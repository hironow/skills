package main

import (
	"github.com/hironow/skills/mutation-sweep/assets/mutation-sweep/pymut"
	"github.com/hironow/skills/mutation-sweep/assets/mutation-sweep/sweepcore"
	"github.com/hironow/skills/mutation-sweep/assets/mutation-sweep/tsmut"
)

type (
	SourceFile = sweepcore.SourceFile
	Key        = sweepcore.Key
	Mutant     = sweepcore.Mutant
	Outcome    = sweepcore.Outcome
	Language   = sweepcore.Language
)

const (
	Survived = sweepcore.Survived
	Caught   = sweepcore.Caught
)

// TSLanguage returns the pure core specification for TypeScript and JavaScript.
func TSLanguage() Language {
	return Language{
		Mutants:  tsmut.Mutants,
		TextOf:   FileTexts,
		Baseline: JUnitBaseline,
		Judge:    JUnitJudge,
	}
}

// PythonLanguage returns the pure core specification for Python.
func PythonLanguage() Language {
	return Language{
		Mutants:  pymut.Mutants,
		TextOf:   FileTexts,
		Baseline: JUnitBaseline,
		Judge:    JUnitJudge,
	}
}

var (
	TSMutants     = tsmut.Mutants
	PythonMutants = pymut.Mutants
)
