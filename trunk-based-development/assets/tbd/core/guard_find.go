package core

import (
	"cmp"
	"path"
	"regexp"
	"slices"
	"strings"
)

const (
	patFindOption = `^-([HLP]|D|O\d*)$`
	patHookName   = `^(applypatch-msg|commit-msg|fsmonitor-watchman|(pre|post|prepare)-[a-z-]+|push-to-checkout|reference-transaction|update)$`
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

// GuardRailDirs returns the directories of a repository that hold only files of
// the guard rails.
func GuardRailDirs() []string {
	return []string{".githooks", ".tbd/bin", ".github/workflows", ".git/hooks", ".claude"}
}

// HoldsOtherWork reports whether a directory of the guard rails holds none of
// them: Claude Code keeps notes and whole worktrees there.
func HoldsOtherWork(dir string) bool {
	return dir == ".claude/projects/" || dir == ".claude/worktrees/"
}

// searchedRepository returns the repository whose guard rails a search reaches.
func (s *evalState) searchedRepository(from string) string {
	if s.holdsRepo(from) {
		return s.home
	}
	return s.repoRoot(from + "/x")
}

// railsOf returns the guard rails that a repository usually has, and those that
// it has on the disk.
func (s *evalState) railsOf(repository string, extra []string) []string {
	usual := slices.Concat(guardRails(), extra)
	rails := slices.Clone(usual)
	for _, file := range s.railFiles[repository] {
		if !slices.Contains(usual, file) {
			rails = append(rails, file)
		}
	}
	return rails
}

// railsBelow returns the guard rails that a search from start reaches. extra
// are the files that the search asks for by name. A search inside a guard rail
// also reaches files that no list can name.
func (s *evalState) railsBelow(start Word, extra ...string) []foundFile {
	var found []foundFile
	for _, dir := range s.all() {
		from := resolvePath(s.goos, dir, slashPath(s.goos, start.Value))
		if s.collectOnly {
			addAncestorDirs(s.goos, s.seenDirs, from+"/")
			if repository := cmp.Or(s.searchedRepository(from), from); !slices.Contains(s.searched, repository) {
				s.searched = append(s.searched, repository)
			}
			continue
		}
		key := strings.Join(append([]string{from, start.Value}, extra...), "\n")
		if _, isKnown := s.railsFound[key]; !isKnown {
			s.railsFound[key] = s.railsFrom(from, strings.TrimSuffix(slashPath(s.goos, start.Value), "/"), extra)
		}
		found = append(found, s.railsFound[key]...)
	}
	return found
}

// railsFrom returns the guard rails below a directory that a command calls name.
func (s *evalState) railsFrom(from, name string, extra []string) []foundFile {
	above, inner := "", strings.Trim(strings.TrimPrefix(from, s.repoRoot(from+"/x")), "/")
	if s.holdsRepo(from) {
		above, inner = strings.TrimPrefix(s.home[min(len(s.home), len(strings.TrimSuffix(from, "/"))):]+"/", "/"), ""
	} else if s.repoRoot(from+"/x") == "" {
		inner = "/"
	}
	var found []foundFile
	for _, rail := range s.railsOf(s.searchedRepository(from), extra) {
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
		if inner != "" && s.namesGuardRail(rail+"x") && file.isDir {
			found = append(found, foundFile{path: file.path + "/x", depth: file.depth + 1, isAny: true})
		}
	}
	if len(found) == 0 && s.canBeGuardPath(from) {
		return []foundFile{{path: name, isDir: true}, {path: name + "/x", depth: 1, isAny: true}}
	}
	return found
}

// holdsRepo reports whether a directory is the repository that the session
// works in, or one above it.
func (s *evalState) holdsRepo(dir string) bool {
	return s.home != "" && strings.HasPrefix(s.canonicalPath(s.home)+"/", strings.TrimSuffix(s.canonicalPath(dir), "/")+"/")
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
	starts, tests := s.orCurrentDirectory(args[:first]), args[first:]
	var named []string
	changes, runsCode := false, false
	for i, a := range tests {
		switch next := tests[min(i+1, len(tests)-1)]; {
		case a.Value == "-delete":
			changes = true
		case runsCommand(a.Value):
			command, _ := foundCommand(tests[i+1:])
			changes = changes || !s.onlyReads(command)
			runsCode = runsCode || !s.runsNoCode(command)
			s.judgeRunCommand(s.onPlainFile(command, starts))
		case a.Value == "-fprint" || a.Value == "-fprint0" || a.Value == "-fprintf" || a.Value == "-fls":
			s.writeTarget(next)
		case a.Value == "-name" && (path.Ext(next.Value) == ".yaml" || path.Ext(next.Value) == ".yml"):
			named = append(named, ".github/workflows/"+next.Value)
		case a.Value == "-name" && regexp.MustCompile(patHookName).MatchString(next.Value):
			named = append(named, ".githooks/"+next.Value, ".git/hooks/"+next.Value)
		}
	}
	patterns := map[string]filePattern{}
	for _, start := range starts {
		s.listPlainFile(start.Value)
		isUnknown := start.HasExpansion || s.cwdUnresolved && !isAbsOrTilde(s.goos, start.Value)
		s.runsUnseenCode = s.runsUnseenCode || runsCode && isUnknown
		s.targetUnresolved = s.targetUnresolved || changes && isUnknown
		for _, file := range s.railsBelow(start, named...) {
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
		parent.depth, parent.isDir, parent.isAny = i, true, false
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
	s.runsUnseenCode = s.runsUnseenCode || !s.showsAll(command)
	s.judgeRunCommand(fillFound(command, file))
}

// onPlainFile returns a command of find or fd for a file that is no guard rail.
// It keeps the {} when only the run knows where the search starts.
func (s *evalState) onPlainFile(command, starts []Word) []Word {
	if slices.ContainsFunc(starts, func(w Word) bool { return w.HasExpansion || s.cwdUnresolved && !isAbsOrTilde(s.goos, w.Value) }) {
		return command
	}
	return fillFound(command, starts[0].Value+"/x")
}

func fillFound(command []Word, file string) []Word {
	filled := slices.Clone(command)
	for i := range filled {
		if len(filled[i].Expansions) == 0 && !filled[i].HasCmdSubst {
			filled[i].HasExpansion = false
		}
		filled[i].Value = regexp.MustCompile(`\{[/.]*\}`).ReplaceAllLiteralString(filled[i].Value, file)
		filled[i].Source = quoteWord(filled[i].Value)
	}
	return filled
}
