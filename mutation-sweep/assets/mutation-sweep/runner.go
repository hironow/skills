package main

// The go test adapter of the TestRunner port.

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	json "github.com/goccy/go-json"

	"github.com/hironow/skills/mutation-sweep/assets/mutation-sweep/sweepcore"
	"github.com/hironow/skills/mutation-sweep/assets/mutation-sweep/testrun"
)

// GoTest runs one package's tests with go test, a mutated file read through
// -overlay so the tree on disk is never written.
//
// Go is the go binary to run (the recipe passes the pinned toolchain's real
// binary), Dir the module directory it runs in, and Package the package
// pattern relative to it. Env is the caller's environment; the child gets it
// without GOFLAGS and without any variable whose name starts with a prefix in
// Scrub, so a developer's shell and CI judge the same tests the same way.
// Timeout is go test's -timeout for one run: a mutant that loops forever is
// stopped by it, and so caught. OutputCap is the most kept of a run's stdout
// and of its stderr; 0 means sweepcore.OutputCap. MemoryCap is the memory one
// run may use; 0 means sweepcore.DefaultMemoryCap. ImportPath and Name are the
// package's, set together; when ImportPath is empty, each run asks go list.
type GoTest struct {
	Go         string
	Dir        string
	Package    string
	Env        []string
	Scrub      []string
	Timeout    time.Duration
	OutputCap  int
	MemoryCap  int64
	ImportPath string
	Name       string
}

// goTestFlags are the flags of every run. -vet=off: vet refuses some mutants
// as a build failure ("suspect and"), and the sweep asks what the tests do;
// vet runs in `just go-lint`. vet also cannot enter the memory watcher's
// directory, which exists only in the overlay. -failfast: one failing test is
// enough to catch.
var goTestFlags = []string{"test", "-json", "-count=1", "-vet=off", "-failfast"}

// Run runs the package's tests once, with each file named in replace (by
// absolute path) read as the given bytes instead of from disk. With no
// replacement it runs the package as it is. A go test that ran and exited
// non-zero is a result, not an error: the verdict reads its exit code.
func (g GoTest) Run(ctx context.Context, replace map[string][]byte) (testrun.Result, error) {
	if g.Timeout <= 0 {
		return testrun.Result{}, errors.New("no timeout for a run: go test would wait for ever on a mutant that loops")
	}
	if stopped := ctx.Err(); stopped != nil {
		return testrun.Result{}, stopped
	}
	work, err := os.MkdirTemp("", "mutation-sweep-")
	if err != nil {
		return testrun.Result{}, err
	}
	defer func() { _ = os.RemoveAll(work) }()

	env := childEnvironment(g.Env, g.Scrub)
	importPath, name := g.ImportPath, g.Name
	if importPath == "" {
		if importPath, name, err = goPackageOf(g.Go, g.Dir, g.Package, env); err != nil {
			return testrun.Result{}, err
		}
	}
	pkgDir := filepath.Join(g.Dir, g.Package)
	if err := refuseWatcherNames(pkgDir); err != nil {
		return testrun.Result{}, err
	}
	limit := g.MemoryCap
	if limit <= 0 {
		limit = sweepcore.DefaultMemoryCap
	}
	markPath := filepath.Join(work, "memory-mark")
	replace = maps.Clone(replace)
	if replace == nil {
		replace = map[string][]byte{}
	}
	replace[filepath.Join(pkgDir, goWatcherDir, "memcap.go")] = []byte(goWatcherSource(limit))
	replace[filepath.Join(pkgDir, goWatcherTest)] = []byte(goWatcherTestSource(name, importPath))

	overlay := map[string]string{}
	n := 0
	for path, src := range replace {
		n++
		file := filepath.Join(work, strconv.Itoa(n)+"-"+filepath.Base(path))
		if err := os.WriteFile(file, src, 0o600); err != nil { //nolint:gosec // G703: a numbered name under the work directory this process made
			return testrun.Result{}, err
		}
		overlay[path] = file
	}
	config, err := json.Marshal(struct{ Replace map[string]string }{overlay})
	if err != nil {
		return testrun.Result{}, err
	}
	configFile := filepath.Join(work, "overlay.json")
	if err := os.WriteFile(configFile, config, 0o600); err != nil { //nolint:gosec // G703: a fixed name under the work directory this process made
		return testrun.Result{}, err
	}

	args := append(append([]string{}, goTestFlags...), "-timeout="+g.Timeout.String(), "-overlay", configFile, g.Package)
	// G204: Go is the go binary the recipe resolved; the arguments are fixed
	// flags, a file this process wrote and the package the recipe names. No
	// shell.
	// nosemgrep: go.lang.security.audit.dangerous-exec-command.dangerous-exec-command
	cmd := exec.CommandContext(ctx, g.Go, args...) //nolint:gosec // G204: see above
	cmd.Dir = g.Dir
	// appended last, so it wins over a variable of that name the run inherits
	// from an outer sweep's run
	env = append(env, memoryMarkEnv+"="+markPath)
	// os/exec sets PWD to Dir only when Env is nil; go takes a PWD that names
	// its directory as that directory's path, so an inherited PWD that reaches
	// the module through a symlink would hide every file the overlay names
	env = append(env, "PWD="+g.Dir)
	cmd.Env = env
	stdout := &cappedBuffer{limit: outputCap(g.OutputCap)}
	stderr := &cappedBuffer{limit: outputCap(g.OutputCap)}
	cmd.Stdout, cmd.Stderr = stdout, stderr
	err = cmd.Run()
	// a run the sweep stopped says so, rather than leave its verdict to what
	// go test wrote before it was killed
	if stopped := ctx.Err(); stopped != nil {
		return testrun.Result{}, stopped
	}
	res := testrun.Result{Stream: stdout.Bytes(), Stderr: stderr.Bytes(), OutputCut: stdout.cut || stderr.cut, Mark: readMark(markPath)}
	var exit *exec.ExitError
	switch {
	case errors.As(err, &exit):
		res.ExitCode = exit.ExitCode()
	case err != nil:
		return testrun.Result{}, fmt.Errorf("run %s test: %w", g.Go, err)
	}
	return res, nil
}

// childEnvironment is env without GOFLAGS, GOGC, and any variable whose name
// starts with one of prefixes. GOFLAGS could add -run, -tags or -mod to every
// run. GOGC=off would keep the GC from running until the memory watcher's
// limit, so every run would seem to use the whole cap, whatever the cap. The prefixes are the switches of the package under the sweep that
// change which cases its tests run (a seed, a trace directory); the
// repository that runs the sweep names them, because the tool cannot know
// them.
func childEnvironment(env, prefixes []string) []string {
	var out []string
	for _, kv := range env {
		name, _, _ := strings.Cut(kv, "=")
		if name == "GOFLAGS" || name == "GOGC" || slices.ContainsFunc(prefixes, func(p string) bool { return strings.HasPrefix(name, p) }) {
			continue
		}
		out = append(out, kv)
	}
	return out
}
