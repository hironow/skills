package core

import (
	"path"
	"regexp"
	"slices"
	"strings"
)

const (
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

// printsKnownText reports whether the guard knows all that a substitution
// prints: each of its commands is one that printResult or echo follows, and gets
// no argument that only the run decides.
func (s *evalState) printsKnownText(body []ScriptEvent) bool {
	for _, ev := range body {
		switch ev.Kind {
		case EventCommand:
			if len(ev.Assignments) > 0 || !s.areKnown(ev.Words) || !s.hasKnownResult(ev.Words) || writesFile(ev.Redirects) {
				return false
			}
		case EventSubstitution, EventNegation, EventBranchEnter, EventElse, EventBranchExit:
		default:
			return false
		}
	}
	return true
}

func (s *evalState) hasKnownResult(words []Word) bool {
	if len(words) == 0 || len(s.functions[words[0].Value]) > 0 {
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
