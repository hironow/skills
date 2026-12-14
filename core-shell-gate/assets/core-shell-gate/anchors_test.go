package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/hironow/skills/core-shell-gate/assets/core-shell-gate/fake"
)

func TestGlossaryAnchorsFollowSelectedFiles(t *testing.T) {
	repo := t.TempDir()
	moduleDir := filepath.Join(repo, "tools", "app")
	if err := os.MkdirAll(moduleDir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(repo, ".git"), []byte("gitdir: ../test"), 0o600); err != nil {
		t.Fatal(err)
	}
	args := []string{"-go", "go", "-module", moduleDir, "-core", "./core", "-shell", "./app", "-decisions", "list", "-glossary-anchors", "registry"}
	loader := fake.Loader{Sources: module()}
	prefix := "tools/app/"
	key := "app/app.go\tlease\tcore.Ok(1)\tanchor"
	const valid = "x\ttools/app/core/core.go#func Ok\nabsence\t!tools/app/app/app.go#absent here\nunselected\ttools/unselected/file.go#outside\n"
	for _, tc := range []struct {
		name, tsv, list string
		code            int
		want            string
	}{
		{"positive core and absence", valid, "", 0, "problems 0"},
		{"shell placement", valid + "lease\t" + prefix + "app/app.go#core.Ok(1)\n", "", 1, key},
		{"accepted shell", valid + "lease\t" + prefix + "app/app.go#core.Ok(1)\n", key + "\tboundary adapter", 0, "listed 1"},
		{"stale exception", valid, key + "\tboundary adapter", 1, "no such decision"},
		{"stale positive", "bad\t" + prefix + "app/app.go#missing", "", 2, "missing"},
		{"violated absence", "bad\t!" + prefix + "core/core.go#func Ok", "", 2, "func Ok"},
		{"malformed outside", "bad\t../escape#needle", "", 2, "line 1"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			code, out, diag := runGate(t, args, loader, fake.DecisionLists{"list": tc.list, "registry": tc.tsv})
			if code != tc.code || !strings.Contains(out+diag, tc.want) {
				t.Fatalf("got %d %s%s, want %d containing %q", code, out, diag, tc.code, tc.want)
			}
		})
	}
}

func TestSourceGlossaryAnchorWithoutGit(t *testing.T) {
	dir := t.TempDir()
	for name, src := range map[string]string{"core.py": "def ok(n): return n > 0", "app.py": "from core import ok\ndef run(n): return ok(n) # tag\tmarker"} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(src), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	args := []string{"-lang", "python", "-module", dir, "-core", "core.py", "-shell", "app.py", "-decisions", "list", "-glossary-anchors", "registry"}
	code, out, diag := runGate(t, args, nil, fake.DecisionLists{"list": "", "registry": "x\tapp.py#ok(n) # tag\tmarker"})
	if code != 1 || !strings.Contains(out, "app.py\tx\tok(n) # tag\\tmarker\tanchor") || !strings.Contains(out, "[app.py:2]") {
		t.Fatalf("got %d %s%s", code, out, diag)
	}
}

