package core

const (
	maxLoopPasses    = 3
	maxUnknownPasses = 8
)

// walkLoop judges the body of a loop again as long as a pass changes what the
// next one sees: a variable or the directory. A value that only grows does not
// keep it going, but one that comes from another variable does.
func (s *evalState) walkLoop(body []ScriptEvent) {
	s.loopDepth++
	defer func() { s.loopDepth-- }()
	for pass := range maxUnknownPasses {
		changes, before, unknown := len(s.journal), s.workDirs, len(s.unknownNames)
		s.walkEvents(body)
		s.workDirs = s.or(before)
		isSettled := !s.hasNewValues(changes) && before.or(s.workDirs).size() == before.size()
		if len(s.unknownNames) == unknown && (isSettled || pass+1 >= maxLoopPasses && !s.hasForeignValues(changes)) {
			return
		}
	}
	s.targetUnresolved, s.exceedsLimit = true, true
}
