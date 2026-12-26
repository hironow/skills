package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/hironow/skills/mutation-sweep/assets/mutation-sweep/sweepcore"
	"github.com/hironow/skills/mutation-sweep/assets/mutation-sweep/testrun"
)

const (
	exitOK        = 0
	exitProblems  = 1
	exitToolError = 2
)

// TestRunner runs the package's tests once. replace maps a file's absolute
// path to the bytes the run reads instead of the file on disk; with none, the
// package runs as it is. A run whose tests fail is a result, not an error.
type TestRunner interface {
	Run(ctx context.Context, replace map[string][]byte) (testrun.Result, error)
}

// Sweep is the imperative shell: it runs the baseline and every mutant through
// Runner, judges each run with Lang's pure core, and holds the survivors to the
// list. PackageDir is the absolute directory of the target; Out gets the
// report. Workers is how many mutants are judged at once; below 2, one at a
// time. Each run is isolated, so they share nothing. The report does not depend
// on it: mutants are reported in source order. Limit is the timeout Runner
// gives each run; the report names the mutants caught only by it. Zero means
// the runner has none to report. Base, when not empty, is the target as it was:
// the sweep then covers only what changed since (ChangedSince). Shard limits
// the sweep to one part of those mutants and of the list; the zero Shard
// sweeps them all.
type Sweep struct {
	Lang       Language
	Runner     TestRunner
	PackageDir string
	Out        io.Writer
	Workers    int
	Limit      time.Duration
	Base       []SourceFile
	Shard      Shard
}

// judged is one mutant's verdict and the limit that gave it ("timeout", or a
// limit sweepcore.Overrun names; "" when a check did), or why the mutant
// could not be judged.
type judged struct {
	outcome Outcome
	by      string
	err     error
}

// Run sweeps files and returns the exit code: exitToolError when a run could
// not be judged (the baseline included), exitProblems when the survivors and
// the list disagree, when there was no mutant, or when no mutant was caught --
// a sweep that checked nothing must not pass -- and exitOK otherwise. A sweep
// since a Base may have nothing to judge, or only survivors that are listed.
func (s Sweep) Run(ctx context.Context, files []SourceFile, expected []Expected) int {
	mutants, err := s.Lang.Mutants(files)
	if err != nil {
		s.printf("mutation-sweep: %v\n", err)
		return exitToolError
	}
	keep := func(in func(Key) bool) {
		mutants = slices.DeleteFunc(mutants, func(m Mutant) bool { return !in(m.Key) })
		expected = slices.DeleteFunc(slices.Clone(expected), func(e Expected) bool { return !in(e.Key) })
	}
	since := len(s.Base) > 0
	if since {
		changed, err := ChangedSince(s.Lang.TextOf, s.Base, files, mutants)
		if err != nil {
			s.printf("mutation-sweep: %v\n", err)
			return exitToolError
		}
		total := len(mutants)
		keep(changed)
		s.printf("mutation sweep: %d of %d mutants are in code that changed since the base\n", len(mutants), total)
	}
	if s.Shard == (Shard{}) {
		s.printf("mutation sweep: %d mutants in %d files\n", len(mutants), len(files))
	} else {
		total := len(mutants)
		keep(s.Shard.Members(mutants))
		s.printf("mutation sweep: shard %s: %d of %d mutants in %d files\n", s.Shard, len(mutants), total, len(files))
	}

	if since && len(mutants) == 0 && len(expected) == 0 {
		s.printf("mutation sweep: nothing to judge\n")
		return exitOK
	}

	if err := s.baseline(ctx); err != nil {
		s.printf("mutation-sweep: TOOL ERROR: %v\n", err)
		return exitToolError
	}

	all := make([]Key, 0, len(mutants))
	var survived []Key
	where := map[Key][]string{}
	caught := 0
	by := map[string]int{}
	verdicts := s.judgeTogether(ctx, mutants)
	for i, m := range mutants {
		at := fmt.Sprintf("%s:%d", m.File, m.Line)
		all = append(all, m.Key)
		where[m.Key] = append(where[m.Key], at)
		var v judged
		if verdicts == nil {
			v = s.judge(ctx, m)
		} else {
			v = verdicts[i]
		}
		if v.err != nil {
			s.printf("mutation-sweep: TOOL ERROR at %s (%s, %s in %q): %v\n", at, m.Decl, m.Operator, m.Expr, v.err)
			return exitToolError
		}
		if v.outcome == Caught {
			caught++
			if v.by != "" {
				by[v.by]++
				s.printf("%-10s%s  %s\n", v.by, at, line(m.Key))
			}
			continue
		}
		survived = append(survived, m.Key)
		s.printf("survived  %s  %s\n", at, line(m.Key))
	}

	problems := Compare(all, survived, expected)
	for _, p := range problems {
		s.printf("PROBLEM: %s %s", line(p.Key), p.Kind)
		if p.Kind == CountMismatch {
			s.printf(" (listed %d, survived %d)", p.Listed, p.Survived)
		}
		if sites := where[p.Key]; len(sites) > 0 {
			s.printf(" [%s]", strings.Join(sites, ", "))
		}
		s.printf("\n")
	}
	limits := []string{fmt.Sprintf("%d by timeout", by["timeout"])}
	for _, kind := range []string{"memory", "output"} {
		if n := by[kind]; n > 0 {
			limits = append(limits, fmt.Sprintf("%d by %s", n, kind))
		}
	}
	s.printf("mutants %d, caught %d (%s), survived %d (listed %d), problems %d\n",
		len(mutants), caught, strings.Join(limits, ", "), len(survived), len(expected), len(problems))

	switch {
	case !since && len(mutants) == 0:
		s.printf("mutation-sweep: FAILED: no mutant at all, so nothing was checked\n")
		return exitProblems
	case !since && caught == 0:
		s.printf("mutation-sweep: FAILED: the tests caught no mutant\n")
		return exitProblems
	case len(problems) > 0:
		s.printf("mutation-sweep: FAILED: the survivors and the list disagree; " +
			"a new survivor needs a test that catches it, or an entry with its reason\n")
		return exitProblems
	}
	return exitOK
}

