// This file sorts last on purpose: see TestMain.

package main

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"
)

// tinyRunner is the real adapter pointed at testdata/tiny, with an
// environment that would change the result if it reached go test or the
// tests: a GOFLAGS go refuses, and a knob the tests fail on.
func tinyRunner(t *testing.T) (GoTest, string) {
	t.Helper()
	goBin, err := exec.LookPath("go")
	if err != nil {
		t.Skipf("no go on PATH: %v", err)
	}
	module, err := filepath.Abs(".")
	if err != nil {
		t.Fatal(err)
	}
	env := append(os.Environ(), "GOFLAGS=-mod=no-such-mode", "SWEEP_FIXTURE_TINY=1")
	pkg, err := tinyPackage()
	if err != nil {
		t.Fatal(err)
	}
	return GoTest{Go: goBin, Dir: module, Package: "./testdata/tiny", Env: env, Scrub: []string{"SWEEP_FIXTURE_"}, Timeout: 2 * time.Minute, ImportPath: pkg[0], Name: pkg[1]},
		filepath.Join(module, "testdata", "tiny")
}

// tinyPackage is testdata/tiny's import path and name, asked of go list once
// per test binary.
var tinyPackage = sync.OnceValues(func() ([2]string, error) {
	goBin, err := exec.LookPath("go")
	if err != nil {
		return [2]string{}, err
	}
	importPath, name, err := goPackageOf(goBin, ".", "./testdata/tiny", childEnvironment(os.Environ(), nil))
	return [2]string{importPath, name}, err
})

// tinyMutant is the mutant of testdata/tiny with that key.
func tinyMutant(t *testing.T, dir string, key Key) Mutant {
	t.Helper()
	files, err := SourceFiles(dir)
	if err != nil {
		t.Fatal(err)
	}
	mutants, err := Mutants(files)
	if err != nil {
		t.Fatal(err)
	}
	for _, m := range mutants {
		if m.Key == key {
			return m
		}
	}
	t.Fatalf("no mutant %+v among %+v", key, mutants)
	return Mutant{}
}

// judge runs the adapter and judges the run.
func judge(t *testing.T, runner GoTest, replace map[string][]byte) Outcome {
	t.Helper()
	res, err := runner.Run(context.Background(), replace)
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	events, err := ParseEvents(res.Stream)
	if err != nil {
		t.Fatalf("ParseEvents: %v\nstderr: %s", err, res.Stderr)
	}
	outcome, err := Verdict(events, res.ExitCode)
	if err != nil {
		t.Fatalf("Verdict: %v\nstream: %s\nstderr: %s", err, res.Stream, res.Stderr)
	}
	return outcome
}

func TestGoTestRunsTheUnchangedPackageInAStrippedEnvironment(t *testing.T) {
	// given the real adapter told to scrub SWEEP_FIXTURE_*, and a shell whose
	// GOFLAGS and SWEEP_FIXTURE_TINY would each fail the run if they reached it
	runner, _ := tinyRunner(t)

	// when it runs the package as it is
	got := judge(t, runner, nil)

	// then every test passes
	if got != Survived {
		t.Errorf("the unchanged package %v, want %v", got, Survived)
	}
}

func TestGoTestReadsTheMutantThroughTheOverlay(t *testing.T) {
	// given Positive's > turned into >=, which TestPositive catches at 0
	runner, dir := tinyRunner(t)
	m := tinyMutant(t, dir, key("tiny.go", "Positive", "n > 0", "> -> >="))

	// when the adapter runs it
	got := judge(t, runner, map[string][]byte{filepath.Join(dir, m.File): m.Mutated()})

	// then the tests saw the mutant, not the file on disk
	if got != Caught {
		t.Errorf("the mutant %v, want %v", got, Caught)
	}
}

func TestGoTestLetsTheTestsJudgeAMutantVetWouldRefuse(t *testing.T) {
	// given OneOrTwo's || turned into &&, which vet calls "suspect and"
	runner, dir := tinyRunner(t)
	m := tinyMutant(t, dir, key("tiny.go", "OneOrTwo", "x == 1 || x == 2", "|| -> &&"))

	// when the adapter runs it
	got := judge(t, runner, map[string][]byte{filepath.Join(dir, m.File): m.Mutated()})

	// then the tests judge it (vet is off), rather than the build failing
	if got != Caught {
		t.Errorf("the mutant %v, want %v", got, Caught)
	}
}

func TestGoTestCompilesAndJudgesATimeBeforeBoundaryMutant(t *testing.T) {
	// given Expired's !now.Before(deadline) turned into !!now.After(deadline),
	// which TestExpired catches at now == deadline
	runner, dir := tinyRunner(t)
	m := tinyMutant(t, dir, key("tiny.go", "Expired", "now.Before(deadline)", "Before -> !After"))

	// when the adapter runs it
	got := judge(t, runner, map[string][]byte{filepath.Join(dir, m.File): m.Mutated()})

	// then it compiles and the boundary test catches it
	if got != Caught {
		t.Errorf("the mutant %v, want %v", got, Caught)
	}
}

