package main

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/hironow/skills/mutation-sweep/assets/mutation-sweep/fake"
	"github.com/hironow/skills/mutation-sweep/assets/mutation-sweep/testrun"
)

// twoSites is a package file with two mutants: Equal's == and Less's <.
var twoSites = []SourceFile{{
	Name: "p.go",
	Src:  []byte("package p\n\nfunc Equal(a, b int) bool { return a == b }\n\nfunc Less(a, b int) bool { return a < b }\n"),
}}

func key(file, decl, expr, op string) Key {
	return Key{File: file, Decl: decl, Expr: expr, Operator: op}
}

var (
	equalKey = key("p.go", "Equal", "a == b", "== -> !=")
	lessKey  = key("p.go", "Less", "a < b", "< -> <=")
)

// result is a captured stream with the exit code go test gave it.
func result(t *testing.T, name string, exit int) testrun.Result {
	t.Helper()
	return testrun.Result{Stream: stream(t, name), ExitCode: exit}
}

// sweepWith runs a sweep of files against runner and returns its exit code
// and what it printed.
func sweepWith(t *testing.T, runner TestRunner, files []SourceFile, expected []Expected) (int, string) {
	t.Helper()
	var out bytes.Buffer
	s := Sweep{Lang: GoLanguage(), Runner: runner, PackageDir: "/pkg", Out: &out}
	code := s.Run(context.Background(), files, expected)
	return code, out.String()
}

func TestSweepPassesWhenEverySurvivorIsListed(t *testing.T) {
	// given the tests catch Equal's mutant and not Less's, and the list names
	// Less's
	runner := &fake.Runner{
		Baseline: result(t, "pass", 0),
		Mutants:  []testrun.Result{result(t, "failing-test", 1), result(t, "pass", 0)},
	}
	listed := []Expected{{Key: lessKey, Reason: "equivalent"}}

	// when the sweep runs
	code, out := sweepWith(t, runner, twoSites, listed)

	// then it passes, having run the baseline and each mutant once, each
	// mutant as its whole file under the package directory
	if code != exitOK {
		t.Fatalf("exit %d, want %d:\n%s", code, exitOK, out)
	}
	if len(runner.Replaced) != 3 || runner.Replaced[0] != nil {
		t.Fatalf("runs %v, want the baseline then two mutants", runner.Replaced)
	}
	mutated := runner.Replaced[1][filepath.Join("/pkg", "p.go")]
	if !strings.Contains(string(mutated), "a != b") {
		t.Errorf("the first mutant's file is %q, want Equal's == flipped", mutated)
	}
	if !strings.Contains(out, "mutants 2, caught 1 (0 by timeout), survived 1 (listed 1), problems 0") {
		t.Errorf("the summary is missing:\n%s", out)
	}
}

func TestSweepReportsTheMutantsCaughtOnlyByTheTimeout(t *testing.T) {
	// given Equal's mutant runs into the 2s limit and Less's fails a check
	runner := &fake.Runner{
		Baseline: result(t, "pass", 0),
		Mutants:  []testrun.Result{result(t, "timeout", 1), result(t, "failing-test", 1)},
	}
	var out bytes.Buffer
	s := Sweep{Lang: GoLanguage(), Runner: runner, PackageDir: "/pkg", Out: &out, Limit: 2 * time.Second}

	// when the sweep runs
	code := s.Run(context.Background(), twoSites, nil)

	// then both are caught and the gate passes, and the report names the one
	// no check failed for
	if code != exitOK {
		t.Fatalf("exit %d, want %d:\n%s", code, exitOK, out.String())
	}
	if !strings.Contains(out.String(), "timeout   p.go:3  "+line(equalKey)+"\n") {
		t.Errorf("the timed-out mutant is not named:\n%s", out.String())
	}
	if strings.Contains(out.String(), "p.go:5") {
		t.Errorf("the mutant a check caught is reported:\n%s", out.String())
	}
	if !strings.Contains(out.String(), "mutants 2, caught 2 (1 by timeout), survived 0 (listed 0), problems 0") {
		t.Errorf("the summary is missing:\n%s", out.String())
	}
}

