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
	case e.isOutput && s.knownOutputs[e.Name] || s.isKnownArgument(e):
		return s.valuesOf(e)
	case !e.IsPlain || s.ownProcess > 0 && environment()[e.Name] == nil && !s.isSetInProcess(e.Name):
		return nil
	case e.Name == "":
		return e.Fallbacks
	case s.isWorkDir(e.Name):
		if dirs := s.shownDirs(e.Name); len(dirs) > 0 {
			return s.valuesOf(e)
		}
		return nil
	case s.unknownNames[e.Name] || s.unknownNames[anyName] || len(s.possibleValues(e.Name)) == 0 || changesByItself(e.Name):
		return nil
	case !e.EachField && slices.ContainsFunc(s.possibleValues(e.Name), func(v []string) bool { return len(v) > 1 }):
		return nil
	}
	return s.valuesOf(e)
}

// isSetInProcess reports whether each value of a variable comes from the code
// of a new shell. That shell does not see what the one around it only sets.
func (s *evalState) isSetInProcess(name string) bool {
	name = s.variable(name)
	return slices.ContainsFunc(s.journal[s.processStart:], func(c variableChange) bool {
		return c.name == name && (c.isLost || len(c.before) == 0)
	})
}

// environment returns the variables that are set outside the script and name a
// place apart from the repository. Only the home directory is always set.
func environment() map[string][][]string {
	places := map[string][][]string{"HOME": {{"~"}}}
	for _, name := range []string{"TMPDIR", "TEMP", "TMP", "RUNNER_TEMP"} {
		places[name] = [][]string{{""}, {"/tmp"}}
	}
	for _, name := range []string{"GITHUB_OUTPUT", "GITHUB_ENV", "GITHUB_PATH", "GITHUB_STEP_SUMMARY"} {
		places[name] = [][]string{{""}, {"/tmp/" + name + ".txt"}}
	}
	return places
}

// isWorkDir reports whether a variable holds the directory of the shell, or the
// one before it, and the script does not set it itself.
func (s *evalState) isWorkDir(name string) bool {
	return (name == "PWD" || name == "OLDPWD") && len(s.values[name]) == 0 && !s.unknownNames[name] && !s.unknownNames[anyName]
}

// shownDirs returns the values of PWD or OLDPWD when the guard knows them all.
func (s *evalState) shownDirs(name string) [][]string {
	dirs := s.lastDirs
	if name == "PWD" && s.cwd != "" && !s.cwdUnresolved {
		dirs = s.all()
	} else if name == "PWD" {
		return nil
	}
	var values [][]string
	for _, dir := range dirs {
		values = append(values, []string{dir})
	}
	return values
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
	s.hasUnseenCalls = s.hasUnseenCalls || (command == "mapfile" || command == "readarray") && anyFlagMatches(args, `^-[a-zA-Z]*C`) || command == "compgen"
	switch command {
	case "read":
		if s.readsKnownList() && readsLine(args) {
			return
		}
	case "mapfile", "readarray", "getopts", "let", "unset":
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
