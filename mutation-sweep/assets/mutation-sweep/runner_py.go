package main

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/hironow/skills/mutation-sweep/assets/mutation-sweep/internal/runmem"
	"github.com/hironow/skills/mutation-sweep/assets/mutation-sweep/sweepcore"
	"github.com/hironow/skills/mutation-sweep/assets/mutation-sweep/testrun"
)

// Pytest runs one Python package's tests with `uv run --no-sync pytest` (when
// UV is set) or `<python> -m pytest` (when Python is set) in an isolated staged
// copy of Dir so the working tree on disk is never written.
type Pytest struct {
	UV      string
	Python  string
	Dir     string
	Package string
	TestDir string
	Env     []string
	Scrub   []string
	Timeout time.Duration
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

// Run stages Dir with replace, prepends the staged workspace (and `src/` when
// present) to PYTHONPATH so editable `.venv` `.pth` links never shadow the
// staged mutant with the unmutated working tree, and executes pytest with
// the memory watcher loaded from the run's directory, which comes first.
func (p Pytest) Run(ctx context.Context, replace map[string][]byte) (testrun.Result, error) {
	if p.Timeout <= 0 {
		return testrun.Result{}, errors.New("no timeout for a run: pytest would wait for ever on a mutant that loops")
	}
	bin := p.UV
	var prefix []string
	if bin != "" {
		prefix = []string{"run", "--no-sync", "pytest"}
	} else {
		if p.Python == "" {
			return testrun.Result{}, errors.New("neither uv nor python binary configured for pytest")
		}
		bin = p.Python
		prefix = []string{"-m", "pytest"}
	}
	limit := p.MemoryCap
	if limit <= 0 {
		limit = sweepcore.DefaultMemoryCap
	}
	return runStagedJUnit(ctx, stagedRun{
		bin:        bin,
		rootDir:    p.Dir,
		env:        p.Env,
		scrub:      p.Scrub,
		timeout:    p.Timeout,
		replace:    replace,
		outputCap:  p.OutputCap,
		waitDelay:  p.WaitDelay,
		watcher:    map[string]string{pytestWatcherModule + ".py": pytestWatcherSource(limit)},
		monitor:    runmem.Pytest(limit),
		prepareEnv: prependStagedPythonPath,
		buildArgs: func(_, reportPath string) []string {
			args := append(append([]string{}, prefix...),
				"-p", pytestWatcherModule,
				"-x",
				"-o", "cache_dir=.pytest_cache",
				"--junit-xml="+reportPath,
			)
			if p.TestDir != "" {
				args = append(args, p.TestDir)
			}
			return args
		},
	})
}

func prependStagedPythonPath(work, runDir string, env []string) []string {
	entries := []string{runDir}
	srcDir := filepath.Join(work, "src")
	if info, err := os.Stat(srcDir); err == nil && info.IsDir() {
		entries = append(entries, srcDir)
	}
	entries = append(entries, work)

	out := make([]string, 0, len(env)+1)
	existing := ""
	for _, kv := range env {
		name, val, _ := strings.Cut(kv, "=")
		if name == "PYTHONPATH" {
			existing = val
			continue
		}
		out = append(out, kv)
	}
	if existing != "" {
		entries = append(entries, existing)
	}
	return append(out, "PYTHONPATH="+strings.Join(entries, string(os.PathListSeparator)))
}
