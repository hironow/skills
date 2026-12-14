//go:build unix

package main

// Windows' os.Getwd does not read PWD, so what this file tests cannot
// happen there.

import (
	"os"
	"path/filepath"
	"testing"
)

func TestGoListResolvesAbsolutePatternsInTheModuleWhenTheCallerEnteredItThroughASymlink(t *testing.T) {
	// given a module the caller entered through a link to it, and -module and
	// the patterns naming it by its own path
	dir, err := filepath.EvalSymlinks(writeModule(t, module()))
	if err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(t.TempDir(), "module")
	if err := os.Symlink(dir, link); err != nil {
		t.Fatal(err)
	}
	t.Chdir(link)

	// when the module is loaded
	got, err := GoList{}.Load(goBinary(t), dir, []string{filepath.Join(dir, "core")}, []string{filepath.Join(dir, "app")})
	// then go list resolves the patterns in the module, as it does after cd
	// to the module's path
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if name := got.Core[0].Files[0].Name; name != "core/core.go" {
		t.Errorf("core file named %q, want core/core.go", name)
	}
}
