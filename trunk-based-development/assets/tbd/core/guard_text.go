package core

import (
	"path"
	"regexp"
	"slices"
	"strings"
)

const (
	patToolVariable = `^(GIT_|GH_|LD_|DYLD_|SSH_|BASH|LESS|RIPGREP_|(ENV|PATH|SHELL|VISUAL|BROWSER)$)|(PAGER|EDITOR)$`
	patNoProgram    = `^(GIT_(AUTHOR|COMMITTER)_|GIT_TRACE|GIT_(DIR|WORK_TREE|CEILING_DIRECTORIES|INDEX_FILE|TERMINAL_PROMPT|OPTIONAL_LOCKS|MERGE_AUTOEDIT)$|GH_(TOKEN|REPO|HOST|DEBUG|FORCE_TTY|PROMPT_DISABLED|NO_UPDATE_NOTIFIER)$|LESSCHARSET$)`
	patEditor       = `^(vim?|nvim|nano|emacs|code)$`
	patEditorWaits  = `^(-w|--wait|-f|-n|-nw)$`
	patFixedPlace   = `^(/|~|[A-Za-z]:[/\\]|\$\{?(PATH|HOME|GOPATH|GOROOT|CARGO_HOME|BUN_INSTALL)\b)`
	patGitRuns      = `^(-O|--(ou|op|ext|exe|te|up|rece))`
	patTextFlag     = `^(-[a-zA-Z]*[mF]|--(message|file|author|date))$`
	patTextValue    = `^(-[a-zA-Z]*[mF].|--(message|file|author|date)=)`
	patSetsDefault  = `\$\{\w+(\[[^]]*\])?:?=`
)

// place tells where the output of a command goes when the command itself does
// not say it: isHeld into a value or out of a function, isWritten into a file.
type place struct {
	isHeld       bool
	isWritten    bool
	isInFunction bool
}

// spelledCommand is a command as it stands in the script.
type spelledCommand struct {
	place
	number   int
	name     string
	outputs  []string
	notes    []string
	words    []Word
	args     []Word
	files    []Word
	texts    []byteRange
	inCode   []string
	assigned []Word
	pipeline int
	isLoud   bool
	isCall   bool
}

// scriptText tells which texts of a script can become a command or a file.
type scriptText struct {
	commands     []spelledCommand
	hasLoud      bool
	isRedirected bool
	loudPipes    map[int]bool
	writingPipes map[int]bool
	isDataOnly   bool
	passedOn     []namedFiles
}

// linesToSearch returns the lines of the script that the line rules search. The
// arguments of some commands are judged one by one, and what they say does
// nothing. A command is loud when it can run a text or a file.
func (s *evalState) linesToSearch(sc ScriptFacts) []string {
	t := scriptText{loudPipes: map[int]bool{}, writingPipes: map[int]bool{}, isDataOnly: !s.writesNonData && !s.cwdUnresolved && !s.targetUnresolved}
	t.commands = s.spellCommands(sc.Events, place{})
	messages := messageFiles(t.commands)
	loudFunctions := s.hasOtherFunction || slices.ContainsFunc(t.commands, func(c spelledCommand) bool { return c.isInFunction && c.isLoud })
	for i := range t.commands {
		c := &t.commands[i]
		c.number, c.notes = i, noteNames(c.outputs, messages)
		c.isLoud = c.isLoud || c.isCall && loudFunctions
		t.hasLoud = t.hasLoud || c.isLoud
		t.isRedirected = t.isRedirected || c.name == "exec"
		if c.pipeline > 0 {
			t.loudPipes[c.pipeline] = t.loudPipes[c.pipeline] || c.isLoud
			t.writingPipes[c.pipeline] = t.writingPipes[c.pipeline] || c.isWritten
		}
	}
	for _, c := range t.commands {
		if t.passesOn(c) {
			t.passedOn = append(t.passedOn, t.filesOf(c))
		}
	}
	lines := sc.linesWithout(t.silentRanges())
	isSilent := t.silentEdits()
	for _, text := range s.editedTexts {
		if !isSilent[text] {
			lines = append(lines, text)
		}
	}
	return lines
}

// silentEdits returns the new texts of each sed, and the texts in each quiet code,
// that do nothing.
func (t scriptText) silentEdits() map[string]bool {
	silent := map[string]bool{}
	for _, c := range t.commands {
		edits := c.inCode
		if c.name == "sed" {
			for _, script := range sedScripts(c.args) {
				texts, _, _ := sedEdits(script)
				edits = append(edits, texts...)
			}
		}
		for _, text := range edits {
			before, isKnown := silent[text]
			silent[text] = t.isSilent(c) && (before || !isKnown)
		}
	}
	return silent
}

