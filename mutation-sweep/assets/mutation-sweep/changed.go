package main

import (
	"fmt"
	"go/token"
)

// ChangedSince says which keys of all a sweep of files judges when it covers
// only what changed since base: every key whose text (Language.TextOf) is not
// the one it had in base, and every key that no mutant has, so an entry of
// the survivor list for code that is gone still shows up.
//
// It cannot see what a change does to the mutants of other code, or a test
// that became weaker: only the whole sweep does.
func ChangedSince(textOf func([]SourceFile) (func(Key) string, error), base, files []SourceFile, all []Mutant) (func(Key) bool, error) {
	before, err := textOf(base)
	if err != nil {
		return nil, fmt.Errorf("the base: %w", err)
	}
	now, err := textOf(files)
	if err != nil {
		return nil, err
	}
	exists := map[Key]bool{}
	for _, m := range all {
		exists[m.Key] = true
	}
	return func(k Key) bool { return !exists[k] || before(k) != now(k) }, nil
}

// DeclarationTexts gives the source of the Go declaration that a key names.
// Declarations of one name, such as two init functions, count as one.
func DeclarationTexts(files []SourceFile) (func(Key) string, error) {
	type place struct{ file, decl string }
	texts := map[place]string{}
	for _, f := range files {
		fset := token.NewFileSet()
		parsed, err := parseSource(fset, f)
		if err != nil {
			return nil, err
		}
		for _, unit := range declarations(parsed) {
			from, to := fset.Position(unit.node.Pos()).Offset, fset.Position(unit.node.End()).Offset
			texts[place{f.Name, unit.name}] += string(f.Src[from:to])
		}
	}
	return func(k Key) string { return texts[place{k.File, k.Decl}] }, nil
}

// FileTexts gives the source of the file that a key names.
func FileTexts(files []SourceFile) (func(Key) string, error) {
	texts := map[string]string{}
	for _, f := range files {
		texts[f.Name] = string(f.Src)
	}
	return func(k Key) string { return texts[k.File] }, nil
}
