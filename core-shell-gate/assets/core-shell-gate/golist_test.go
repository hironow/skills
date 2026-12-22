package main

import (
	"errors"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/hironow/skills/core-shell-gate/assets/core-shell-gate/fake"
)

func TestGoListTypeChecksForTheArchitectureGoBuildsFor(t *testing.T) {
	// given a shell constant that fits only where uintptr is 32 bits wide
	sources := module()
	sources[1].Files["app/arch.go"] = "package app\n\nimport \"unsafe\"\n\nconst top uint32 = 1 << (unsafe.Sizeof(uintptr(0))*8 - 1)\n"
	dir := writeModule(t, sources)
	t.Setenv("GOOS", "linux")
	t.Setenv("GOARCH", "386")

	// when the module is loaded for linux/386
	_, err := GoList{}.Load(goBinary(t), dir, []string{"./core"}, []string{"./app"})
	// then it type-checks with 386's sizes
	if err != nil {
		t.Errorf("Load: %v", err)
	}
}

func TestGoListRefusesAPackageThatUsesCgo(t *testing.T) {
	for _, cgo := range []string{"1", "0"} {
		t.Run("CGO_ENABLED="+cgo, func(t *testing.T) {
			// given a shell package with a cgo file, and cgo on or off, as
			// when GOOS names another system or no C compiler is around
			sources := module()
			sources[1].Files["app/c.go"] = "package app\n\n// int two(void) { return 2; }\nimport \"C\"\n\nfunc Two() int { return int(C.two()) }\n"
			dir := writeModule(t, sources)
			t.Setenv("CGO_ENABLED", cgo)

			// when it is loaded
			_, err := GoList{}.Load(goBinary(t), dir, []string{"./core"}, []string{"./app"})

			// then the load refuses it either way, rather than skip the file
			if err == nil || !strings.Contains(err.Error(), "example.com/m/app uses cgo") {
				t.Errorf("err = %v, want one saying example.com/m/app uses cgo", err)
			}
		})
	}
}

func TestGoListReadsTheSameFilesWhetherCgoIsOnOrOff(t *testing.T) {
	for _, cgo := range []string{"1", "0"} {
		t.Run("CGO_ENABLED="+cgo, func(t *testing.T) {
			// given a core with one file for builds with cgo and one without
			sources := module()
			sources[0].Files["core/with_cgo.go"] = "//go:build cgo\n\npackage core\n\nfunc Run(f func()) { f() }\n"
			sources[0].Files["core/without_cgo.go"] = "//go:build !cgo\n\npackage core\n\nfunc Run() {}\n"
			dir := writeModule(t, sources)
			t.Setenv("CGO_ENABLED", cgo)

			// when it is loaded
			got, err := GoList{}.Load(goBinary(t), dir, []string{"./core"}, []string{"./app"})
			// then the files are those of a build without cgo, wherever it runs
			if err != nil {
				t.Fatalf("Load: %v", err)
			}
			var names []string
			for _, f := range got.Core[0].Files {
				names = append(names, f.Name)
			}
			if want := []string{"core/core.go", "core/without_cgo.go"}; !slices.Equal(names, want) {
				t.Errorf("core files %v, want %v", names, want)
			}
		})
	}
}

func TestGoListLoadsACoreThatBuildsOnlyWithoutCgo(t *testing.T) {
	for _, cgo := range []string{"1", "0"} {
		t.Run("CGO_ENABLED="+cgo, func(t *testing.T) {
			// given a core whose every file is for builds without cgo, and no
			// test file, which go/build would count as a file of the package
			sources := module()
			sources[0].Files["core/core.go"] = "//go:build !cgo\n\npackage core\n\nfunc Ok(n int) bool { return n > 0 }\n"
			delete(sources[0].Files, "core/core_test.go")
			dir := writeModule(t, sources)
			t.Setenv("CGO_ENABLED", cgo)

			// when it is loaded
			got, err := GoList{}.Load(goBinary(t), dir, []string{"./core"}, []string{"./app"})
			// then the gate reads it, as the build it judges does
			if err != nil {
				t.Fatalf("Load: %v", err)
			}
			if name := got.Core[0].Files[0].Name; name != "core/core.go" {
				t.Errorf("core file named %q, want core/core.go", name)
			}
		})
	}
}

func TestGoListLoadsAModuleGivenAsARelativeDirectory(t *testing.T) {
	// given the working directory is the module, as in a just recipe
	t.Chdir(writeModule(t, module()))

	// when the module is loaded as "."
	got, err := GoList{}.Load(goBinary(t), ".", []string{"./core"}, []string{"./app"})
	// then its files keep their module-relative names
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if name := got.Core[0].Files[0].Name; name != "core/core.go" {
		t.Errorf("core file named %q, want core/core.go", name)
	}
}

func TestGoListReportsAMissingGoCommand(t *testing.T) {
	// when the go command does not exist
	_, err := GoList{}.Load(filepath.Join(t.TempDir(), "no-go"), writeModule(t, module()), []string{"./core"}, []string{"./app"})

	// then the load fails
	if err == nil {
		t.Error("Load with a missing go command succeeded")
	}
}

func TestOSFilesReadsTheDecisionList(t *testing.T) {
	// given a decision list on disk
	path := filepath.Join(t.TempDir(), "shell-decisions.txt")
	if err := os.WriteFile(path, []byte("# none yet\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	// when it is read, and a missing one too
	got, err := osFiles{}.Read(path)
	_, missing := osFiles{}.Read(path + ".gone")

	// then the text comes back, and the missing file is not-exist, as the fake says
	if err != nil || string(got) != "# none yet\n" {
		t.Errorf("Read = %q, %v", got, err)
	}
	_, fakeMissing := fake.DecisionLists{}.Read("gone")
	if !errors.Is(missing, fs.ErrNotExist) || !errors.Is(fakeMissing, fs.ErrNotExist) {
		t.Errorf("missing file: real %v, fake %v, want both fs.ErrNotExist", missing, fakeMissing)
	}
}

func TestTheBinaryLinksNoFake(t *testing.T) {
	// when the binary's dependencies are listed
	// The go command the test resolved, with fixed arguments. No shell.
	// nosemgrep: go.lang.security.audit.dangerous-exec-command.dangerous-exec-command
	out, err := exec.Command(goBinary(t), "list", "-deps", ".").Output()
	if err != nil {
		t.Fatalf("go list -deps: %v", err)
	}

	// then none of them is a fake
	for dep := range strings.FieldsSeq(string(out)) {
		if strings.HasSuffix(dep, "/fake") {
			t.Errorf("the binary links %s", dep)
		}
	}
}