func TestSweepCatchesAMutantWhoseRunWritesPastTheOutputCap(t *testing.T) {
	// given Equal's mutant writes more output than the sweep keeps, so its
	// stream is cut short, and Less's fails a check
	runner := &fake.Runner{
		Baseline: result(t, "pass", 0),
		Mutants:  []testrun.Result{{OutputCut: true, ExitCode: 1}, result(t, "failing-test", 1)},
	}

	// when the sweep runs
	code, out := sweepWith(t, runner, twoSites, nil)

	// then the cut run is caught without reading its stream, and the report
	// names it apart from the mutants a check caught
	if code != exitOK {
		t.Fatalf("exit %d, want %d:\n%s", code, exitOK, out)
	}
	if !strings.Contains(out, "output    p.go:3  "+line(equalKey)+"\n") {
		t.Errorf("the mutant cut at the output cap is not named:\n%s", out)
	}
	if !strings.Contains(out, "mutants 2, caught 2 (0 by timeout, 1 by output), survived 0 (listed 0), problems 0") {
		t.Errorf("the summary is missing:\n%s", out)
	}
}

func TestSweepCatchesAMutantWhoseRunItsWatcherStoppedAtTheMemoryCap(t *testing.T) {
	// given Equal's mutant makes the tests pass the memory cap, so the
	// watcher stops them, and Less's mutant writes past the output cap
	stopped := testrun.Result{Mark: []byte("half 1073741900 2147483648\nexceeded 2147490000 2147483648\n"), ExitCode: 3}
	runner := &fake.Runner{
		Baseline: result(t, "pass", 0),
		Mutants:  []testrun.Result{stopped, {OutputCut: true, ExitCode: 1}},
	}

	// when the sweep runs
	code, out := sweepWith(t, runner, twoSites, nil)

	// then both are caught, each named by the limit it went past
	if code != exitOK {
		t.Fatalf("exit %d, want %d:\n%s", code, exitOK, out)
	}
	if !strings.Contains(out, "memory    p.go:3  "+line(equalKey)+"\n") || !strings.Contains(out, "output    p.go:5  "+line(lessKey)+"\n") {
		t.Errorf("the mutants are not named by their limits:\n%s", out)
	}
	if !strings.Contains(out, "mutants 2, caught 2 (0 by timeout, 1 by memory, 1 by output), survived 0 (listed 0), problems 0") {
		t.Errorf("the summary is missing:\n%s", out)
	}
}

func TestSweepStopsAtAMutantRunItCannotJudgeForItsMark(t *testing.T) {
	// given a mutant run whose mark says pytest-xdist would split it
	runner := &fake.Runner{
		Baseline: result(t, "pass", 0),
		Rest:     testrun.Result{Mark: []byte("xdist 4\n"), ExitCode: 3},
	}

	// when the sweep runs
	code, out := sweepWith(t, runner, twoSites, nil)

	// then it is a tool error that says what to do
	if code != exitToolError || !strings.Contains(out, "PYTEST_ADDOPTS='-n 0'") {
		t.Fatalf("exit %d, want %d with the advice:\n%s", code, exitToolError, out)
	}
}

func TestSweepStopsWhenTheBaselineWritesPastTheOutputCap(t *testing.T) {
	// given the unchanged tests pass but write more output than the sweep keeps
	cut := result(t, "pass", 0)
	cut.OutputCut = true
	runner := &fake.Runner{Baseline: cut, Rest: result(t, "failing-test", 1)}

	// when the sweep runs
	code, out := sweepWith(t, runner, twoSites, nil)

	// then no mutant is judged against a baseline it could not read whole
	if code != exitToolError {
		t.Fatalf("exit %d, want %d:\n%s", code, exitToolError, out)
	}
	if !strings.Contains(out, "TOOL ERROR: the unchanged tests wrote more than the 64 MiB of output") {
		t.Errorf("the reason is missing:\n%s", out)
	}
	if len(runner.Replaced) != 1 {
		t.Errorf("%d runs, want the baseline only", len(runner.Replaced))
	}
}

