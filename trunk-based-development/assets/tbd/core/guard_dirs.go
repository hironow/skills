package core

import (
	"slices"
	"strings"
)

const maxWorkDirs = 16

// workDirs holds the directories that the shell can be in at a point: cwd and
// some others. When cwdUnresolved is set, it can also be one that only the run
// knows. lastDirs are those that cd - goes back to.
type workDirs struct {
	cwd           string
	otherDirs     []string
	cwdUnresolved bool
	lastDirs      []string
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
	if s.collectOnly {
		addAncestorDirs(s.goos, s.seenDirs, dir+"/")
	} else if s.canBeGuardPath(dir + "/") {
		s.visitsGuardrail = true
	}
}

func (s *evalState) enterDirectory(w Word) {
	target := slashPath(s.goos, w.Value)
	dirs := s.all()
	if w.HasExpansion || hasExpansionText(w.Value) {
		for _, dir := range dirs {
			s.noteVisit(resolvePath(s.goos, dir, target))
		}
		s.cwdUnresolved = true
		return
	}
	if isAbsOrTilde(s.goos, target) {
		dirs = dirs[:1]
		s.cwdUnresolved = false
	}
	for i := range dirs {
		dirs[i] = resolvePath(s.goos, dirs[i], target)
		s.noteVisit(dirs[i])
	}
	s.cwd, s.otherDirs = dirs[0], dirs[1:]
}

func (s *evalState) changeDirectory(args []Word) {
	ops := operands(args)
	target := Word{Value: "~"}
	if len(ops) > 0 {
		target = ops[0]
	}
	before := s.all()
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
}

func (s *evalState) writeTarget(w Word) {
	if s.runsOnOtherHost {
		return
	}
	target := slashPath(s.goos, w.Value)
	dirs := s.all()
	if isAbsOrTilde(s.goos, target) {
		dirs = dirs[:1]
	} else if s.cwdUnresolved {
		s.targetUnresolved = true
	}
	s.targetUnresolved = s.targetUnresolved || w.HasExpansion && !hasPattern(w.Value) || strings.ContainsAny(w.Value, "${")
	for _, dir := range dirs {
		resolved := resolvePath(s.goos, dir, target)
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
