// This file sorts last on purpose: see TestMain.

package main

import (
	"context"
	"errors"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/hironow/skills/mutation-sweep/assets/mutation-sweep/sweepcore"
)

// capRunner is the real adapter for a package under module, with a 64 MiB
// memory cap.
func capRunner(t *testing.T, module, pkg string) GoTest {
	t.Helper()
	goBin, err := exec.LookPath("go")
	if err != nil {
		t.Fatalf("no go on PATH: %v", err)
	}
	dir, err := filepath.Abs(module)
	if err != nil {
		t.Fatal(err)
	}
	return GoTest{Go: goBin, Dir: dir, Package: pkg, Env: os.Environ(), Timeout: 2 * time.Minute, MemoryCap: 64 << 20}
}

func TestGoTestStopsARunPastItsMemoryCap(t *testing.T) {
	t.Parallel()
	// given a package that grows to 256 MB while its package variables are
	// initialized, before any init or test runs, so the watcher must already
	// be running then (a test that grows later meets the same watcher);
	// when it runs under a 64 MiB cap
	res, err := capRunner(t, ".", "./testdata/memcap/initgrow").Run(context.Background(), nil)
	if err != nil {
		t.Fatalf("Run: %v", err)
	}

	// then its watcher stopped it, and the sweep reads that from the mark
	if limit, err := sweepcore.Overrun(res); limit != "memory" || err != nil {
		t.Fatalf("Overrun = %q, %v, want memory; exit %d, mark %q, stderr %s, stream %s", limit, err, res.ExitCode, res.Mark, res.Stderr, res.Stream)
	}
}

func TestGoTestStopsARunPastItsCapWhoseFinalizersNeverRun(t *testing.T) {
	t.Parallel()
	// given a package that holds the one finalizer goroutine while its
	// package variables are initialized and then grows to 48 MiB, so no check
	// the watcher queues at a GC can run: what a loaded machine does when the
	// process ends before that goroutine is scheduled
	runner := capRunner(t, ".", "./testdata/memcap/stuck")
	runner.MemoryCap = 32 << 20

	// when it runs under a 32 MiB cap
	res, err := runner.Run(context.Background(), nil)
	if err != nil {
		t.Fatalf("Run: %v", err)
	}

	// then the watcher's last check, after the tests, stopped it
	if limit, err := sweepcore.Overrun(res); limit != "memory" || err != nil {
		t.Fatalf("Overrun = %q, %v, want memory; exit %d, mark %q, stderr %s, stream %s", limit, err, res.ExitCode, res.Mark, res.Stderr, res.Stream)
	}
}