func (t scriptText) isSilent(c spelledCommand) bool {
	return !c.isLoud && !t.isUsed(c)
}

// silentRanges returns the texts that do nothing.
func (t scriptText) silentRanges() []byteRange {
	var silent, kept []byteRange
	for _, c := range t.commands {
		if !t.hasLoud && t.isDataOnly {
			silent = append(silent, quotedRanges(c.assigned)...)
		}
		switch {
		case t.isSilent(c):
			silent = append(silent, c.texts...)
			silent = append(silent, t.textsInside(c)...)
		case !liftsSubstitutions(c.name):
			for _, w := range c.words {
				kept = append(kept, w.at)
			}
		}
	}
	return slices.DeleteFunc(silent, func(r byteRange) bool {
		return slices.ContainsFunc(kept, func(k byteRange) bool { return k.start <= r.start && r.end <= k.end })
	})
}

// isUsed reports whether what a command prints can become a command or a file
// that is not data.
func (t scriptText) isUsed(c spelledCommand) bool {
	if c.name == "git config" {
		return c.isWritten
	}
	isMoved := t.isRedirected || c.isHeld || c.isWritten || t.writingPipes[c.pipeline] || t.loudPipes[c.pipeline]
	return isMoved && (t.hasLoud || !t.isDataOnly) && !t.isIdleNote(c)
}

// isIdleNote reports whether a command only writes into notes that no command
// passes on: files for people, such as the message of a commit.
func (t scriptText) isIdleNote(c spelledCommand) bool {
	if len(c.notes) == 0 || t.isRedirected || c.isHeld || t.writingPipes[c.pipeline] && !c.isWritten || t.loudPipes[c.pipeline] {
		return false
	}
	return !slices.ContainsFunc(c.notes, func(note string) bool {
		return slices.ContainsFunc(t.passedOn, func(f namedFiles) bool { return f.writer != c.number && f.writtenTo != note && f.canBe(note) })
	})
}

// passesOn reports whether what is in the files of a command can become another
// command or go into another file.
func (t scriptText) passesOn(c spelledCommand) bool {
	return c.isLoud || c.isHeld || c.isWritten || t.writingPipes[c.pipeline] || t.loudPipes[c.pipeline] || c.copiesFiles()
}

// namedFiles is what the arguments and the inputs of a command can name.
// writer is the number of the command when what it reads goes nowhere but into its
// own notes, and writtenTo is the note when there is only one.
type namedFiles struct {
	writer    int
	writtenTo string
	isAny     bool
	names     []string
	patterns  []*regexp.Regexp
}

func (t scriptText) filesOf(c spelledCommand) namedFiles {
	files := namedFiles{writer: -1}
	if len(c.notes) > 0 && !c.isLoud && !c.isHeld && !t.loudPipes[c.pipeline] && !c.copiesFiles() {
		files.writer = c.number
		if len(c.notes) == 1 {
			files.writtenTo = c.notes[0]
		}
	}
	for _, w := range slices.Concat(c.args, c.assigned, c.files) {
		files.isAny = files.isAny || w.HasExpansion || strings.HasPrefix(w.Value, "/") && path.Ext(w.Value) == ""
		files.names = append(files.names, w.Value)
		if hasPattern(w.Value) {
			if re, _ := compilePattern(path.Base(w.Value), true); re != nil {
				files.patterns = append(files.patterns, re)
			}
		}
	}
	return files
}

func (f namedFiles) canBe(note string) bool {
	return f.isAny || slices.ContainsFunc(f.names, func(name string) bool { return holdsName(name, note) }) ||
		slices.ContainsFunc(f.patterns, func(re *regexp.Regexp) bool { return re.MatchString(note) })
}

// holdsName reports whether a text holds the name of a note. One without an
// extension has to stand there as a word.
func holdsName(text, note string) bool {
	if path.Ext(note) != "" {
		return strings.Contains(text, note)
	}
	return slices.Contains(strings.FieldsFunc(text, func(r rune) bool { return strings.ContainsRune(" \t\n/;|&<>()'\"=@`", r) }), note)
}

// copiesFiles reports whether a command gives a file another name.
func (c spelledCommand) copiesFiles() bool {
	name := c.name
	if command, _ := xargsCommand(c.args); name == "xargs" && len(command) > 0 {
		name = command[0].Value
	}
	return name == "cp" || name == "mv" || name == "ln" || name == "install"
}