// anchorModule makes a repository with a Git marker and the module tools/app
// inside it, writes files (module-relative name to text) into the module, and
// returns the gate's arguments: the fake module's ./core and ./app packages,
// the decision list "list", and the anchor registry "registry".
func anchorModule(t *testing.T, files map[string]string) []string {
	t.Helper()
	repo := t.TempDir()
	if err := os.WriteFile(filepath.Join(repo, ".git"), []byte("gitdir: ../test"), 0o600); err != nil {
		t.Fatal(err)
	}
	moduleDir := filepath.Join(repo, "tools", "app")
	if err := os.MkdirAll(moduleDir, 0o700); err != nil {
		t.Fatal(err)
	}
	for name, text := range files {
		file := filepath.Join(moduleDir, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(file), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(file, []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	return []string{"-go", "go", "-module", moduleDir, "-core", "./core", "-shell", "./app", "-decisions", "list", "-glossary-anchors", "registry"}
}

func TestGoAnchorInNeitherRoleStopsTheGate(t *testing.T) {
	for _, tc := range []struct {
		name, tsv string
		want      []string
	}{
		{
			"unselected package", "node\ttools/app/other/other.go#func Node\n",
			[]string{`anchor "node": other/other.go is in neither -core nor -shell; add it to one of them`},
		},
		{
			"module root", "main\ttools/app/main.go#func main\n",
			[]string{`anchor "main": main.go is in neither -core nor -shell`},
		},
		{
			"the first positive anchor names the file", "gone\t!tools/app/other/other.go#absent\nnode\ttools/app/other/other.go#func Node\n",
			[]string{`anchor "node": other/other.go is in neither`},
		},
		{
			"every such file, in path order", "z\ttools/app/zeta/zeta.go#func Z\nnode\ttools/app/other/other.go#func Node\n",
			[]string{"anchor \"node\": other/other.go is in neither -core nor -shell; add it to one of them\nanchor \"z\": zeta/zeta.go is in neither"},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			// given a positive anchor in a Go file of a package neither role selects
			args := anchorModule(t, nil)

			// when the gate runs
			code, out, diag := runGate(t, args, fake.Loader{Sources: module()}, fake.DecisionLists{"list": "", "registry": tc.tsv})

			// then it stops as a tool error naming each file
			for _, want := range tc.want {
				if code != exitToolError || !strings.Contains(diag, want) {
					t.Errorf("got %d %s%s, want %d containing %q", code, out, diag, exitToolError, want)
				}
			}
		})
	}
}

func TestGoAnchorTheGoCommandDoesNotBuildIsLeftOut(t *testing.T) {
	nested := map[string]string{"sub/go.mod": "module example.com/sub\n"}
	for _, tc := range []struct {
		name, tsv string
		files     map[string]string
	}{
		{"test file", "t\ttools/app/other/other_test.go#func TestX\n", nil},
		{"testdata", "t\ttools/app/testdata/x.go#func X\n", nil},
		{"testdata below a package", "t\ttools/app/other/testdata/x.go#func X\n", nil},
		{"vendor", "t\ttools/app/vendor/example.com/v/v.go#func V\n", nil},
		{"underscore directory", "t\ttools/app/_tools/x.go#func X\n", nil},
		{"dot directory", "t\ttools/app/.hidden/x.go#func X\n", nil},
		{"underscore file", "t\ttools/app/other/_x.go#func X\n", nil},
		{"dot file", "t\ttools/app/other/.x.go#func X\n", nil},
		{"not Go", "t\ttools/app/other/README.md#Node\n", nil},
		{"nested module", "t\ttools/app/sub/x.go#func X\n", nested},
		{"below a nested module", "t\ttools/app/sub/inner/x.go#func X\n", nested},
		{"negative row", "gone\t!tools/app/other/other.go#absent\n", nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			// given an anchor in a file no package of the module builds, or a negative one
			args := anchorModule(t, tc.files)

			// when the gate runs
			code, out, diag := runGate(t, args, fake.Loader{Sources: module()}, fake.DecisionLists{"list": "", "registry": tc.tsv})

			// then it passes without reading the file
			if code != exitOK || !strings.Contains(out, "problems 0") {
				t.Errorf("got %d %s%s, want %d", code, out, diag, exitOK)
			}
		})
	}
}

func TestGoAnchorInAFileTheLoaderLeftOutTakesItsDirectorysRole(t *testing.T) {
	windows := map[string]string{
		"app/app_windows.go":   "package app\n\nfunc Win() bool { return true }\n",
		"core/core_windows.go": "package core\n\nfunc Win() bool { return true }\n",
	}
	for _, tc := range []struct {
		name, tsv string
		code      int
		want      string
	}{
		{"shell", "win\ttools/app/app/app_windows.go#func Win\n", exitProblems, "PROBLEM: app/app_windows.go\twin\tfunc Win\tanchor is a shell decision and is not listed [app/app_windows.go:3]"},
		{"core", "win\ttools/app/core/core_windows.go#func Win\n", exitOK, "problems 0"},
		{"literal missing", "win\ttools/app/app/app_windows.go#func Gone\n", exitToolError, `"func Gone"`},
		{"forbidden literal", "win\t!tools/app/app/app_windows.go#func Win\n", exitToolError, "forbidden"},
		{"file missing", "win\ttools/app/app/app_gone.go#func Win\n", exitToolError, "app/app_gone.go"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			// given an anchor in a file of a selected package's directory that
			// the loader did not read, as a build constraint makes it do
			args := anchorModule(t, windows)

			// when the gate runs
			code, out, diag := runGate(t, args, fake.Loader{Sources: module()}, fake.DecisionLists{"list": "", "registry": tc.tsv})

			// then the file is read and checked in that package's role
			if code != tc.code || !strings.Contains(out+diag, tc.want) {
				t.Errorf("got %d %s%s, want %d containing %q", code, out, diag, tc.code, tc.want)
			}
		})
	}
}