func TestSweepFailsOnAnUnlistedSurvivor(t *testing.T) {
	// given both mutants survive and the list names one
	runner := &fake.Runner{Baseline: result(t, "pass", 0), Rest: result(t, "pass", 0)}
	listed := []Expected{{Key: equalKey, Reason: "equivalent"}}

	// when the sweep runs
	code, out := sweepWith(t, runner, twoSites, listed)

	// then it fails and names the one nobody listed, with its line
	if code != exitProblems {
		t.Fatalf("exit %d, want %d:\n%s", code, exitProblems, out)
	}
	if !strings.Contains(out, "p.go:5") || !strings.Contains(out, "a < b") {
		t.Errorf("the unlisted survivor is not named:\n%s", out)
	}
	if strings.Contains(out, "is not listed (listed") {
		t.Errorf("an unlisted survivor carries counts, which only a count mismatch has:\n%s", out)
	}
}

func TestSweepReportsTheCountsOfAKeyThatSurvivesLessOftenThanListed(t *testing.T) {
	// given the same expression twice in one declaration, listed twice, and
	// the tests catch one of the two
	twins := []SourceFile{{
		Name: "p.go",
		Src:  []byte("package p\n\nfunc Twice(a, b int) bool { return a == b || a == b }\n"),
	}}
	k := key("p.go", "Twice", "a == b", "== -> !=")
	runner := &fake.Runner{
		Baseline: result(t, "pass", 0),
		Mutants:  []testrun.Result{result(t, "failing-test", 1), result(t, "pass", 0), result(t, "failing-test", 1)},
	}
	listed := []Expected{{Key: k, Reason: "r"}, {Key: k, Reason: "r"}}

	// when the sweep runs
	code, out := sweepWith(t, runner, twins, listed)

	// then it fails and gives both counts and both sites
	if code != exitProblems {
		t.Fatalf("exit %d, want %d:\n%s", code, exitProblems, out)
	}
	if !strings.Contains(out, "survives a different number of times than it is listed (listed 2, survived 1) [p.go:3, p.go:3]\n") {
		t.Errorf("the count mismatch is not reported with its counts:\n%s", out)
	}
}

func TestSweepReportsAListedKeyThatNoMutantHasWithoutASite(t *testing.T) {
	// given the list names a mutant the package does not have
	runner := &fake.Runner{Baseline: result(t, "pass", 0), Rest: result(t, "failing-test", 1)}
	gone := key("p.go", "Removed", "x > y", "> -> >=")

	// when the sweep runs
	code, out := sweepWith(t, runner, twoSites, []Expected{{Key: gone, Reason: "r"}})

	// then it fails, and the line ends at the problem: there is no site to show
	if code != exitProblems {
		t.Fatalf("exit %d, want %d:\n%s", code, exitProblems, out)
	}
	if !strings.Contains(out, "is listed but no such mutant exists\n") {
		t.Errorf("the stale entry is not reported cleanly:\n%s", out)
	}
}

func TestSweepShowsWhatGoTestWroteToStderrOnlyWhenItWroteSomething(t *testing.T) {
	// given a baseline that fails, once with stderr and once without
	loud := result(t, "failing-test", 1)
	loud.Stderr = []byte("go: updates to go.mod needed\n")

	_, withStderr := sweepWith(t, &fake.Runner{Baseline: loud}, twoSites, nil)
	_, without := sweepWith(t, &fake.Runner{Baseline: result(t, "failing-test", 1)}, twoSites, nil)

	// then only the first report carries it
	if !strings.Contains(withStderr, "test runner's stderr:\ngo: updates to go.mod needed") {
		t.Errorf("stderr is missing:\n%s", withStderr)
	}
	if strings.Contains(without, "test runner's stderr") {
		t.Errorf("an empty stderr is reported:\n%s", without)
	}
}

func TestSweepIsAToolErrorWhenTheBaselineFails(t *testing.T) {
	runner := &fake.Runner{Baseline: result(t, "failing-test", 1), Rest: result(t, "failing-test", 1)}

	code, out := sweepWith(t, runner, twoSites, nil)

	if code != exitToolError {
		t.Fatalf("exit %d, want %d:\n%s", code, exitToolError, out)
	}
	if len(runner.Replaced) != 1 {
		t.Errorf("ran %d times; nothing should run after a failing baseline", len(runner.Replaced))
	}
}

