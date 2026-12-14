package main

import (
	"fmt"
	"io"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
)

var skippedDirs = map[string]bool{
	".git":          true,
	"__pycache__":   true,
	".pytest_cache": true,
	".ruff_cache":   true,
	".ty_cache":     true,
	".mypy_cache":   true,
}

var symlinkedDirs = map[string]bool{
	"node_modules": true,
	".venv":        true,
	"venv":         true,
}

// stageWorkspace copies rootDir into a fresh temporary directory without
// writing to rootDir, symlinking heavy dependency directories and substituting
// each absolute path in replace with its mutated bytes.
func stageWorkspace(rootDir string, replace map[string][]byte) (string, error) {
	rootAbs, err := filepath.Abs(rootDir)
	if err != nil {
		return "", err
	}
	// WalkDir does not follow a root that is itself a symlink, as rootDir is
	// when the caller entered the module through one; the walk starts where it
	// points, and each file is looked up in pending under rootAbs, the path the
	// replacements are keyed by
	walkRoot, err := filepath.EvalSymlinks(rootAbs)
	if err != nil {
		return "", err
	}
	work, err := os.MkdirTemp("", "mutation-sweep-")
	if err != nil {
		return "", err
	}
	pending := make(map[string][]byte, len(replace))
	for p, b := range replace {
		abs, err := filepath.Abs(p)
		if err != nil {
			_ = os.RemoveAll(work)
			return "", err
		}
		pending[abs] = b
	}
	type linkSpec struct {
		target string
		dst    string
	}
	var links []linkSpec
	err = filepath.WalkDir(walkRoot, func(srcPath string, d fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		rel, err := filepath.Rel(walkRoot, srcPath)
		if err != nil {
			return err
		}
		dstPath := filepath.Join(work, rel)
		if d.IsDir() {
			if skippedDirs[d.Name()] {
				return filepath.SkipDir
			}
			if symlinkedDirs[d.Name()] {
				links = append(links, linkSpec{target: srcPath, dst: dstPath})
				return filepath.SkipDir
			}
			return os.MkdirAll(dstPath, 0o700) //nolint:gosec // G703: relative path walked under rootAbs into the fresh temp directory
		}
		key := filepath.Join(rootAbs, rel)
		data, mutated := pending[key]
		if mutated {
			delete(pending, key)
		} else if d.Type()&os.ModeSymlink != 0 {
			target, err := os.Readlink(srcPath)
			if err != nil {
				return err
			}
			links = append(links, linkSpec{target: target, dst: dstPath})
			return nil
		}
		info, err := os.Stat(srcPath)
		if err != nil {
			return err
		}
		mode := os.FileMode(0o600)
		if info.Mode().Perm()&0o100 != 0 {
			mode = 0o700
		}
		if mutated {
			return os.WriteFile(dstPath, data, mode) //nolint:gosec // G703: relative path walked under rootAbs into the fresh temp directory
		}
		return copyFile(srcPath, dstPath, mode)
	})
	if err != nil {
		_ = os.RemoveAll(work)
		return "", err
	}
	for _, ln := range links {
		if err := os.Symlink(ln.target, ln.dst); err != nil {
			_ = os.RemoveAll(work)
			return "", err
		}
	}
	if len(pending) > 0 {
		_ = os.RemoveAll(work)
		for p := range maps.Keys(pending) {
			return "", fmt.Errorf("replacement %s is outside module root %s", p, rootAbs)
		}
	}
	return work, nil
}

// copyFile copies src to a new file dst through a small buffer, so a large
// file in the module costs no more memory than a small one.
func copyFile(src, dst string, mode os.FileMode) error {
	in, err := os.Open(src) //nolint:gosec // G304: file inside rootAbs selected by WalkDir
	if err != nil {
		return err
	}
	defer func() { _ = in.Close() }()
	out, err := os.OpenFile(dst, os.O_WRONLY|os.O_CREATE|os.O_EXCL, mode) //nolint:gosec // G304: relative path walked under rootAbs into the fresh temp directory
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		_ = out.Close()
		return err
	}
	return out.Close()
}
