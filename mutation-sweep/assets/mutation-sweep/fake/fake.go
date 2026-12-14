// Package fake holds an in-memory version of the sweep's TestRunner port.
// Tests use it; the binary never links this package (TestTheBinaryLinksNoFake
// in main_test.go).
package fake

import (
	"context"
	"maps"

	"github.com/hironow/skills/mutation-sweep/assets/mutation-sweep/testrun"
)

// Runner answers a run of the unchanged package (no replacement) with
// Baseline. It answers the runs with a replacement, in order, with Mutants,
// and with Rest once Mutants is used up. Err, when set, fails every run.
// Replaced records each run's replacements, in order, the unchanged runs as
// nil.
type Runner struct {
	Baseline testrun.Result
	Mutants  []testrun.Result
	Rest     testrun.Result
	Err      error
	Replaced []map[string][]byte
	answered int
}

func (r *Runner) Run(_ context.Context, replace map[string][]byte) (testrun.Result, error) {
	if len(replace) == 0 {
		r.Replaced = append(r.Replaced, nil)
	} else {
		r.Replaced = append(r.Replaced, maps.Clone(replace))
	}
	if r.Err != nil {
		return testrun.Result{}, r.Err
	}
	if len(replace) == 0 {
		return r.Baseline, nil
	}
	defer func() { r.answered++ }()
	if r.answered < len(r.Mutants) {
		return r.Mutants[r.answered], nil
	}
	return r.Rest, nil
}