func TestSweepIsAToolErrorWhenAMutantDoesNotBuild(t *testing.T) {
	runner := &fake.Runner{Baseline: result(t, "pass", 0), Rest: result(t, "compile-error", 1)}

	code, out := sweepWith(t, runner, twoSites, nil)

	if code != exitToolError {
		t.Fatalf("exit %d, want %d:\n%s", code, exitToolError, out)
	}
	if !strings.Contains(out, "p.go:3") {
		t.Errorf("the mutant that did not build is not named:\n%s", out)
	}
}

func TestSweepIsAToolErrorWhenTheRunnerFails(t *testing.T) {
	runner := &fake.Runner{Err: errors.New("go: not found")}

	code, out := sweepWith(t, runner, twoSites, nil)

	if code != exitToolError {
		t.Fatalf("exit %d, want %d:\n%s", code, exitToolError, out)
	}
}

func TestSweepFailsWithNoMutants(t *testing.T) {
	// given a package with no operator the sweep flips, and nothing listed
	runner := &fake.Runner{Baseline: result(t, "pass", 0)}
	files := []SourceFile{{Name: "p.go", Src: []byte("package p\n\nfunc F() int { return 1 }\n")}}

	// when the sweep runs
	code, out := sweepWith(t, runner, files, nil)

	// then it fails: a sweep that checked nothing is not a pass
	if code != exitProblems {
		t.Fatalf("exit %d, want %d:\n%s", code, exitProblems, out)
	}
}

func TestSweepFailsWhenNoMutantIsCaught(t *testing.T) {
	// given every mutant survives and the list names them all
	runner := &fake.Runner{Baseline: result(t, "pass", 0), Rest: result(t, "pass", 0)}
	listed := []Expected{{Key: equalKey, Reason: "r"}, {Key: lessKey, Reason: "r"}}

	// when the sweep runs
	code, out := sweepWith(t, runner, twoSites, listed)

	// then it fails even though the list matches: tests that catch nothing
	// are not tests the sweep can vouch for
	if code != exitProblems {
		t.Fatalf("exit %d, want %d:\n%s", code, exitProblems, out)
	}
}

// byContent judges a mutant by what its file says, so the answer does not
// depend on the order the runs arrive in. It holds every mutant run until
// `together` of them are in flight at once, and records the most it saw.
type byContent struct {
	t        *testing.T
	together int

	mu       sync.Mutex
	inFlight int
	most     int
	gate     chan struct{}
	open     sync.Once
}

func (r *byContent) Run(ctx context.Context, replace map[string][]byte) (testrun.Result, error) {
	if len(replace) == 0 {
		return result(r.t, "pass", 0), nil
	}
	r.mu.Lock()
	r.inFlight++
	r.most = max(r.most, r.inFlight)
	if r.inFlight == r.together {
		r.open.Do(func() { close(r.gate) })
	}
	r.mu.Unlock()
	defer func() {
		r.mu.Lock()
		r.inFlight--
		r.mu.Unlock()
	}()
	select {
	case <-r.gate:
	case <-ctx.Done():
		return testrun.Result{}, ctx.Err()
	}
	for _, src := range replace {
		if strings.Contains(string(src), "a != b") {
			return result(r.t, "failing-test", 1), nil
		}
	}
	return result(r.t, "pass", 0), nil
}

func TestSweepWithWorkersJudgesMutantsTogetherAndReportsInSourceOrder(t *testing.T) {
	// given a sequential sweep's report of the two-site package
	sequential := &fake.Runner{
		Baseline: result(t, "pass", 0),
		Mutants:  []testrun.Result{result(t, "failing-test", 1), result(t, "pass", 0)},
	}
	wantCode, want := sweepWith(t, sequential, twoSites, nil)

	// when the same sweep runs with two workers, against a runner that answers
	// only once both mutants are in flight
	runner := &byContent{t: t, together: 2, gate: make(chan struct{})}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	var out bytes.Buffer
	s := Sweep{Lang: GoLanguage(), Runner: runner, PackageDir: "/pkg", Out: &out, Workers: 2}
	code := s.Run(ctx, twoSites, nil)

	// then both ran at once, never more than the workers allow, and the report
	// is the sequential one, line for line
	if runner.most != 2 {
		t.Fatalf("at most %d mutant(s) in flight, want 2:\n%s", runner.most, out.String())
	}
	if code != wantCode || out.String() != want {
		t.Errorf("exit %d and report\n%s\nwant exit %d and\n%s", code, out.String(), wantCode, want)
	}
}

