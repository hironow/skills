package main

import (
	"bytes"
	"encoding/xml"
	"errors"
	"fmt"
	"time"

	"github.com/hironow/skills/mutation-sweep/assets/mutation-sweep/testrun"
)

type junitRoot struct {
	XMLName  xml.Name
	Suites   []junitSuite `xml:"testsuite"`
	Tests    int          `xml:"tests,attr"`
	Failures int          `xml:"failures,attr"`
	Errors   int          `xml:"errors,attr"`
	Skipped  int          `xml:"skipped,attr"`
	Elapsed  float64      `xml:"time,attr"`
	Cases    []junitCase  `xml:"testcase"`
}

type junitSuite struct {
	Suites   []junitSuite `xml:"testsuite"`
	Tests    int          `xml:"tests,attr"`
	Failures int          `xml:"failures,attr"`
	Errors   int          `xml:"errors,attr"`
	Skipped  int          `xml:"skipped,attr"`
	Elapsed  float64      `xml:"time,attr"`
	Cases    []junitCase  `xml:"testcase"`
}

type junitCase struct {
	Failure *junitFailure `xml:"failure"`
	Error   *junitFailure `xml:"error"`
	Skipped *struct{}     `xml:"skipped"`
}

type junitFailure struct {
	Type    string `xml:"type,attr"`
	Message string `xml:"message,attr"`
}

type junitSummary struct {
	tests             int
	failures          int
	errors            int
	skipped           int
	elapsed           float64
	timeoutFailure    bool
	collectionFailure bool
}

func parseJUnit(stream []byte) (junitSummary, error) {
	if len(bytes.TrimSpace(stream)) == 0 {
		return junitSummary{}, errors.New("the test runner wrote no JUnit report (syntax or build error?)")
	}
	var root junitRoot
	if err := xml.Unmarshal(stream, &root); err != nil {
		return junitSummary{}, fmt.Errorf("parse JUnit report: %w", err)
	}
	var suites []junitSuite
	switch root.XMLName.Local {
	case "testsuite":
		suites = []junitSuite{{
			Suites:   root.Suites,
			Tests:    root.Tests,
			Failures: root.Failures,
			Errors:   root.Errors,
			Skipped:  root.Skipped,
			Elapsed:  root.Elapsed,
			Cases:    root.Cases,
		}}
	case "testsuites":
		suites = root.Suites
	default:
		return junitSummary{}, fmt.Errorf("unexpected JUnit root element <%s>", root.XMLName.Local)
	}
	sum := foldSuites(suites)
	sum.elapsed = max(root.Elapsed, sum.elapsed)
	return sum, nil
}

func foldSuites(suites []junitSuite) junitSummary {
	var sum junitSummary
	for _, s := range suites {
		if len(s.Suites) == 0 {
			sum.tests += s.Tests
			sum.failures += s.Failures
			sum.errors += s.Errors
			sum.skipped += s.Skipped
			sum.elapsed += s.Elapsed
			scanJUnitCases(&sum, s.Cases, false)
			continue
		}
		// Parent <testsuite> wrapping nested `describe(...)` suites: fold child
		// suites recursively and count only direct <testcase> children here so
		// rolled-up parent attributes are never double-counted.
		sub := foldSuites(s.Suites)
		sum.tests += sub.tests
		sum.failures += sub.failures
		sum.errors += sub.errors
		sum.skipped += sub.skipped
		sum.elapsed += max(s.Elapsed, sub.elapsed)
		sum.timeoutFailure = sum.timeoutFailure || sub.timeoutFailure
		sum.collectionFailure = sum.collectionFailure || sub.collectionFailure
		scanJUnitCases(&sum, s.Cases, true)
	}
	return sum
}

func scanJUnitCases(sum *junitSummary, cases []junitCase, addCounts bool) {
	for _, c := range cases {
		if addCounts {
			sum.tests++
			if c.Failure != nil {
				sum.failures++
			}
			if c.Error != nil {
				sum.errors++
			}
			if c.Skipped != nil {
				sum.skipped++
			}
		}
		if c.Failure != nil && c.Failure.Type == "TimeoutError" {
			sum.timeoutFailure = true
		}
		if c.Error != nil && c.Error.Message == "collection failure" {
			sum.collectionFailure = true
		}
	}
}

func judgeJUnitSummary(sum junitSummary, exitCode int, limit time.Duration) (Outcome, bool, error) {
	if sum.collectionFailure {
		return 0, false, errors.New("test collection failed (syntax or import error)")
	}
	if sum.tests == 0 {
		return 0, false, fmt.Errorf("the test runner ran no tests (exit %d)", exitCode)
	}
	failed := sum.failures > 0 || sum.errors > 0
	switch {
	case failed && exitCode == 0:
		return 0, false, errors.New("a test failed in the JUnit report but the runner exited 0")
	case failed:
		timedOut := limit > 0 && sum.timeoutFailure && sum.elapsed >= limit.Seconds()
		return Caught, timedOut, nil
	case exitCode != 0:
		return 0, false, fmt.Errorf("all tests passed in the JUnit report but the runner exited %d", exitCode)
	default:
		return Survived, false, nil
	}
}

// JUnitJudge judges one run of a JUnit-reporting test runner (bun test or
// pytest) from its captured JUnit XML, exit code, and timeout flag.
func JUnitJudge(res testrun.Result, limit time.Duration) (Outcome, bool, error) {
	if res.TimedOut {
		return Caught, true, nil
	}
	sum, err := parseJUnit(res.Stream)
	if err != nil {
		return 0, false, err
	}
	return judgeJUnitSummary(sum, res.ExitCode, limit)
}

// JUnitBaseline checks the run of the unchanged target: it must have survived
// with at least one non-skipped test executed.
func JUnitBaseline(res testrun.Result) error {
	if res.TimedOut {
		return errors.New("the unchanged target timed out")
	}
	sum, err := parseJUnit(res.Stream)
	if err != nil {
		return fmt.Errorf("the unchanged target: %w", err)
	}
	outcome, _, err := judgeJUnitSummary(sum, res.ExitCode, 0)
	if err != nil {
		return fmt.Errorf("the unchanged target: %w", err)
	}
	if outcome != Survived {
		return fmt.Errorf("the unchanged target's tests fail (%s)", outcome)
	}
	if sum.tests <= sum.skipped {
		return errors.New("the unchanged target passed without running a test")
	}
	return nil
}
