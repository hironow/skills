package core

import "slices"

const maxLoopPasses = 3

// walkLoop judges the body of a loop again as long as a pass changes what the
// next one sees: a variable or the directory.
func (s *evalState) walkLoop(body []ScriptEvent) {
	copies := copyingAssignments(body)
	for range maxLoopPasses {
		changes, before := len(s.journal), s.workDirs
		s.walkEvents(body)
		s.workDirs = s.or(before)
		s.passValuesOn(copies)
		if !s.hasNewValues(changes) && before.or(s.workDirs).size() == before.size() {
			return
		}
	}
}

// passValuesOn hands each value from variable to variable, as many times as a
// loop can do it: a=$b; b=$c; c=x.
func (s *evalState) passValuesOn(copies []Assignment) {
	for range copies {
		changes := len(s.journal)
		for _, a := range copies {
			s.assign(a)
		}
		if !s.hasNewValues(changes) {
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
