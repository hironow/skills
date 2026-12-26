package core

import (
	"maps"
	"regexp"
	"slices"
	"strings"
)

const (
	maxCodeDepth = 8
	maxCodeBytes = 16 * maxGuardTotalBytes

	patEnvSplits = `^-[a-zA-Z0]*S`
)

func (s *evalState) walkScript(sc ScriptFacts) {
	for _, name := range sc.UnknownNames {
		s.unknownNames[name] = true
	}
	s.hasUnseenCalls = sc.sharesFunctions
	s.walkEvents(sc.Events)
	s.isAnyMoment = true
	s.judgeTraps(0)
	for i := 0; s.readsCode && i < len(s.texts); i++ {
		s.judgeShellCode([]Word{{Value: s.texts[i]}})
	}
	if s.readsPatch {
		s.judgePatches()
	}
	s.judgeXargsCommands()
	s.runsUnseenCode = s.runsUnseenCode || s.hasUnknownBody && s.hasUnseenCalls
}

// judgeXargsCommands judges each command that xargs runs with each text of the
// script. What a command prints can only reach the next one of its pipeline. A
// command that comes again only gets the texts that the one in front of it prints.
func (s *evalState) judgeXargsCommands() {
	texts, printedBy := uniqueTexts(s.texts), map[string][]string{}
	names := s.fileNames(texts)
	var last xargsRun
	var printed []string
	for i, run := range s.xargsRuns {
		inputs := texts
		source := joinWords(run.command, wordSource) + "\x00" + joinWords(run.command, wordValue)
		isPassedOn := i+1 < len(s.xargsRuns) && s.xargsRuns[i+1].pipeline == run.pipeline
		if !isPassedOn && s.takesOnlyFiles(run.command) {
			inputs = names
			source += "\x00"
		}
		before, isAgain := printedBy[source]
		if isAgain {
			inputs = nil
		}
		if run.pipeline == last.pipeline {
			inputs = uniqueTexts(slices.Concat(inputs, printed))
		}
		last = run
		start := len(s.texts)
		for _, text := range inputs {
			if !s.spend(judgeCost + len(text) + len(s.written.texts)/8) {
				return
			}
			files := s.written.texts
			s.written.texts = maps.Clone(files)
			s.judgeRunCommand(fillXargs(run.command, text))
			s.written.texts = files
		}
		printed = uniqueTexts(slices.Concat(before, s.texts[start:]))
		printedBy[source] = printed
	}
}

// fileNames returns the words of the texts that matter to a command that takes
// them for names of files: guard rails and flags. A plain name stands for the rest.
func (s *evalState) fileNames(texts []string) []string {
	names := []string{"x"}
	for _, text := range texts {
		mentions := s.mentionsGuardPath(text)
		for word := range strings.FieldsSeq(text) {
			if strings.HasPrefix(strings.TrimLeft(word, `"'`), "-") || mentions && s.mentionsGuardPath(word) || s.canMatchGuardPath(word) {
				names = append(names, word)
			}
		}
	}
	return uniqueTexts(names)
}

// canMatchGuardPath reports whether a pattern that spells a hidden name can
// match a guard rail.
func (s *evalState) canMatchGuardPath(word string) bool {
	spellsHidden := s.matchesDots || word[0] == '.' || strings.Contains(word, "/.")
	return hasPattern(word) && spellsHidden && s.spend(judgeCost) && slices.ContainsFunc(s.resolveAll(slashPath(s.goos, word)), s.canBeGuardPath)
}

// takesOnlyFiles reports whether a command of xargs takes each word of its
// input for the name of a file, unless it is a flag.
func (s *evalState) takesOnlyFiles(command []Word) bool {
	idx, _ := findCommand(s.goos, command)
	if idx > 0 || len(command) == 0 {
		return false
	}
	switch nameAt(s.goos, command, 0) {
	case "git", "find", "awk", "gawk", "mawk":
		return false
	case "sed":
		scripts := sedScripts(command[1:])
		if len(scripts) == 0 || slices.ContainsFunc(scripts, func(script string) bool { return strings.Contains(script, "{}") }) {
			return false
		}
	}
	return s.runsNoCode(command)
}

func uniqueTexts(texts []string) []string {
	isKnown := make(map[string]bool, len(texts))
	var unique []string
	for _, text := range texts {
		if !isKnown[text] {
			isKnown[text] = true
			unique = append(unique, text)
		}
	}
	return unique
}

// judgeTraps judges the code of each trap that a process set, where it runs: at
// the end of the process.
func (s *evalState) judgeTraps(before int) {
	for len(s.traps) > before {
		code := s.traps[before]
		s.traps = slices.Delete(s.traps, before, before+1)
		s.judgeTrap(code)
	}
}

