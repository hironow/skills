package core

import (
	"regexp"
	"slices"
	"strconv"
	"strings"
)

// Expansion is a part of a Word that a variable or a printed text fills in.
// Start and End give its place in the word's Value.
type Expansion struct {
	Start, End int
	Name       string
	Fallbacks  [][]string
	Quoted     bool
	EachField  bool
	IsPlain    bool
}

// anyName stands for every variable in ScriptFacts.UnknownNames.
const anyName = "="

// Assignment gives a variable one value, or one value after another for the
// words of a for loop.
type Assignment struct {
	Name     string
	Words    []Word
	Appends  bool
	EachWord bool
	IsMaybe  bool
}

const (
	maxVariableValues = 1024
	maxRemoteLookups  = 20
	judgeCost         = 64
	patVariableName   = `^[A-Za-z_][A-Za-z0-9_]*$`
	patReadArray      = `^-[a-zA-Z]*a$`
	patEchoFlag       = `^-[neE]+$`
	plainWordBytes    = "-+@%=:,./_0123456789abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ"
)

// spend counts work on code inside code. It reports false when the limit is
// reached, and the code counts as unread.
func (s *evalState) spend(size int) bool {
	s.codeBytes += size
	if s.codeBytes > maxCodeBytes {
		s.exceedsLimit = true
		s.runsUnseenCode = true
		return false
	}
	return true
}

// judgeCommand judges a command as it is written, and once more for each value
// that the script gives to its variables, the last value first.
func (s *evalState) judgeCommand(ev ScriptEvent) {
	if s.codeDepth > 0 && !s.spend(16) {
		return
	}
	for _, a := range ev.Assignments {
		s.assign(a)
	}
	before := cwdFrame{s.cwd, s.cwdUnresolved, s.cdCount}
	s.judgeOnce(ev)
	after := cwdFrame{s.cwd, s.cwdUnresolved, s.cdCount}
	words := slices.Clone(ev.Words)
	for _, r := range ev.Redirects {
		words = append(words, r.Target)
	}
	for round := range s.countRounds(words) {
		if !s.spend(judgeCost + s.filledSize(words, round)) {
			return
		}
		filled := ScriptEvent{Kind: ev.Kind, Words: s.fillWords(ev.Words, round)}
		for _, r := range ev.Redirects {
			for _, target := range s.fillWords([]Word{r.Target}, round) {
				text := r.Text
				if r.IsHereString {
					text = target.Value
				}
				filled.Redirects = append(filled.Redirects, Redirect{Target: target, IsWrite: r.IsWrite, Text: text})
			}
		}
		s.cwd, s.cwdUnresolved, s.cdCount = before.cwd, before.unresolved, before.cdCount
		s.noteFilledText(filled.Words)
		s.judgeOnce(filled)
		s.cwd, s.cwdUnresolved, s.cdCount = after.cwd, after.unresolved, after.cdCount
	}
}

// noteFilledText hands to the line rules the words that only they judge.
func (s *evalState) noteFilledText(words []Word) {
	idx, _ := findCommand(s.goos, words)
	if idx < len(words) && isUnknownCommand(commandName(s.goos, words[idx].Value)) {
		s.commandLines = append(s.commandLines, joinWords(words[idx:], wordSource))
	}
	reHumanText := regexp.MustCompile(patHumanTrailer + "|" + patHumanComment)
	for _, w := range words {
		if len(w.Expansions) == 0 && w.wasFilled && reHumanText.MatchString(w.Value) {
			s.commandLines = append(s.commandLines, w.Value)
		}
	}
}

func (s *evalState) assign(a Assignment) {
	for round := range max(1, s.countRounds(a.Words)) {
		if !s.spend(s.filledSize(a.Words, round)) {
			return
		}
		var fields []string
		for _, w := range s.fillWords(a.Words, round) {
			if a.EachWord {
				s.addValue(a.Name, []string{w.Value})
			}
			fields = append(fields, w.Value)
		}
		if old := s.values[a.Name]; a.Appends && len(old) > 0 {
			fields = appendFields(old[len(old)-1], fields)
		}
		if !a.EachWord {
			s.addValue(a.Name, fields)
		}
	}
}

func appendFields(old, added []string) []string {
	if len(old) == 1 && len(added) == 1 {
		return []string{old[0] + added[0], old[0] + " " + added[0]}
	}
	return slices.Concat(old, added)
}

