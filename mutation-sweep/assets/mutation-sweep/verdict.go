package main

import (
	"bytes"
	"errors"
	"fmt"
	"strings"
	"time"

	json "github.com/goccy/go-json"

	"github.com/hironow/skills/mutation-sweep/assets/mutation-sweep/testrun"
)

// GoLanguage returns the pure core specification for Go packages.
func GoLanguage() Language {
	return Language{
		Mutants: Mutants,
		TextOf:  DeclarationTexts,
		Baseline: func(res testrun.Result) error {
			events, err := ParseEvents(res.Stream)
			if err != nil {
				return err
			}
			return Baseline(events, res.ExitCode)
		},
		Judge: func(res testrun.Result, limit time.Duration) (Outcome, bool, error) {
			events, err := ParseEvents(res.Stream)
			if err != nil {
				return 0, false, err
			}
			outcome, err := Verdict(events, res.ExitCode)
			if err != nil {
				return 0, false, err
			}
			return outcome, outcome == Caught && TimedOut(events, limit), nil
		},
	}
}

// TestEvent is one line of `go test -json` (cmd/test2json).
type TestEvent struct {
	Action      string
	Package     string
	ImportPath  string
	Test        string
	Output      string
	FailedBuild string
	Elapsed     float64
}

// ParseEvents decodes a `go test -json` stream.
func ParseEvents(stream []byte) ([]TestEvent, error) {
	var events []TestEvent
	for i, line := range bytes.Split(stream, []byte("\n")) {
		if len(bytes.TrimSpace(line)) == 0 {
			continue
		}
		var e TestEvent
		if err := json.Unmarshal(line, &e); err != nil {
			return nil, fmt.Errorf("line %d of the go test stream is not an event: %w", i+1, err)
		}
		if e.Action == "" {
			return nil, fmt.Errorf("line %d of the go test stream has no Action: %s", i+1, line)
		}
		events = append(events, e)
	}
	return events, nil
}

// Verdict judges one run of the package's tests from its events and exit code.
func Verdict(events []TestEvent, exitCode int) (Outcome, error) {
	if len(events) == 0 {
		return 0, fmt.Errorf("go test wrote no events (exit %d)", exitCode)
	}
	var passed, failed, skipped bool
	var build strings.Builder
	for _, e := range events {
		switch e.Action {
		case "build-output":
			build.WriteString(e.Output)
		case "build-fail":
			return 0, fmt.Errorf("the package did not build:\n%s", build.String())
		case "fail":
			if e.FailedBuild != "" {
				return 0, fmt.Errorf("the package did not build (%s):\n%s", e.FailedBuild, build.String())
			}
			failed = true
		case "pass":
			passed = passed || e.Test == ""
		case "skip":
			skipped = skipped || e.Test == ""
		}
	}
	lastPassed, onlyItsOutputFailed := lastCheck(events)
	switch {
	case skipped:
		return 0, errors.New("go test skipped the package (no test files?)")
	case failed && exitCode == 0:
		return 0, errors.New("a test failed but go test exited 0")
	case onlyItsOutputFailed && exitCode == 1:
		return Survived, nil
	case failed:
		return Caught, nil
	case passed && exitCode != 0:
		return 0, fmt.Errorf("the package passed but go test exited %d", exitCode)
	case passed && !lastPassed:
		return 0, errors.New("go test passed, but the memory watcher's last check did not run, so the run's memory use is unknown")
	case passed:
		return Survived, nil
	}
	return 0, fmt.Errorf("go test reported no package result (exit %d)", exitCode)
}

// lastCheck reads the events of the memory watcher's last check, the example
// goWatcherExample: whether it passed, and whether it is the only test that
// failed and failed on go test's report that its output differs (`got:`),
// which a goroutine a test left printing causes after the check ran.
func lastCheck(events []TestEvent) (passed, onlyItsOutputFailed bool) {
	var failed, got, otherFailed bool
	for _, e := range events {
		mine := e.Test == goWatcherExample
		switch e.Action {
		case "pass":
			passed = passed || mine
		case "fail":
			failed = failed || mine
			otherFailed = otherFailed || !mine && e.Test != ""
		case "output":
			got = got || mine && e.Output == "got:\n"
		}
	}
	return passed, failed && got && !otherFailed
}

// Baseline checks the run of the unchanged package.
func Baseline(events []TestEvent, exitCode int) error {
	outcome, err := Verdict(events, exitCode)
	if err != nil {
		return fmt.Errorf("the unchanged package: %w", err)
	}
	if outcome != Survived {
		return fmt.Errorf("the unchanged package's tests fail (%s)", outcome)
	}
	var ran, passed bool
	for _, e := range events {
		if e.Test == "" || e.Test == goWatcherExample {
			continue
		}
		ran = ran || e.Action == "run"
		passed = passed || e.Action == "pass"
	}
	if !ran || !passed {
		return errors.New("the unchanged package passed without running a test")
	}
	return nil
}

// TimedOut reports whether a run was stopped by go test's timeout, limit.
func TimedOut(events []TestEvent, limit time.Duration) bool {
	if limit <= 0 {
		return false
	}
	text := "panic: test timed out after " + limit.String() + "\n"
	var said, tookThatLong bool
	for _, e := range events {
		switch {
		case e.Action == "output" && e.Output == text:
			said = true
		case e.Action == "fail" && e.Test == "" && e.Elapsed >= limit.Seconds():
			tookThatLong = true
		}
	}
	return said && tookThatLong
}
