package main

// This file sorts last on purpose: see TestMain. Its fakes run on every OS;
// zz_subprocess_unix_test.go adds what only Unix has.

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"
)

func init() {
	processFakes["family"] = fakeFamilyMain
	processFakes["heartbeat"] = fakeHeartbeatMain
	processFakes["pwd"] = fakePWDMain
}

// childStarts set up the child of fakeFamilyMain, by SWEEP_FAKE_CHILD:
//   - group: in the runner's process group (on Windows, its process tree),
//     holding the runner's stdout;
//   - quiet: the same, holding none of its output.
//
// The Unix tests add "session".
var childStarts = map[string]func(child *exec.Cmd){
	"group": func(child *exec.Cmd) { child.Stdout = os.Stdout },
	"quiet": func(*exec.Cmd) {},
}

// fakeFamilyMain stands in for a test runner that runs the tests in a child
// of its own, as uv runs python. The child beats in SWEEP_FAKE_HEARTBEAT and
// starts as SWEEP_FAKE_CHILD says (childStarts).
//
// Once the child has beaten, the runner writes the child's pid to
// SWEEP_FAKE_READY and exits with SWEEP_FAKE_EXIT, or sleeps 10 s when that
// is "hang".
func fakeFamilyMain() int {
	exe, err := os.Executable()
	if err != nil {
		return fakeFailed(err)
	}
	heartbeat := os.Getenv("SWEEP_FAKE_HEARTBEAT")
	// nosemgrep: go.lang.security.audit.dangerous-exec-command.dangerous-exec-command
	child := exec.Command(exe) //nolint:gosec // G204: the test binary itself, as a fake child
	child.Env = append(os.Environ(), "SWEEP_FAKE_RUNNER=heartbeat")
	start, ok := childStarts[os.Getenv("SWEEP_FAKE_CHILD")]
	if !ok {
		return fakeFailed(fmt.Errorf("no child start %q", os.Getenv("SWEEP_FAKE_CHILD")))
	}
	start(child)
	if err := child.Start(); err != nil {
		return fakeFailed(err)
	}
	for deadline := time.Now().Add(5 * time.Second); beats(heartbeat) == 0; time.Sleep(5 * time.Millisecond) {
		if time.Now().After(deadline) {
			return fakeFailed(errors.New("the child never beat"))
		}
	}
	if err := os.WriteFile(os.Getenv("SWEEP_FAKE_READY"), []byte(strconv.Itoa(child.Process.Pid)), 0o600); err != nil {
		return fakeFailed(err)
	}
	if os.Getenv("SWEEP_FAKE_EXIT") == "hang" {
		time.Sleep(10 * time.Second)
	}
	code, _ := strconv.Atoi(os.Getenv("SWEEP_FAKE_EXIT"))
	return code
}

// fakeHeartbeatMain appends a byte to SWEEP_FAKE_HEARTBEAT every 20 ms, for
// at most 10 s. It opens the file once, so a test's temporary directory can
// be removed while it still beats.
func fakeHeartbeatMain() int {
	f, err := os.OpenFile(os.Getenv("SWEEP_FAKE_HEARTBEAT"), os.O_WRONLY|os.O_CREATE|os.O_APPEND, 0o600)
	if err != nil {
		return fakeFailed(err)
	}
	defer func() { _ = f.Close() }()
	for range 500 {
		if _, err := f.WriteString("x"); err != nil {
			return fakeFailed(err)
		}
		time.Sleep(20 * time.Millisecond)
	}
	return 0
}

// fakePWDMain stands in for a test runner that passes only when its PWD
// names the directory it runs in. It exits 3 when it has no PWD.
func fakePWDMain() int {
	name, ok := os.LookupEnv("PWD")
	if !ok {
		return 3
	}
	pwd, err := os.Stat(name)
	if err != nil {
		return fakeFailed(err)
	}
	dot, err := os.Stat(".")
	if err != nil {
		return fakeFailed(err)
	}
	if !os.SameFile(pwd, dot) {
		return fakeFailed(fmt.Errorf("PWD %s is not the directory the run is in", name))
	}
	return 0
}

func fakeFailed(err error) int {
	_, _ = os.Stderr.WriteString(err.Error() + "\n")
	return 2
}

// beats is how many times the child has beaten so far.
func beats(heartbeat string) int64 {
	info, err := os.Stat(heartbeat)
	if err != nil {
		return 0
	}
	return info.Size()
}

// family is a run of fakeFamilyMain as bun, whose output the sweep waits for
// at most 200 ms after the run ends.
type family struct {
	child   string
	exit    string
	timeout time.Duration
}

// runner returns the adapter, the child's heartbeat file and the file the
// runner writes the child's pid to.
func (f family) runner(t *testing.T) (BunTest, string, string) {
	t.Helper()
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	heartbeat, ready := filepath.Join(dir, "heartbeat"), filepath.Join(dir, "ready")
	return BunTest{
		Bun:       exe,
		Dir:       t.TempDir(),
		Timeout:   f.timeout,
		WaitDelay: 200 * time.Millisecond,
		Env: append(os.Environ(), "SWEEP_FAKE_RUNNER=family", "SWEEP_FAKE_CHILD="+f.child,
			"SWEEP_FAKE_EXIT="+f.exit, "SWEEP_FAKE_HEARTBEAT="+heartbeat, "SWEEP_FAKE_READY="+ready),
	}, heartbeat, ready
}

