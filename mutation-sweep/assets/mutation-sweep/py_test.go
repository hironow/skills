package main

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

const pyFixture = `# Python decision core with classes, chained comparisons, f-strings, and comprehensions.
READY: bool = 1 >= 0


class Slot:
    def empty(self, items: list[str]) -> bool:
        return len(items) <= 0


def renewable(remaining: int, window: int, held: bool) -> bool:
    return held and remaining <= window


def classify(x: int | None, allowed: set[int]) -> list[int]:
    msg = f"static a < b {x is not None}"
    _ = msg
    if x is None or x not in allowed:
        return []
    return [v for v in allowed if 0 <= v < x and v in allowed]


def spread(a: int, b: int) -> bool:
    return (
        a == 1  # first
        or b != 2
    )
`

func TestPythonMutantsFindsOperatorsSkipsForInAndPreservesChainedComparisons(t *testing.T) {
	// given a Python module with module-level assignments, methods, functions,
	// f-strings, `is` / `is not`, `in` / `not in`, `for ... in`, and `0 <= v < x`
	got, err := PythonMutants([]SourceFile{{Name: "lease.py", Src: []byte(pyFixture)}})
	if err != nil {
		t.Fatalf("PythonMutants: %v", err)
	}

	want := []struct {
		key  Key
		line int
	}{
		{key("lease.py", "READY", "1 >= 0", ">= -> >"), 2},
		{key("lease.py", "Slot.empty", "len(items) <= 0", "<= -> <"), 7},
		{key("lease.py", "renewable", "held and remaining <= window", "and -> or"), 11},
		{key("lease.py", "renewable", "remaining <= window", "<= -> <"), 11},
		{key("lease.py", "classify", "x is not None", "is not -> is"), 15},
		{key("lease.py", "classify", "x is None or x not in allowed", "or -> and"), 17},
		{key("lease.py", "classify", "x is None", "is -> is not"), 17},
		{key("lease.py", "classify", "x not in allowed", "not in -> in"), 17},
		{key("lease.py", "classify", "0 <= v < x and v in allowed", "and -> or"), 19},
		{key("lease.py", "classify", "0 <= v < x", "<= -> <"), 19},
		{key("lease.py", "classify", "0 <= v < x", "< -> <="), 19},
		{key("lease.py", "classify", "v in allowed", "in -> not in"), 19},
		{key("lease.py", "spread", "a == 1 or b != 2", "or -> and"), 25},
		{key("lease.py", "spread", "a == 1", "== -> !="), 24},
		{key("lease.py", "spread", "b != 2", "!= -> =="), 25},
	}
	if len(got) != len(want) {
		for _, m := range got {
			t.Logf("got line %d %+v", m.Line, m.Key)
		}
		t.Fatalf("got %d mutants, want %d", len(got), len(want))
	}
	for i, w := range want {
		if got[i].Key != w.key || got[i].Line != w.line {
			t.Errorf("mutant %d = line %d %+v, want line %d %+v", i, got[i].Line, got[i].Key, w.line, w.key)
		}
	}
	// Chained comparison `0 <= v < x` must not insert parentheses around `v < x`
	if !strings.Contains(string(got[9].Mutated()), "if 0 < v < x and v in allowed]") {
		t.Errorf("chained comparison mutated to:\n%s", got[9].Mutated())
	}
	if !strings.Contains(string(got[10].Mutated()), "if 0 <= v <= x and v in allowed]") {
		t.Errorf("chained comparison mutated to:\n%s", got[10].Mutated())
	}
}

func TestPythonMutantsKeepsBooleanGrouping(t *testing.T) {
	tests := []struct {
		expr string
		at   int
		want string
	}{
		{"a or b or c", 0, "(a or b) and c"},
		{"a or b or c", 1, "a and b or c"},
		{"a and b and c", 0, "a and b or c"},
		{"a and b and c", 1, "(a or b) and c"},
		{"z or x and y", 0, "z and (x and y)"},
		{"z or x and y", 1, "z or (x or y)"},
		{"x and y or z", 1, "x or y or z"},
	}
	for _, tt := range tests {
		t.Run(tt.expr+" #"+string(rune('0'+tt.at)), func(t *testing.T) {
			src := "def f(a: bool, b: bool, c: bool, x: bool, y: bool, z: bool) -> bool:\n    return " + tt.expr + "\n"
			got, err := PythonMutants([]SourceFile{{Name: "p.py", Src: []byte(src)}})
			if err != nil {
				t.Fatalf("PythonMutants: %v", err)
			}
			wantFile := "def f(a: bool, b: bool, c: bool, x: bool, y: bool, z: bool) -> bool:\n    return " + tt.want + "\n"
			if string(got[tt.at].Mutated()) != wantFile {
				t.Errorf("got  %q\nwant %q", got[tt.at].Mutated(), wantFile)
			}
		})
	}
}

func TestPythonMutantsRejectsUnclosedString(t *testing.T) {
	for _, bad := range []string{
		"s = 'unclosed\n",
		"s = '''unclosed\n",
		"s = f'unclosed {a < b'\n",
	} {
		if _, err := PythonMutants([]SourceFile{{Name: "bad.py", Src: []byte(bad)}}); err == nil {
			t.Errorf("PythonMutants accepted %q", bad)
		}
	}
}