func (s *evalState) judgeTrap(code []Word) {
	outer := s.workDirs
	s.noteUnread(code)
	s.judgeCode(joinWords(code, wordValue))
	s.workDirs = outer
}

// fillXargs returns the command that xargs runs when it reads text.
func fillXargs(command []Word, text string) []Word {
	text = strings.TrimRight(text, "\n")
	if i := slices.IndexFunc(command, func(w Word) bool { return strings.Contains(w.Value, "{}") }); i >= 0 {
		filled := slices.Clone(command)
		filled[i].Value = strings.ReplaceAll(filled[i].Value, "{}", text)
		return filled
	}
	filled := slices.Clip(command)
	for _, v := range strings.Fields(text) {
		filled = append(filled, Word{Value: v, Source: v})
	}
	return filled
}

// judgeRunCommand judges words that another command runs as a command.
func (s *evalState) judgeRunCommand(words []Word) {
	if s.codeDepth == maxCodeDepth || !s.spend(len(joinWords(words, wordSource))) {
		s.runsUnseenCode = true
		return
	}
	outer := s.workDirs
	s.codeDepth++
	s.judgeOnce(ScriptEvent{Kind: EventCommand, Words: words, isProgram: true})
	s.codeDepth--
	s.workDirs = outer
}

// judgeOperandCommand judges the command among the operands of a command that
// the guard does not know, such as flock or uv run. It may run on another machine.
func (s *evalState) judgeOperandCommand(name string, args []Word) {
	s.judgeRelease(name, args)
	start := slices.IndexFunc(args, func(w Word) bool {
		return w.Value == "--" || w.Source == w.Value && (isJudgedOperand(w.Value) || isWriter(w.Value))
	})
	if start < 0 || takesNoCommand(name) {
		return
	}
	words := args[start:]
	switch words[0].Value {
	case "--":
		words = words[1:]
	case "sh", "bash", "zsh", "fish", "dash", "ksh":
		if code, _ := shellCode(words[1:]); code == nil {
			return
		}
	}
	outer, writes, isUnresolved := s.mayRunElsewhere, s.writesGuardrail, s.targetUnresolved
	s.mayRunElsewhere = true
	s.judgeRunCommand(words)
	s.mayRunElsewhere = outer
	if name == "ssh" {
		s.writesGuardrail, s.targetUnresolved = writes, isUnresolved
	}
}

// judgeCode judges a text that a command runs in the same shell. Code inside
// code is read down to maxCodeDepth and up to maxCodeBytes in all.
func (s *evalState) judgeCode(code string) {
	if s.codeDepth == maxCodeDepth || !s.spend(len(code)) {
		s.exceedsLimit = true
		s.runsUnseenCode = true
		return
	}
	facts := parseBash(code, true)
	s.runsUnseenCode = s.runsUnseenCode || facts.HasUnseenCode || facts.TooLarge
	s.hidesGit = s.hidesGit || facts.IsUnparsed && mentionsGit(code)
	for _, name := range facts.UnknownNames {
		s.unknownNames[name] = true
	}
	s.hasUnseenCalls = s.hasUnseenCalls || facts.sharesFunctions
	s.commandLines = append(append(s.commandLines, facts.Lines...), facts.Substitutions...)
	changes := len(s.journal)
	s.codeDepth++
	s.walkEvents(facts.Events)
	s.codeDepth--
	s.joinChanges(changes)
}

// judgeShellCode judges words that a command hands to a new shell: one word is
// code, several are a command and its arguments. The code sees args as $1, $2 and so on.
func (s *evalState) judgeShellCode(words []Word, args ...Word) {
	code := joinWords(words, wordSource)
	if len(words) == 1 {
		code = words[0].Value
		s.noteUnread(words)
	}
	outer, outerStart, knewArguments := s.workDirs, s.processStart, s.knowsArguments
	traps, changes := len(s.traps), len(s.journal)
	s.replaceArguments(argumentLists(args), true)
	s.knowsArguments = s.areArgumentsKnown(args)
	s.ownProcess++
	s.processStart = len(s.journal)
	s.judgeCode(code)
	s.judgeTraps(traps)
	s.ownProcess--
	s.undoChanges(changes)
	s.workDirs, s.processStart, s.knowsArguments = outer, outerStart, knewArguments
}

// noteUnread records that code holds parts that only the run decides.
func (s *evalState) noteUnread(code []Word) {
	for _, w := range code {
		s.runsUnseenCode = s.runsUnseenCode || w.HasExpansion
		s.readsCode = s.readsCode || w.HasCmdSubst
	}
}

