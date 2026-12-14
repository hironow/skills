package main

import (
	"fmt"
	"go/build"
	"os"
	"path/filepath"
	"slices"

	"github.com/hironow/skills/mutation-sweep/assets/mutation-sweep/sweepcore"
)

// SourceFiles reads the package's non-test Go files as go/build selects them
// for this host: build constraints are honoured, and _test.go files are left
// out. They are the files the sweep mutates; the tests that judge the mutants
// are the package's own.
func SourceFiles(dir string) ([]SourceFile, error) {
	pkg, err := build.Default.ImportDir(dir, 0)
	if err != nil {
		return nil, fmt.Errorf("read the package in %s: %w", dir, err)
	}
	// a Go package is its whole directory, so a file cannot be left out
	return readSources(dir, slices.Concat(pkg.GoFiles, pkg.CgoFiles), "move it to its own package")
}

// readSources reads the files named by their paths relative to dir, in the
// order given, naming each by its slash path. It first checks their sizes and
// refuses sources too large to sweep, adding advice to the error.
func readSources(dir string, names []string, advice string) ([]SourceFile, error) {
	sizes := make([]sweepcore.SourceSize, 0, len(names))
	for _, rel := range names {
		info, err := os.Stat(filepath.Join(dir, rel))
		if err != nil {
			return nil, err
		}
		sizes = append(sizes, sweepcore.SourceSize{Name: filepath.ToSlash(rel), Size: info.Size()})
	}
	if err := sweepcore.CheckSourceSizes(sizes); err != nil {
		return nil, fmt.Errorf("%w: %s", err, advice)
	}
	out := make([]SourceFile, 0, len(names))
	for _, rel := range names {
		src, err := os.ReadFile(filepath.Join(dir, rel)) //nolint:gosec // G304: a file the caller found inside dir
		if err != nil {
			return nil, err
		}
		out = append(out, SourceFile{Name: filepath.ToSlash(rel), Src: src})
	}
	return out, nil
}
