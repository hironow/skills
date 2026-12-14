package main

// This file sorts last on purpose: see TestMain.

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/hironow/skills/mutation-sweep/assets/mutation-sweep/sweepcore"
	"github.com/hironow/skills/mutation-sweep/assets/mutation-sweep/testrun"
)

func TestTheBunWatcherStopsARunPastItsCap(t *testing.T) {
	// given bun, and testdata/bun-watch, whose bunfig.toml preloads a file of
	// its own. These tests fail, not skip, without bun: a skipped test would
	// leave the watcher untested.
	bun, err := exec.LookPath("bun")
	if err != nil {
		t.Fatalf("the Bun watcher's tests need bun: %v", err)
	}
	dir := t.TempDir()
	if err := os.CopyFS(dir, os.DirFS(filepath.Join("testdata", "bun-watch"))); err != nil {
		t.Fatal(err)
	}
	run := func(t *testing.T, tests string, limit int64) testrun.Result {
		t.Helper()
		runner := BunTest{Bun: bun, Dir: dir, Package: ".", TestTarget: tests, Env: os.Environ(), Timeout: time.Minute, MemoryCap: limit}
		res, err := runner.Run(context.Background(), nil)
		if err != nil {
			t.Fatal(err)
		}
		return res
	}

	t.Run("a run under the default cap leaves no mark, and the project's preload runs before the watcher", func(t *testing.T) {
		res := run(t, "./healthy.test.ts", 0) // 0: the default cap
		if res.ExitCode != 0 || len(res.Mark) != 0 {
			t.Fatalf("exit %d, mark %q; want 0 and none\n%s", res.ExitCode, res.Mark, res.Stderr)
		}
	})

	t.Run("a run that keeps 320 MiB under a 160 MiB cap is stopped and caught by memory", func(t *testing.T) {
		res := run(t, "./grow.test.ts", 160<<20)
		if limit, err := sweepcore.Overrun(res); limit != "memory" || err != nil || res.ExitCode == 0 {
			t.Fatalf("exit %d, mark %q judged %q, %v; want a stopped run caught by memory\n%s", res.ExitCode, res.Mark, limit, err, res.Stderr)
		}
	})

	t.Run("a run that keeps 160 MiB under a 256 MiB cap passes, and leaves the half mark a baseline refuses", func(t *testing.T) {
		res := run(t, "./half.test.ts", 256<<20)
		limit, err := sweepcore.Overrun(res)
		if res.ExitCode != 0 || limit != "" || err != nil {
			t.Fatalf("exit %d, mark %q judged %q, %v; want 0 and no limit\n%s", res.ExitCode, res.Mark, limit, err, res.Stderr)
		}
		if err := sweepcore.CheckBaseline(res); err == nil || !strings.Contains(err.Error(), "more than half") {
			t.Fatalf("baseline with mark %q: %v; want the half refusal", res.Mark, err)
		}
	})
}

func TestBunStopsDuringProjectPreload(t *testing.T) {
	// The preload holds its allocation until the run is stopped, so the test
	// does not race the stop. On Windows the stop starts taskkill, which can
	// take longer than a short hold. A run the watcher never stops reaches
	// its timeout, which the assertion rejects.
	phase, res := runPreloadAllocation(t, 160<<20, "Infinity")
	assertStoppedDuringAllocation(t, phase, res)
}

func TestBunBaselineSeesHalfCapInProjectPreload(t *testing.T) {
	_, res := runPreloadAllocation(t, 480<<20, "500")
	if limit, err := sweepcore.Overrun(res); res.ExitCode != 0 || res.TimedOut || limit != "" || err != nil {
		t.Fatalf("exit %d, timeout %t, mark %q, verdict %q, %v", res.ExitCode, res.TimedOut, res.Mark, limit, err)
	}
	if err := sweepcore.CheckBaseline(res); err == nil || !strings.Contains(err.Error(), "more than half") {
		t.Fatalf("baseline with preload mark %q: %v", res.Mark, err)
	}
}

// runPreloadAllocation runs testdata/bun-preload under limit. Its preload
// holds 256 MiB for holdMS milliseconds; "Infinity" holds it until the run
// is stopped. The value is always set, so none is inherited.
func runPreloadAllocation(t *testing.T, limit int64, holdMS string) (string, testrun.Result) {
	t.Helper()
	bun, err := exec.LookPath("bun")
	if err != nil {
		t.Fatal(err)
	}
	phase := filepath.Join(t.TempDir(), "phase")
	env := append(os.Environ(), "SWEEP_FIXTURE_PHASE="+phase, "SWEEP_FIXTURE_HOLD_MS="+holdMS)
	runner := BunTest{Bun: bun, Dir: "testdata/bun-preload", Env: env, Timeout: time.Minute, MemoryCap: limit}
	res, err := runner.Run(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	return phase, res
}

func assertStoppedDuringAllocation(t *testing.T, phase string, res testrun.Result) {
	t.Helper()
	got, err := os.ReadFile(phase)
	if err != nil || string(got) != "entered" {
		t.Fatalf("allocation phase %q, %v; mark %q, output %s", got, err, res.Mark, res.Stderr)
	}
	if limit, err := sweepcore.Overrun(res); limit != "memory" || err != nil || res.TimedOut || res.ExitCode == 0 {
		t.Fatalf("exit %d, timeout %t, mark %q, verdict %q, %v", res.ExitCode, res.TimedOut, res.Mark, limit, err)
	}
}
