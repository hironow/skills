// Package sourcegate checks syntax trees of the selected source modules.
package sourcegate

import (
	"fmt"
	"io/fs"
	"path"
	"slices"
	"strings"

	ts "github.com/odvcencio/gotreesitter"
	"github.com/odvcencio/gotreesitter/grammars/javascript"
	"github.com/odvcencio/gotreesitter/grammars/python"
	"github.com/odvcencio/gotreesitter/grammars/rust"
	"github.com/odvcencio/gotreesitter/grammars/tsx"
	"github.com/odvcencio/gotreesitter/grammars/typescript"
)

func grammar(file string) *ts.Language {
	switch path.Ext(file) {
	case ".rs":
		return rust.Language()
	case ".py":
		return python.Language()
	case ".ts", ".cts", ".mts":
		return typescript.Language()
	case ".tsx":
		return tsx.Language()
	default:
		return javascript.Language()
	}
}

func eligible(file, lang string) bool {
	name := path.Base(file)
	ext := path.Ext(name)
	stem := strings.TrimSuffix(name, ext)
	if lang == "rust" {
		return ext == ".rs"
	}
	if lang == "python" {
		return ext == ".py" && !strings.HasPrefix(name, "test_") && !strings.HasSuffix(stem, "_test") && name != "conftest.py"
	}
	return slices.Contains([]string{".ts", ".tsx", ".js", ".jsx", ".mts", ".cts", ".mjs", ".cjs"}, ext) &&
		!strings.HasSuffix(stem, ".test") && !strings.HasSuffix(stem, ".spec") && !strings.HasSuffix(stem, ".d")
}

// skippedDir reports whether collect leaves out a directory with this name:
// build output, dependencies, tests, and hidden directories.
func skippedDir(name, lang string) bool {
	return lang == "rust" && name == "target" || strings.HasPrefix(name, ".") ||
		slices.Contains([]string{"node_modules", "__pycache__", "__tests__", "tests", "test", "coverage", "venv", "dist", "build"}, name)
}

func collect(root fs.FS, patterns []string, lang string) (map[string]bool, error) {
	files := map[string]bool{}
	for _, pattern := range patterns {
		dir := path.Clean(strings.TrimSuffix(pattern, "/..."))
		if !fs.ValidPath(dir) {
			return nil, fmt.Errorf("invalid module-relative path %q", pattern)
		}
		found := false
		err := fs.WalkDir(root, dir, func(file string, d fs.DirEntry, err error) error {
			if err != nil {
				return err
			}
			if d.IsDir() && file != "." && skippedDir(d.Name(), lang) {
				return fs.SkipDir
			}
			if d.Type().IsRegular() && eligible(file, lang) {
				files[file] = true
				found = true
			}
			return nil
		})
		if err != nil {
			return nil, err
		}
		if !found {
			return nil, fmt.Errorf("%q matched no %s source files", pattern, lang)
		}
	}
	return files, nil
}

// judged reports whether collect, walking the module root, would pick file:
// it is eligible and no directory on its path is one collect skips.
func judged(file, lang string) bool {
	if !eligible(file, lang) {
		return false
	}
	for dir := path.Dir(file); dir != "."; dir = path.Dir(dir) {
		if skippedDir(path.Base(dir), lang) {
			return false
		}
	}
	return true
}