func TestSweepWithWorkersNeverRunsMoreThanItsWorkers(t *testing.T) {
	// given four mutants and two workers
	four := []SourceFile{{
		Name: "p.go",
		Src:  []byte("package p\n\nfunc A(a, b int) bool { return a == b }\n\nfunc B(a, b int) bool { return a < b }\n\nfunc C(a, b int) bool { return a > b }\n\nfunc D(a, b int) bool { return a != b }\n"),
	}}
	runner := &byContent{t: t, together: 2, gate: make(chan struct{})}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	var out bytes.Buffer
	s := Sweep{Lang: GoLanguage(), Runner: runner, PackageDir: "/pkg", Out: &out, Workers: 2}

	// when the sweep runs
	s.Run(ctx, four, nil)

	// then no more than two were ever in flight
	if runner.most != 2 {
		t.Fatalf("at most %d mutant(s) in flight, want exactly 2:\n%s", runner.most, out.String())
	}
}

// failsOn answers like byContent's judge, and fails the run of any mutant
// whose file contains bad.
type failsOn struct {
	t   *testing.T
	bad string
}

func (r failsOn) Run(_ context.Context, replace map[string][]byte) (testrun.Result, error) {
	for _, src := range replace {
		if strings.Contains(string(src), r.bad) {
			return testrun.Result{}, errors.New("the runner broke")
		}
	}
	if len(replace) == 0 {
		return result(r.t, "pass", 0), nil
	}
	return result(r.t, "failing-test", 1), nil
}

func TestSweepWithWorkersNamesTheRunThatBrokeNotTheOnesItStopped(t *testing.T) {
	// given the runner breaks on Less's mutant, the second in source order
	var out bytes.Buffer
	s := Sweep{Lang: GoLanguage(), Runner: failsOn{t, "a <= b"}, PackageDir: "/pkg", Out: &out, Workers: 2}

	// when the sweep runs with two workers
	code := s.Run(context.Background(), twoSites, nil)

	// then it is a tool error that names that site and that cause
	if code != exitToolError {
		t.Fatalf("exit %d, want %d:\n%s", code, exitToolError, out.String())
	}
	if !strings.Contains(out.String(), "TOOL ERROR at p.go:5") || !strings.Contains(out.String(), "the runner broke") {
		t.Errorf("the report does not name the broken run:\n%s", out.String())
	}
	if strings.Contains(out.String(), "context canceled") {
		t.Errorf("the report blames a run the sweep itself stopped:\n%s", out.String())
	}
}

// stoppedOrBroken fails the run of any mutant whose file contains bad, and
// holds every other mutant's run until the sweep stops it, for at most five
// seconds: a run the sweep fails to stop says so instead of hanging the test
// until go test's timeout. started is closed when the first mutant's run
// begins.
type stoppedOrBroken struct {
	t       *testing.T
	bad     string
	started chan struct{}
	once    sync.Once
}

func (r *stoppedOrBroken) Run(ctx context.Context, replace map[string][]byte) (testrun.Result, error) {
	if len(replace) == 0 {
		return result(r.t, "pass", 0), nil
	}
	r.once.Do(func() { close(r.started) })
	for _, src := range replace {
		if r.bad != "" && strings.Contains(string(src), r.bad) {
			return testrun.Result{}, errors.New("the runner broke")
		}
	}
	select {
	case <-ctx.Done():
		return testrun.Result{}, ctx.Err()
	case <-time.After(5 * time.Second):
		return testrun.Result{}, errors.New("the sweep did not stop this run")
	}
}