func (s *evalState) addValue(name string, fields []string) {
	if len(fields) == 0 {
		fields = []string{""}
	}
	s.noteHooksSwitch(name + "=" + strings.Join(fields, " "))
	kept := slices.DeleteFunc(s.values[name], func(v []string) bool { return slices.Equal(v, fields) })
	if len(kept) == maxVariableValues {
		s.exceedsLimit = true
		s.runsUnseenCode = true
		kept = kept[1:]
	}
	s.values[name] = append(kept, fields)
}

func (s *evalState) valuesOf(e Expansion) [][]string {
	if len(e.Fallbacks) == 0 && len(s.arguments) == 0 {
		return s.values[e.Name]
	}
	values := slices.Clone(e.Fallbacks)
	if e.Name == "@" || e.Name == "*" {
		return append(values, s.arguments...)
	}
	if position, err := strconv.Atoi(e.Name); err == nil {
		for _, a := range s.arguments {
			if 0 < position && position <= len(a) {
				values = append(values, a[position-1:position])
			}
		}
	}
	return append(values, s.values[e.Name]...)
}

// assignWords gives a variable its value for each word such as f=x behind env.
func (s *evalState) assignWords(words []Word) {
	reAssignment := regexp.MustCompile(patAssignment)
	for _, w := range words {
		s.noteHooksSwitch(w.Value)
		if name, value, _ := strings.Cut(w.Value, "="); !w.HasExpansion && reAssignment.MatchString(w.Value) {
			s.addValue(strings.TrimSuffix(name, "+"), []string{value})
		}
	}
}

// noteRead gives the variables of read and mapfile the text that stands in the
// script as their input. One variable takes a line, several take its words.
func (s *evalState) noteRead(command string, args []Word, redirects []Redirect) {
	if command != "read" && command != "mapfile" && command != "readarray" {
		return
	}
	var names []string
	reName := regexp.MustCompile(patVariableName)
	for _, a := range args {
		if reName.MatchString(a.Value) {
			names = append(names, a.Value)
		}
	}
	switch {
	case len(names) > 0:
	case command == "read":
		names = []string{"REPLY"}
	default:
		names = []string{"MAPFILE"}
	}
	readsArray := command != "read" || slices.ContainsFunc(args, func(w Word) bool { return regexp.MustCompile(patReadArray).MatchString(w.Value) })
	for _, text := range appendTexts(s.inputs, redirects) {
		if !s.spend(judgeCost + len(text)) {
			return
		}
		lines := strings.Split(strings.TrimRight(text, "\n"), "\n")
		if command == "read" && readsArray {
			lines = strings.Fields(text)
		}
		if readsArray {
			s.addValue(names[len(names)-1], lines)
			continue
		}
		for _, line := range lines {
			s.readLine(names, line)
		}
	}
}

func (s *evalState) readLine(names []string, line string) {
	separators := " \t"
	if ifs := s.values["IFS"]; len(ifs) > 0 {
		separators += strings.Join(ifs[len(ifs)-1], " ")
	}
	for i, name := range names {
		line = strings.TrimLeft(line, separators)
		end := strings.IndexAny(line, separators)
		if i == len(names)-1 || end < 0 {
			end = len(line)
		}
		s.addValue(name, []string{line[:end]})
		line = line[end:]
	}
}

func appendTexts(texts []string, redirects []Redirect) []string {
	texts = slices.Clip(texts)
	for _, r := range redirects {
		if r.Text != "" {
			texts = append(texts, r.Text)
		}
	}
	return texts
}

func (s *evalState) defineShellAliases(args []Word) {
	for _, a := range args {
		if name, code, ok := strings.Cut(a.Value, "="); ok && s.spend(judgeCost+len(code)) {
			s.functions[name] = ParseBashScript(code + ` "$@"`).Events
		}
	}
}

// setArguments reads the arguments that set gives to the script: all that
// follow its flags.
func (s *evalState) setArguments(args []Word) {
	for i := 0; i < len(args); i++ {
		switch v := args[i].Value; {
		case v == "--":
			s.addArguments(args[i+1:])
			return
		case strings.HasPrefix(v, "-") || strings.HasPrefix(v, "+"):
			if strings.HasSuffix(v, "o") {
				i++
			}
		default:
			s.addArguments(args[i:])
			return
		}
	}
}

func echoedText(args []Word) string {
	reEchoFlag := regexp.MustCompile(patEchoFlag)
	readsEscapes := false
	for len(args) > 0 && reEchoFlag.MatchString(args[0].Value) {
		readsEscapes = readsEscapes || strings.Contains(args[0].Value, "e")
		args = args[1:]
	}
	text := joinWords(args, wordValue)
	if readsEscapes {
		return unescape(text)
	}
	return strings.ReplaceAll(text, `\n`, "\n")
}

