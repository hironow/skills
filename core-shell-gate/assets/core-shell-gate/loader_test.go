package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/hironow/skills/core-shell-gate/assets/core-shell-gate/core"
	"github.com/hironow/skills/core-shell-gate/assets/core-shell-gate/fake"
)

// module is a small module the contract tests load: a core package, a shell
// package that calls it, and a core test file no loader may return.
func module() []fake.Source {
	return []fake.Source{
		{Dir: "core", Path: "example.com/m/core", Files: map[string]string{
			"core/core.go":      "package core\n\nfunc Ok(n int) bool { return n > 0 }\n",
			"core/core_test.go": "package core\n\nimport \"testing\"\n\nfunc TestOk(t *testing.T) {}\n",
		}},
		{Dir: "app", Path: "example.com/m/app", Files: map[string]string{
			"app/app.go": "package app\n\nimport \"example.com/m/core\"\n\nfunc Run() bool { return core.Ok(1) }\n",
		}},
	}
}

// writeModule lays the sources out as a module on disk, for the real loader.
func writeModule(t *testing.T, sources []fake.Source) string {
	t.Helper()
	dir := t.TempDir()
	files := map[string]string{"go.mod": "module example.com/m\n\ngo 1.27\n"}
	for _, s := range sources {
		for name, text := range s.Files {
			files[name] = text
		}
	}
	for name, text := range files {
		path := filepath.Join(dir, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

func goBinary(t *testing.T) string {
	t.Helper()
	bin, err := exec.LookPath("go")
	if err != nil {
		t.Fatalf("the contract tests need the go command: %v", err)
	}
	return bin
}

// loaders are the implementations of PackageLoader the contract holds for,
// each ready to load the given sources.
func loaders(t *testing.T) map[string]func(sources []fake.Source) (PackageLoader, string) {
	return map[string]func([]fake.Source) (PackageLoader, string){
		"fake": func(sources []fake.Source) (PackageLoader, string) {
			return fake.Loader{Sources: sources}, "."
		},
		"go list": func(sources []fake.Source) (PackageLoader, string) {
			return GoList{}, writeModule(t, sources)
		},
	}
}

func TestLoaderContractLoadsCoreAndShellByRole(t *testing.T) {
	for name, newLoader := range loaders(t) {
		t.Run(name, func(t *testing.T) {
			// given a module with a core package and a shell package that calls it
			loader, dir := newLoader(module())

			// when both are loaded
			got, err := loader.Load(goBinary(t), dir, []string{"./core"}, []string{"./app"})
			// then each comes back in its role, without test files, parsed under
			// its module-relative name, with the shell's call resolved to the core
			if err != nil {
				t.Fatalf("Load: %v", err)
			}
			if len(got.Core) != 1 || len(got.Shell) != 1 {
				t.Fatalf("core %d, shell %d packages, want 1 and 1", len(got.Core), len(got.Shell))
			}
			for _, c := range []struct {
				pkg   core.Package
				path  string
				files []string
			}{
				{got.Core[0], "example.com/m/core", []string{"core/core.go"}},
				{got.Shell[0], "example.com/m/app", []string{"app/app.go"}},
			} {
				var names []string
				for _, f := range c.pkg.Files {
					names = append(names, f.Name)
					if pos := got.Fset.Position(f.Syntax.Package); pos.Filename != f.Name {
						t.Errorf("%s parsed as %q, want %q", f.Name, pos.Filename, f.Name)
					}
				}
				if c.pkg.Path != c.path || !slices.Equal(names, c.files) {
					t.Errorf("package %s with %v, want %s with %v", c.pkg.Path, names, c.path, c.files)
				}
			}
			var calls int
			for id, obj := range got.Shell[0].Info.Uses {
				if id.Name == "Ok" && obj.Pkg() != nil && obj.Pkg().Path() == "example.com/m/core" {
					calls++
				}
			}
			if calls != 1 {
				t.Errorf("app's call of core.Ok resolves %d times, want 1", calls)
			}
		})
	}
}

func TestLoaderContractKnowsTheStandardPackages(t *testing.T) {
	for name, newLoader := range loaders(t) {
		t.Run(name, func(t *testing.T) {
			// given a shell package that imports a standard package
			sources := module()
			sources[1].Files["app/app.go"] = "package app\n\nimport (\n\t\"strings\"\n\n\t\"example.com/m/core\"\n)\n\nfunc Run(s string) bool { return core.Ok(len(strings.TrimSpace(s))) }\n"
			loader, dir := newLoader(sources)

			// when it is loaded
			got, err := loader.Load(goBinary(t), dir, []string{"./core"}, []string{"./app"})
			// then the standard packages it reaches, directly or through another
			// standard package, are known as standard, and the module's are not
			if err != nil {
				t.Fatalf("Load: %v", err)
			}
			for path, want := range map[string]bool{
				"strings":            true,
				"unicode/utf8":       true,
				"example.com/m/core": false,
				"example.com/m/app":  false,
			} {
				if got.Standard[path] != want {
					t.Errorf("Standard[%q] = %v, want %v", path, got.Standard[path], want)
				}
			}
		})
	}
}

func TestLoaderContractRefusesAmbiguousOrEmptyPatterns(t *testing.T) {
	for _, c := range []struct {
		name         string
		core, shell  []string
		wantInReason string
	}{
		{"one pattern in both roles", []string{"./core"}, []string{"./core"}, "./core"},
		{"a package matched in both roles", []string{"./..."}, []string{"./app"}, "example.com/m/app"},
		{"a pattern matching nothing", []string{"./core", "./missing"}, []string{"./app"}, "./missing"},
	} {
		for name, newLoader := range loaders(t) {
			t.Run(c.name+"/"+name, func(t *testing.T) {
				// when the module is loaded with the patterns
				loader, dir := newLoader(module())
				_, err := loader.Load(goBinary(t), dir, c.core, c.shell)

				// then the load fails and names what is wrong
				if err == nil || !strings.Contains(err.Error(), c.wantInReason) {
					t.Errorf("err = %v, want one naming %s", err, c.wantInReason)
				}
			})
		}
	}
}

func TestLoaderContractRefusesAPackageThatDoesNotTypeCheck(t *testing.T) {
	for name, newLoader := range loaders(t) {
		t.Run(name, func(t *testing.T) {
			// given a core package with a type error
			sources := module()
			sources[0].Files["core/core.go"] = "package core\n\nfunc Ok(n int) bool { return n }\n"
			loader, dir := newLoader(sources)

			// when it is loaded
			_, err := loader.Load(goBinary(t), dir, []string{"./core"}, []string{"./app"})

			// then the load fails, naming the package
			if err == nil || !strings.Contains(err.Error(), "example.com/m/core") {
				t.Errorf("err = %v, want one naming example.com/m/core", err)
			}
		})
	}
}