func (s *evalState) judgeShell(args []Word) {
	if checksSyntax(args) {
		return
	}
	code, operands := shellCode(args)
	before := s.otherCommands
	if code != nil {
		changes := len(s.journal)
		if len(operands) > 0 {
			s.setCurrent("0", [][]string{{operands[0].Value}}, false)
		}
		s.judgeShellCode(code, operands[min(1, len(operands)):]...)
		s.undoChanges(changes)
	}
	valueNext := false
	for i, a := range args {
		if valueNext {
			valueNext = false
			continue
		}
		v := a.Value
		switch {
		case strings.HasPrefix(v, "--command") || strings.HasPrefix(v, "--init-command"):
			s.runsUnseenCode = true
			return
		case v == "--rcfile" || v == "--init-file":
			valueNext = true
		case strings.HasPrefix(v, "--"):
		case len(v) >= 2 && v[0] == '-' && strings.ContainsAny(v[1:], "cs"):
			if code == nil && s.judgeInputCode(args[i+1:]) {
				return
			}
			s.runsUnseenCode = s.runsUnseenCode || code == nil || s.otherCommands > before
			s.readsCode = s.readsCode || code == nil
			return
		case len(v) >= 2 && (v[0] == '-' || v[0] == '+') && (v[len(v)-1] == 'o' || v[len(v)-1] == 'O'):
			valueNext = true
		case len(v) >= 1 && (v[0] == '-' || v[0] == '+'):
		default:
			s.readsCode = s.readsCode || isProcessSubstitution(a) || isStandardInput(v)
			s.otherCommands++
			s.judgeRelease(commandName(s.goos, v), args[i+1:])
			s.runFile(a, args[i+1:], false)
			return
		}
	}
	if !s.judgeInputCode(nil) {
		s.runsUnseenCode = true
		s.readsCode = true
	}
}

// judgeInputCode judges the code that a shell reads from its input. It reports
// false when the command alone does not tell the whole input.
func (s *evalState) judgeInputCode(args []Word) bool {
	code, isWhole := wholeInput(s.ownInputs)
	if !isWhole {
		return false
	}
	before := s.otherCommands
	s.judgeShellCode([]Word{{Value: code}}, operands(args)...)
	s.runsUnseenCode = s.runsUnseenCode || s.otherCommands > before
	return true
}

// wholeInput returns the text that a here-document or a here-string gives to a
// command. It reports false when the redirects alone do not tell the whole text.
func wholeInput(redirects []Redirect) (text string, isWhole bool) {
	var input Redirect
	for _, r := range redirects {
		if !r.IsWrite && !r.isOtherInput {
			input = r
		}
	}
	if input.Text == "" || input.Target.HasExpansion && input.IsHereString || len(input.heredoc.Expansions) > 0 || input.heredoc.HasExpansion {
		return "", false
	}
	return input.Text, true
}

// shellCode returns the code that a shell takes with -c: its first operand
// after all of its options. The operands after it are $0, $1 and so on.
func shellCode(args []Word) (code, operands []Word) {
	takesCode, valueNext := false, false
	for i, a := range args {
		v := a.Value
		code, isCommand := strings.CutPrefix(v, "--command=")
		switch {
		case valueNext:
			valueNext = false
		case isCommand:
			return []Word{{Value: code, HasExpansion: a.HasExpansion, HasCmdSubst: a.HasCmdSubst}}, args[i+1:]
		case v == "--command":
			takesCode = true
		case v == "--rcfile" || v == "--init-file":
			valueNext = true
		case v == "-" || strings.HasPrefix(v, "--"):
		case strings.HasPrefix(v, "-") || strings.HasPrefix(v, "+"):
			takesCode = takesCode || v[0] == '-' && strings.Contains(v, "c")
			valueNext = strings.ContainsAny(v, "oO")
		case takesCode:
			return args[i : i+1], args[i+1:]
		default:
			return nil, nil
		}
	}
	return nil, nil
}

// wrapperDirectory returns the directory in which env -C or sudo -D runs the
// command behind it.
func wrapperDirectory(goos string, words []Word) (dir Word, ok bool) {
	for i, w := range words {
		file, isJoined := strings.CutPrefix(w.Value, "--chdir=")
		first := commandName(goos, words[0].Value)
		switch {
		case isJoined:
			dir, ok = Word{Value: file, HasExpansion: w.HasExpansion}, true
		case w.Value == "--chdir" || w.Value == "-C" && first == "env" || w.Value == "-D" && first == "sudo":
			dir, ok = words[min(i+1, len(words)-1)], true
		}
	}
	return dir, ok
}

