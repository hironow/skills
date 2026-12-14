package main

import (
	"fmt"
	"io/fs"
	"path/filepath"
	"slices"
	"strings"
)

var pySkippedDirs = map[string]bool{
	".git":          true,
	".venv":         true,
	"venv":          true,
	"__pycache__":   true,
	".pytest_cache": true,
	".ruff_cache":   true,
	".ty_cache":     true,
	".mypy_cache":   true,
	"tests":         true,
	"test":          true,
}

// PythonSourceFiles reads the non-test Python source files under dir (`.py`,
// excluding `test_*.py`, `*_test.py`, `conftest.py`, and `tests/` or `.venv/`
// directories), sorted by relative slash path.
func PythonSourceFiles(dir string) ([]SourceFile, error) {
	var names []string
	err := filepath.WalkDir(dir, func(p string, d fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if d.IsDir() {
			if p != dir && pySkippedDirs[d.Name()] {
				return filepath.SkipDir
			}
			return nil
		}
		base := d.Name()
		if !isPythonProductionFile(base) {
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
		return nil, fmt.Errorf("read Python package in %s: %w", dir, err)
	}
	if len(names) == 0 {
		return nil, fmt.Errorf("no Python source files in %s", dir)
	}
	slices.Sort(names)
	return readSources(dir, names, "narrow -package so the sweep leaves it out")
}

func isPythonProductionFile(base string) bool {
	if !strings.HasSuffix(base, ".py") || base == "conftest.py" {
		return false
	}
	if strings.HasPrefix(base, "test_") || strings.HasSuffix(base, "_test.py") {
		return false
	}
	return true
}
