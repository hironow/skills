package main

import (
	"bytes"
	"cmp"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"time"

	"github.com/hironow/skills/mutation-sweep/assets/mutation-sweep/internal/runmem"
	"github.com/hironow/skills/mutation-sweep/assets/mutation-sweep/sweepcore"
	"github.com/hironow/skills/mutation-sweep/assets/mutation-sweep/testrun"
)

// BunTest runs one TypeScript or JavaScript package's tests with `bun test` in
// an isolated staged copy of Dir so the working tree on disk is never written.
type BunTest struct {
	Bun        string
	Dir        string
	Package    string
	TestTarget string
	Env        []string
	Scrub      []string
	Timeout    time.Duration
	// OutputCap is the most kept of a run's stdout, of its stderr and of its
	// report; 0 means sweepcore.OutputCap.
	OutputCap int
	// WaitDelay is how long the sweep waits for a run's output to close once
	// the run has exited or been stopped: a process the run started may still
	// hold it. 0 means 5 s.
	WaitDelay time.Duration
	// MemoryCap is the memory one run may use; 0 means
	// sweepcore.DefaultMemoryCap.
	MemoryCap int64
}

// Run stages Dir with replace, executes `bun test --bail --reporter=junit`
// with the memory watcher preloaded from the run's directory, and returns the
// JUnit XML report and exit code.
func (b BunTest) Run(ctx context.Context, replace map[string][]byte) (testrun.Result, error) {
	if b.Timeout <= 0 {
		return testrun.Result{}, errors.New("no timeout for a run: bun test would wait for ever on a mutant that loops")
	}
	ms := max(int64(1), b.Timeout.Milliseconds())
	limit := b.MemoryCap
	if limit <= 0 {
		limit = sweepcore.DefaultMemoryCap
	}
	return runStagedJUnit(ctx, stagedRun{
		bin:       b.Bun,
		rootDir:   b.Dir,
		env:       b.Env,
		scrub:     b.Scrub,
		timeout:   b.Timeout,
		replace:   replace,
		outputCap: b.OutputCap,
		waitDelay: b.WaitDelay,
		watcher:   bunWatcherSources(limit),
		monitor:   runmem.Bun(limit),
		buildArgs: func(runDir, reportPath string) []string {
			args := []string{
				"test",
				"--preload=" + filepath.Join(runDir, bunWatcherPreload),
				"--bail",
				"--timeout=" + strconv.FormatInt(ms, 10),
				"--reporter=junit",
				"--reporter-outfile=" + reportPath,
			}
			target := b.TestTarget
			if target == "" {
				target = b.Package
			}
			if target != "" && target != "." {
				args = append(args, filepath.ToSlash(target))
			}
			return args
		},
	})
}

type stagedRun struct {
	bin       string
	rootDir   string
	env       []string
	scrub     []string
	timeout   time.Duration
	replace   map[string][]byte
	outputCap int
	waitDelay time.Duration
	// watcher is the files of the run's memory watcher, by name, written to
	// the run's directory before it starts; nil leaves the run unwatched.
	watcher    map[string]string
	monitor    runmem.Monitor
	prepareEnv func(work, runDir string, env []string) []string
	buildArgs  func(runDir, reportPath string) []string
}