func wordValues(words []Word) []string {
	values := make([]string, len(words))
	for i, w := range words {
		values[i] = w.Value
	}
	return values
}

func (s *evalState) addArguments(words []Word) {
	s.arguments = append(slices.Clip(s.arguments), wordValues(words))
}

// callFunction judges the body of a function with the arguments of a call.
// Code that is judged later, such as a substitution in the body, sees the
// arguments of every call.
func (s *evalState) callFunction(name string, body []ScriptEvent, args []Word) {
	call := name + " " + joinWords(args, wordSource)
	if slices.Contains(s.activeCalls, call) {
		return
	}
	if s.codeDepth == maxCodeDepth {
		s.exceedsLimit = true
		s.runsUnseenCode = true
		return
	}
	s.activeCalls = append(s.activeCalls, call)
	defer func() { s.activeCalls = s.activeCalls[:len(s.activeCalls)-1] }()
	outer := s.arguments
	s.arguments = nil
	s.addArguments(args)
	given := s.arguments
	frame := cwdFrame{s.cwd, s.cwdUnresolved, s.cdCount}
	s.codeDepth++
	s.walkEvents(body)
	s.codeDepth--
	s.cwd, s.cwdUnresolved, s.cdCount = frame.cwd, frame.unresolved, frame.cdCount
	s.arguments = slices.Concat(given, outer)
	if len(s.arguments) > maxVariableValues {
		s.exceedsLimit = true
		s.runsUnseenCode = true
		s.arguments = s.arguments[:maxVariableValues]
	}
}

func (s *evalState) countRounds(words []Word) int {
	rounds := 0
	for _, w := range words {
		for _, e := range w.Expansions {
			rounds = max(rounds, len(s.valuesOf(e)))
		}
	}
	return rounds
}

// filledSize returns how much text and how many words one round puts together.
func (s *evalState) filledSize(words []Word, round int) int {
	size := 0
	if s.codeBytes > maxCodeBytes {
		return size
	}
	for _, w := range words {
		size += len(w.Value) + 1
		for _, e := range w.Expansions {
			if values := s.valuesOf(e); len(values) > 0 {
				for _, field := range values[max(0, len(values)-1-round)] {
					size += len(field) + 1
				}
			}
		}
	}
	return size
}

// fillWords fills in the values of one round; round 0 has the last values.
func (s *evalState) fillWords(words []Word, round int) []Word {
	var filled []Word
	for _, w := range words {
		if len(w.Expansions) == 0 {
			filled = append(filled, w)
			continue
		}
		filled = append(filled, fillWord(w, func(e Expansion) []string {
			values := s.valuesOf(e)
			if len(values) == 0 {
				return nil
			}
			return values[max(0, len(values)-1-round)]
		})...)
	}
	return filled
}

// fillWord splits an unquoted value into words the way the shell does.
func fillWord(w Word, valueOf func(Expansion) []string) []Word {
	var done []string
	text, from := "", 0
	quoted, unknown := false, w.HasOtherExpansion
	for _, e := range w.Expansions {
		text += w.Value[from:e.Start]
		from = e.End
		quoted = quoted || e.Quoted
		value := valueOf(e)
		switch {
		case value == nil:
			unknown = true
			text += w.Value[e.Start:e.End]
			continue
		case !e.Quoted:
			value = splitBlanks(strings.Join(value, " "))
		case !e.EachField:
			value = []string{strings.Join(value, " ")}
		}
		for i, field := range value {
			if i > 0 {
				done = append(done, text)
				text = ""
			}
			text += field
		}
	}
	done = append(done, text+w.Value[from:])
	var words []Word
	for _, v := range done {
		if v == "" && !quoted {
			continue
		}
		words = append(words, Word{Value: v, Source: quoteWord(v), HasExpansion: unknown, HasCmdSubst: w.HasCmdSubst && strings.Contains(v, "$()"), wasFilled: true})
	}
	return words
}

// splitBlanks splits text at blanks. A blank at an end leaves an empty field there.
func splitBlanks(text string) []string {
	fields := strings.Fields(text)
	if strings.TrimLeft(text, " \t\n") != text {
		fields = slices.Insert(fields, 0, "")
	}
	if strings.TrimRight(text, " \t\n") != text {
		fields = append(fields, "")
	}
	return fields
}

func quoteWord(value string) string {
	if value != "" && strings.Trim(value, plainWordBytes) == "" {
		return value
	}
	return "'" + strings.ReplaceAll(value, "'", `'\''`) + "'"
}