func TestSweepWithWorkersNamesTheBrokenRunEvenAfterARunItStopped(t *testing.T) {
	// given Equal's run, first in source order, is still going when Less's
	// run breaks, so the sweep stops it
	runner := &stoppedOrBroken{t: t, bad: "a <= b", started: make(chan struct{})}
	var out bytes.Buffer
	s := Sweep{Lang: GoLanguage(), Runner: runner, PackageDir: "/pkg", Out: &out, Workers: 2}

	// when the sweep runs with two workers
	code := s.Run(context.Background(), twoSites, nil)

	// then the tool error names Less's site and cause, not the stopped run
	if code != exitToolError {
		t.Fatalf("exit %d, want %d:\n%s", code, exitToolError, out.String())
	}
	if !strings.Contains(out.String(), "TOOL ERROR at p.go:5") || !strings.Contains(out.String(), "the runner broke") {
		t.Errorf("the report does not name the broken run:\n%s", out.String())
	}
	if strings.Contains(out.String(), "context canceled") {
		t.Errorf("the report blames a run the sweep itself stopped:\n%s", out.String())
	}
}

func TestSweepWithWorkersIsAToolErrorWhenItIsStoppedFromOutside(t *testing.T) {
	// given runs that never finish, and a caller who gives up
	runner := &stoppedOrBroken{t: t, started: make(chan struct{})}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go func() {
		<-runner.started
		cancel()
	}()
	var out bytes.Buffer
	s := Sweep{Lang: GoLanguage(), Runner: runner, PackageDir: "/pkg", Out: &out, Workers: 2}

	// when the sweep runs with two workers
	code := s.Run(ctx, twoSites, nil)

	// then nothing was judged, and the sweep says so instead of calling the
	// stopped runs caught
	if code != exitToolError {
		t.Fatalf("exit %d, want %d:\n%s", code, exitToolError, out.String())
	}
	if !strings.Contains(out.String(), "context canceled") {
		t.Errorf("the report does not say the sweep was stopped:\n%s", out.String())
	}
}

// eightSites is a package file with a mutant site in each of eight functions.
var eightSites = []SourceFile{{
	Name: "p.go",
	Src: []byte("package p\n\n" +
		"func A(x int) bool { return x == 1 }\n\nfunc B(x int) bool { return x < 2 }\n\n" +
		"func C(x int) bool { return x > 3 }\n\nfunc D(x int) bool { return x != 4 }\n\n" +
		"func E(x int) bool { return x <= 5 }\n\nfunc F(x int) bool { return x >= 6 }\n\n" +
		"func G(x int) bool { return x == 7 }\n\nfunc H(x int) bool { return x < 8 }\n"),
}}

// checksOnly is a runner whose tests check these lines and no others: a
// mutant that changes one of them is caught, and every other one survives.
type checksOnly struct {
	t     *testing.T
	lines []string
}

func (r checksOnly) survives(src []byte) bool {
	for _, l := range r.lines {
		if !bytes.Contains(src, []byte(l)) {
			return false
		}
	}
	return true
}

func (r checksOnly) Run(_ context.Context, replace map[string][]byte) (testrun.Result, error) {
	for _, src := range replace {
		if !r.survives(src) {
			return result(r.t, "failing-test", 1), nil
		}
	}
	return result(r.t, "pass", 0), nil
}

// shardedFixture is eightSites under a runner that checks half the functions,
// with what each of the two shards should find. It stops the test when the
// fixture no longer gives both shards a caught mutant and a survivor.
func shardedFixture(t *testing.T) (checksOnly, []Expected, [3]struct{ mutants, caught int }) {
	t.Helper()
	runner := checksOnly{t: t, lines: []string{"return x == 1", "return x > 3", "return x <= 5", "return x == 7"}}
	mutants, err := GoLanguage().Mutants(eightSites)
	if err != nil {
		t.Fatal(err)
	}
	var listed []Expected
	var want [3]struct{ mutants, caught int }
	survivors := [3]int{}
	first := Shard{Index: 1, Count: 2}.Members(mutants)
	for _, m := range mutants {
		part := 2
		if first(m.Key) {
			part = 1
		}
		want[part].mutants++
		if runner.survives(m.Mutated()) {
			listed = append(listed, Expected{Key: m.Key, Reason: "r"})
			survivors[part]++
		} else {
			want[part].caught++
		}
	}
	for part := 1; part <= 2; part++ {
		if want[part].caught == 0 || survivors[part] == 0 {
			t.Fatalf("shard %d/2 has %d caught and %d surviving mutants; change the fixture so both shards have some of each", part, want[part].caught, survivors[part])
		}
	}
	return runner, listed, want
}

