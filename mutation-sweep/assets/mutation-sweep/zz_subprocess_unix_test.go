//go:build unix

// This file sorts last on purpose: see TestMain.

package main

import (
	"context"
	"os"
	"os/exec"
	"syscall"
	"testing"
	"time"
)

func init() {
	childStarts["session"] = func(child *exec.Cmd) {
		child.Stdout = os.Stdout
		child.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	}
}

func TestSweepContextEndsOnASignalToStop(t *testing.T) {
	for _, sig := range []syscall.Signal{syscall.SIGINT, syscall.SIGTERM, syscall.SIGHUP} {
		t.Run(sig.String(), func(t *testing.T) {
			// given the context the sweep runs under
			ctx, stop := sweepContext()
			defer stop()

			// when the process gets the signal
			if err := syscall.Kill(os.Getpid(), sig); err != nil {
				t.Fatal(err)
			}

			// then the context ends, and the process lives on to stop its runs
			select {
			case <-ctx.Done():
			case <-time.After(5 * time.Second):
				t.Fatalf("the sweep did not stop on %v", sig)
			}
		})
	}
}

func TestStagedRunStopsWaitingForOutputAProcessItStartedHolds(t *testing.T) {
	t.Parallel()
	// given a run that hangs past its timeout, and a child in a session of its
	// own that holds the run's stdout, out of reach of what stops the run
	runner, _, ready := family{child: "session", exit: "hang", timeout: 2 * time.Second}.runner(t)
	t.Cleanup(func() { killChild(ready) })

	// when the run is stopped at its timeout
	start := time.Now()
	res, err := runner.Run(context.Background(), nil)
	took := time.Since(start)

	// then the sweep stops waiting for that stdout soon after and judges a
	// timeout
	if _, statErr := os.Stat(ready); statErr != nil {
		t.Fatalf("the child never started, so nothing held the output: %v", statErr)
	}
	if err != nil || !res.TimedOut || took > 5*time.Second {
		t.Errorf("err %v, timed out %v, took %v; want a timeout within 5 s", err, res.TimedOut, took)
	}
}

func TestStagedRunLeavesNoProcessOfTheRunBehind(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name         string
		run          family
		wantExit     int
		wantTimedOut bool
	}{
		{"a run that failed, its child holding its output", family{child: "group", exit: "1", timeout: 10 * time.Second}, 1, false},
		{"a run that passed, its child holding none of its output", family{child: "quiet", exit: "0", timeout: 10 * time.Second}, 0, false},
		{"a run that passed, its child holding its output", family{child: "group", exit: "0", timeout: 10 * time.Second}, 0, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			// given the run
			runner, heartbeat, _ := tt.run.runner(t)

			// when it ends
			res, err := runner.Run(context.Background(), nil)

			// then its verdict is its own, and the child is gone with it
			if err != nil || res.ExitCode != tt.wantExit || res.TimedOut != tt.wantTimedOut {
				t.Errorf("err %v, exit %d, timed out %v; want exit %d, timed out %v (stderr %q)",
					err, res.ExitCode, res.TimedOut, tt.wantExit, tt.wantTimedOut, res.Stderr)
			}
			if stillBeating(t, heartbeat) {
				t.Error("a process the run started outlived it")
			}
		})
	}
}
