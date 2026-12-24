package core

// workDirs tells the directory that the shell is in. cwdUnresolved: only the run knows it.
type workDirs struct {
	cwd           string
	cwdUnresolved bool
	cdCount       int
}

func (s *evalState) initCWD(cwd string) {
	if cwd == "" {
		return
	}
	s.cwd = resolvePath(s.goos, "", cwd)
	if s.collectOnly {
		addAncestorDirs(s.goos, s.seenDirs, s.cwd+"/")
		return
	}
	if s.isGuardPath(s.cwd + "/") {
		s.visitsGuardrail = true
	}
}

func (s *evalState) enterDirectory(w Word) {
	if w.HasExpansion || hasExpansionText(w.Value) {
		s.cwdUnresolved = true
		return
	}
	target := slashPath(s.goos, w.Value)
	if isAbsOrTilde(s.goos, target) {
		s.cwdUnresolved = false
	} else if s.cwdUnresolved {
		return
	}
	s.cwd = resolvePath(s.goos, s.cwd, target)
	if s.collectOnly {
		addAncestorDirs(s.goos, s.seenDirs, s.cwd+"/")
		return
	}
	if s.isGuardPath(s.cwd + "/") {
		s.visitsGuardrail = true
	}
}

func (s *evalState) changeDirectory(args []Word) {
	ops := operands(args)
	target := Word{Value: "~"}
	if len(ops) > 0 {
		target = ops[0]
	}
	if !target.HasExpansion && target.Value == "-" {
		s.cwdUnresolved = true
	} else {
		s.enterDirectory(target)
	}
	s.cdCount++
}

func (s *evalState) writeTarget(w Word) {
	if s.runsOnOtherHost {
		return
	}
	if w.HasExpansion || hasExpansionText(w.Value) {
		s.targetUnresolved = true
		return
	}
	target := slashPath(s.goos, w.Value)
	if !isAbsOrTilde(s.goos, target) && s.cwdUnresolved {
		s.targetUnresolved = true
		return
	}
	resolved := resolvePath(s.goos, s.cwd, target)
	if s.collectOnly {
		addAncestorDirs(s.goos, s.seenDirs, resolved)
		return
	}
	if s.isGuardPath(resolved) {
		s.writesGuardrail = true
	}
	if isNonDataPath(s.goos, resolved) {
		s.writesNonData = true
	}
}