// stillBeating reports whether the child beats on after the run returned: it
// gives a kill 100 ms to land, then watches the heartbeat for 200 ms.
func stillBeating(t *testing.T, heartbeat string) bool {
	t.Helper()
	time.Sleep(100 * time.Millisecond)
	before := beats(heartbeat)
	if before == 0 {
		t.Fatal("the child never beat, so the test shows nothing")
	}
	time.Sleep(200 * time.Millisecond)
	return beats(heartbeat) > before
}

// killChild kills the child whose pid is in ready, if there is one: for a
// test whose child is meant to outlive the run.
func killChild(ready string) {
	text, err := os.ReadFile(ready)
	if err != nil {
		return
	}
	// a pid of 0 or less would signal a whole process group on Unix
	if pid, err := strconv.Atoi(string(text)); err == nil && pid > 0 {
		if p, err := os.FindProcess(pid); err == nil {
			_ = p.Kill()
			// on Windows, wait for it to end, so that it no longer holds the
			// heartbeat open when the test's directory is removed; on Unix it
			// is not this process's child and Wait returns at once
			_, _ = p.Wait()
		}
	}
}

func TestStagedRunJudgesARunThatExitedWhileAProcessItStartedHeldItsOutput(t *testing.T) {
	t.Parallel()
	// given a run that passes, and a child that holds the run's stdout (on
	// Windows nothing stops that child once the run has exited by itself)
	runner, heartbeat, ready := family{child: "group", exit: "0", timeout: 10 * time.Second}.runner(t)
	t.Cleanup(func() { killChild(ready) })

	// when the run exits
	start := time.Now()
	res, err := runner.Run(context.Background(), nil)
	took := time.Since(start)

	// then the sweep stops waiting for that stdout soon after, judges the run
	// by its own exit, and says why the output ended
	if beats(heartbeat) == 0 {
		t.Fatalf("the child never started, so nothing held the output (stderr %q)", res.Stderr)
	}
	if err != nil || res.ExitCode != 0 || res.TimedOut || took > 5*time.Second {
		t.Fatalf("err %v, exit %d, timed out %v, took %v; want exit 0 within 5 s", err, res.ExitCode, res.TimedOut, took)
	}
	if !strings.Contains(string(res.Stderr), "kept its output open") {
		t.Errorf("stderr %q does not say why the output ended", res.Stderr)
	}
}

func TestStagedRunStopsTheProcessesOfARunAtItsTimeout(t *testing.T) {
	t.Parallel()
	// given a run that hangs past its timeout, its child holding its output
	runner, heartbeat, _ := family{child: "group", exit: "hang", timeout: 2 * time.Second}.runner(t)

	// when it is stopped at its timeout
	res, err := runner.Run(context.Background(), nil)

	// then it is judged a timeout, and the child is gone with it
	if err != nil || res.ExitCode != -1 || !res.TimedOut {
		t.Errorf("err %v, exit %d, timed out %v; want exit -1, timed out (stderr %q)", err, res.ExitCode, res.TimedOut, res.Stderr)
	}
	if stillBeating(t, heartbeat) {
		t.Error("a process the run started outlived it")
	}
}

func TestStagedRunStopsTheProcessesOfARunTheSweepStops(t *testing.T) {
	t.Parallel()
	// given a run that hangs, its child holding its output
	runner, heartbeat, ready := family{child: "group", exit: "hang", timeout: 10 * time.Second}.runner(t)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	// when the sweep stops once the child has started
	go func() {
		for _, err := os.Stat(ready); err != nil && ctx.Err() == nil; _, err = os.Stat(ready) {
			time.Sleep(5 * time.Millisecond)
		}
		cancel()
	}()
	_, err := runner.Run(ctx, nil)

	// then the run says the sweep stopped it, and the child is gone with it
	if !errors.Is(err, context.Canceled) {
		t.Errorf("err %v, want context.Canceled", err)
	}
	if stillBeating(t, heartbeat) {
		t.Error("a process the run started outlived it")
	}
}

func TestStagedRunGivesTheRunAPWDThatNamesItsDirectory(t *testing.T) {
	t.Parallel()
	// given a sweep started in another directory than the staged copy the
	// run starts in
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	runner := BunTest{
		Bun:     exe,
		Dir:     t.TempDir(),
		Timeout: 10 * time.Second,
		Env:     append(os.Environ(), "SWEEP_FAKE_RUNNER=pwd", "PWD="+t.TempDir()),
	}

	// when the run runs
	res, err := runner.Run(context.Background(), nil)

	// then its PWD names the staged copy it runs in
	if err != nil || res.ExitCode != 0 {
		t.Errorf("err %v, exit %d; want exit 0 (stderr %q)", err, res.ExitCode, res.Stderr)
	}
}

func TestStagedRunKeepsAScrubbedPWDOut(t *testing.T) {
	t.Parallel()
	// given a sweep told to scrub PWD
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	runner := BunTest{
		Bun:     exe,
		Dir:     t.TempDir(),
		Timeout: 10 * time.Second,
		Scrub:   []string{"PWD"},
		Env:     append(os.Environ(), "SWEEP_FAKE_RUNNER=pwd", "PWD="+t.TempDir()),
	}

	// when the run runs
	res, err := runner.Run(context.Background(), nil)

	// then the run has no PWD
	if err != nil || res.ExitCode != 3 {
		t.Errorf("err %v, exit %d; want exit 3, no PWD (stderr %q)", err, res.ExitCode, res.Stderr)
	}
}
