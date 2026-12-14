package main

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"

	"github.com/hironow/skills/core-shell-gate/assets/core-shell-gate/internal/glossary"
)

func readAnchors(file, module string, lists DecisionListReader) (glossary.Registry, error) {
	if file == "" {
		return nil, nil
	}
	data, err := lists.Read(file)
	if err != nil {
		return nil, fmt.Errorf("read glossary anchors: %w", err)
	}
	prefix, err := modulePrefix(module)
	if err != nil {
		return nil, err
	}
	return glossary.Parse(data, prefix)
}

// claims anchors emits paths relative to the worktree root. A worktree can
// have a .git file or directory; a standalone module uses its own root.
func modulePrefix(module string) (string, error) {
	abs, err := filepath.Abs(module)
	if err != nil {
		return "", err
	}
	module, err = filepath.EvalSymlinks(abs)
	if err != nil {
		return "", err
	}
	for dir := module; ; dir = filepath.Dir(dir) {
		_, err = os.Stat(filepath.Join(dir, ".git"))
		if err == nil {
			rel, err := filepath.Rel(dir, module)
			if err != nil {
				return "", err
			}
			if rel == "." {
				return "", nil
			}
			return filepath.ToSlash(rel) + "/", nil
		}
		if !errors.Is(err, fs.ErrNotExist) {
			return "", err
		}
		if filepath.Dir(dir) == dir {
			return "", nil
		}
	}
}
