package main

import (
	"os"

	"github.com/hironow/skills/core-shell-gate/assets/core-shell-gate/core"
)

// PackageLoader loads the packages the gate checks. It resolves the patterns in
// the module directory, reads each matched package's non-test Go files, parses
// them under their module-relative names, and type-checks them. goBin is the
// go command to use. A pattern given in both roles, a pattern that matches no
// package, a package matched in both roles, and a package that does not build
// or type-check are errors.
type PackageLoader interface {
	Load(goBin, module string, corePatterns, shellPatterns []string) (core.Packages, error)
}

// DecisionListReader reads the decision list file.
type DecisionListReader interface {
	Read(path string) ([]byte, error)
}

// osFiles reads decision lists from the file system.
type osFiles struct{}

func (osFiles) Read(path string) ([]byte, error) { return os.ReadFile(path) }
