package core

import (
	"maps"
	"regexp"
	"slices"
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
	isOutput   bool
	isIndirect bool
	operator   valueOperator
	key        string
}

// Assignment gives a variable one value, or one value after another for the
// words of a for loop. When it Replaces, the old value is gone after it.
type Assignment struct {
	Name     string
	Words    []Word
	Appends  bool
	EachWord bool
	IsMaybe  bool
	Replaces bool

	isReference bool
	isText      bool
	isList      bool
}

const (
	maxVariableValues = 1024
	maxRemoteLookups  = 20
	maxCombinations   = maxVariableValues
	maxAppendedValues = 8
	judgeCost         = 64
	railCost          = 8
	wordCost          = 8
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

func (s *evalState) judgeCommand(ev ScriptEvent) {
	if s.codeDepth > 0 && !s.spend(16) {
		return
	}
	splitsAnew := s.unknownNames[anyName]
	for _, a := range ev.Assignments {
		s.assign(a)
	}
	if len(ev.Words) > 0 && ev.Words[0].Value == "read" {
		s.unknownNames[anyName] = splitsAnew
	}
	ev.Redirects = s.fillHeredocs(ev.Redirects)
	ev.Words = s.withLoopWords(ev.Words)
	words := slices.Clone(ev.Words)
	for _, r := range ev.Redirects {
		words = append(words, r.Target)
	}
	start, printed := s.workDirs, len(s.printed)
	if s.judgeKnownForms(ev, words) {
		return
	}
	after := s.workDirs
	s.workDirs, s.printed = start, s.printed[:printed]
	s.judgeForms(ev, newValueForms(words, s.valuesOf))
	s.workDirs = after.or(s.workDirs)
}

// judgeForms judges a command once for each combination of values.
func (s *evalState) judgeForms(ev ScriptEvent, forms valueForms) {
	start, end, outer := s.workDirs, s.workDirs, s.guessesOutput
	defer func() { s.guessesOutput = outer }()
	if idx, _ := findCommand(s.goos, ev.Words); !forms.isAll && idx < len(ev.Words) && (ev.Words[idx].HasExpansion || isJudgedOperand(ev.Words[idx].Value)) {
		s.exceedsLimit = true
	}
	s.guessesOutput = slices.ContainsFunc(ev.Words, s.holdsGuess)
	guesses := s.guessesOutput
	for round := range forms.rounds {
		if !s.spend(judgeCost + forms.size(ev, round)) {
			return
		}
		filled := ScriptEvent{Kind: ev.Kind, Words: forms.fill(ev.Words, round), isCertain: ev.isCertain && forms.rounds == 1}
		for _, r := range ev.Redirects {
			for _, target := range forms.fill([]Word{r.Target}, round) {
				text := r.Text
				if r.IsHereString {
					text = target.Value
				}
				r.Target, r.Text = target, text
				filled.Redirects = append(filled.Redirects, r)
			}
		}
		s.workDirs = start
		s.guessesOutput = guesses
		s.noteFilledText(filled.Words)
		s.judgeOnce(filled)
		if round == 0 {
			end = s.workDirs
		}
		end = end.or(s.workDirs)
	}
	s.workDirs = end
}

// holdsGuess reports whether a word holds the output of a program that the guard
// does not run. The guard then knows the words of the output, but not their order.
func (s *evalState) holdsGuess(w Word) bool {
	return slices.ContainsFunc(w.Expansions, func(e Expansion) bool {
		return e.isOutput && !s.knownOutputs[e.Name] || s.unknownNames[e.Name] && !s.isLoopWord[e.Name]
	})
}

// fillHeredocs adds the texts that here-documents have with the values of their
// variables. Not all combinations are read, but each value is. A text that can
// have only one value of each takes the place of the one with the names.
func (s *evalState) fillHeredocs(redirects []Redirect) []Redirect {
	for i, r := range slices.Clip(redirects) {
		if len(r.heredoc.Expansions) == 0 {
			continue
		}
		text := []Word{r.heredoc}
		forms := newValueForms(text, s.knownValuesOf)
		isKnown := forms.rounds == 1 && s.areKnown(text)
		if !isKnown {
			forms = newValueForms(text, s.valuesOf)
			forms.isAll = false
		}
		for round := range forms.most {
			if !s.spend(judgeCost + forms.sizeOf(text, round)) {
				return redirects
			}
			filled := forms.fill(text, round)
			if isKnown {
				redirects = slices.Clone(redirects)
				redirects[i].Text, redirects[i].heredoc = joinWords(filled, wordValue), Word{}
				continue
			}
			for _, w := range filled {
				redirects = append(slices.Clip(redirects), Redirect{Text: w.Value, isOtherInput: true})
			}
		}
	}
	return redirects
}

// noteFilledText hands to the line rules the words that only they judge.
func (s *evalState) noteFilledText(words []Word) {
	idx, _ := findCommand(s.goos, words)
	if idx < len(words) && isUnknownCommand(nameAt(s.goos, words, idx)) {
		s.commandLines = append(s.commandLines, joinWords(words[idx:], wordSource))
	}
	for _, w := range words {
		if w.wasFilled && s.humanText.MatchString(w.Value) {
			s.commandLines = append(s.commandLines, w.Value)
		}
	}
}

// assign gives a variable its values. A path with one pattern behind another,
// as a walk through directories makes it, counts as a path with one pattern.
func (s *evalState) assign(a Assignment) {
	switch {
	case a.isText:
		s.assignText(a)
		return
	case s.isReference(a):
		s.refer(a)
		return
	}
	before := s.possibleValues(a.Name)
	forms := newValueForms(a.Words, s.valuesOf)
	replaces := a.Replaces && forms.isAll && !s.isShared[s.variable(a.Name)]
	if a.IsMaybe && !replaces && len(before) == 0 {
		s.addValue(a.Name, []string{""})
	}
	s.isLoopWord[a.Name] = a.EachWord && !slices.ContainsFunc(a.Words, func(w Word) bool { return w.HasExpansion && !w.wasSplit })
	if a.Name == "IFS" {
		s.unknownNames[anyName] = true
	}
	if !s.areKnown(a.Words) {
		s.unknownNames[a.Name] = true
	}
	var results [][]string
	for round := range max(1, forms.rounds) {
		if !s.spend(forms.sizeOf(a.Words, round)) {
			break
		}
		filled := forms.fill(a.Words, round)
		for i := range filled {
			for filled[i].HasExpansion && strings.Contains(filled[i].Value, "/*/*") {
				filled[i].Value = strings.ReplaceAll(filled[i].Value, "/*/*", "/*")
			}
		}
		results = append(results, wordValues(filled))
		if bare := withoutUnknown(filled); bare != nil {
			results = append(results, bare)
		}
	}
	if replaces {
		s.setCurrent(a.Name, nil, true)
	}
	for _, fields := range results {
		if !a.EachWord && !a.isList {
			fields = []string{strings.Join(fields, " ")}
		}
		switch {
		case a.EachWord:
			for _, field := range fields {
				s.addValue(a.Name, []string{field})
			}
		case a.Appends && len(before) > 0:
			for _, old := range before[max(0, len(before)-maxAppendedValues):] {
				s.addValue(a.Name, appendFields(old, fields, a.isList))
			}
		default:
			s.addValue(a.Name, fields)
		}
	}
}

// withoutUnknown returns the values that words have when all that is unknown in
// them is empty, or nil when that gives no flag and no command.
func withoutUnknown(words []Word) []string {
	values := wordValues(words)
	matters := false
	for i, w := range words {
		if text := knownText(w); text != w.Value && (strings.HasPrefix(text, "-") || isJudgedOperand(text)) {
			values[i] = text
			matters = true
		}
	}
	if !matters {
		return nil
	}
	return values
}

// appendFields returns what a+=(b) gives, or a+=b, which makes the text of the
// first element longer.
func appendFields(old, added []string, isList bool) []string {
	if isList || len(old) == 0 {
		return slices.Concat(old, added)
	}
	return slices.Concat([]string{old[0] + strings.Join(added, " ")}, old[1:])
}

func (s *evalState) addValue(name string, fields []string) {
	if len(fields) == 0 {
		fields = []string{""}
	}
	s.noteHooksSwitch(name + "=" + strings.Join(fields, " "))
	switch {
	case holdsShellCode(name):
		s.judgeTool(strings.Join(fields, " "))
	case name == "BASH_ENV" || name == "ENV":
		s.runFile(Word{Value: strings.Join(fields, " ")}, nil, false)
	}
	s.releases = s.releases || (name == "TBD_ADMIN_LAND" || name == "TBD_RELEASE_MANAGER") && strings.Join(fields, "") != ""
	s.keepValue(name, fields)
}

func (s *evalState) valuesOf(e Expansion) [][]string {
	values := s.valuesOfName(e.Name)
	if e.isIndirect {
		values = s.valuesBehind(e.Name)
	}
	if e.operator.name != "" {
		values = s.changeValues(e, values)
	}
	if len(e.Fallbacks) == 0 {
		return values
	}
	return slices.Concat(e.Fallbacks, values)
}

// assignWords gives a variable its value for each word such as f=x behind env.
func (s *evalState) assignWords(words []Word) {
	for _, w := range words {
		s.noteHooksSwitch(w.Value)
		if name, value, _ := strings.Cut(w.Value, "="); !w.HasExpansion && regexp.MustCompile(patAssignment).MatchString(w.Value) {
			name = strings.TrimSuffix(name, "+")
			s.addValue(name, []string{value})
			s.unknownNames[name] = true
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
		if delimiter := readDelimiter(args); delimiter != "" {
			lines = strings.Split(strings.TrimRight(text, "\n"), delimiter)
		}
		if command == "read" && readsArray {
			separators := s.fieldSeparators() + "\n"
			lines = strings.FieldsFunc(text, func(r rune) bool { return strings.ContainsRune(separators, r) })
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

// readDelimiter returns the character that ends a line for read or mapfile, when
// -d gives one.
func readDelimiter(args []Word) string {
	for i, a := range args {
		flags, delimiter, hasFlag := strings.Cut(a.Value, "d")
		switch {
		case !hasFlag || !strings.HasPrefix(flags, "-"):
		case delimiter != "":
			return delimiter[:1]
		case i+1 < len(args) && args[i+1].Value != "":
			return args[i+1].Value[:1]
		}
	}
	return ""
}

func (s *evalState) fieldSeparators() string {
	if ifs := s.possibleValues("IFS"); len(ifs) > 0 {
		return " \t" + strings.Join(ifs[len(ifs)-1], " ")
	}
	return " \t"
}

func (s *evalState) readLine(names []string, line string) {
	separators := s.fieldSeparators()
	for i, name := range names {
		line = strings.TrimLeft(line, separators)
		field := line
		if end := strings.IndexAny(line, separators); end != -1 && i != len(names)-1 {
			field = line[:end]
		}
		s.addValue(name, []string{field})
		line = line[len(field):]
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

func echoedText(args []Word) string {
	readsEscapes := false
	for len(args) > 0 && strings.HasPrefix(args[0].Value, "-") && regexp.MustCompile(patEchoFlag).MatchString(args[0].Value) {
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

// valueForms holds the combinations of values that words can take.
type valueForms struct {
	values map[string][][]string
	counts map[string]int
	names  []string
	rounds int
	most   int
	isAll  bool
}

func newValueForms(words []Word, valuesOf func(Expansion) [][]string) valueForms {
	f := valueForms{values: map[string][][]string{}, counts: map[string]int{}, isAll: true}
	for _, w := range words {
		for _, e := range w.Expansions {
			values, ok := f.values[expansionKey(e)]
			if !ok {
				values = valuesOf(e)
				f.values[expansionKey(e)] = values
			}
			if n := len(values); n > 0 {
				f.counts[e.Name] = max(f.counts[e.Name], n)
			}
		}
	}
	if len(f.counts) == 0 {
		return f
	}
	f.names = slices.Sorted(maps.Keys(f.counts))
	f.rounds = 1
	for _, n := range f.counts {
		f.most = max(f.most, n)
		f.rounds = min(f.rounds*n, maxCombinations+1)
	}
	if f.rounds > maxCombinations {
		f.rounds, f.isAll = f.most, false
	}
	return f
}

func expansionKey(e Expansion) string {
	if e.key != "" {
		return e.key
	}
	parts := []string{e.Name}
	for _, fallback := range e.Fallbacks {
		parts = append(parts, strings.Join(fallback, "\x01"))
	}
	return strings.Join(parts, "\x00")
}

func (f valueForms) pick(e Expansion, round int) []string {
	values := f.values[expansionKey(e)]
	if len(values) == 0 {
		return nil
	}
	for _, name := range f.names {
		if name == e.Name || !f.isAll {
			break
		}
		round /= f.counts[name]
	}
	return values[len(values)-1-round%len(values)]
}

func (f valueForms) size(ev ScriptEvent, round int) int {
	size := f.sizeOf(ev.Words, round)
	for _, r := range ev.Redirects {
		size += f.sizeOf([]Word{r.Target}, round)
	}
	return size
}

// sizeOf returns how much text and how many words one round puts together.
func (f valueForms) sizeOf(words []Word, round int) int {
	size := 0
	for _, w := range words {
		size += len(w.Value) + 1
		for _, e := range w.Expansions {
			for _, field := range f.pick(e, round) {
				size += len(field) + wordCost*(1+strings.Count(field, " "))
			}
		}
	}
	return size
}

// fill returns the words of one round. Round 0 has the last value of each
// variable. Not all combinations are judged when there are too many.
func (f valueForms) fill(words []Word, round int) []Word {
	var filled []Word
	for _, w := range words {
		if len(w.Expansions) == 0 {
			filled = append(filled, w)
			continue
		}
		filled = append(filled, fillWord(w, func(e Expansion) []string { return f.pick(e, round) })...)
	}
	return filled
}

// fillWord splits an unquoted value into words the way the shell does.
func fillWord(w Word, valueOf func(Expansion) []string) []Word {
	var words []Word
	var text, known strings.Builder
	from := 0
	quoted, unknown := false, w.HasOtherExpansion
	add := func(value string) {
		text.WriteString(value)
		known.WriteString(value)
	}
	end := func() {
		words = append(words, Word{Value: text.String(), known: known.String()})
		text.Reset()
		known.Reset()
	}
	for _, e := range w.Expansions {
		text.WriteString(w.Value[from:e.Start])
		known.WriteString(textBetween(w.Value, from, e.Start, w.unknown))
		from = e.End
		quoted = quoted || e.Quoted
		value := valueOf(e)
		switch {
		case value == nil:
			unknown = true
			text.WriteString(w.Value[e.Start:e.End])
			continue
		case !e.Quoted:
			value = splitBlanks(strings.Join(value, " "))
		case !e.EachField:
			value = []string{strings.Join(value, " ")}
		}
		words = slices.Grow(words, len(value))
		for i, field := range value {
			if i > 0 {
				end()
			}
			add(field)
		}
	}
	text.WriteString(w.Value[from:])
	known.WriteString(textBetween(w.Value, from, len(w.Value), w.unknown))
	end()
	words = slices.DeleteFunc(words, func(v Word) bool { return v.Value == "" && !quoted })
	for i := range words {
		v := &words[i]
		v.Source = quoteWord(v.Value)
		v.HasExpansion = unknown
		v.wasSplit = w.wasSplit
		v.HasCmdSubst = w.HasCmdSubst && strings.Contains(v.Value, "$()")
		v.wasFilled = true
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
