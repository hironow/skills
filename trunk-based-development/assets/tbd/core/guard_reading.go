package core

import (
	"regexp"
	"slices"
	"strings"
)

const (
	patAwkValue        = `^(-[Fv]|--(field-separator|assign))$`
	patAwkRuns         = `[|>@]|system|getline`
	patPagerRuns       = `^\+|^-[a-zA-Z]*[oOkT]|^--(log-file|LOG-FILE|lesskey|tag)`
	patSedInPlace      = `^-[a-zA-Z]*i|^--in-place`
	patGitLists        = `^(list|get-url|--list|--show-current|-vv?|-a|-r)$`
	patGitRunsOrWrites = `^(-O|--(ou|op|ex|te|up))`
)

// onlyReads reports whether a command that gets the names of files only reads them.
func (s *evalState) onlyReads(command []Word) bool {
	idx, _ := findCommand(s.goos, command)
	return idx >= len(command) || isReadOnly(nameAt(s.goos, command, idx), command[idx+1:])
}

// isReadOnly reports whether a command changes nothing but what its redirects
// name, and runs no other command.
func isReadOnly(name string, args []Word) bool {
	switch name {
	case "tee", "mkdir":
		return false
	case "sort", "tree":
		return !anyFlagMatches(args, `^-[a-zA-Z]*o|^--(o|co)`)
	case "rg":
		return !anyFlagMatches(args, `^--pre`)
	case "uniq", "xxd":
		return len(outputOperands(name, args)) == 0
	case "sed":
		return !anyFlagMatches(args, patSedInPlace) && onlyEditsText(args)
	case "awk", "gawk", "mawk":
		return onlyPrints(args)
	case "find":
		return !slices.ContainsFunc(args, func(w Word) bool {
			return w.Value == "-delete" || runsCommand(w.Value) || strings.HasPrefix(w.Value, "-fprint") || w.Value == "-fls"
		})
	case "less", "more":
		return !slices.ContainsFunc(args, func(w Word) bool { return regexp.MustCompile(patPagerRuns).MatchString(w.Value) })
	case "git":
		return onlyReadsRepo(args)
	default:
		return isDataCommand(name) || isSearchCommand(name) || isReader(name)
	}
}

// onlyEditsText reports whether the scripts of sed neither run a command nor
// name a file.
func onlyEditsText(args []Word) bool {
	return !anyFlagMatches(args, `^-[a-zA-Z]*f|^--file`) && !slices.ContainsFunc(sedScripts(args), func(script string) bool {
		_, flags, rest := sedEdits(script)
		return rest != "" || strings.Contains(flags, "e")
	})
}

// onlyPrints reports whether awk gets its program as a text that starts no
// command and writes no file.
func onlyPrints(args []Word) bool {
	flags, operands := splitFlags(args, patAwkValue)
	if len(operands) == 0 || operands[0].HasExpansion || anyLineMatches(flags, `^-[^Fv]`) {
		return false
	}
	return !regexp.MustCompile(patAwkRuns).MatchString(operands[0].Value)
}

// onlyReadsRepo reports whether git, called with args, changes nothing and runs
// no other program.
func onlyReadsRepo(args []Word) bool {
	for len(args) > 1 && (args[0].Value == "-C" || args[0].Value == "--no-pager" || args[0].Value == "-P") {
		if args[0].Value == "-C" {
			args = args[1:]
		}
		args = args[1:]
	}
	if len(args) == 0 {
		return false
	}
	switch args[0].Value {
	case "status", "log", "show", "diff", "ls-files", "ls-tree", "rev-parse", "rev-list", "merge-base", "blame", "describe", "shortlog", "cat-file", "grep":
		return !anyFlagMatches(args, patGitRunsOrWrites)
	case "remote", "branch", "worktree", "stash":
		return len(args) > 1 && regexp.MustCompile(patGitLists).MatchString(args[1].Value)
	default:
		return false
	}
}

func anyFlagMatches(args []Word, pattern string) bool {
	flags, _ := splitFlags(args, noFlagTakesValue)
	return anyLineMatches(flags, pattern)
}

// isReader reports whether a program only reads the files that it names.
func isReader(name string) bool {
	switch name {
	case "test", "[", "[[", ":", "false", "stat", "file", "du", "diff", "cmp", "comm", "cut", "tr", "nl", "tac", "od", "strings", "jq",
		"md5sum", "sha1sum", "sha256sum", "cksum", "basename", "dirname", "realpath", "readlink", "date", "sleep", "seq", "uname", "mktemp":
		return true
	default:
		return false
	}
}