func TestSourceAnchorInNeitherRoleStopsTheGate(t *testing.T) {
	sources := map[string]map[string]string{
		"python": {"core.py": "def ok(n): return n > 0\n", "app.py": "from core import ok\ndef run(n): return ok(n)\n"},
		"rust":   {"domain.rs": "pub fn decide(n:i32)->bool { n > 0 }\n", "app.rs": "fn run()->bool {crate::domain::decide(1)}\n"},
	}
	roles := map[string][]string{
		"python": {"-core", "core.py", "-shell", "app.py"},
		"rust":   {"-core", "domain.rs", "-shell", "app.rs"},
	}
	for _, tc := range []struct {
		name, lang, tsv string
		code            int
		want            string
	}{
		{"unselected file", "python", "node\tother.py#def node\n", exitToolError, `anchor "node": other.py is in neither -core nor -shell; add it to one of them`},
		{"below the root", "python", "node\tpkg/sub/mod.py#def node\n", exitToolError, `anchor "node": pkg/sub/mod.py is in neither`},
		{"every such file, in path order", "python", "z\tzeta.py#z\nnode\tother.py#def node\n", exitToolError, "anchor \"node\": other.py is in neither -core nor -shell; add it to one of them\nanchor \"z\": zeta.py is in neither"},
		{"rust source", "rust", "t\tsrc/other.rs#fn x\n", exitToolError, `anchor "t": src/other.rs is in neither`},
		{"python tests directory", "python", "t\ttests/helper.py#x\n", exitOK, "problems 0"},
		{"tests directory below the root", "python", "t\tpkg/tests/helper.py#x\n", exitOK, "problems 0"},
		{"python test file", "python", "t\ttest_other.py#x\n", exitOK, "problems 0"},
		{"hidden directory", "python", "t\t.venv/lib/x.py#x\n", exitOK, "problems 0"},
		{"other language", "python", "t\tother.ts#x\n", exitOK, "problems 0"},
		{"not source", "python", "t\tnotes.md#x\n", exitOK, "problems 0"},
		{"negative row", "python", "gone\t!other.py#absent\n", exitOK, "problems 0"},
		{"rust integration test", "rust", "t\ttests/it.rs#fn x\n", exitOK, "problems 0"},
		{"rust test helper", "rust", "t\ttests/common/mod.rs#fn x\n", exitOK, "problems 0"},
		{"rust build output", "rust", "t\ttarget/debug/build/x.rs#fn x\n", exitOK, "problems 0"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			// given an anchor in a file outside the selected ones
			dir := t.TempDir()
			for name, src := range sources[tc.lang] {
				if err := os.WriteFile(filepath.Join(dir, name), []byte(src), 0o600); err != nil {
					t.Fatal(err)
				}
			}
			args := append([]string{"-lang", tc.lang, "-module", dir, "-decisions", "list", "-glossary-anchors", "registry"}, roles[tc.lang]...)

			// when the gate runs
			code, out, diag := runGate(t, args, nil, fake.DecisionLists{"list": "", "registry": tc.tsv})

			// then it stops only when collect, walking the module, would pick the file
			if code != tc.code || !strings.Contains(out+diag, tc.want) {
				t.Errorf("got %d %s%s, want %d containing %q", code, out, diag, tc.code, tc.want)
			}
		})
	}
}
