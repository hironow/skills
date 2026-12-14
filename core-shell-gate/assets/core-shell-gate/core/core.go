// Package core is the functional core of core-shell-gate: it takes parsed,
// type-checked packages and the decision list as values and returns the
// problems, with no I/O. The contract it keeps is in
// ../../../references/tool-contract.md.
package core

import (
	"go/ast"
	"go/token"
	"go/types"
)

// File is one Go file of a package: its path relative to the module, with
// forward slashes, its syntax tree and the source bytes used by the parser.
type File struct {
	Name   string
	Syntax *ast.File
	Source []byte
}

// Package is one package the gate checks, parsed and type-checked. Info holds
// the maps NewInfo makes.
type Package struct {
	Path  string
	Files []File
	Types *types.Package
	Info  *types.Info
}

// NewInfo makes the type information the gate reads, for the loader to fill
// while it type-checks a package.
func NewInfo() *types.Info {
	return &types.Info{
		Types:      map[ast.Expr]types.TypeAndValue{},
		Defs:       map[*ast.Ident]types.Object{},
		Uses:       map[*ast.Ident]types.Object{},
		Selections: map[*ast.SelectorExpr]*types.Selection{},
	}
}

// Packages is what a loader hands the gate: the core and shell packages,
// sharing one file set, and whether each package they reach is standard, by
// import path, as the go command reports it.
type Packages struct {
	Fset     *token.FileSet
	Core     []Package
	Shell    []Package
	Standard map[string]bool
}

// Input is what the gate checks: the packages, the import paths the core may
// use beyond the pure standard library, and the decision list.
type Input struct {
	Packages
	AllowImports []string
	Listed       []Listed
	AnchorSites  []Site
}