func TestGoTestStopsARunAtItsTimeoutAndTheVerdictSeesIt(t *testing.T) {
	// given a mutant of testdata/tiny that never returns, and a 1s limit
	runner, dir := tinyRunner(t)
	runner.Timeout = time.Second
	looping := []byte("package tiny\n\nimport \"time\"\n\nfunc Positive(n int) bool {\n\tfor {\n\t}\n}\n\nfunc OneOrTwo(x int) bool { return x == 1 || x == 2 }\n\nfunc Expired(now, deadline time.Time) bool { return !now.Before(deadline) }\n")

	// when the adapter runs it
	res, err := runner.Run(context.Background(), map[string][]byte{filepath.Join(dir, "tiny.go"): looping})
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	events, err := ParseEvents(res.Stream)
	if err != nil {
		t.Fatalf("ParseEvents: %v", err)
	}

	// then go test stopped it, and what this Go prints is what TimedOut reads
	if got, err := Verdict(events, res.ExitCode); err != nil || got != Caught {
		t.Fatalf("verdict %v, %v, want %v", got, err, Caught)
	}
	if !TimedOut(events, time.Second) {
		t.Errorf("the run is not seen as timed out:\n%s", res.Stream)
	}
}

func TestGoTestReportsARunTheSweepStopped(t *testing.T) {
	// given a mutant of testdata/tiny whose test sleeps (killing go test leaves
	// its test binary until -timeout, and a sleep costs no CPU meanwhile), and
	// a sweep that stops once the run has started
	runner, dir := tinyRunner(t)
	runner.Timeout = 5 * time.Second
	sleeping := []byte("package tiny\n\nimport \"time\"\n\nfunc Positive(n int) bool {\n\ttime.Sleep(time.Minute)\n\treturn n > 0\n}\n\nfunc OneOrTwo(x int) bool { return x == 1 || x == 2 }\n\nfunc Expired(now, deadline time.Time) bool { return !now.Before(deadline) }\n")
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	time.AfterFunc(500*time.Millisecond, cancel)

	// when the adapter runs it
	_, err := runner.Run(ctx, map[string][]byte{filepath.Join(dir, "tiny.go"): sleeping})

	// then the run says the sweep stopped it, so no verdict reads a run cut short
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("Run: %v, want context.Canceled", err)
	}
}

func TestGoTestRefusesToRunWithoutATimeout(t *testing.T) {
	// given an adapter nobody gave a timeout
	runner, _ := tinyRunner(t)
	runner.Timeout = 0

	// when it is asked to run
	_, err := runner.Run(context.Background(), nil)

	// then it refuses: go test reads a zero timeout as no timeout at all
	if err == nil || !strings.Contains(err.Error(), "no timeout") {
		t.Errorf("Run: %v, want a refusal", err)
	}
}

func TestGoTestPassesOnAKnobNobodyAskedItToScrub(t *testing.T) {
	// given the same shell, and an adapter with no prefix to scrub
	runner, _ := tinyRunner(t)
	runner.Scrub = nil

	// when it runs the package as it is
	got := judge(t, runner, nil)

	// then the knob reaches the tests, and the one that watches for it fails
	if got != Caught {
		t.Errorf("the unchanged package %v, want %v", got, Caught)
	}
}

func TestChildEnvironmentDropsGOFLAGSAndEveryVariableWithAScrubbedPrefix(t *testing.T) {
	env := []string{
		"PATH=/bin",
		"GOFLAGS=-tags=x",
		"CI_SIM_SEED=7",
		"SIM_TRACES=/t",
		"SIMULATOR=kept",
		"GOFLAGSX=kept",
		"HOME=/h",
	}

	got := childEnvironment(env, []string{"CI_SIM_", "SIM_"})

	want := []string{"PATH=/bin", "SIMULATOR=kept", "GOFLAGSX=kept", "HOME=/h"}
	if !slices.Equal(got, want) {
		t.Errorf("got %q, want %q", got, want)
	}
}

func TestChildEnvironmentDropsOnlyGOFLAGSAndGOGCWithNoPrefix(t *testing.T) {
	env := []string{"PATH=/bin", "GOFLAGS=-tags=x", "GOGC=off", "CI_SIM_SEED=7"}

	got := childEnvironment(env, nil)

	want := []string{"PATH=/bin", "CI_SIM_SEED=7"}
	if !slices.Equal(got, want) {
		t.Errorf("got %q, want %q", got, want)
	}
}

func TestGoTestKeepsAtMostItsOutputCapOfARun(t *testing.T) {
	t.Parallel()
	// given the real adapter with a cap far below what a run writes
	runner, _ := tinyRunner(t)
	runner.OutputCap = 512

	// when the unchanged package runs
	res, err := runner.Run(context.Background(), nil)
	if err != nil {
		t.Fatalf("Run: %v", err)
	}

	// then only the first 512 bytes of its stream are kept, and the run says
	// it was cut
	if !res.OutputCut || len(res.Stream) != 512 {
		t.Fatalf("OutputCut %v with %d bytes of stream, want cut at 512", res.OutputCut, len(res.Stream))
	}
}