func TestPythonMutantsSkipsFStringFormatSpecsInCallsAndRawEscapedQuotes(t *testing.T) {
	const src = `def render(n: int, val: int) -> bool:
    hexed = str(f"{n:#06x}")
    padded = str(f"{val if val > 0 else 1:0>8d}")
    raw_q = r"\"a < b\""
    raw_f = rf"\"x < y\" {n == 1}"
    _ = (hexed, padded, raw_q, raw_f)
    return n < val
`
	got, err := PythonMutants([]SourceFile{{Name: "fmt.py", Src: []byte(src)}})
	if err != nil {
		t.Fatalf("PythonMutants: %v", err)
	}
	want := []Key{
		key("fmt.py", "render", "val > 0", "> -> >="),
		key("fmt.py", "render", "n == 1", "== -> !="),
		key("fmt.py", "render", "n < val", "< -> <="),
	}
	if len(got) != len(want) {
		for _, m := range got {
			t.Logf("got line %d %+v", m.Line, m.Key)
		}
		t.Fatalf("got %d mutants, want %d", len(got), len(want))
	}
	for i, w := range want {
		if got[i].Key != w {
			t.Errorf("mutant %d = %+v, want %+v", i, got[i].Key, w)
		}
	}
}

func TestPrependStagedPythonPath(t *testing.T) {
	work := t.TempDir()
	srcDir := filepath.Join(work, "src")
	if err := os.MkdirAll(srcDir, 0o755); err != nil {
		t.Fatal(err)
	}
	runDir := t.TempDir()
	// the run's directory comes first, so no module of the project hides the
	// memory watcher's
	got := prependStagedPythonPath(work, runDir, []string{"PATH=/usr/bin", "PYTHONPATH=/orig/root"})
	wantPath := strings.Join([]string{runDir, srcDir, work, "/orig/root"}, string(os.PathListSeparator))
	if !slices.Contains(got, "PATH=/usr/bin") || !slices.Contains(got, "PYTHONPATH="+wantPath) {
		t.Errorf("env = %v, want PATH=/usr/bin and PYTHONPATH=%s", got, wantPath)
	}
}

func TestPythonSourceFilesSelectsNonTestModules(t *testing.T) {
	dir := t.TempDir()
	for _, name := range []string{
		"lease.py",
		"__init__.py",
		"test_lease.py",
		"lease_test.py",
		"conftest.py",
		filepath.Join("sub", "policy.py"),
		filepath.Join("tests", "helper.py"),
		filepath.Join(".venv", "lib", "mod.py"),
		filepath.Join("__pycache__", "lease.cpython-314.pyc"),
	} {
		full := filepath.Join(dir, name)
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, []byte("X = 1\n"), 0o600); err != nil {
			t.Fatal(err)
		}
	}

	got, err := PythonSourceFiles(dir)
	if err != nil {
		t.Fatalf("PythonSourceFiles: %v", err)
	}

	want := []string{"__init__.py", "lease.py", "sub/policy.py"}
	if !slices.Equal(names(got), want) {
		t.Errorf("selected %v, want %v", names(got), want)
	}

	if _, err := PythonSourceFiles(t.TempDir()); err == nil {
		t.Error("PythonSourceFiles accepted an empty directory")
	}
}

func TestPytestAdapterStagesMutantScrubsEnvAndReadsJUnit(t *testing.T) {
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	root := t.TempDir()
	target := filepath.Join(root, "pkg", "lease.py")
	if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(target, []byte("def ok(n: int) -> bool:\n    return n > 0\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	runner := Pytest{
		UV:      exe,
		Dir:     root,
		Package: "./pkg",
		Env:     append(os.Environ(), "SWEEP_FAKE_RUNNER=pytest", "GOFLAGS=-bad", "MYAPP_SECRET=1"),
		Scrub:   []string{"MYAPP_"},
		Timeout: 2 * time.Second,
	}

	baseRes, err := runner.Run(context.Background(), nil)
	if err != nil {
		t.Fatalf("baseline Run: %v", err)
	}
	if err := PythonLanguage().Baseline(baseRes); err != nil {
		t.Fatalf("Baseline: %v (stderr: %s)", err, baseRes.Stderr)
	}

	mutRes, err := runner.Run(context.Background(), map[string][]byte{
		target: []byte("def ok(n: int) -> bool:\n    return n >= 0\n"),
	})
	if err != nil {
		t.Fatalf("mutant Run: %v", err)
	}
	outcome, timedOut, err := PythonLanguage().Judge(mutRes, runner.Timeout)
	if err != nil || outcome != Caught || timedOut {
		t.Errorf("mutant got (%v, %v, %v), want (caught, false, nil)", outcome, timedOut, err)
	}

	// Python mode (`-python` without `-uv`) and explicit TestDir forwarding
	pyRunner := runner
	pyRunner.UV = ""
	pyRunner.Python = exe
	pyRunner.TestDir = "tests/test_lease.py"
	pyRunner.Env = append(pyRunner.Env, "SWEEP_EXPECT_ARG=tests/test_lease.py")
	pyRes, err := pyRunner.Run(context.Background(), nil)
	if err != nil {
		t.Fatalf("Python mode Run: %v", err)
	}
	if err := PythonLanguage().Baseline(pyRes); err != nil {
		t.Errorf("Python mode Baseline: %v (stderr: %s)", err, pyRes.Stderr)
	}

	noBin := runner
	noBin.UV = ""
	noBin.Python = ""
	if _, err := noBin.Run(context.Background(), nil); err == nil {
		t.Error("Pytest ran with neither UV nor Python configured")
	}

	noTimeout := runner
	noTimeout.Timeout = 0
	if _, err := noTimeout.Run(context.Background(), nil); err == nil {
		t.Error("Pytest ran without a timeout")
	}
}