func runStagedJUnit(ctx context.Context, cfg stagedRun) (testrun.Result, error) {
	if err := ctx.Err(); err != nil {
		return testrun.Result{}, err
	}
	work, err := stageWorkspace(cfg.rootDir, cfg.replace)
	if err != nil {
		return testrun.Result{}, err
	}
	defer func() { _ = os.RemoveAll(work) }()

	// the run's own directory, outside the staged copy: its report, its
	// memory mark and its memory watcher
	runDir, err := os.MkdirTemp("", "mutation-sweep-run-")
	if err != nil {
		return testrun.Result{}, err
	}
	defer func() { _ = os.RemoveAll(runDir) }()
	reportPath := filepath.Join(runDir, "junit.xml")
	for name, src := range cfg.watcher {
		if err := os.WriteFile(filepath.Join(runDir, name), []byte(src), 0o600); err != nil {
			return testrun.Result{}, err
		}
	}

	deadline, stopDeadline := context.WithTimeout(ctx, cfg.timeout)
	defer stopDeadline()
	runCtx, cancel := context.WithCancel(deadline)
	defer cancel()

	args := cfg.buildArgs(runDir, reportPath)
	// G204: bin is the test runner binary resolved by the caller; arguments are
	// fixed flags, a temp report path made by this process, and the target path.
	// nosemgrep: go.lang.security.audit.dangerous-exec-command.dangerous-exec-command
	cmd := exec.CommandContext(runCtx, cfg.bin, args...) //nolint:gosec // G204: see above
	cmd.Dir = work
	// os/exec sets PWD to Dir only when Env is nil, and the inherited PWD names
	// the caller's directory, the working tree the run is staged away from; it
	// goes in before the scrub, so a scrub of PWD still keeps it out
	env := childEnvironment(slices.Concat(cfg.env, []string{"PWD=" + work}), cfg.scrub)
	if cfg.prepareEnv != nil {
		env = cfg.prepareEnv(work, runDir, env)
	}
	// appended after the scrub and last, so neither a scrub prefix nor a
	// variable of that name the run inherits from an outer sweep's run hides it
	markPath := filepath.Join(runDir, "memory-mark")
	env = append(env, memoryMarkEnv+"="+markPath)
	cmd.Env = env
	limit := outputCap(cfg.outputCap)
	outBuf, errBuf := &cappedBuffer{limit: limit}, &cappedBuffer{limit: limit}
	cmd.Stdout, cmd.Stderr = outBuf, errBuf
	cmd.WaitDelay = cmp.Or(cfg.waitDelay, 5*time.Second)
	startProcessGroup(cmd)
	var sampledMark []byte
	err = cmd.Start()
	if err == nil {
		sampledMark, err = cfg.monitor.Wait(cmd, cancel, markPath)
		killProcessGroup(cmd)
	}

	// Distinguish outer cancellation (caller / sibling worker error) from this
	// single mutant hitting its per-run timeout.
	if ctx.Err() != nil {
		return testrun.Result{}, ctx.Err()
	}
	if errors.Is(runCtx.Err(), context.DeadlineExceeded) {
		return testrun.Result{Stderr: combinedOutput(outBuf.Bytes(), errBuf.Bytes()), ExitCode: -1, TimedOut: true}, nil
	}

	res := testrun.Result{Stderr: combinedOutput(outBuf.Bytes(), errBuf.Bytes()), OutputCut: outBuf.cut || errBuf.cut, Mark: append(readMark(markPath), sampledMark...)}
	// a report over the cap is not read: the run counts as cut
	if info, statErr := os.Stat(reportPath); statErr == nil && info.Size() > int64(limit) {
		res.OutputCut = true
	} else {
		res.Stream, _ = os.ReadFile(reportPath) //nolint:gosec // G304: fixed reportPath inside the temp runDir created above
	}
	var exit *exec.ExitError
	switch {
	case errors.As(err, &exit):
		res.ExitCode = exit.ExitCode()
	case errors.Is(err, exec.ErrWaitDelay):
		// the run exited 0; the verdict reads its exit and its report as they are
		note := fmt.Sprintf("mutation-sweep: a process the run started kept its output open; the pipes were closed after %s\n", cmd.WaitDelay)
		res.Stderr = append([]byte(note), res.Stderr...)
	case err != nil:
		return testrun.Result{}, fmt.Errorf("run %s: %w", cfg.bin, err)
	}
	return res, nil
}

func combinedOutput(stdout, stderr []byte) []byte {
	switch {
	case len(stderr) == 0:
		return stdout
	case len(stdout) == 0:
		return stderr
	default:
		return append(append(bytes.Clone(stderr), '\n'), stdout...)
	}
}
