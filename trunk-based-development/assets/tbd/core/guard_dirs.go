package core

import (
	"regexp"
	"slices"
	"strings"
)

const (
	maxWorkDirs      = 16
	pathBytesPerCost = 4

	patVariableIn = `\$\{?([A-Za-z_]\w*)`
)

// workDirs holds the directories that the shell can be in at a point: cwd and
// some others. When cwdUnresolved is set, it can also be one that only the run
// knows. lastDirs are those that cd - goes back to, and left those that pushd
// left behind, the last one first.
type workDirs struct {
	cwd           string
	otherDirs     []string
	cwdUnresolved bool
	lastDirs      []string
	left          []workDirs
	leaves        pushdResult
}

// pushdResult tells about directories that pushd left whether it can have failed,
// and whether it went to one that only the run knows.
type pushdResult struct {
	canFail   bool
	isUnknown bool
}

func (d workDirs) equals(e workDirs) bool {
	return d.cwd == e.cwd && d.cwdUnresolved == e.cwdUnresolved && d.leaves == e.leaves && slices.Equal(d.otherDirs, e.otherDirs) && slices.EqualFunc(d.left, e.left, workDirs.equals)
}

func (d workDirs) all() []string {
	return append([]string{d.cwd}, d.otherDirs...)
}

func (d workDirs) size() int {
	if d.cwdUnresolved {
		return 2 + len(d.otherDirs)
	}
	return 1 + len(d.otherDirs)
}

// or returns the directories of d and of e.
func (d workDirs) or(e workDirs) workDirs {
	d.cwdUnresolved = d.cwdUnresolved || e.cwdUnresolved
	d.otherDirs = slices.Clip(d.otherDirs)
	for _, dir := range e.all() {
		switch {
		case dir == d.cwd || slices.Contains(d.otherDirs, dir):
		case len(d.otherDirs) == maxWorkDirs:
			d.cwdUnresolved = true
		default:
			d.otherDirs = append(d.otherDirs, dir)
		}
	}
	if !slices.Equal(d.lastDirs, e.lastDirs) {
		d.lastDirs = nil
	}
	if !slices.EqualFunc(d.left, e.left, workDirs.equals) {
		d.left = nil
	}
	return d
}

func (s *evalState) initCWD(cwd string) {
	if cwd == "" {
		return
	}
	s.cwd = resolvePath(s.goos, "", cwd)
	s.home = s.repoRoot(s.cwd + "/x")
	s.noteVisit(s.cwd)
}

func (s *evalState) noteVisit(dir string) {
	s.seesDrive = s.seesDrive || onWSLDrive(s.goos, dir)
	if s.collectOnly {
		addAncestorDirs(s.goos, s.seenDirs, dir+"/")
	} else if s.canBeGuardPath(dir + "/") {
		s.visitsGuardrail = true
	}
}

// resolveAll returns where a target is, seen from each directory that the shell
// can be in. It returns nothing when the paths are too long to read them all.
func (s *evalState) resolveAll(target string) []string {
	places := s.all()
	if isAbsOrTilde(s.goos, target) {
		places = places[:1]
	}
	if !s.spend(len(places) * (len(s.cwd) + len(target)) / pathBytesPerCost) {
		return nil
	}
	for i := range places {
		places[i] = resolvePath(s.goos, places[i], target)
	}
	return places
}

func (s *evalState) enterDirectory(w Word) {
	target := slashPath(s.goos, w.Value)
	dirs := s.resolveAll(target)
	for _, dir := range dirs {
		s.noteVisit(dir)
	}
	if len(dirs) == 0 || w.HasExpansion || hasExpansionText(w.Value) {
		s.cwdUnresolved = true
		return
	}
	s.cwdUnresolved = s.cwdUnresolved && !isAbsOrTilde(s.goos, target)
	s.cwd, s.otherDirs = dirs[0], dirs[1:]
}

// moveShell judges cd, pushd and popd. A function with that name can run instead.
func (s *evalState) moveShell(name string, args []Word) {
	called := s.workDirs
	switch {
	case name == "cd" || name == "pushd" && len(operands(args)) == 1 && len(args) == 1 && !strings.HasPrefix(args[0].Value, "+"):
		canFail := s.changeDirectory(args)
		if name == "pushd" {
			called.leaves = pushdResult{canFail, s.cwdUnresolved && !called.cwdUnresolved}
			s.left = append([]workDirs{called}, called.left[:min(len(called.left), maxWorkDirs)]...)
		}
	case len(args) > 0 || len(s.left) == 0:
		s.cwdUnresolved, s.left = true, nil
	default:
		s.returnFrom(name, called)
	}
	if len(s.functions[name]) > 0 {
		s.workDirs = s.or(called)
	}
}