// onlyOutput returns the file that a command writes when it writes no other.
func onlyOutput(redirects []Redirect) []string {
	if files := outputFiles(redirects); len(files) == 1 {
		return []string{files[0].Target.Value}
	}
	return nil
}

// noteNames returns the names of the files when each of them is a note.
func noteNames(files, messages []string) []string {
	var names []string
	for _, file := range files {
		name := noteName(file, messages)
		if name == "" {
			return nil
		}
		names = append(names, name)
	}
	return names
}

// noteName returns the name of the note that a command writes: a file for people
// by its extension, or one that git or gh takes for a message.
func noteName(file string, messages []string) string {
	name := path.Base(file)
	switch ext := path.Ext(name); {
	case file == "" || hasExpansionText(name):
		return ""
	case ext == ".txt" || ext == ".md" || ext == ".log" || slices.Contains(messages, file):
		return name
	default:
		return ""
	}
}

// messageFiles returns the files that git and gh take for a message, as they
// stand in the script.
func messageFiles(commands []spelledCommand) []string {
	var files []string
	for _, c := range commands {
		if c.name != "git" && c.name != "gh" {
			continue
		}
		for _, w := range flagValues(c.args, "F", "--file", "--body-file", "--notes-file") {
			_, file, isField := strings.Cut(w.Value, "=@")
			if !isField {
				file = w.Value
			}
			files = append(files, file)
		}
	}
	return files
}

// textsInside returns the texts of the commands that print an argument of c,
// such as -m "$(cat <<EOF)", when they only print.
func (t scriptText) textsInside(c spelledCommand) []byteRange {
	var texts []byteRange
	for _, w := range c.args {
		if !w.HasCmdSubst || w.wasSplit || liftsSubstitutions(c.name) {
			continue
		}
		var inside []byteRange
		onlyPrints := true
		for _, d := range t.commands {
			if len(d.words) > 0 && w.at.start < d.words[0].at.start && d.words[0].at.end <= w.at.end {
				onlyPrints = onlyPrints && isDataCommand(d.name) && !d.isWritten
				inside = append(inside, d.texts...)
			}
		}
		if onlyPrints {
			texts = append(texts, inside...)
		}
	}
	return texts
}

// liftsSubstitutions reports whether the text of a substitution among the
// arguments is not part of the command: see liftedSubstitutions.
func liftsSubstitutions(name string) bool {
	return isDataCommand(name) || isSearchCommand(name) || name == "test" || name == "["
}

// spellCommands returns the commands among the events. The events of a function
// stand twice in a script, where it is defined and as a branch behind that.
func (s *evalState) spellCommands(events []ScriptEvent, at place) []spelledCommand {
	var commands []spelledCommand
	var outer []place
	for i := 0; i < len(events); i++ {
		switch ev := events[i]; ev.Kind {
		case EventDefine:
			commands = append(commands, s.spellCommands(ev.Body, place{true, at.isWritten, true})...)
			i += len(ev.Body) + 2
		case EventLoop:
			commands = append(commands, s.spellCommands(ev.Body, at)...)
		case EventSubstitution:
			commands = append(commands, s.spellCommands(ev.Body, place{true, at.isWritten, at.isInFunction})...)
		case EventPipeline:
			outer = append(outer, at)
		case EventInput:
			outer = append(outer, at)
			at.isWritten = at.isWritten || writesFile(ev.Redirects)
			commands = append(commands, spelledCommand{place: place{isHeld: true}, files: inputFiles(ev.Redirects)})
		case EventInputEnd:
			at, outer = outer[len(outer)-1], outer[:len(outer)-1]
		case EventCommand, EventAssign:
			commands = append(commands, s.spellCommand(ev, at))
		}
	}
	return commands
}

func inputFiles(redirects []Redirect) []Word {
	var files []Word
	for _, r := range redirects {
		if !r.IsWrite {
			files = append(files, r.Target)
		}
	}
	return files
}

func writesFile(redirects []Redirect) bool {
	return slices.ContainsFunc(redirects, func(r Redirect) bool { return r.IsWrite && r.Target.Value != "/dev/null" })
}

