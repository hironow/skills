package core

import (
	"regexp"
	"slices"
	"strings"
)

const (
	patToolVariable = `^(GIT_|GH_|LD_|DYLD_|SSH_|BASH|LESS|RIPGREP_|(ENV|PATH|SHELL|VISUAL|BROWSER)$)|(PAGER|EDITOR)$`
	patNoProgram    = `^(GIT_(AUTHOR|COMMITTER)_|GIT_(INDEX_FILE|TERMINAL_PROMPT|OPTIONAL_LOCKS)$|GH_(TOKEN|REPO|HOST|PROMPT_DISABLED|NO_UPDATE_NOTIFIER)$)`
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
	name     string
	words    []Word
	args     []Word
	texts    []byteRange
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
}

// linesToSearch returns the lines of the script that the line rules search. The
// arguments of some commands are judged one by one, and what they say does
// nothing. A command is loud when it can run a text or a file.
func (s *evalState) linesToSearch(sc ScriptFacts) []string {
	t := scriptText{loudPipes: map[int]bool{}, writingPipes: map[int]bool{}, isDataOnly: !s.writesNonData && !s.cwdUnresolved && !s.targetUnresolved}
	t.commands = s.spellCommands(sc.Events, place{})
	loudFunctions := s.hasOtherFunction || slices.ContainsFunc(t.commands, func(c spelledCommand) bool { return c.isInFunction && c.isLoud })
	for i := range t.commands {
		c := &t.commands[i]
		c.isLoud = c.isLoud || c.isCall && loudFunctions
		t.hasLoud = t.hasLoud || c.isLoud
		t.isRedirected = t.isRedirected || c.name == "exec"
		if c.pipeline > 0 {
			t.loudPipes[c.pipeline] = t.loudPipes[c.pipeline] || c.isLoud
			t.writingPipes[c.pipeline] = t.writingPipes[c.pipeline] || c.isWritten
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

// silentEdits returns the new texts of each sed that does nothing with them.
func (t scriptText) silentEdits() map[string]bool {
	silent := map[string]bool{}
	for _, c := range t.commands {
		if c.name != "sed" {
			continue
		}
		for _, script := range sedScripts(c.args) {
			texts, _, _ := sedEdits(script)
			for _, text := range texts {
				before, isKnown := silent[text]
				silent[text] = t.isSilent(c) && (before || !isKnown)
			}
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
	return isMoved && (t.hasLoud || !t.isDataOnly)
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
		case EventInputEnd:
			at, outer = outer[len(outer)-1], outer[:len(outer)-1]
		case EventCommand, EventAssign:
			commands = append(commands, s.spellCommand(ev, at))
		}
	}
	return commands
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
	if idx >= len(ev.Words) || printsCommand(ev.Words[:idx]) {
		c.isLoud = runsText
		if len(wrappers) > 0 && wrappers[0].Value == "exec" && writesFile(ev.Redirects) {
			c.name, c.isLoud = "exec", true
		}
		return c
	}
	c.args = ev.Words[idx+1:]
	c.name = nameAt(s.goos, ev.Words, idx)
	c.isWritten = c.isWritten || writesOperands(c.name, c.args)
	switch {
	case runsText || ev.Words[idx].HasExpansion || strings.ContainsAny(ev.Words[idx].Value, `/\\`) || setsDefault(c.args):
		c.isLoud = true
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
		c.isLoud = !isQuiet(c.name, c.args)
		c.texts = quotedRanges(c.args)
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
	return name == "tee" && len(operands(args)) > 0 || name == "sed" && anyFlagMatches(args, patSedInPlace) || copiesInput(name, args)
}

// copiesInput reports whether a command puts its input into a file.
func copiesInput(name string, args []Word) bool {
	return (name == "cp" || name == "install") && slices.ContainsFunc(args, func(w Word) bool { return isStandardInput(w.Value) })
}

// setsDefault reports whether an argument such as ${x:=word} sets a variable.
func setsDefault(args []Word) bool {
	reSetsDefault := regexp.MustCompile(patSetsDefault)
	return slices.ContainsFunc(args, func(w Word) bool { return reSetsDefault.MatchString(w.Source) })
}

// isQuiet reports whether a command runs neither a text nor a file.
func isQuiet(name string, args []Word) bool {
	switch name {
	case "tee", "mkdir", "rm", "rmdir", "mv", "cp", "touch", "chmod", "ln", "function", "which", "type", "exit", "return", "break", "continue", "shift", "wait",
		"export", "declare", "typeset", "local", "readonly", "unset", "gofmt", "goimports", "gofumpt", "shfmt", "prettier":
		return true
	case "sed":
		return onlyEditsText(args)
	default:
		return isReadOnly(name, args)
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
	switch args[0].Value {
	case "config":
		flags, names := configArguments(args[1:])
		return args, !readsConfig(flags, names)
	case "add", "blame", "cat-file", "cherry-pick", "describe", "diff", "for-each-ref", "grep", "log", "ls-files", "ls-remote", "merge-base", "notes", "reset", "rev-parse", "revert", "shortlog", "show", "status", "tag":
		return args, slices.ContainsFunc(args, func(w Word) bool { return strings.Contains(w.Value, "ext::") })
	case "branch", "checkout", "commit", "fetch", "push", "restore", "stash", "switch", "worktree":
		return args, hasUnknownArgument(args[1:]) || slices.ContainsFunc(args, func(w Word) bool { return strings.Contains(w.Value, "ext::") })
	default:
		return args, true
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
	case "issue", "label", "pr", "release", "run", "workflow":
		return !names[1].HasExpansion
	case "repo":
		return names[1].Value == "view"
	default:
		return false
	}
}

// changesTools reports whether the script sets a variable that names a program,
// or a setting of git, gh or a shell.
func (s *evalState) changesTools() bool {
	reTool, reNoProgram := regexp.MustCompile(patToolVariable), regexp.MustCompile(patNoProgram)
	for name := range s.values {
		if reTool.MatchString(name) && !reNoProgram.MatchString(name) {
			return true
		}
	}
	for name := range s.unknownNames {
		if reTool.MatchString(name) && !reNoProgram.MatchString(name) {
			return true
		}
	}
	return false
}
