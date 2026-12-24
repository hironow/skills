package core

import (
	"path"
	"regexp"
	"slices"
	"strings"
)

const (
	maxKnownEvents = 100

	patXargsReads  = `^-a|^--arg`
	patReadsLine   = `^(-r|-d|-rd|)$`
	patListsNames  = `^(-z|-c|--(cached|full-name|name-only|diff-filter=.*))$`
	patGrepsLines  = `^-([vEFGPiwxz]+|-(invert-match|extended-regexp|fixed-strings|ignore-case))$`
	patKeepsLines  = `^-([hnruz0-9]+|-(lines=.*|unique|reverse))$`
	patFdPrints    = `^-([a-zA-Z]*[lxX0]|-(list-details|exec|exec-batch|format))$`
	patFindPrints  = `^-(f?printf|f?ls|fprint0?|exec|execdir|ok|okdir|delete|files0-from)$`
	patDateField   = `%[-_0^#+]*[0-9]*:*[a-zA-Z%]`
	patPlainFormat = `^([^-%\\]|%s|\\n)([^%\\]|%s|\\n)*$`
)

// printResult prints what a command that only names a place or a time gives.
func (s *evalState) printResult(name string, args []Word) {
	switch name {
	case "pwd":
		for _, dir := range s.shownDirs("PWD") {
			s.print(dir[0] + "\n")
		}
	case "git":
		if wordsAre(args, "rev-parse", "--show-toplevel") {
			for _, dir := range s.shownDirs("PWD") {
				if root := s.repoRoot(dir[0] + "/x"); root != "" {
					s.print(root + "\n")
				}
			}
		}
	case "dirname":
		for _, w := range operands(args) {
			s.print(path.Dir(slashPath(s.goos, w.Value)) + "\n")
		}
	case "basename":
		names := operands(args)
		if len(names) == 0 {
			return
		}
		suffix := append(names[1:], Word{})[0].Value
		s.print(strings.TrimSuffix(path.Base(slashPath(s.goos, names[0].Value)), suffix) + "\n")
	case "cygpath":
		for _, w := range operands(args) {
			s.print(w.Value + "\n")
		}
	case "date":
		s.print(shownDate(args) + "\n")
	}
}

// shownDate returns what date prints, with a 0 for each field.
func shownDate(args []Word) string {
	for _, w := range args {
		if format, ok := strings.CutPrefix(w.Value, "+"); ok {
			return regexp.MustCompile(patDateField).ReplaceAllString(format, "0")
		}
	}
	return "0"
}

func holdsText(words []Word, text string) bool {
	return slices.ContainsFunc(words, func(w Word) bool { return strings.Contains(w.Value, text) })
}

func wordsAre(words []Word, values ...string) bool {
	return slices.EqualFunc(words, values, func(w Word, value string) bool { return w.Value == value })
}

// printsKnownText reports whether the guard knows all that a part of the script
// prints: each of its commands is one that printResult or echo follows, or that
// lists files, and gets no argument that only the run decides. Behind a pipe a
// command can also pass on the lines that it gets.
func (s *evalState) printsKnownText(body []ScriptEvent) bool {
	pipes := 0
	for _, ev := range body {
		switch ev.Kind {
		case EventCommand:
			isFunction := len(ev.Words) > 0 && len(s.functions[ev.Words[0].Value]) > 0
			if len(ev.Assignments) > 0 || isFunction || !s.areKnown(ev.Words) || writesFile(ev.Redirects) {
				return false
			}
			passesOn := pipes > 0 && !readsFile(ev.Redirects) && passesLines(ev.Words)
			if !passesOn && !s.hasKnownResult(ev.Words) && !listsOnlyFiles(ev.Words) {
				return false
			}
		case EventPipe:
			pipes++
		case EventInputEnd:
			pipes--
		case EventSubstitution, EventNegation, EventBranchEnter, EventElse, EventBranchExit, EventPipeline, EventSubshellEnter, EventSubshellExit:
		default:
			return false
		}
	}
	return true
}

