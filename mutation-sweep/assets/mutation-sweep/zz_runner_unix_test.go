//go:build unix

package main

// This file sorts last on purpose: see TestMain. It holds what only Unix
// has: Windows' os.Getwd does not read PWD.

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

func TestGoTestReadsTheMutantWhenTheCallersPWDNamesTheModuleThroughASymlink(t *testing.T) {
	// given a sweep whose PWD names the module by a second path, as a shell
	// that entered it through a symlink has: through a link to /, which names
	// every directory again, so go still finds go.mod above it
	runner, dir := tinyRunner(t)
	link := filepath.Join(t.TempDir(), "root")
	if err := os.Symlink("/", link); err != nil {
		t.Fatal(err)
	}
	runner.Env = append(runner.Env, "PWD="+filepath.Join(link, runner.Dir))
	m := tinyMutant(t, dir, key("tiny.go", "Positive", "n > 0", "> -> >="))

	// when the adapter runs the mutant, keyed by the module's own path
	got := judge(t, runner, map[string][]byte{filepath.Join(dir, m.File): m.Mutated()})

	// then the tests see the mutant and catch it
	if got != Caught {
		t.Errorf("the mutant %v, want %v", got, Caught)
	}
}

func TestGoPackageOfListsAWorkspaceModuleWhenTheCallersPWDReachesItThroughASymlink(t *testing.T) {
	// given a module of the workspace GOWORK names, and a PWD that names the
	// module through a link, a path no module of the workspace has
	goBin, err := exec.LookPath("go")
	if err != nil {
		t.Fatal(err)
	}
	root := t.TempDir()
	for name, src := range map[string]string{
		"go.work":    "go 1.24\n\nuse ./mod\n",
		"mod/go.mod": "module example.com/mod\n\ngo 1.24\n",
		"mod/p/p.go": "package p\n",
	} {
		file := filepath.Join(root, name)
		if err := os.MkdirAll(filepath.Dir(file), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(file, []byte(src), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	link := filepath.Join(t.TempDir(), "mod")
	if err := os.Symlink(filepath.Join(root, "mod"), link); err != nil {
		t.Fatal(err)
	}
	env := append(childEnvironment(os.Environ(), nil), "GOWORK="+filepath.Join(root, "go.work"), "PWD="+link)

	// when the package is asked of go list in the module's own directory
	importPath, name, err := goPackageOf(goBin, filepath.Join(root, "mod"), "./p", env)

	// then go list finds it in the workspace
	if err != nil || importPath != "example.com/mod/p" || name != "p" {
		t.Errorf("got %q %q, %v; want example.com/mod/p p", importPath, name, err)
	}
}
