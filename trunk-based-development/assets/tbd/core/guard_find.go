package core

import (
	"path"
	"regexp"
	"slices"
	"strings"
)

const (
	patFindOption = `^-([HLP]|D|O\d*)$`
)

// guardRails returns the files and directories of the guard rails that a search
// can find in a repository. Directories end in a slash.
func guardRails() []string {
	return []string{
		".githooks/", ".githooks/pre-push", ".githooks/commit-msg", ".claude/", ".claude/settings.json",
		".tbd/", ".tbd/bin/", ".tbd/bin/tbd", ".tbd/config.yaml", ".tbd/tbd.lock", ".tbd/quarantine",
		".github/", ".github/workflows/", ".github/workflows/tbd-queue.yaml", ".git/hooks/", ".git/hooks/pre-push", ".git/config",
	}
}

// railsBelow returns the guard rails that a search from start reaches. extra
// are the names of workflows that the search asks for.
func (s *evalState) railsBelow(start Word, extra ...string) []foundFile {
	var found []foundFile
	name := strings.TrimSuffix(slashPath(s.goos, start.Value), "/")
	for _, dir := range s.all() {
		from := resolvePath(s.goos, dir, slashPath(s.goos, start.Value))
		if s.collectOnly {
			addAncestorDirs(s.goos, s.seenDirs, from+"/")
			continue
		}
		above, inner := "", strings.Trim(strings.TrimPrefix(from, s.repoRoot(from+"/x")), "/")
		if s.holdsRepo(from) {
			above, inner = strings.TrimPrefix(strings.TrimPrefix(s.home, strings.TrimSuffix(from, "/"))+"/", "/"), ""
		} else if s.repoRoot(from+"/x") == "" {
			inner = "/"
		}
		before := len(found)
		for _, rail := range append(guardRails(), extra...) {
			below := above + rail
			if inner != "" {
				var ok bool
				if below, ok = strings.CutPrefix(rail, inner+"/"); !ok {
					continue
				}
			}
			file := foundFile{path: strings.TrimSuffix(name+"/"+below, "/"), isDir: strings.HasSuffix(rail, "/")}
			file.depth = strings.Count(strings.TrimSuffix("/"+below, "/"), "/")
			found = append(found, file)
		}
		if len(found) == before && s.canBeGuardPath(from) {
			found = append(found, foundFile{path: name, isDir: true}, foundFile{path: name + "/x", depth: 1})
		}
	}
	return found
}

// holdsRepo reports whether a directory is the repository that the session
// works in, or one above it.
func (s *evalState) holdsRepo(dir string) bool {
	return s.home != "" && strings.HasPrefix(s.home+"/", strings.TrimSuffix(dir, "/")+"/")
}

// list prints a path that a command finds, on a line of its own.
func (s *evalState) list(file string) {
	s.printed = append(s.printed, file+"\n")
	s.listed[file+"\n"] = true
}

func (s *evalState) judgeFind(args []Word) {
	for len(args) > 0 && regexp.MustCompile(patFindOption).MatchString(args[0].Value) {
		args = args[1:]
	}
	first := slices.IndexFunc(args, func(w Word) bool {
		return strings.HasPrefix(w.Value, "-") || w.Value == "(" || w.Value == "!"
	})
	if first < 0 {
		first = len(args)
	}
	starts, tests := args[:first], args[first:]
	if len(starts) == 0 {
		starts = []Word{{Value: "."}}
	}
	var workflows []string
	changes := false
	for i, a := range tests {
		switch next := tests[min(i+1, len(tests)-1)]; {
		case a.Value == "-delete":
			changes = true
		case runsCommand(a.Value):
			command, _ := foundCommand(tests[i+1:])
			changes = changes || !s.onlyReads(command)
			s.judgeRunCommand(command)
		case a.Value == "-fprint" || a.Value == "-fprint0" || a.Value == "-fprintf" || a.Value == "-fls":
			s.writeTarget(next)
		case a.Value == "-name" && (path.Ext(next.Value) == ".yaml" || path.Ext(next.Value) == ".yml"):
			workflows = append(workflows, ".github/workflows/"+next.Value)
		}
	}
	patterns := map[string]filePattern{}
	for _, start := range starts {
		s.runsUnseenCode = s.runsUnseenCode || changes && (start.HasExpansion || s.cwdUnresolved && !isAbsOrTilde(s.goos, start.Value))
		for _, file := range s.railsBelow(start, workflows...) {
			if !s.spend(judgeCost) {
				return
			}
			s.judgeFound(tests, file, patterns)
		}
	}
}

// judgeFound judges what find does with a file when its tests let it through.
func (s *evalState) judgeFound(tests []Word, file foundFile, patterns map[string]filePattern) {
	for i := range file.depth {
		parent := file
		for range file.depth - i {
			parent.path = parent.path[:strings.LastIndexByte(parent.path, '/')]
		}
		parent.depth, parent.isDir = i, true
		e := findTests{words: tests, file: parent, patterns: patterns}
		if e.list(certain); e.isPruned {
			return
		}
	}
	e := findTests{words: tests, file: file, patterns: patterns}
	switch answer := e.list(certain); {
	case e.isOutside:
		return
	case !e.hasAction && answer != never:
		s.list(file.path)
	}
	for _, at := range e.actions {
		switch {
		case tests[at].Value == "-delete":
			s.writeTarget(Word{Value: file.path})
		case runsCommand(tests[at].Value):
			command, _ := foundCommand(tests[at+1:])
			s.judgeCommandOn(command, file.path)
		default:
			s.list(file.path)
		}
	}
}

// judgeCommandOn judges a command that find or fd runs with a path in place of
// {}. fd puts it at the end when there is no {}.
func (s *evalState) judgeCommandOn(command []Word, file string) {
	s.runsUnseenCode = s.runsUnseenCode || !s.onlyReads(command)
	filled := slices.Clone(command)
	for i := range filled {
		filled[i].Value = regexp.MustCompile(`\{[/.]*\}`).ReplaceAllLiteralString(filled[i].Value, file)
		filled[i].Source = quoteWord(filled[i].Value)
	}
	s.judgeRunCommand(filled)
}

// onlyReads reports whether a command that gets the names of files only reads them.
func (s *evalState) onlyReads(command []Word) bool {
	idx, _ := findCommand(s.goos, command)
	if idx >= len(command) {
		return true
	}
	name := commandName(s.goos, command[idx].Value)
	return name != "tee" && name != "mkdir" && (isDataCommand(name) || isSearchCommand(name) || isReader(name))
}

// isReader reports whether a program only reads the files that it names.
func isReader(name string) bool {
	switch name {
	case "test", "[", "stat", "file", "du", "diff", "cmp", "comm", "cut", "tr", "uniq", "nl", "tac", "od", "xxd", "strings", "jq",
		"md5sum", "sha1sum", "sha256sum", "cksum", "basename", "dirname", "realpath", "readlink", "date", "sleep", "seq", "uname":
		return true
	default:
		return false
	}
}
