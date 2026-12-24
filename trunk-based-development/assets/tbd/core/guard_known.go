package core

import (
	"regexp"
	"slices"
	"strings"
)

// anyName stands for every variable in ScriptFacts.UnknownNames.
const anyName = "="

// judgeKnownForms judges a command with each known value filled in. What is not
// known stays an expansion. It reports whether no other value is possible.
func (s *evalState) judgeKnownForms(ev ScriptEvent, words []Word) bool {
	forms := newValueForms(words, s.knownValuesOf)
	if !forms.isAll {
		s.judgeOnce(ev)
		return false
	}
	isComplete := true
	for _, w := range words {
		for _, e := range w.Expansions {
			if s.knownValuesOf(e) == nil && s.valuesOf(e) != nil {
				isComplete = false
			}
		}
	}
	if forms.rounds == 0 {
		s.judgeOnce(ev)
		return isComplete
	}
	s.judgeForms(ev, forms)
	return isComplete
}

func (s *evalState) areKnown(words []Word) bool {
	return !slices.ContainsFunc(words, func(w Word) bool {
		return w.HasOtherExpansion && !isOnlyPattern(w) || slices.ContainsFunc(w.Expansions, func(e Expansion) bool { return s.knownValuesOf(e) == nil })
	})
}

// isOnlyPattern reports whether nothing in a word is unknown but which files its
// pattern names. The guard compares a pattern with its own paths.
func isOnlyPattern(w Word) bool {
	return hasPattern(w.Value) && !w.HasCmdSubst && len(w.unknown) == 0 && !strings.ContainsAny(knownText(w), "${`")
}

// knownValuesOf returns the values of an expansion when it can have no other
// value here.
func (s *evalState) knownValuesOf(e Expansion) [][]string {
	switch {
	case !e.IsPlain || s.ownProcess > 0:
		return nil
	case e.Name == "":
		return e.Fallbacks
	case s.unknownNames[e.Name] || s.unknownNames[anyName] || len(s.possibleValues(e.Name)) == 0 || changesByItself(e.Name):
		return nil
	case !e.EachField && slices.ContainsFunc(s.possibleValues(e.Name), func(v []string) bool { return len(v) > 1 }):
		return nil
	}
	return s.valuesOf(e)
}

// changesByItself reports whether the shell gives a variable its value.
func changesByItself(name string) bool {
	switch name {
	case "PWD", "OLDPWD", "RANDOM", "SRANDOM", "SECONDS", "LINENO", "REPLY", "OPTARG", "OPTIND", "MAPFILE", "PIPESTATUS", "FUNCNAME", "DIRSTACK", "_", "@", "*":
		return true
	default:
		return strings.HasPrefix(name, "BASH") || strings.HasPrefix(name, "EPOCH") || strings.Trim(name, "0123456789") == ""
	}
}

// noteSetNames records the variables that read and its kin set at run time.
func (s *evalState) noteSetNames(command string, args []Word) {
	switch command {
	case "read", "mapfile", "readarray", "getopts", "let", "unset":
	case "printf":
		if len(args) < 2 || !strings.HasPrefix(args[0].Value, "-v") {
			return
		}
		args = args[:2]
	default:
		return
	}
	for _, a := range args {
		name := anyName
		if !a.HasExpansion {
			name = regexp.MustCompile(`^(-v)?([A-Za-z_]\w*).*$`).ReplaceAllString(a.Value, "$2")
		}
		if namesTool(name) {
			s.readsTool = s.readsTool || command != "unset"
			continue
		}
		s.unknownNames[name] = true
	}
}