// returnFrom takes the shell back to the directory that pushd left last. popd
// forgets it, and pushd puts the one that the shell is in there. When that pushd
// can have failed, the shell can also stay where it is or go back further.
func (s *evalState) returnFrom(name string, called workDirs) {
	left := called.left[1:]
	if name == "pushd" {
		left = append([]workDirs{called}, left...)
	}
	s.workDirs = called.left[0]
	s.left, s.lastDirs = left, called.all()
	if called.cwdUnresolved {
		s.lastDirs = nil
	}
	if last := called.left[0].leaves; last.canFail {
		called.cwdUnresolved = called.cwdUnresolved && !last.isUnknown
		s.workDirs = s.or(called)
		for _, dirs := range left[:min(1, len(left))] {
			s.workDirs = s.or(dirs)
		}
	}
}

// changeDirectory judges cd, and reports whether it can fail.
func (s *evalState) changeDirectory(args []Word) bool {
	ops := operands(args)
	target := Word{Value: "~"}
	if len(ops) > 0 {
		target = ops[0]
	}
	from, before := s.workDirs, s.all()
	if s.cwdUnresolved {
		before = nil
	}
	switch {
	case target.HasExpansion || target.Value != "-":
		s.enterDirectory(target)
	case len(s.lastDirs) == 0:
		s.cwdUnresolved = true
	default:
		s.cwd, s.otherDirs = s.lastDirs[0], s.lastDirs[1:]
	}
	s.lastDirs = before
	canFail := slices.ContainsFunc(s.all(), s.canBeMissing)
	change := directoryChange{s.workDirs, from, canFail}
	if canFail {
		s.workDirs = s.or(from)
		if before != nil {
			s.lastDirs = slices.Concat(before, from.lastDirs)
		}
	}
	if last := s.lastChange; last != nil {
		change = directoryChange{last.done.or(change.done), last.failed.or(from), last.canFail || change.canFail}
	}
	s.lastChange = &change
	return canFail
}

// canBeMissing reports whether cd to a directory can fail. While the directories
// to look up are collected, any of them can be missing.
func (s *evalState) canBeMissing(dir string) bool {
	if s.directories == nil {
		return s.collectOnly
	}
	return !s.directories[dir]
}

// directoryChange holds the directories that the shell can be in when the last
// command, a cd, succeeded and when it failed.
type directoryChange struct {
	done    workDirs
	failed  workDirs
	canFail bool
}

// of returns the change when it tells the status of the command: when the
// command is cd itself and it can fail.
func (c *directoryChange) of(ev ScriptEvent, functions map[string][]shellFunction) *directoryChange {
	if c == nil || !c.canFail || len(ev.Words) == 0 {
		return nil
	}
	if name := ev.Words[0].Value; name != "cd" && name != "pushd" || len(functions[name]) > 0 {
		return nil
	}
	return c
}

func (c *directoryChange) negated() *directoryChange {
	if c == nil {
		return nil
	}
	return &directoryChange{c.failed, c.done, c.canFail}
}

// isApart reports whether a path with an unknown part starts in a directory
// that neither holds the repository nor belongs to a guard rail.
func (s *evalState) isApart(target string) bool {
	head := target[:max(0, strings.IndexAny(target, "${`"))]
	head = head[:strings.LastIndexByte(head, '/')+1]
	if s.home == "" || head == "" || strings.HasPrefix(head, "~") || strings.Contains(target, "..") {
		return false
	}
	return !slices.ContainsFunc(s.all(), func(dir string) bool {
		place := strings.TrimSuffix(s.canonicalPath(resolvePath(s.goos, dir, head)), "/") + "/"
		return strings.HasPrefix(s.canonicalPath(s.home)+"/", place) || strings.Contains(place, "/.")
	})
}

// canBeSeveral reports whether the shell can make several words of one that
// holds the output of a command. The first of them stands behind the known start
// of the word.
func (s *evalState) canBeSeveral(w Word) bool {
	if !w.wasSplit || !w.HasExpansion {
		return false
	}
	holdsOutput := func(text string) bool { return strings.Contains(text, "$(") || strings.Contains(text, "`") }
	return holdsOutput(w.Value) || slices.ContainsFunc(regexp.MustCompile(patVariableIn).FindAllStringSubmatch(w.Value, -1), func(m []string) bool {
		return !s.isLoopWord[m[1]] && slices.ContainsFunc(s.possibleValues(m[1]), func(value []string) bool { return holdsOutput(strings.Join(value, " ")) })
	})
}

func (s *evalState) writeTarget(w Word) {
	target := slashPath(s.goos, w.Value)
	s.targetUnresolved = s.targetUnresolved || s.cwdUnresolved && !isAbsOrTilde(s.goos, target)
	isUnknown := w.HasExpansion && !hasPattern(w.Value) || strings.ContainsAny(w.Value, "${")
	s.targetUnresolved = s.targetUnresolved || isUnknown && (!s.isApart(target) || s.canBeSeveral(w))
	for _, resolved := range s.resolveAll(target) {
		if s.collectOnly {
			addAncestorDirs(s.goos, s.seenDirs, resolved)
			continue
		}
		if s.canBeGuardPath(resolved) {
			s.writesGuardrail = true
		}
		if isNonDataPath(s.goos, resolved) {
			s.writesNonData = true
		}
	}
}