// prefixCode returns the code that env -S or rtk, somewhere before the command
// at idx, takes as one string.
func prefixCode(goos string, words []Word, idx int) []Word {
	prefix := ""
	for i := range min(idx, len(words)) {
		v := words[i].Value
		if name := commandName(goos, v); isWrapper(name) {
			prefix = name
			if name == "rtk" {
				if code := rtkCode(words[i+1:]); code != nil {
					return code
				}
			}
			continue
		}
		if prefix != "env" {
			continue
		}
		code, ok := strings.CutPrefix(v, "--split-string=")
		if !ok && regexp.MustCompile(patEnvSplits).MatchString(v) {
			_, code, ok = strings.Cut(v, "S")
		}
		if !ok && v != "--split-string" {
			continue
		}
		split := words[i]
		split.Value = code
		rest := words[i+1:]
		if code == "" && len(rest) > 0 {
			split, rest = rest[0], rest[1:]
		}
		if len(rest) > 0 {
			split.Value += " " + joinWords(rest, wordSource)
		}
		return []Word{split}
	}
	return nil
}

// rtkCode returns the code that rtk run takes with -c, and that rtk err, test
// and summary take after --shell.
func rtkCode(args []Word) []Word {
	sub, shell := "", false
	for i := 0; i < len(args); i++ {
		v := args[i].Value
		code, isCommand := strings.CutPrefix(v, "--command=")
		switch {
		case sub == "" && strings.HasPrefix(v, "-"):
		case sub == "":
			if sub = v; sub != "run" && sub != "err" && sub != "test" && sub != "summary" {
				return nil
			}
		case isCommand:
			return []Word{{Value: code, HasExpansion: args[i].HasExpansion, HasCmdSubst: args[i].HasCmdSubst}}
		case v == "-c" || v == "--command":
			return args[min(i+1, len(args)):min(i+2, len(args))]
		case v == "--shell":
			shell = true
			i++
		case strings.HasPrefix(v, "--shell="):
			shell = true
		case strings.HasPrefix(v, "-"):
		case shell:
			return args[i : i+1]
		default:
			return nil
		}
	}
	return nil
}

func (s *evalState) judgeRebaseCommands(args []Word) {
	for i, a := range args {
		flag, code, joined := strings.Cut(a.Value, "=")
		if strings.HasPrefix(a.Value, "-x") {
			flag, code, joined = "--exec", a.Value[2:], len(a.Value) > 2
		}
		switch {
		case !abbreviates(flag, "--exec", "--ex"):
		case joined:
			s.judgeShellCode([]Word{{Value: code, HasExpansion: a.HasExpansion, HasCmdSubst: a.HasCmdSubst}})
		default:
			s.judgeShellCode(args[min(i+1, len(args)):min(i+2, len(args))])
		}
	}
}

// isUnknownCommand reports whether only the line rules judge a command.
func isUnknownCommand(name string) bool {
	switch name {
	case "dd", "set", "shift", "eval", "trap", "xargs", "find", "cd", "pushd", "popd", "chown", "chgrp", "install", "ln", "source", ".":
		return false
	default:
		return !isJudgedOperand(name) && !takesNoCommand(name)
	}
}

func isJudgedOperand(name string) bool {
	switch name {
	case "git", "gh", "sh", "bash", "zsh", "fish", "dash", "ksh", "sed", "perl",
		"rm", "rmdir", "unlink", "shred", "truncate", "touch", "tee", "chmod", "mv", "cp":
		return true
	default:
		return false
	}
}

// handsOver reports whether a command does nothing itself: it runs a text or
// other words, and these are judged as commands of their own.
func handsOver(name string) bool {
	switch name {
	case "sh", "bash", "zsh", "fish", "dash", "ksh", "eval", "xargs", "function":
		return true
	default:
		return false
	}
}

// takesNoCommand reports whether the operands of a command are only text,
// patterns, names or files.
func takesNoCommand(name string) bool {
	switch name {
	case "cat", "echo", "printf", "mkdir", "ls", "wc", "head", "tail", "pwd", "true",
		"grep", "egrep", "fgrep", "zgrep", "rg", "ag", "ack", "man", "which", "whereis", "type", "hash", "test", "[":
		return true
	default:
		return false
	}
}

func isProcessSubstitution(w Word) bool {
	return strings.HasPrefix(w.Source, "<(")
}

func joinWords(words []Word, text func(Word) string) string {
	texts := make([]string, len(words))
	for i, w := range words {
		texts[i] = text(w)
	}
	return strings.Join(texts, " ")
}

func wordValue(w Word) string { return w.Value }

func wordSource(w Word) string { return w.Source }