// judgeTogether judges every mutant with Workers runs in flight and returns the
// verdicts in the mutants' order. It returns nil with fewer than two workers:
// the caller then judges one at a time and stops at the first tool error. A
// tool error stops the runs not yet started; the caller reports the first one
// in source order, and a run cut short by that stop never hides the cause.
func (s Sweep) judgeTogether(ctx context.Context, mutants []Mutant) []judged {
	if s.Workers < 2 {
		return nil
	}
	ctx, stop := context.WithCancel(ctx)
	defer stop()
	verdicts := make([]judged, len(mutants))
	next := make(chan int)
	var wg sync.WaitGroup
	for range s.Workers {
		wg.Go(func() {
			for i := range next {
				verdicts[i] = s.judge(ctx, mutants[i])
				if verdicts[i].err != nil {
					stop()
				}
			}
		})
	}
	for i := range mutants {
		next <- i
	}
	close(next)
	wg.Wait()

	// A stopped run reports the cancellation; show the error that caused it.
	var cause error
	for _, v := range verdicts {
		if v.err != nil && !errors.Is(v.err, context.Canceled) {
			cause = v.err
			break
		}
	}
	if cause != nil {
		for i := range verdicts {
			if errors.Is(verdicts[i].err, context.Canceled) {
				verdicts[i].err = nil
				verdicts[i].outcome = Caught
			}
		}
	}
	return verdicts
}

// baseline runs the unchanged target; it must pass with at least one test.
func (s Sweep) baseline(ctx context.Context) error {
	res, err := s.Runner.Run(ctx, nil)
	if err != nil {
		return err
	}
	if err := sweepcore.CheckBaseline(res); err != nil {
		return withStderr(err, res)
	}
	if err := s.Lang.Baseline(res); err != nil {
		return withStderr(err, res)
	}
	return nil
}

// judge runs one mutant and judges the run.
func (s Sweep) judge(ctx context.Context, m Mutant) judged {
	path := filepath.Join(s.PackageDir, m.File)
	res, err := s.Runner.Run(ctx, map[string][]byte{path: m.Mutated()})
	if err != nil {
		return judged{err: err}
	}
	limit, err := sweepcore.Overrun(res)
	switch {
	case err != nil:
		return judged{err: withStderr(err, res)}
	case limit != "":
		return judged{outcome: Caught, by: limit}
	}
	outcome, timedOut, err := s.Lang.Judge(res, s.Limit)
	if err != nil {
		return judged{err: withStderr(err, res)}
	}
	if timedOut {
		return judged{outcome: outcome, by: "timeout"}
	}
	return judged{outcome: outcome}
}

func (s Sweep) printf(format string, args ...any) {
	_, _ = fmt.Fprintf(s.Out, format, args...)
}

// line is a key as the survivor list writes it, without the reason.
func line(k Key) string {
	return strings.Join([]string{k.File, k.Decl, k.Expr, k.Operator}, "\t")
}

// withStderr adds what the test runner wrote to stderr, if anything, to err.
func withStderr(err error, res testrun.Result) error {
	if len(res.Stderr) == 0 {
		return err
	}
	return fmt.Errorf("%w\ntest runner's stderr:\n%s", err, res.Stderr)
}
