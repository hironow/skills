package core

func (s *evalState) walkEvents(events []ScriptEvent) {
	var subshells []workDirs
	var branches []workDirs
	var traps, inputs, changes []int
	for _, ev := range events {
		switch ev.Kind {
		case EventCommand:
			s.judgeCommand(ev)
		case EventAssign:
			for _, a := range ev.Assignments {
				s.assign(a)
			}
		case EventDefine:
			s.functions[ev.Words[0].Value] = shellFunction{body: ev.Body}
		case EventLoop:
			s.walkLoop(ev.Body)
		case EventSubstitution:
			s.walkSubstitution(ev.Body)
		case EventInput:
			inputs = append(inputs, len(s.inputs))
			s.judgeCommand(ev)
		case EventInputEnd:
			s.inputs = s.inputs[:inputs[len(inputs)-1]]
			inputs = inputs[:len(inputs)-1]
		case EventSubshellEnter:
			subshells = append(subshells, s.workDirs)
			traps = append(traps, len(s.traps))
			changes = append(changes, len(s.journal))
		case EventSubshellExit:
			if len(subshells) > 0 {
				s.judgeTraps(traps[len(traps)-1])
				traps = traps[:len(traps)-1]
				s.undoChanges(changes[len(changes)-1])
				changes = changes[:len(changes)-1]
				top := subshells[len(subshells)-1]
				subshells = subshells[:len(subshells)-1]
				s.cwd = top.cwd
				s.cwdUnresolved = top.cwdUnresolved
			}
		case EventBranchEnter:
			branches = append(branches, s.workDirs)
			changes = append(changes, len(s.journal))
		case EventBranchExit:
			if len(branches) > 0 {
				top := branches[len(branches)-1]
				branches = branches[:len(branches)-1]
				s.joinChanges(changes[len(changes)-1])
				changes = changes[:len(changes)-1]
				if s.cdCount != top.cdCount {
					s.cwdUnresolved = true
				}
			}
		}
	}
}

// walkSubstitution judges code that runs in a copy of the shell.
func (s *evalState) walkSubstitution(body []ScriptEvent) {
	outer, traps, changes := s.workDirs, len(s.traps), len(s.journal)
	s.walkEvents(body)
	s.judgeTraps(traps)
	s.undoChanges(changes)
	s.workDirs = outer
}