func sweepShard(t *testing.T, runner TestRunner, files []SourceFile, expected []Expected, shard Shard) (int, string) {
	t.Helper()
	var out bytes.Buffer
	s := Sweep{Lang: GoLanguage(), Runner: runner, PackageDir: "/pkg", Out: &out, Shard: shard}
	code := s.Run(context.Background(), files, expected)
	return code, out.String()
}

func TestShardedSweepsTogetherJudgeLikeTheWholeSweep(t *testing.T) {
	// given a package whose survivors are all listed
	runner, listed, want := shardedFixture(t)
	total := want[1].mutants + want[2].mutants

	// when the whole sweep runs, it passes
	if code, out := sweepShard(t, runner, eightSites, listed, Shard{}); code != exitOK {
		t.Fatalf("whole sweep: exit %d, want %d:\n%s", code, exitOK, out)
	}

	// then each shard passes too, sweeps only its own mutants, and holds them
	// to its own entries of the list
	for part := 1; part <= 2; part++ {
		code, out := sweepShard(t, runner, eightSites, listed, Shard{Index: part, Count: 2})
		if code != exitOK {
			t.Fatalf("shard %d/2: exit %d, want %d:\n%s", part, code, exitOK, out)
		}
		head := fmt.Sprintf("mutation sweep: shard %d/2: %d of %d mutants in 1 files\n", part, want[part].mutants, total)
		if !strings.HasPrefix(out, head) {
			t.Errorf("shard %d/2 report starts %q, want %q", part, out[:strings.IndexByte(out, '\n')+1], head)
		}
		summary := fmt.Sprintf("mutants %d, caught %d ", want[part].mutants, want[part].caught)
		if !strings.Contains(out, summary) {
			t.Errorf("shard %d/2 summary is not %q:\n%s", part, summary, out)
		}
	}
}

func TestShardedSweepFailsOnlyInTheShardOfAnUnlistedSurvivor(t *testing.T) {
	// given the list leaves out one survivor
	runner, listed, _ := shardedFixture(t)
	mutants, err := GoLanguage().Mutants(eightSites)
	if err != nil {
		t.Fatal(err)
	}
	missing := listed[0].Key
	own := 2
	if (Shard{Index: 1, Count: 2}).Members(mutants)(missing) {
		own = 1
	}

	// when each shard runs
	for part := 1; part <= 2; part++ {
		code, out := sweepShard(t, runner, eightSites, listed[1:], Shard{Index: part, Count: 2})

		// then only the survivor's own shard fails, and it names the survivor
		switch {
		case part == own && code != exitProblems:
			t.Errorf("shard %d/2 holds the unlisted survivor: exit %d, want %d:\n%s", part, code, exitProblems, out)
		case part == own && !strings.Contains(out, "PROBLEM: "+line(missing)+" survived and is not listed"):
			t.Errorf("shard %d/2 does not name the unlisted survivor:\n%s", part, out)
		case part != own && code != exitOK:
			t.Errorf("shard %d/2 does not hold the unlisted survivor: exit %d, want %d:\n%s", part, code, exitOK, out)
		}
	}
}

// changedSince is p.go as it was before a change of Less.
var changedSince = []SourceFile{{
	Name: "p.go",
	Src:  []byte("package p\n\nfunc Equal(a, b int) bool { return a == b }\n\nfunc Less(a, b int) bool { return a > b }\n"),
}}

func sweepSince(t *testing.T, runner TestRunner, base []SourceFile, expected []Expected, shard Shard) (int, string) {
	t.Helper()
	var out bytes.Buffer
	s := Sweep{Lang: GoLanguage(), Runner: runner, PackageDir: "/pkg", Out: &out, Base: base, Shard: shard}
	code := s.Run(context.Background(), twoSites, expected)
	return code, out.String()
}

