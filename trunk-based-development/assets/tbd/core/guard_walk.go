package core

// openPart is a part of the script that the judge is in: a subshell, a branch
// or a command with an input. It keeps what the shell had in front of it.
type openPart struct {
	dirs    workDirs
	after   *workDirs
	traps   int
	changes int
	inputs  int
}

func (s *evalState) walkEvents(events []ScriptEvent) {
	var open []openPart
	enter := func() { open = append(open, openPart{s.workDirs, nil, len(s.traps), len(s.journal), len(s.inputs)}) }
	leave := func() openPart {
		last := open[len(open)-1]
		open = open[:len(open)-1]
		return last
	}
	for _, ev := range events {
		switch ev.Kind {
		case EventCommand:
			s.judgeCommand(ev)
		case EventAssign:
			for _, a := range ev.Assignments {
				s.assign(a)
			}
		case EventDefine:
			s.defineFunction(ev.Words[0].Value, shellFunction{body: ev.Body}, ev.isCertain)
		case EventLoop:
			s.walkLoop(ev.Body)
		case EventSubstitution:
			enter()
			s.walkEvents(ev.Body)
			s.endProcess(leave())
		case EventSubshellEnter:
			enter()
		case EventSubshellExit:
			s.endProcess(leave())
		case EventInput:
			enter()
			s.judgeCommand(ev)
		case EventInputEnd:
			s.inputs = s.inputs[:leave().inputs]
		case EventBranchEnter:
			enter()
		case EventElse:
			last := &open[len(open)-1]
			after := s.workDirs
			last.after, last.changes = &after, len(s.journal)
			s.workDirs = after.or(last.dirs)
		case EventBranchExit:
			s.endBranch(leave(), ev.isFinal)
		}
	}
}

// endProcess gives the shell back what it had before a process of its own.
func (s *evalState) endProcess(p openPart) {
	s.judgeTraps(p.traps)
	s.undoChanges(p.changes)
	s.workDirs = p.dirs
}

// endBranch keeps what the shell has when the branch ran and when it did not.
// A branch that is final ends with exit or return.
func (s *evalState) endBranch(p openPart, isFinal bool) {
	s.joinChanges(p.changes)
	otherwise := p.dirs
	if p.after != nil {
		otherwise = *p.after
	}
	if isFinal {
		s.workDirs = otherwise
	} else {
		s.workDirs = s.or(otherwise)
	}
}
