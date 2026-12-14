// Package fake holds in-memory stand-ins for the gate's driven ports, for
// tests and local runs. The binary never links it.
package fake

import (
	"errors"
	"fmt"
	"go/ast"
	"go/importer"
	"go/parser"
	"go/token"
	"go/types"
	"io/fs"
	"maps"
	"os/exec"
	"slices"
	"strings"
	"sync"

	"github.com/hironow/skills/core-shell-gate/assets/core-shell-gate/core"
)

// Source is one package of an in-memory module: its directory relative to the
// module root, its import path, and its files, module-relative name to text.
type Source struct {
	Dir   string
	Path  string
	Files map[string]string
}

// Loader loads packages from memory. A package may import another of the
// Sources; like the real loader, which reads an import from export data, the
// importing package then sees its own copy of the imported package, not the
// *types.Package the load returns. Err, when set, is what every load returns
// instead.
type Loader struct {
	Sources []Source
	Err     error
}

var stdImporter = sync.OnceValue(importer.Default)

// standard is the set of standard packages, from the go command on the PATH,
// the one the tests give as -go. Every package that is not one of the Sources
// is read as a standard one, so all of them count as standard.
var standard = sync.OnceValues(func() (map[string]bool, error) {
	out, err := exec.Command("go", "list", "std").Output()
	if err != nil {
		return nil, fmt.Errorf("go list std: %w", err)
	}
	set := map[string]bool{}
	for line := range strings.Lines(string(out)) {
		set[strings.TrimSpace(line)] = true
	}
	return set, nil
})

// Load picks the packages each pattern matches and type-checks them. A
// pattern is ./dir, ./dir/... or ./...; goBin and module are not used.
func (l Loader) Load(_, _ string, corePatterns, shellPatterns []string) (core.Packages, error) {
	if l.Err != nil {
		return core.Packages{}, l.Err
	}
	for _, p := range corePatterns {
		if slices.Contains(shellPatterns, p) {
			return core.Packages{}, fmt.Errorf("pattern %s is given as both -core and -shell", p)
		}
	}
	roles := map[string]string{}
	pick := func(patterns []string, role string) error {
		for _, p := range patterns {
			matched := false
			for _, s := range l.Sources {
				if !matches(p, s.Dir) {
					continue
				}
				matched = true
				if prev, ok := roles[s.Path]; ok && prev != role {
					return fmt.Errorf("package %s is matched by both -core and -shell", s.Path)
				}
				roles[s.Path] = role
			}
			if !matched {
				return fmt.Errorf("pattern %s matches no package", p)
			}
		}
		return nil
	}
	if err := pick(corePatterns, "core"); err != nil {
		return core.Packages{}, err
	}
	if err := pick(shellPatterns, "shell"); err != nil {
		return core.Packages{}, err
	}
	std, err := standard()
	if err != nil {
		return core.Packages{}, err
	}
	out := core.Packages{Fset: token.NewFileSet(), Standard: std}
	imported := map[string]*types.Package{}
	var imp importerFunc
	imp = func(path string) (*types.Package, error) {
		if p, ok := imported[path]; ok {
			return p, nil
		}
		i := slices.IndexFunc(l.Sources, func(s Source) bool { return s.Path == path })
		if i < 0 {
			return stdImporter().Import(path)
		}
		p, err := typeCheck(out.Fset, l.Sources[i], imp)
		if err != nil {
			return nil, err
		}
		imported[path] = p.Types
		return p.Types, nil
	}
	for _, s := range l.Sources {
		role, ok := roles[s.Path]
		if !ok {
			continue
		}
		p, err := typeCheck(out.Fset, s, imp)
		if err != nil {
			return core.Packages{}, err
		}
		if role == "core" {
			out.Core = append(out.Core, p)
		} else {
			out.Shell = append(out.Shell, p)
		}
	}
	return out, nil
}

func matches(pattern, dir string) bool {
	if pattern == "./..." {
		return true
	}
	if base, ok := strings.CutSuffix(pattern, "/..."); ok {
		base = strings.TrimPrefix(base, "./")
		return dir == base || strings.HasPrefix(dir, base+"/")
	}
	return strings.TrimPrefix(pattern, "./") == dir
}

func typeCheck(fset *token.FileSet, s Source, imp types.Importer) (core.Package, error) {
	p := core.Package{Path: s.Path, Info: core.NewInfo()}
	var syntax []*ast.File
	for _, name := range slices.Sorted(maps.Keys(s.Files)) {
		if strings.HasSuffix(name, "_test.go") {
			continue
		}
		f, err := parser.ParseFile(fset, name, s.Files[name], parser.SkipObjectResolution)
		if err != nil {
			return core.Package{}, fmt.Errorf("package %s: %w", s.Path, err)
		}
		p.Files = append(p.Files, core.File{Name: name, Syntax: f, Source: []byte(s.Files[name])})
		syntax = append(syntax, f)
	}
	conf := types.Config{Importer: imp}
	var err error
	if p.Types, err = conf.Check(s.Path, fset, syntax, p.Info); err != nil {
		return core.Package{}, fmt.Errorf("package %s: %w", s.Path, err)
	}
	return p, nil
}

type importerFunc func(path string) (*types.Package, error)

func (f importerFunc) Import(path string) (*types.Package, error) { return f(path) }

// DecisionLists is an in-memory set of decision list files, path to text.
type DecisionLists map[string]string

// Read returns the list at path, or an error wrapping fs.ErrNotExist.
func (d DecisionLists) Read(path string) ([]byte, error) {
	text, ok := d[path]
	if !ok {
		return nil, fmt.Errorf("read %s: %w", path, fs.ErrNotExist)
	}
	return []byte(text), nil
}

// ErrLoad is a load failure a test can set as Loader.Err.
var ErrLoad = errors.New("fake: load failed")
