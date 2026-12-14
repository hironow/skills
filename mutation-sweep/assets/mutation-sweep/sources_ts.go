package main

import (
	"fmt"
	"io/fs"
	"path/filepath"
	"slices"
	"strings"
)

var tsCodeExts = map[string]bool{
	".ts":  true,
	".js":  true,
	".mjs": true,
	".cjs": true,
}

var tsSkippedDirs = map[string]bool{
	".git":         true,
	"node_modules": true,
	"dist":         true,
	"build":        true,
	"coverage":     true,
	"__tests__":    true,
}

// TSSourceFiles reads the non-test TypeScript and JavaScript source files under
// dir (`.ts`, `.js`, `.mjs`, `.cjs`, excluding JSX/TSX, `.d.*` declaration
// files, and `*.test.*` / `*.spec.*` files), sorted by relative slash path.
func TSSourceFiles(dir string) ([]SourceFile, error) {
	var names []string
	err := filepath.WalkDir(dir, func(p string, d fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if d.IsDir() {
			if p != dir && tsSkippedDirs[d.Name()] {
				return filepath.SkipDir
			}
			return nil
		}
		base := d.Name()
		if !isTSProductionFile(base) {
			return nil
		}
		rel, err := filepath.Rel(dir, p)
		if err != nil {
			return err
		}
		names = append(names, rel)
		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("read TypeScript/JavaScript package in %s: %w", dir, err)
	}
	if len(names) == 0 {
		return nil, fmt.Errorf("no TypeScript or JavaScript source files in %s", dir)
	}
	slices.Sort(names)
	return readSources(dir, names, "narrow -package so the sweep leaves it out")
}

func isTSProductionFile(base string) bool {
	ext := filepath.Ext(base)
	if !tsCodeExts[ext] {
		return false
	}
	if strings.HasSuffix(base, ".d.ts") {
		return false
	}
	stem := strings.TrimSuffix(base, ext)
	if strings.HasSuffix(stem, ".test") || strings.HasSuffix(stem, ".spec") || strings.HasSuffix(stem, "_test") {
		return false
	}
	return true
}