func (s *evalState) spellCommand(ev ScriptEvent, at place) spelledCommand {
	c := spelledCommand{place: at, words: ev.Words, pipeline: ev.pipeline}
	for _, a := range ev.Assignments {
		c.assigned = append(c.assigned, a.Words...)
	}
	idx, wrappers := findCommand(s.goos, ev.Words)
	runsText := prefixCode(s.goos, ev.Words, idx) != nil
	hasOutput := slices.ContainsFunc(ev.Words, func(w Word) bool { return strings.Contains(w.Source, ">(") })
	c.isWritten = c.isWritten || hasOutput || writesFile(ev.Redirects)
	if !at.isWritten && !hasOutput {
		c.outputs = onlyOutput(ev.Redirects)
	}
	c.files = inputFiles(ev.Redirects)
	if idx >= len(ev.Words) || printsCommand(ev.Words[:idx]) {
		c.isLoud = runsText
		if len(wrappers) > 0 && wrappers[0].Value == "exec" && writesFile(ev.Redirects) {
			c.name, c.isLoud = "exec", true
		}
		return c
	}
	c.args = ev.Words[idx+1:]
	c.name = nameAt(s.goos, ev.Words, idx)
	if writesOperands(c.name, c.args) {
		c.isWritten, c.outputs = true, nil
	}
	c.isHeld = c.isHeld || setsFromInput(c.name)
	switch {
	case runsText || ev.Words[idx].HasExpansion || strings.ContainsAny(ev.Words[idx].Value, `/\\`) || setsDefault(c.args):
		c.isLoud = true
		c.files = append(c.files, ev.Words[idx])
	case len(s.functions[c.name]) > 0:
		c.isCall, c.isHeld = true, true
		c.texts = quotedRanges(c.args)
	case c.name == "set" || c.name == "printf" && len(c.args) > 0 && strings.HasPrefix(c.args[0].Value, "-v"):
	case c.name == "git":
		c.args, c.isLoud = gitArguments(c.args)
		if len(c.args) > 0 && c.args[0].Value == "config" {
			c.name = "git config"
		}
		c.texts = wordRanges(c.args)
	case c.name == "gh":
		c.isLoud = !isJudgedGh(c.args)
		c.texts = wordRanges(c.args)
	case isSearchCommand(c.name):
		c.isLoud = !isReadOnly(c.name, c.args)
		c.texts = wordRanges(c.args)
	case c.name == "find":
		c.isLoud, c.texts = !s.findsQuietly(c.args), quotedRanges(c.args)
	case c.name == "xargs":
		command, _ := xargsCommand(c.args)
		c.isLoud, c.texts = !s.runsNoCode(command), quotedRanges(c.args)
	default:
		c.texts = quotedRanges(c.args)
		s.spellProgram(&c, ev.Redirects)
	}
	for _, r := range ev.Redirects {
		c.texts = append(c.texts, r.at)
	}
	return c
}

func wordRanges(words []Word) []byteRange {
	var ranges []byteRange
	for _, w := range words {
		ranges = append(ranges, w.at)
	}
	return ranges
}

func quotedRanges(words []Word) []byteRange {
	var ranges []byteRange
	for _, w := range words {
		ranges = append(ranges, w.quotes...)
	}
	return ranges
}

// writesOperands reports whether a command puts a text into a file that it names.
func writesOperands(name string, args []Word) bool {
	return name == "tee" && len(operands(args)) > 0 || name == "sed" && anyFlagMatches(args, patSedInPlace) || copiesInput(name, args) || isClipboard(name)
}

func isClipboard(name string) bool {
	return name == "pbcopy" || name == "clip" || name == "wl-copy"
}

// setsFromInput reports whether a command gives variables what it reads.
func setsFromInput(name string) bool {
	return name == "read" || name == "mapfile" || name == "readarray"
}

// copiesInput reports whether a command puts its input into a file.
func copiesInput(name string, args []Word) bool {
	return (name == "cp" || name == "install") && slices.ContainsFunc(args, func(w Word) bool { return isStandardInput(w.Value) })
}

// setsDefault reports whether an argument such as ${x:=word} sets a variable.
func setsDefault(args []Word) bool {
	return slices.ContainsFunc(args, func(w Word) bool {
		return strings.Contains(w.Source, "=") && regexp.MustCompile(patSetsDefault).MatchString(w.Source)
	})
}

// isQuiet reports whether a command runs neither a text nor a file.
func isQuiet(name string, args []Word) bool {
	switch name {
	case "tee", "mkdir", "rm", "rmdir", "mv", "cp", "touch", "chmod", "ln", "function", "which", "type", "exit", "return", "break", "continue", "shift", "wait",
		"export", "declare", "typeset", "local", "readonly", "unset", "gofmt", "goimports", "gofumpt", "shfmt", "prettier":
		return true
	case "sed":
		return onlyEditsText(args)
	case "mapfile", "readarray":
		return !anyFlagMatches(args, `^-[a-zA-Z]*C`)
	default:
		return name == "read" || isClipboard(name) || isReadOnly(name, args)
	}
}

