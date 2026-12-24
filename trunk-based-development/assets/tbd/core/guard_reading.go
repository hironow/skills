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
	patChecksSyntax    = `^-[a-zA-Z]*n[a-zA-Z]*$`
	patSedInPlace      = `^-[a-zA-Z]*i|^--in-place`
	patGitLists        = `^(list|get-url|--list|--show-current|-vv?|-a|-r)$`
	patGitRunsOrWrites = `^(-O|--(ou|op|ex|te|up))`
)

// onlyReads reports whether a command that gets the names of files only reads them.
func (s *evalState) onlyReads(command []Word) bool {
	idx, _ := findCommand(s.goos, command)
	if idx >= len(command) {
		return true
	}
	name, args := nameAt(s.goos, command, idx), command[idx+1:]
	switch name {
	case "yq":
		flags, files := splitFlags(args, noFlagTakesValue)
		return !changesInPlace(name, flags, files)
	case "git":
		return onlyReadsRepo(args) || len(args) > 0 && args[0].Value == "add"
	default:
		return isReadOnly(name, args)
	}
}

// runsNoCode reports whether a command that gets the names of files runs no
// code. It can still change the files.
func (s *evalState) runsNoCode(command []Word) bool {
	if s.onlyReads(command) {
		return true
	}
	idx, _ := findCommand(s.goos, command)
	name := nameAt(s.goos, command, idx)
	return name == "yq" || name == "tar" && onlyPacks(command[idx+1:]) || isQuiet(name, command[idx+1:])
}

// onlyPacks reports whether tar puts files into an archive and starts no other
// program that it can name.
func onlyPacks(args []Word) bool {
	flags, _ := splitFlags(args, patTarValue)
	if len(args) > 0 && !strings.HasPrefix(args[0].Value, "-") {
		flags = append(flags, "-"+args[0].Value)
	}
	return anyLineMatches(flags, `^-[a-zA-Z]*c|^--create$`) && !anyLineMatches(flags, `^-[a-zA-Z]*[IF]|^--(use|to-c|checkpoint-|rsh|rmt|info|new-)`)
}

// findsQuietly reports whether find writes no list into a file and runs no code
// with the files that it finds.
func (s *evalState) findsQuietly(args []Word) bool {
	for i, a := range args {
		if runsCommand(a.Value) {
			if command, _ := foundCommand(args[i+1:]); !s.runsNoCode(command) {
				return false
			}
		}
	}
	return !slices.ContainsFunc(args, func(w Word) bool { return strings.HasPrefix(w.Value, "-fprint") || w.Value == "-fls" })
}

// showsAll reports whether the judge sees all that a command does with a file
// that find gives it. It knows the files that cp and its kin write, and the
// code of a shell when nothing in it is left to the run.
func (s *evalState) showsAll(command []Word) bool {
	idx, _ := findCommand(s.goos, command)
	if s.onlyReads(command) {
		return true
	}
	switch name := nameAt(s.goos, command, idx); name {
	case "install":
		return true
	case "sh", "bash", "zsh", "dash", "ksh":
		code, _ := shellCode(command[idx+1:])
		return len(code) == 1 && !code[0].HasExpansion
	default:
		return changesOnlyItsFiles(name) && name != "tee"
	}
}

// changesOnlyItsFiles reports whether a command changes nothing but the files
// that its arguments name.
func changesOnlyItsFiles(name string) bool {
	switch name {
	case "cp", "mv", "ln", "rm", "chmod", "touch", "truncate", "mkdir", "tee":
		return true
	default:
		return false
	}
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
		return !anyFlagMatches(args, `^--(pre|hos)`)
	case "ag", "ack":
		return !anyFlagMatches(args, `^--(pager|output)`)
	case "actionlint":
		return !anyFlagMatches(args, `^--?(shellcheck|pyflakes)`)
	case "sh", "bash", "zsh", "dash", "ksh":
		return checksSyntax(args)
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

// checksSyntax reports whether a shell only reads its script: -n stands in front
// of the script. +n takes that back, and an interactive shell ignores it.
func checksSyntax(args []Word) bool {
	checks := false
	for _, a := range args {
		switch {
		case strings.HasPrefix(a.Value, "+") || regexp.MustCompile(`^-[a-zA-Z]*i`).MatchString(a.Value):
			return false
		case !strings.HasPrefix(a.Value, "-"):
			return checks
		}
		checks = checks || regexp.MustCompile(patChecksSyntax).MatchString(a.Value)
	}
	return checks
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
	case "remote", "branch", "worktree", "stash":
		return len(args) > 1 && regexp.MustCompile(patGitLists).MatchString(args[1].Value)
	default:
		return isGitReader(args[0].Value) && !anyFlagMatches(args, patGitRunsOrWrites)
	}
}

// isGitReader reports whether a command of git changes no file, branch or setting.
func isGitReader(command string) bool {
	switch command {
	case "status", "log", "show", "diff", "ls-files", "ls-tree", "rev-parse", "rev-list", "merge-base", "blame", "describe", "shortlog", "cat-file", "grep",
		"for-each-ref", "name-rev", "check-ignore", "check-attr", "hash-object", "diff-tree", "diff-index", "diff-files", "count-objects", "cherry", "range-diff":
		return true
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
		"md5sum", "sha1sum", "sha256sum", "sha512sum", "cksum", "basename", "dirname", "realpath", "readlink", "date", "sleep", "seq", "uname", "mktemp",
		"shellcheck", "yamllint", "fold", "column", "paste", "join", "expand", "unexpand", "rev", "fmt", "numfmt", "hexdump",
		"zcat", "gzcat", "bzcat", "xzcat", "zgrep", "nproc", "whoami", "id", "df", "ps", "printenv":
		return true
	default:
		return false
	}
}
