package core

import "slices"

const (
	maxLoopPasses    = 3
	maxUnknownPasses = 8
)

// walkLoop judges the body of a loop again as long as a pass changes what the
// next one sees: a variable or the directory.
func (s *evalState) walkLoop(body []ScriptEvent) {
	s.loopDepth++
	defer func() { s.loopDepth-- }()
	copies := copyingAssignments(body)
	for pass := 1; pass <= maxUnknownPasses; pass++ {
		changes, before, unknown := len(s.journal), s.workDirs, len(s.unknownNames)
		s.walkEvents(body)
		s.workDirs = s.or(before)
		s.passValuesOn(copies)
		switch {
		case len(s.unknownNames) > unknown:
			s.targetUnresolved = s.targetUnresolved || pass == maxUnknownPasses
		case pass >= maxLoopPasses || !s.hasNewValues(changes) && before.or(s.workDirs).size() == before.size():
			return
		}
	}
}

// passValuesOn hands each value from variable to variable, as many times as a
// loop can do it: a=$b; b=$c; c=x.
func (s *evalState) passValuesOn(copies []Assignment) {
	for range copies {
		changes, unknown := len(s.journal), len(s.unknownNames)
		for _, a := range copies {
			s.assign(a)
		}
		if !s.hasNewValues(changes) && len(s.unknownNames) == unknown {
			return
		}
	}
}

// copyingAssignments returns the assignments that give a variable the value of
// another one as it is.
func copyingAssignments(events []ScriptEvent) []Assignment {
	var copies []Assignment
	for _, ev := range events {
		for _, a := range ev.Assignments {
			if !a.Appends && len(a.Words) == 1 && slices.ContainsFunc(a.Words[0].Expansions, func(e Expansion) bool {
				return e.Start == 0 && e.End == len(a.Words[0].Value)
			}) {
				a.Replaces = false
				copies = append(copies, a)
			}
		}
		if ev.Kind == EventLoop {
			copies = append(copies, copyingAssignments(ev.Body)...)
		}
	}
	return copies
}