// gitArguments returns the arguments of git from its subcommand on, and whether
// the text of the command has to be searched, too: the judge of the arguments
// does not see all that they do.
func gitArguments(args []Word) (rest []Word, isLoud bool) {
	for len(args) > 1 && strings.HasPrefix(args[0].Value, "-") {
		switch args[0].Value {
		case "-C", "--git-dir", "--work-tree":
			args = args[1:]
		case "--no-pager", "-P", "--no-optional-locks", "--literal-pathspecs":
		default:
			return args, true
		}
		args = args[1:]
	}
	switch {
	case len(args) == 0 || args[0].HasExpansion || anyFlagMatches(args, patGitRuns):
		return args, true
	case showsHelp(args[0].Value, args[1:]):
		return args, false
	}
	runsAddress := slices.ContainsFunc(args, func(w Word) bool { return strings.Contains(w.Value, "ext::") })
	switch args[0].Value {
	case "config":
		flags, names := configArguments(args[1:])
		return args, !readsConfig(flags, names)
	case "add", "cherry-pick", "ls-remote", "notes", "reset", "revert", "tag":
		return args, runsAddress
	case "branch", "checkout", "commit", "fetch", "push", "restore", "stash", "switch", "worktree":
		return args, runsAddress || hasUnknownArgument(args[1:])
	default:
		return args, runsAddress || !isGitReader(args[0].Value)
	}
}

// hasUnknownArgument reports whether an expansion can give git another argument.
// The quoted value of a flag such as -m cannot.
func hasUnknownArgument(args []Word) bool {
	reTextFlag, reTextValue := regexp.MustCompile(patTextFlag), regexp.MustCompile(patTextValue)
	for i, w := range args {
		isText := i > 0 && reTextFlag.MatchString(args[i-1].Value) || reTextValue.MatchString(w.Value)
		if w.HasExpansion && (!isText || w.wasSplit) {
			return true
		}
	}
	return false
}

// isJudgedGh reports whether the judge of its arguments sees all that gh does.
func isJudgedGh(args []Word) bool {
	_, names := splitFlags(args, patGhValue)
	if len(names) < 2 || names[0].HasExpansion {
		return false
	}
	switch names[0].Value {
	case "api":
		return true
	case "issue", "label", "pr", "release", "run", "workflow", "search", "project", "gist", "cache", "secret", "variable", "ruleset", "auth":
		return !names[1].HasExpansion
	case "repo":
		return names[1].Value == "view" || names[1].Value == "edit" || names[1].Value == "list"
	default:
		return false
	}
}

// changesTools reports whether the script sets a variable that names a program,
// or a setting of git, gh or a shell.
func (s *evalState) changesTools() bool {
	for name, values := range s.values {
		if namesTool(name) && slices.ContainsFunc(values, func(v []string) bool { return !s.isUsualTool(name, strings.Join(v, " ")) }) {
			return true
		}
	}
	for name := range s.unknownNames {
		if namesTool(name) && len(s.values[name]) == 0 {
			return true
		}
	}
	return s.readsTool
}

func namesTool(variable string) bool {
	return regexp.MustCompile(patToolVariable).MatchString(variable) && !regexp.MustCompile(patNoProgram).MatchString(variable)
}

// isUsualTool reports whether the value of a variable that names a program names
// one that runs no text: a pager, an editor, or for PATH the directories of
// programs that the script does not write itself.
func (s *evalState) isUsualTool(variable, value string) bool {
	words := strings.Fields(value)
	switch {
	case len(words) == 0:
		return variable != "PATH"
	case variable == "PATH":
		reFixed := regexp.MustCompile(patFixedPlace)
		return !s.writesNonData && !s.targetUnresolved && !slices.ContainsFunc(strings.Split(value, ":"), func(dir string) bool { return !reFixed.MatchString(dir) })
	case variable == "LESS":
		words = slices.Insert(words, 0, "less")
	case !regexp.MustCompile(`(PAGER|EDITOR|VISUAL|BROWSER)$`).MatchString(variable):
		return false
	}
	var args []Word
	for _, w := range words[1:] {
		args = append(args, Word{Value: w})
	}
	if regexp.MustCompile(patEditor).MatchString(words[0]) {
		return !slices.ContainsFunc(args, func(w Word) bool { return !regexp.MustCompile(patEditorWaits).MatchString(w.Value) })
	}
	return isReadOnly(words[0], args)
}
