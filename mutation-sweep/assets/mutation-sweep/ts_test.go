package main

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/hironow/skills/mutation-sweep/assets/mutation-sweep/sweepcore"
)

const tsFixture = `// TypeScript decision core with generics, type aliases, regex, and templates.
export interface Slot<T> {
  items: Array<T>;
}

export type Predicate<T> = (v: T) => boolean;

function parse<T>(xs: Array<T>): Map<string, Array<T>> {
  return new Map<string, Array<T>>();
}

export class Bag<E> {
  empty(slot: Slot<E>): boolean {
    return slot.items.length <= 0;
  }
}

export const renewable = (remainingMs: number, windowMs: number, held: boolean): boolean => {
  return held && remainingMs <= windowMs;
};

export function check(a: number, b: number, tag: string): boolean {
  const rx = /a < b && c === d/g;
  const label = ` + "`static a < b ${tag === \"vip\"}`" + `;
  const m = parse<number>([a]);
  void rx;
  void m;
  return label.length > 0 && (a !== b || a == b || a != 0 || b >= 10);
}

export function spread(a: number, b: number): boolean {
  return a === 1 || // first
    b === 2;
}
`

func TestTSMutantsFindsOperatorsSkipsTypesAndNamesDeclarations(t *testing.T) {
	// given a TypeScript file mixing generics, type declarations, regexes,
	// template literals, classes, arrow functions, and multiline expressions
	got, err := TSMutants([]SourceFile{{Name: "lease.ts", Src: []byte(tsFixture)}})
	if err != nil {
		t.Fatalf("TSMutants: %v", err)
	}

	// then only runtime comparison and logical operators are mutated, in source
	// order, with normalized one-line expressions
	want := []struct {
		key  Key
		line int
	}{
		{key("lease.ts", "Bag.empty", "slot.items.length <= 0", "<= -> <"), 14},
		{key("lease.ts", "renewable", "held && remainingMs <= windowMs", "&& -> ||"), 19},
		{key("lease.ts", "renewable", "remainingMs <= windowMs", "<= -> <"), 19},
		{key("lease.ts", "check", `tag === "vip"`, "=== -> !=="), 24},
		{key("lease.ts", "check", "label.length > 0 && (a !== b || a == b || a != 0 || b >= 10)", "&& -> ||"), 28},
		{key("lease.ts", "check", "label.length > 0", "> -> >="), 28},
		{key("lease.ts", "check", "a !== b || a == b || a != 0 || b >= 10", "|| -> &&"), 28},
		{key("lease.ts", "check", "a !== b || a == b || a != 0", "|| -> &&"), 28},
		{key("lease.ts", "check", "a !== b || a == b", "|| -> &&"), 28},
		{key("lease.ts", "check", "a !== b", "!== -> ==="), 28},
		{key("lease.ts", "check", "a == b", "== -> !="), 28},
		{key("lease.ts", "check", "a != 0", "!= -> =="), 28},
		{key("lease.ts", "check", "b >= 10", ">= -> >"), 28},
		{key("lease.ts", "spread", "a === 1 || b === 2", "|| -> &&"), 32},
		{key("lease.ts", "spread", "a === 1", "=== -> !=="), 32},
		{key("lease.ts", "spread", "b === 2", "=== -> !=="), 33},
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
}

func TestTSMutantsKeepsLogicalGrouping(t *testing.T) {
	tests := []struct {
		expr string
		at   int
		want string
	}{
		{"a || b || c", 0, "(a || b) && c"},
		{"a || b || c", 1, "a && b || c"},
		{"a && b && c", 0, "a && b || c"},
		{"a && b && c", 1, "(a || b) && c"},
		{"z || x && y", 0, "z && (x && y)"},
		{"z || x && y", 1, "z || (x || y)"},
		{"x && y || z", 1, "x || y || z"},
	}
	for _, tt := range tests {
		t.Run(tt.expr+" #"+string(rune('0'+tt.at)), func(t *testing.T) {
			src := "export function f(a: boolean, b: boolean, c: boolean, x: boolean, y: boolean, z: boolean): boolean { return " + tt.expr + "; }\n"
			got, err := TSMutants([]SourceFile{{Name: "p.ts", Src: []byte(src)}})
			if err != nil {
				t.Fatalf("TSMutants: %v", err)
			}
			wantFile := "export function f(a: boolean, b: boolean, c: boolean, x: boolean, y: boolean, z: boolean): boolean { return " + tt.want + "; }\n"
			if string(got[tt.at].Mutated()) != wantFile {
				t.Errorf("got  %q\nwant %q", got[tt.at].Mutated(), wantFile)
			}
		})
	}
}

func TestTSMutantsHandlesDivisionAsSatisfiesAndTernary(t *testing.T) {
	const src = `export function ratio(a: number, b: number, raw: unknown): boolean {
  const n = (raw as Array<number>)[0] satisfies number;
  return a / b < n ? n > 0 : n === 0;
}
`
	got, err := TSMutants([]SourceFile{{Name: "r.ts", Src: []byte(src)}})
	if err != nil {
		t.Fatalf("TSMutants: %v", err)
	}
	var ops []string
	for _, m := range got {
		ops = append(ops, m.Operator)
	}
	want := []string{"< -> <=", "> -> >=", "=== -> !=="}
	if !slices.Equal(ops, want) {
		t.Errorf("operators = %v, want %v", ops, want)
	}
}

func TestTSMutantsHandlesNestedComparisonsClassFieldsTypeofAndNonNullDivision(t *testing.T) {
	const src = `export class Pool {
  items: Array<string> = [];
  static cap?: Map<string, number>;
  check(x: number, y: number, z: number, w: number, total: number, limit: number): boolean {
    const { a }: Record<string, number> = { a: 1 };
    if (x < y) {
      if (z > (w + a)) {
        return Pool.cap!.get("k")! / total < limit;
      }
    }
    return typeof x === "number" || typeof y === "number" || z > 0;
  }
}
`
	got, err := TSMutants([]SourceFile{{Name: "pool.ts", Src: []byte(src)}})
	if err != nil {
		t.Fatalf("TSMutants: %v", err)
	}
	want := []Key{
		key("pool.ts", "Pool.check", "x < y", "< -> <="),
		key("pool.ts", "Pool.check", "z > (w+a)", "> -> >="),
		key("pool.ts", "Pool.check", `Pool.cap!.get("k")!/total < limit`, "< -> <="),
		key("pool.ts", "Pool.check", `typeof x === "number" || typeof y === "number" || z > 0`, "|| -> &&"),
		key("pool.ts", "Pool.check", `typeof x === "number" || typeof y === "number"`, "|| -> &&"),
		key("pool.ts", "Pool.check", `typeof x === "number"`, "=== -> !=="),
		key("pool.ts", "Pool.check", `typeof y === "number"`, "=== -> !=="),
		key("pool.ts", "Pool.check", "z > 0", "> -> >="),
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
	if !strings.Contains(string(got[3].Mutated()), `return (typeof x === "number" || typeof y === "number") && z > 0;`) {
		t.Errorf("typeof grouping mutated to:\n%s", got[3].Mutated())
	}
}

func TestTSSourceFilesSelectsNonTestCodeFiles(t *testing.T) {
	dir := t.TempDir()
	for _, name := range []string{
		"lease.ts",
		"util.js",
		"esm.mjs",
		"cjs.cjs",
		"lease.test.ts",
		"lease_test.ts",
		"lease.spec.js",
		"types.d.ts",
		"view.tsx",
		filepath.Join("sub", "rule.ts"),
		filepath.Join("__tests__", "helper.ts"),
		filepath.Join("node_modules", "pkg", "index.js"),
	} {
		full := filepath.Join(dir, name)
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, []byte("export const x = 1;\n"), 0o600); err != nil {
			t.Fatal(err)
		}
	}

	got, err := TSSourceFiles(dir)
	if err != nil {
		t.Fatalf("TSSourceFiles: %v", err)
	}

	want := []string{"cjs.cjs", "esm.mjs", "lease.ts", "sub/rule.ts", "util.js"}
	if !slices.Equal(names(got), want) {
		t.Errorf("selected %v, want %v", names(got), want)
	}

	if _, err := TSSourceFiles(t.TempDir()); err == nil {
		t.Error("TSSourceFiles accepted an empty directory")
	}
}

func TestBunTestAdapterStagesMutantScrubsEnvAndReadsJUnit(t *testing.T) {
	// given a fake bun stand-in handled by TestMain re-exec of os.Executable()
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	root := t.TempDir()
	target := filepath.Join(root, "src", "lease.ts")
	if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(target, []byte("export const ok = (n: number) => n > 0;\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	runner := BunTest{
		Bun:     exe,
		Dir:     root,
		Package: "./src",
		Env:     append(os.Environ(), "SWEEP_FAKE_RUNNER=bun", "GOFLAGS=-bad", "MYAPP_SECRET=1"),
		Scrub:   []string{"MYAPP_"},
		Timeout: 2 * time.Second,
	}

	// when running baseline and a mutant
	baseRes, err := runner.Run(context.Background(), nil)
	if err != nil {
		t.Fatalf("baseline Run: %v", err)
	}
	if err := TSLanguage().Baseline(baseRes); err != nil {
		t.Fatalf("Baseline: %v (stderr: %s)", err, baseRes.Stderr)
	}

	mutRes, err := runner.Run(context.Background(), map[string][]byte{
		target: []byte("export const ok = (n: number) => n >= 0;\n"),
	})
	if err != nil {
		t.Fatalf("mutant Run: %v", err)
	}
	outcome, timedOut, err := TSLanguage().Judge(mutRes, runner.Timeout)
	if err != nil || outcome != Caught || timedOut {
		t.Errorf("mutant got (%v, %v, %v), want (caught, false, nil)", outcome, timedOut, err)
	}

	// and a mutant that hangs past Timeout is stopped and marked TimedOut
	shortRunner := runner
	shortRunner.Timeout = 100 * time.Millisecond
	hangRes, err := shortRunner.Run(context.Background(), map[string][]byte{
		target: []byte("// HANG\n"),
	})
	if err != nil {
		t.Fatalf("hang Run: %v", err)
	}
	if !hangRes.TimedOut {
		t.Errorf("hang TimedOut = false, want true")
	}

	// and the original file on disk was never modified
	disk, err := os.ReadFile(target)
	if err != nil || !strings.Contains(string(disk), "n > 0") {
		t.Errorf("disk file = %q, %v", disk, err)
	}

	// and TestTarget / "." package target forwarding and cancelled context work
	splitRunner := runner
	splitRunner.Package = "."
	splitRunner.TestTarget = "./tests"
	splitRunner.Env = append(splitRunner.Env, "SWEEP_EXPECT_ARG=./tests")
	if res, err := splitRunner.Run(context.Background(), nil); err != nil || res.ExitCode != 0 {
		t.Errorf("splitRunner got exit=%d, err=%v, stderr=%s", res.ExitCode, err, res.Stderr)
	}
	dotRunner := runner
	dotRunner.Package = "."
	dotRunner.Env = append(dotRunner.Env, "SWEEP_EXPECT_NO_TARGET=1")
	if res, err := dotRunner.Run(context.Background(), nil); err != nil || res.ExitCode != 0 {
		t.Errorf("dotRunner got exit=%d, err=%v, stderr=%s", res.ExitCode, err, res.Stderr)
	}
	canceled, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := runner.Run(canceled, nil); err == nil {
		t.Error("BunTest ignored a canceled caller context")
	}

	// and a zero timeout is refused
	noTimeout := runner
	noTimeout.Timeout = 0
	if _, err := noTimeout.Run(context.Background(), nil); err == nil {
		t.Error("BunTest ran without a timeout")
	}
}

func TestABunOrPytestRunPastItsMemoryCapIsCaughtByMemory(t *testing.T) {
	// given the fake bun and pytest, which leave a mark that they went past
	// the memory cap when the source holds GROW
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	root := t.TempDir()
	for _, file := range []string{filepath.Join("src", "lease.ts"), filepath.Join("pkg", "lease.py")} {
		if err := os.MkdirAll(filepath.Join(root, filepath.Dir(file)), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(root, file), []byte("ok\n"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	outer := filepath.Join(t.TempDir(), "outer-mark")
	for name, env := range map[string]struct {
		scrub []string
		extra string
	}{
		"a scrub prefix that matches the mark's variable": {scrub: []string{"MUTATION_SWEEP_"}},
		"the mark an outer sweep's run set":               {extra: memoryMarkEnv + "=" + outer},
	} {
		for _, runner := range []struct {
			TestRunner
			file string
		}{
			{BunTest{Bun: exe, Dir: root, Package: "./src", Env: append(os.Environ(), "SWEEP_FAKE_RUNNER=bun", env.extra), Scrub: env.scrub, Timeout: 10 * time.Second}, filepath.Join("src", "lease.ts")},
			{Pytest{UV: exe, Dir: root, Package: "./pkg", Env: append(os.Environ(), "SWEEP_FAKE_RUNNER=pytest", env.extra), Scrub: env.scrub, Timeout: 10 * time.Second}, filepath.Join("pkg", "lease.py")},
		} {
			// when a mutant's run goes past its memory cap, under name
			res, err := runner.Run(context.Background(), map[string][]byte{filepath.Join(root, runner.file): []byte("GROW\n")})
			if err != nil {
				t.Fatalf("%T, %s: %v", runner.TestRunner, name, err)
			}

			// then the run's own mark says so, and the sweep catches the mutant by memory
			if limit, err := sweepcore.Overrun(res); limit != "memory" || err != nil {
				t.Errorf("%T, %s: mark %q judged %q, %v; want memory", runner.TestRunner, name, res.Mark, limit, err)
			}
		}
	}
	if _, err := os.Stat(outer); err == nil {
		t.Error("a run wrote to the mark an outer sweep's run set")
	}
}

func TestARunStartsNothingOnceTheSweepIsStopped(t *testing.T) {
	// given a stopped sweep and a target directory that does not exist
	stopped, cancel := context.WithCancel(context.Background())
	cancel()
	missing := filepath.Join(t.TempDir(), "missing")

	for _, runner := range []TestRunner{
		BunTest{Bun: "bun", Dir: missing, Timeout: time.Second},
		Pytest{Python: "python", Dir: missing, Timeout: time.Second},
		GoTest{Go: "go", Dir: missing, Package: ".", Timeout: time.Second},
	} {
		// when a run starts
		_, err := runner.Run(stopped, nil)

		// then it says the sweep stopped before it copies or starts anything
		if !errors.Is(err, context.Canceled) {
			t.Errorf("%T: %v, want context.Canceled", runner, err)
		}
	}
}

func TestCombinedOutput(t *testing.T) {
	if got := string(combinedOutput([]byte("out"), nil)); got != "out" {
		t.Errorf("stdout only = %q", got)
	}
	if got := string(combinedOutput(nil, []byte("err"))); got != "err" {
		t.Errorf("stderr only = %q", got)
	}
	if got := string(combinedOutput([]byte("out"), []byte("err"))); got != "err\nout" {
		t.Errorf("both = %q", got)
	}
}

func TestTSMutantsRejectsUnclosedLexicalConstructs(t *testing.T) {
	for _, bad := range []string{
		"const s = \"unclosed;\n",
		"const s = `unclosed ${a < b;\n",
		"/* unclosed comment",
		"const r = /unclosed;\n",
	} {
		if _, err := TSMutants([]SourceFile{{Name: "bad.ts", Src: []byte(bad)}}); err == nil {
			t.Errorf("TSMutants accepted %q", bad)
		}
	}
}

func TestStagedRunKeepsAtMostItsOutputCapOfARun(t *testing.T) {
	// given the fake bun and the size of the report it writes
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	root := t.TempDir()
	target := filepath.Join(root, "src", "lease.ts")
	if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(target, []byte("export const ok = (n: number) => n > 0;\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	runner := BunTest{Bun: exe, Dir: root, Package: "./src", Env: append(os.Environ(), "SWEEP_FAKE_RUNNER=bun"), Timeout: 10 * time.Second}
	whole, err := runner.Run(context.Background(), nil)
	if err != nil || whole.OutputCut || len(whole.Stream) == 0 {
		t.Fatalf("run under the default cap: cut %v, %d bytes, %v", whole.OutputCut, len(whole.Stream), err)
	}
	report := len(whole.Stream)

	tests := []struct {
		name       string
		cap        int
		stdout     int
		wantCut    bool
		wantStream int
	}{
		{"a report at the cap is read", report, 0, false, report},
		{"a report over the cap is not read", report - 1, 0, true, 0},
		{"stdout over the cap cuts the run", report, report + 1, true, report},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			r := runner
			r.OutputCap = tt.cap
			r.Env = append(r.Env, "SWEEP_FAKE_STDOUT_BYTES="+strconv.Itoa(tt.stdout))

			// when the unchanged package runs
			res, err := r.Run(context.Background(), nil)
			if err != nil {
				t.Fatalf("Run: %v", err)
			}

			// then the run is cut exactly when something went past the cap
			if res.OutputCut != tt.wantCut || len(res.Stream) != tt.wantStream {
				t.Fatalf("cut %v with %d bytes of report, want cut %v with %d", res.OutputCut, len(res.Stream), tt.wantCut, tt.wantStream)
			}
		})
	}
}
