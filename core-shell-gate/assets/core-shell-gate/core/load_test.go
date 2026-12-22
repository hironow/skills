package core

import (
	"fmt"
	"go/ast"
	"go/build"
	"go/importer"
	"go/parser"
	"go/token"
	"go/types"
	"io"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
)

// corePath is the import path of the core package most tests load.
const corePath = "example.com/m/core"

// testedStd are the standard packages the tests import. Listing them, with
// their dependencies, in one go list call takes a fraction of a second;
// importer.Default runs go list once per package, which took most of the
// test binary's time and made each mutant of a mutation sweep slow.
var testedStd = []string{
	"bytes", "cmp", "container/heap", "container/list", "container/ring", "crypto/sha256", "crypto/sha512",
	"encoding/base32", "encoding/base64", "encoding/binary", "encoding/hex", "errors", "flag", "fmt", "hash",
	"hash/adler32", "hash/crc32", "hash/crc64", "hash/fnv", "iter", "maps", "math", "math/big", "math/bits",
	"math/cmplx", "net/netip", "net/url", "path", "regexp", "regexp/syntax", "slices", "sort", "strconv",
	"strings", "time", "unicode", "unicode/utf16", "unicode/utf8", "unique",
	"context", "io", "io/fs", "log", "math/rand", "math/rand/v2", "os", "reflect", "sync", "sync/atomic", "syscall",
	"bufio", "database/sql", "net", "net/http", "path/filepath",
}

// stdExports maps each standard package the tests have read to its export
// data file.
// It starts empty on purpose: stdImporter fills it as the tests read packages.
// nosemgrep: trailofbits.go.iterate-over-empty-map.iterate-over-empty-map
var stdExports = map[string]string{}

// standardPackages is the set of standard packages the tests have read. Every
// package loaded reads from outside its srcs comes through stdImporter, so
// every one of them is in the set, with its dependencies.
func standardPackages() map[string]bool {
	set := map[string]bool{}
	for path := range stdExports {
		set[path] = true
	}
	return set
}

// stdImporter reads the standard library's export data, once per test
// binary. It lists testedStd up front and any other package when it is first
// imported, with the go command of the Go that built the test.
var stdImporter = sync.OnceValue(func() types.Importer {
	exports := stdExports
	list := func(paths ...string) error {
		goBin := filepath.Join(build.Default.GOROOT, "bin", "go")
		// goBin is the go command of the Go that built the test; the flags are fixed and
		// the paths are standard packages. No shell.
		// nosemgrep: go.lang.security.audit.dangerous-exec-command.dangerous-exec-command
		out, err := exec.Command(goBin, append([]string{"list", "-export", "-deps", "-f", "{{.ImportPath}}={{.Export}}"}, paths...)...).Output()
		if err != nil {
			return fmt.Errorf("go list -export %v: %w", paths, err)
		}
		for line := range strings.Lines(string(out)) {
			path, file, _ := strings.Cut(strings.TrimSpace(line), "=")
			exports[path] = file
		}
		return nil
	}
	// A failure here shows up again, with its reason, when a package is
	// looked up.
	_ = list(testedStd...)
	return importer.ForCompiler(token.NewFileSet(), "gc", func(path string) (io.ReadCloser, error) {
		if _, ok := exports[path]; !ok {
			if err := list(path); err != nil {
				return nil, err
			}
		}
		return os.Open(exports[path])
	})
})

// src is one package of a test: its import path and its files, name to text.
type src struct {
	path  string
	files map[string]string
}

// loaded parses and type-checks the packages, so a package may import another
// one of them, the way the loader does for the gate. Like the real loader,
// which reads an import from export data, an importing package sees its own
// copy of the imported package, not the *types.Package returned here: code
// under test must compare packages by path.
func loaded(t *testing.T, srcs ...src) (*token.FileSet, []Package) {
	t.Helper()
	fset := token.NewFileSet()
	byPath := map[string]src{}
	for _, s := range srcs {
		byPath[s.path] = s
	}
	imported := map[string]*types.Package{}
	var imp importerFunc
	imp = func(path string) (*types.Package, error) {
		if dep, ok := imported[path]; ok {
			return dep, nil
		}
		s, ok := byPath[path]
		if !ok {
			return stdImporter().Import(path)
		}
		p := typeChecked(t, fset, s, imp)
		imported[path] = p.Types
		return p.Types, nil
	}
	var out []Package
	for _, s := range srcs {
		out = append(out, typeChecked(t, fset, s, imp))
	}
	return fset, out
}

func typeChecked(t *testing.T, fset *token.FileSet, s src, imp types.Importer) Package {
	t.Helper()
	p := Package{Path: s.path, Info: NewInfo()}
	var syntax []*ast.File
	for _, name := range slices.Sorted(maps.Keys(s.files)) {
		f, err := parser.ParseFile(fset, name, s.files[name], parser.SkipObjectResolution)
		if err != nil {
			t.Fatalf("parse %s: %v", name, err)
		}
		p.Files = append(p.Files, File{Name: name, Syntax: f})
		syntax = append(syntax, f)
	}
	var err error
	if p.Types, err = (&types.Config{Importer: imp}).Check(s.path, fset, syntax, p.Info); err != nil {
		t.Fatalf("type-check %s: %v", s.path, err)
	}
	return p
}

type importerFunc func(path string) (*types.Package, error)

func (f importerFunc) Import(path string) (*types.Package, error) { return f(path) }

func TestLoadedTypeChecksAPackageAgainstAnEarlierOne(t *testing.T) {
	// when a shell package that imports a core package is loaded
	_, pkgs := loaded(t,
		src{"example.com/m/core", map[string]string{"core/core.go": "package core\n\nfunc Ok(n int) bool { return n > 0 }\n"}},
		src{"example.com/m/app", map[string]string{"app/app.go": "package app\n\nimport \"example.com/m/core\"\n\nvar ok = core.Ok(1)\n"}},
	)

	// then the shell's use of the core resolves to the core's path, in a copy
	// of the core package, as it does when a loader reads export data
	var found bool
	for id, obj := range pkgs[1].Info.Uses {
		if id.Name == "Ok" && obj.Pkg().Path() == pkgs[0].Path {
			found = true
			if obj.Pkg() == pkgs[0].Types {
				t.Error("app sees the very *types.Package loaded returns; it should see a copy")
			}
		}
	}
	if !found {
		t.Error("app's core.Ok does not resolve to the core package")
	}
}
