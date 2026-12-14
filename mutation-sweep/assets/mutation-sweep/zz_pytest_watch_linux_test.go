//go:build linux

package main

// This file sorts last on purpose: see TestMain.

import (
	"context"
	"os"
	"testing"
	"time"

	"github.com/hironow/skills/mutation-sweep/assets/mutation-sweep/sweepcore"
)

func TestThePytestWatcherLimitsTheDataOfARunOnLinux(t *testing.T) {
	// given a test that asks for 256 MiB in one C call under a 64 MiB cap:
	// the watcher thread cannot run until the call returns
	uv, dir := pytestWatchProject(t)
	runner := Pytest{UV: uv, Dir: dir, TestDir: "linux/test_one_call.py", Env: os.Environ(), Timeout: time.Minute, MemoryCap: 64 << 20}

	// when it runs
	res, err := runner.Run(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}

	// then the data limit, twice the cap, fails the call with MemoryError,
	// which the test expects, before the run passes its cap
	if limit, err := sweepcore.Overrun(res); res.ExitCode != 0 || limit != "" || err != nil {
		t.Fatalf("exit %d, mark %q judged %q, %v; want 0 and no limit\n%s", res.ExitCode, res.Mark, limit, err, res.Stderr)
	}
}