func TestGoTestRecordsAnOverCapFirstSampleBeforeExit(t *testing.T) {
	runner := capRunner(t, ".", "./testdata/memcap/initgrow")
	// Even the runtime alone exceeds one byte at the first observation.
	runner.MemoryCap = 1
	res, err := runner.Run(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	if res.ExitCode == 0 || res.TimedOut || !strings.HasPrefix(string(res.Mark), "exceeded ") {
		t.Fatalf("exit %d, timed out %t, mark %q; want a stopped run with exceeded first", res.ExitCode, res.TimedOut, res.Mark)
	}
}

func TestGoTestStopsMemoryGrowthInsideATest(t *testing.T) {
	t.Parallel()
	// TestFill retains 40 MiB only after its test body starts.
	runner := capRunner(t, ".", "./testdata/memcap/half")
	runner.MemoryCap = 32 << 20
	res, err := runner.Run(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	events, err := ParseEvents(res.Stream)
	if err != nil {
		t.Fatal(err)
	}
	if !slices.ContainsFunc(events, func(e TestEvent) bool {
		return e.Test == "TestFill" && e.Action == "output" && strings.Contains(e.Output, "starting bounded allocation")
	}) {
		t.Fatalf("TestFill did not reach its allocation: %s", res.Stream)
	}
	if res.ExitCode == 0 || res.TimedOut {
		t.Fatalf("exit %d, timed out %t; want watcher to stop the run", res.ExitCode, res.TimedOut)
	}
	if limit, err := sweepcore.Overrun(res); limit != "memory" || err != nil {
		t.Fatalf("Overrun = %q, %v, want memory; mark %q", limit, err, res.Mark)
	}
}

func TestGoTestMarksARunPastHalfItsMemoryCap(t *testing.T) {
	t.Parallel()
	// given a package whose test keeps 40 MiB, run inside an outer sweep's
	// run whose environment names that run's mark file
	outer := filepath.Join(t.TempDir(), "outer-mark")
	runner := capRunner(t, ".", "./testdata/memcap/half")
	runner.Env = append(runner.Env, memoryMarkEnv+"="+outer)
	res, err := runner.Run(context.Background(), nil)
	if err != nil {
		t.Fatalf("Run: %v", err)
	}

	// then it passes, and as a baseline it is refused for using more than
	// half of the 64 MiB cap
	if res.ExitCode != 0 {
		t.Fatalf("exit %d, want 0; stderr %s", res.ExitCode, res.Stderr)
	}
	if err := sweepcore.CheckBaseline(res); err == nil || !strings.Contains(err.Error(), "more than half of the 64 MiB memory cap") {
		t.Fatalf("CheckBaseline: %v, want more than half of the cap; mark %q", err, res.Mark)
	}
	// and the outer run's mark file was not written
	if _, err := os.Stat(outer); !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("outer mark file: %v, want it not to exist", err)
	}
}

func TestGoTestWatcherBuildsInAMainPackageOfAGo111Module(t *testing.T) {
	t.Parallel()
	// given a package main in a module that declares go 1.11, the first go
	// version with modules
	runner := capRunner(t, "testdata/memcap/old", "./p")
	runner.MemoryCap = 0

	// when the unchanged package runs under the default cap
	res, err := runner.Run(context.Background(), nil)
	if err != nil {
		t.Fatalf("Run: %v", err)
	}

	// then it builds with the watcher and passes, and leaves no mark; its
	// tests also read the goroutines as a leak check does, and find none of
	// the watcher
	if err := GoLanguage().Baseline(res); err != nil || len(res.Mark) != 0 {
		t.Fatalf("Baseline: %v, mark %q; stderr %s", err, res.Mark, res.Stderr)
	}
}

func TestGoTestRefusesAPackageThatHoldsTheWatchersName(t *testing.T) {
	// given a package with a directory of the watcher's name on disk
	module := t.TempDir()
	for name, text := range map[string]string{
		"go.mod":                              "module example.com/m\n\ngo 1.21\n",
		"p/p.go":                              "package p\n",
		"p/zz_mutation_sweep_memcap/keep.txt": "",
	} {
		path := filepath.Join(module, name)
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}

	// when it runs
	_, err := capRunner(t, module, "./p").Run(context.Background(), nil)

	// then the sweep refuses rather than hide that directory
	if err == nil || !strings.Contains(err.Error(), "zz_mutation_sweep_memcap") {
		t.Fatalf("Run: %v, want a refusal naming zz_mutation_sweep_memcap", err)
	}
}

func TestGoPackageOfWantsOnePackage(t *testing.T) {
	goBin, err := exec.LookPath("go")
	if err != nil {
		t.Fatalf("no go on PATH: %v", err)
	}

	// a pattern that names one package gives its import path and name
	importPath, name, err := goPackageOf(goBin, "testdata/memcap/old", "./p", os.Environ())
	if err != nil || importPath != "example.com/old/p" || name != "main" {
		t.Fatalf("goPackageOf = %q, %q, %v, want example.com/old/p and main", importPath, name, err)
	}

	// a pattern that names several is refused
	if _, _, err := goPackageOf(goBin, ".", "./testdata/memcap/...", os.Environ()); err == nil || !strings.Contains(err.Error(), "want one package") {
		t.Fatalf("goPackageOf of several packages: %v, want a refusal", err)
	}
}