func (s *evalState) hasKnownResult(words []Word) bool {
	if len(words) == 0 {
		return false
	}
	switch name, args := words[0].Value, words[1:]; name {
	case "pwd", "dirname", "cd", "true":
		return true
	case "date":
		return !holdsText(args, "%Z")
	case "basename", "cygpath":
		return !anyFlagMatches(args, `^-(-|[a-zA-Z]*[aszfDPSWHFO])`)
	case "echo":
		return !holdsText(args, `\`)
	case "printf":
		return len(args) > 0 && !holdsText(args[1:], `\`) && regexp.MustCompile(patPlainFormat).MatchString(args[0].Value)
	case "git":
		return wordsAre(args, "rev-parse", "--show-toplevel") && len(s.values["GIT_WORK_TREE"]) == 0
	default:
		return false
	}
}

func readsFile(redirects []Redirect) bool {
	return slices.ContainsFunc(redirects, func(r Redirect) bool { return !r.IsWrite })
}

// readsKnownList reports whether the guard knows all that a command reads.
func (s *evalState) readsKnownList() bool {
	return s.knowsInput && !readsFile(s.ownInputs)
}

// replaceInput notes that exec without a command gives the shell another input.
// Redirects alone print their file inside $( ).
func (s *evalState) replaceInput(wrappers []Word, redirects []Redirect) {
	s.passesInput = s.passesInput || !s.hasOwnInput && slices.ContainsFunc(redirects, func(r Redirect) bool { return isStandardInput(r.Target.Value) })
	if len(wrappers) > 0 && readsFile(redirects) {
		s.knowsInput = false
	}
}

// readsLine reports whether read gives one variable a line as it stands.
func readsLine(args []Word) bool {
	names := 0
	for _, a := range args {
		if !regexp.MustCompile(patReadsLine).MatchString(a.Value) {
			names++
		}
	}
	return names == 1
}

// passesLines reports whether a command prints some of the lines that it reads,
// in some order.
func passesLines(words []Word) bool {
	if len(words) == 0 {
		return false
	}
	var known string
	most := 0
	switch words[0].Value {
	case "grep", "egrep", "fgrep":
		known, most = patGrepsLines, 1
	case "sort", "uniq", "head", "tail", "cat", "tac":
		known = patKeepsLines
	default:
		return false
	}
	flags, operands := splitFlags(words[1:], `^-n$`)
	return len(operands) <= most && allMatch(flags, known)
}

// readsInput reports whether a command prints what it makes of its input: no
// argument names a file.
func readsInput(name string, args []Word) bool {
	takesValue, most := noFlagTakesValue, 0
	switch name {
	case "cat", "tac", "nl", "uniq", "rev", "paste", "envsubst":
	case "head", "tail":
		takesValue = `^-[nc]$`
	case "sort":
		takesValue = `^-[kotST]$`
	case "cut":
		takesValue = `^-[bcdf]$`
	case "grep", "egrep", "fgrep":
		takesValue, most = patSearchValue, 1
	case "sed":
		takesValue, most = `^-[ef]$`, 1
	case "awk", "gawk":
		takesValue, most = patAwkFlagValue, 1
	case "tr":
		most = 2
	case "tee":
		most = len(args)
	default:
		return false
	}
	flags, files := splitFlags(args, takesValue)
	if most == 1 && anyLineMatches(flags, `^-[a-zA-Z]*[ef]|^--(regexp|expression|file)`) {
		most = 0
	}
	files = slices.DeleteFunc(files, func(w Word) bool { return w.Value == "-" })
	return len(files) <= most
}

func allMatch(texts []string, pattern string) bool {
	re := regexp.MustCompile(pattern)
	return !slices.ContainsFunc(texts, func(text string) bool { return !re.MatchString(text) })
}

// listsOnlyFiles reports whether a command prints nothing but names of files,
// and the guard lists each guard rail among them.
func listsOnlyFiles(words []Word) bool {
	if len(words) == 0 || slices.ContainsFunc(words, func(w Word) bool { return w.wasSplit && w.HasExpansion && !isOnlyPattern(w) }) {
		return false
	}
	name, args := words[0].Value, words[1:]
	if name == "git" && len(args) > 0 {
		name, args = "git "+args[0].Value, args[1:]
	}
	switch flags, _ := splitFlags(args, noFlagTakesValue); name {
	case "git ls-files", "git diff":
		isDiff := name == "git diff"
		return isDiff == slices.Contains(flags, "--name-only") && (!isDiff || holdsSpecs(args)) && allMatch(flags, patListsNames)
	case "find":
		return !anyLineMatches(flags, patFindPrints)
	case "ls":
		return allMatch(flags, `^-[1AatrSU]+$`)
	case "fd", "fdfind":
		return !anyLineMatches(flags, patFdPrints)
	default:
		return searchToolOf(name).values != "" && newSearch(name, args).has("l", "files", "files-with-matches", "files-without-match", "name-only")
	}
}

// holdsSpecs reports whether pathspecs stand behind the -- of a command of git.
func holdsSpecs(args []Word) bool {
	at := slices.IndexFunc(args, func(w Word) bool { return w.Value == "--" })
	return at >= 0 && at+1 < len(args)
}

// listPlainFile prints a name that stands for the files that are no guard rails.
func (s *evalState) listPlainFile(below string) {
	s.print(strings.TrimPrefix(below+"/x", "./") + "\n")
}
