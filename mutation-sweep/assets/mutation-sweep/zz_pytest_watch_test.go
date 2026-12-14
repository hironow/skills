package main

// This file sorts last on purpose: see TestMain.

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/hironow/skills/mutation-sweep/assets/mutation-sweep/sweepcore"
	"github.com/hironow/skills/mutation-sweep/assets/mutation-sweep/testrun"
)

// pytestWatchProject copies testdata/pytest-watch to a new directory and
// installs its locked pytest there with uv. These tests fail, not skip,
// without uv: a skipped test would leave the watcher untested.
func pytestWatchProject(t *testing.T) (uv, dir string) {
	t.Helper()
	uv, err := exec.LookPath("uv")
	if err != nil {
		t.Fatalf("the pytest watcher's tests need uv: %v", err)
	}
	dir = t.TempDir()
	if err := os.CopyFS(dir, os.DirFS(filepath.Join("testdata", "pytest-watch"))); err != nil {
		t.Fatal(err)
	}
	sync := exec.Command(uv, "sync", "--frozen", "--quiet") //nolint:gosec // G204: uv from PATH, fixed arguments
	sync.Dir = dir
	if out, err := sync.CombinedOutput(); err != nil {
		t.Fatalf("uv sync: %v\n%s", err, out)
	}
	return uv, dir
}

func TestThePytestWatcherStopsARunPastItsCap(t *testing.T) {
	uv, dir := pytestWatchProject(t)
	run := func(t *testing.T, tests string, limit int64, env ...string) testrun.Result {
		t.Helper()
		runner := Pytest{UV: uv, Dir: dir, TestDir: tests, Env: append(os.Environ(), env...), Timeout: time.Minute, MemoryCap: limit}
		res, err := runner.Run(context.Background(), nil)
		if err != nil {
			t.Fatal(err)
		}
		return res
	}

	t.Run("a run under the default cap leaves no mark, and its tests do not see the watcher", func(t *testing.T) {
		res := run(t, "tests/test_healthy.py", 0) // 0: the default cap
		if res.ExitCode != 0 || len(res.Mark) != 0 {
			t.Fatalf("exit %d, mark %q; want 0 and none\n%s", res.ExitCode, res.Mark, res.Stderr)
		}
	})

	t.Run("a run that keeps 320 MiB under a 64 MiB cap is stopped and caught by memory", func(t *testing.T) {
		res := run(t, "tests/test_grow.py", 64<<20)
		killedOnDarwin := runtime.GOOS == "darwin" && (res.ExitCode == -1 || res.ExitCode == 137)
		if limit, err := sweepcore.Overrun(res); limit != "memory" || err != nil || res.TimedOut || (res.ExitCode != 3 && !killedOnDarwin) {
			t.Fatalf("exit %d, mark %q judged %q, %v; want watcher exit or macOS kill and memory\n%s", res.ExitCode, res.Mark, limit, err, res.Stderr)
		}
	})

	t.Run("a run that keeps 160 MiB under a 256 MiB cap passes, and leaves the half mark a baseline refuses", func(t *testing.T) {
		res := run(t, "tests/test_half.py", 256<<20)
		limit, err := sweepcore.Overrun(res)
		if res.ExitCode != 0 || limit != "" || err != nil {
			t.Fatalf("exit %d, mark %q judged %q, %v; want 0 and no limit\n%s", res.ExitCode, res.Mark, limit, err, res.Stderr)
		}
		if err := sweepcore.CheckBaseline(res); err == nil || !strings.Contains(err.Error(), "more than half") {
			t.Fatalf("baseline with mark %q: %v; want the half refusal", res.Mark, err)
		}
	})

	t.Run("a run pytest-xdist would split cannot be judged, and runs in one process as the error advises", func(t *testing.T) {
		// given tests whose ini adds -n 2
		res := run(t, "xdist/test_split.py", sweepcore.DefaultMemoryCap)
		if err := sweepcore.CheckBaseline(res); err == nil || !strings.Contains(err.Error(), "would start 2 processes") {
			t.Fatalf("exit %d, mark %q: %v; want the xdist refusal\n%s", res.ExitCode, res.Mark, err, res.Stderr)
		}

		// when the run is repeated with the advice
		advice := "PYTEST_ADDOPTS=-n 0"
		if !strings.Contains(sweepcore.CheckBaseline(res).Error(), "PYTEST_ADDOPTS='-n 0'") {
			t.Fatalf("the refusal does not advise %s", advice)
		}
		res = run(t, "xdist/test_split.py", sweepcore.DefaultMemoryCap, advice)

		// then it passes in the pytest process itself, with no mark
		if err := sweepcore.CheckBaseline(res); err != nil || res.ExitCode != 0 {
			t.Fatalf("exit %d, mark %q: %v; want 0 and no refusal\n%s", res.ExitCode, res.Mark, err, res.Stderr)
		}
	})
}