func TestASweepSinceABaseJudgesOnlyWhatChanged(t *testing.T) {
	// given Less changed since the base, and the list names Equal's mutant, which this sweep does not judge
	runner := &fake.Runner{Baseline: result(t, "pass", 0), Mutants: []testrun.Result{result(t, "failing-test", 1)}}

	// when the sweep runs
	code, out := sweepSince(t, runner, changedSince, []Expected{{Key: equalKey, Reason: "r"}}, Shard{})

	// then it passes after the baseline and the mutant of Less, and says what it left out
	if code != exitOK {
		t.Fatalf("exit %d, want %d:\n%s", code, exitOK, out)
	}
	if len(runner.Replaced) != 2 || !strings.Contains(string(runner.Replaced[1][filepath.Join("/pkg", "p.go")]), "a <= b") {
		t.Errorf("runs %q, want the baseline and Less's mutant", runner.Replaced)
	}
	if !strings.HasPrefix(out, "mutation sweep: 1 of 2 mutants are in code that changed since the base\n") {
		t.Errorf("does not say what it left out:\n%s", out)
	}
	if !strings.Contains(out, "mutants 1, caught 1 (0 by timeout), survived 0 (listed 0), problems 0") {
		t.Errorf("the summary is missing:\n%s", out)
	}
}

func TestASweepSinceABaseHoldsItsSurvivorsToTheList(t *testing.T) {
	for _, tc := range []struct {
		name     string
		expected []Expected
		want     int
		says     string
	}{
		{"the list does not name it", nil, exitProblems, "FAILED: the survivors and the list disagree"},
		{"the list names it", []Expected{{Key: lessKey, Reason: "equivalent"}}, exitOK, "problems 0"},
	} {
		runner := &fake.Runner{Baseline: result(t, "pass", 0), Mutants: []testrun.Result{result(t, "pass", 0)}}
		if code, out := sweepSince(t, runner, changedSince, tc.expected, Shard{}); code != tc.want || !strings.Contains(out, tc.says) {
			t.Errorf("%s: exit %d, want %d:\n%s", tc.name, code, tc.want, out)
		}
	}
}

func TestASweepSinceTheSameSourcesRunsNothing(t *testing.T) {
	// given nothing changed: there is neither a mutant to judge nor an entry to check
	runner := &fake.Runner{}
	code, out := sweepSince(t, runner, twoSites, []Expected{{Key: lessKey, Reason: "equivalent"}}, Shard{})
	if code != exitOK || len(runner.Replaced) != 0 || !strings.Contains(out, "nothing to judge") {
		t.Errorf("exit %d after %d runs, want %d after none:\n%s", code, len(runner.Replaced), exitOK, out)
	}
}

func TestASweepSinceABaseNamesAnEntryThatNoMutantHas(t *testing.T) {
	// given nothing changed but the list, which names a condition that is not there
	gone := key("p.go", "Less", "a > b", "> -> >=")
	runner := &fake.Runner{Baseline: result(t, "pass", 0)}
	code, out := sweepSince(t, runner, twoSites, []Expected{{Key: gone, Reason: "r"}}, Shard{})
	if code != exitProblems || !strings.Contains(out, "PROBLEM: "+line(gone)+" is listed but no such mutant exists") || !strings.Contains(out, "FAILED: the survivors and the list disagree") {
		t.Errorf("exit %d, want %d and the entry:\n%s", code, exitProblems, out)
	}
}

func TestASweepSinceABaseSplitsOnlyWhatChanged(t *testing.T) {
	// given one changed mutant and two shards: one judges it, and the other has nothing to do
	runs := 0
	for part := 1; part <= 2; part++ {
		runner := &fake.Runner{Baseline: result(t, "pass", 0), Mutants: []testrun.Result{result(t, "failing-test", 1)}}
		code, out := sweepSince(t, runner, changedSince, nil, Shard{Index: part, Count: 2})
		if code != exitOK {
			t.Errorf("shard %d/2: exit %d, want %d:\n%s", part, code, exitOK, out)
		}
		runs += len(runner.Replaced)
	}
	if runs != 2 {
		t.Errorf("%d runs in both shards, want the baseline and the mutant in one of them", runs)
	}
}

func TestASweepSinceABaseItCannotReadIsAToolError(t *testing.T) {
	runner := &fake.Runner{}
	code, out := sweepSince(t, runner, []SourceFile{{Name: "p.go", Src: []byte("package")}}, nil, Shard{})
	if code != exitToolError || !strings.Contains(out, "base") || len(runner.Replaced) != 0 {
		t.Errorf("exit %d after %d runs, want %d after none:\n%s", code, len(runner.Replaced), exitToolError, out)
	}
}
