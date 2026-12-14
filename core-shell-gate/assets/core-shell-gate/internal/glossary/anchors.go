// Package glossary checks the placement of literal anchors emitted by claims anchors.
package glossary

import (
	"bytes"
	"errors"
	"fmt"
	"go/token"
	"io/fs"
	"maps"
	"path"
	"slices"
	"strings"

	"github.com/hironow/skills/core-shell-gate/assets/core-shell-gate/core"
)

type anchor struct {
	term, needle string
	absent       bool
}

// Registry indexes repository anchors by selected module-relative path.
type Registry map[string][]anchor

func Parse(data []byte, modulePrefix string) (Registry, error) {
	registry := Registry{}
	for i, line := range strings.Split(string(data), "\n") {
		line = strings.TrimSuffix(line, "\r")
		if line == "" {
			continue
		}
		term, value, ok := strings.Cut(line, "\t")
		value, absent := strings.CutPrefix(value, "!")
		file, needle, hasNeedle := strings.Cut(value, "#")
		if !ok || strings.TrimSpace(term) == "" || !hasNeedle || needle == "" || !fs.ValidPath(file) || file == "." || strings.ContainsAny(file, "\\:\x00\t") {
			return nil, fmt.Errorf("anchor line %d: want term<TAB>[!]repository/path#literal", i+1)
		}
		rel, inside := strings.CutPrefix(file, modulePrefix)
		if inside {
			registry[rel] = append(registry[rel], anchor{term, needle, absent})
		}
	}
	return registry, nil
}

// Sites checks positive and negative assertions against the exact source bytes
// parsed by the loader. Each positive shell row produces one decision.
func (r Registry) Sites(file string, source []byte, pure bool) ([]core.Site, error) {
	var sites []core.Site
	for _, entry := range r[file] {
		at := bytes.Index(source, []byte(entry.needle))
		if entry.absent {
			if at >= 0 {
				return nil, fmt.Errorf("anchor %q: %s contains forbidden literal %q", entry.term, file, entry.needle)
			}
			continue
		}
		if at < 0 {
			return nil, fmt.Errorf("anchor %q: %s is missing literal %q", entry.term, file, entry.needle)
		}
		if !pure {
			pos := token.Position{Filename: file, Line: 1 + bytes.Count(source[:at], []byte("\n"))}
			sites = append(sites, core.Site{Key: core.NewKey(file, entry.term, entry.needle, core.KindAnchor), Pos: pos})
		}
	}
	return sites, nil
}

// GoSites checks the anchors in the files the loader read, then the anchors in
// the module's other Go files the go command builds. Such a file in the
// directory of a loaded package (one a build constraint left out) is read from
// module and checked in that package's role. A positive anchor in any other
// such file is an error, outside a nested module: the file is in neither role.
func (r Registry) GoSites(pkgs core.Packages, module fs.FS) ([]core.Site, error) {
	var sites []core.Site
	loaded := map[string]bool{}
	pureDir := map[string]bool{}
	for _, role := range []struct {
		pkgs []core.Package
		pure bool
	}{{pkgs.Core, true}, {pkgs.Shell, false}} {
		for _, pkg := range role.pkgs {
			for _, f := range pkg.Files {
				loaded[f.Name] = true
				pureDir[path.Dir(f.Name)] = role.pure
				found, err := r.Sites(f.Name, f.Source, role.pure)
				if err != nil {
					return nil, err
				}
				sites = append(sites, found...)
			}
		}
	}
	var unplaced []error
	for _, file := range slices.Sorted(maps.Keys(r)) {
		if loaded[file] || !goBuilt(file) {
			continue
		}
		if pure, ok := pureDir[path.Dir(file)]; ok {
			source, err := fs.ReadFile(module, file)
			if err != nil {
				return nil, fmt.Errorf("anchor %q: %w", r[file][0].term, err)
			}
			found, err := r.Sites(file, source, pure)
			if err != nil {
				return nil, err
			}
			sites = append(sites, found...)
			continue
		}
		term, positive := r.firstPositive(file)
		if !positive {
			continue
		}
		nested, err := inNestedModule(module, file)
		if err != nil {
			return nil, err
		}
		if !nested {
			unplaced = append(unplaced, unplacedAnchor(term, file))
		}
	}
	if len(unplaced) > 0 {
		return nil, errors.Join(unplaced...)
	}
	return sites, nil
}

// goBuilt reports whether the go command builds file into a package: a .go
// file that is not a test, with no name on its path that the go command
// ignores (testdata, vendor, or one starting with _ or .).
func goBuilt(file string) bool {
	if !strings.HasSuffix(file, ".go") || strings.HasSuffix(file, "_test.go") {
		return false
	}
	for _, name := range strings.Split(file, "/") {
		if name == "testdata" || name == "vendor" || strings.HasPrefix(name, "_") || strings.HasPrefix(name, ".") {
			return false
		}
	}
	return true
}

// inNestedModule reports whether a directory between file and the module root
// holds a go.mod, which makes the file part of another module.
func inNestedModule(module fs.FS, file string) (bool, error) {
	for dir := path.Dir(file); dir != "."; dir = path.Dir(dir) {
		_, err := fs.Stat(module, path.Join(dir, "go.mod"))
		if err == nil {
			return true, nil
		}
		if !errors.Is(err, fs.ErrNotExist) {
			return false, err
		}
	}
	return false, nil
}

// firstPositive returns the term of the file's first positive anchor.
func (r Registry) firstPositive(file string) (string, bool) {
	for _, entry := range r[file] {
		if !entry.absent {
			return entry.term, true
		}
	}
	return "", false
}

func unplacedAnchor(term, file string) error {
	return fmt.Errorf("anchor %q: %s is in neither -core nor -shell; add it to one of them", term, file)
}

// Unplaced is the error for every file with a positive anchor that skip
// rejects, one line per file in path order, or nil when there is none.
func (r Registry) Unplaced(skip func(file string) bool) error {
	var unplaced []error
	for _, file := range slices.Sorted(maps.Keys(r)) {
		if term, positive := r.firstPositive(file); positive && !skip(file) {
			unplaced = append(unplaced, unplacedAnchor(term, file))
		}
	}
	return errors.Join(unplaced...)
}
