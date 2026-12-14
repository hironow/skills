package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// The streams under testdata/streams are real `go test -json` output (JSON
// Lines, one event per line), captured on 2026-11-18 with Go 1.27.3 from a
// one-function package and its two tests, with the host paths replaced. Each
// was run as the sweep runs a mutant
// (-count=1 -vet=off -failfast -timeout=2m), except vet-rejects (vet left on)
// and timeout (-timeout=2s, so the capture did not wait two minutes).

// stream reads one captured stream.
func stream(t *testing.T, name string) []byte {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("testdata", "streams", name+".jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	return b
}

// lines returns the stream with only the lines that keep reports true for.
func lines(b []byte, keep func(string) bool) []byte {
	var out []byte
	for line := range strings.Lines(string(b)) {
		if keep(line) {
			out = append(out, line...)
		}
	}
	return out
}

func TestVerdict(t *testing.T) {
	ldWarning := []byte(`{"ImportPath":"example.com/fixture/pass [example.com/fixture/pass.test]","Action":"build-output","Output":"ld: warning: ignoring duplicate libraries\n"}` + "\n")
	tests := []struct {
		name   string
		stream func(t *testing.T) []byte
		exit   int
		want   Outcome // zero: a tool error
	}{
		{"every test passes", named("pass"), 0, Survived},
		{"a test fails", named("failing-test"), 1, Caught},
		{"with vet off, the tests judge a vet-suspect mutant", named("vet-off-judges"), 1, Caught},
		{"a panic aborts the test binary", named("panic"), 1, Caught},
		{"a test runs out of time", named("timeout"), 1, Caught},
		{"vet refuses the build", named("vet-rejects"), 1, 0},
		{"the package does not compile", named("compile-error"), 1, 0},
		{"the package has no test files", named("no-test-files"), 0, 0},
		{"an empty stream", func(*testing.T) []byte { return nil }, 0, 0},
		{"an empty stream with a failing exit", func(*testing.T) []byte { return nil }, 1, 0},
		{"a pass with a failing exit", named("pass"), 1, 0},
		{"a failing test with exit 0", named("failing-test"), 0, 0},
		{"a test skips and the package passes", inline(
			`{"Action":"run","Package":"p","Test":"TestOne"}`,
			`{"Action":"skip","Package":"p","Test":"TestOne"}`,
			`{"Action":"pass","Package":"p"}`), 0, Survived},
		{"a pass with no package-level pass event", func(t *testing.T) []byte {
			return lines(stream(t, "pass"), func(l string) bool {
				return !strings.Contains(l, `"Action":"pass","Package":"example.com/fixture/pass","Elapsed"`)
			})
		}, 0, 0},
		{"a build failure without its build-fail event", func(t *testing.T) []byte {
			return lines(stream(t, "vet-rejects"), func(l string) bool { return !strings.Contains(l, `"build-fail"`) })
		}, 1, 0},
		{"a linker warning is not a failure", func(t *testing.T) []byte {
			return append(bytes.Clone(ldWarning), stream(t, "pass")...)
		}, 0, Survived},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			// given a stream and the exit code go test returned with it
			events, err := ParseEvents(tt.stream(t))
			if err != nil {
				t.Fatalf("ParseEvents: %v", err)
			}

			// when it is judged
			got, err := Verdict(events, tt.exit)

			// then it is caught, survived, or a tool error, never a guess
			if tt.want == 0 {
				if err == nil {
					t.Fatalf("got %v, want a tool error", got)
				}
				return
			}
			if err != nil {
				t.Fatalf("got a tool error %v, want %v", err, tt.want)
			}
			if got != tt.want {
				t.Errorf("got %v, want %v", got, tt.want)
			}
		})
	}
}

func TestParseEventsRefusesALineThatIsNotAnEvent(t *testing.T) {
	b := append(stream(t, "pass"), "FAIL something\n"...)

	if _, err := ParseEvents(b); err == nil {
		t.Error("a line that is not JSON gave no error")
	}
}

func TestBaselineWantsAPassingTest(t *testing.T) {
	tests := []struct {
		name   string
		stream func(t *testing.T) []byte
		exit   int
		ok     bool
	}{
		{"every test passes", named("pass"), 0, true},
		{"a test fails", named("failing-test"), 1, false},
		{"no test ran", func(t *testing.T) []byte {
			return lines(stream(t, "pass"), func(l string) bool { return !strings.Contains(l, `"Test":`) })
		}, 0, false},
		{"every test that ran skipped", inline(
			`{"Action":"run","Package":"p","Test":"TestOne"}`,
			`{"Action":"skip","Package":"p","Test":"TestOne"}`,
			`{"Action":"pass","Package":"p"}`), 0, false},
		{"a test passed that never ran", inline(
			`{"Action":"pass","Package":"p","Test":"TestOne"}`,
			`{"Action":"pass","Package":"p"}`), 0, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			events, err := ParseEvents(tt.stream(t))
			if err != nil {
				t.Fatalf("ParseEvents: %v", err)
			}

			err = Baseline(events, tt.exit)

			if tt.ok && err != nil {
				t.Errorf("the baseline was refused: %v", err)
			}
			if !tt.ok && err == nil {
				t.Error("the baseline was accepted")
			}
		})
	}
}

// named reads the captured stream of that name.
func named(name string) func(t *testing.T) []byte {
	return func(t *testing.T) []byte { return stream(t, name) }
}

func TestTimedOut(t *testing.T) {
	// run is a failing run of one test: what the test printed, how long the
	// test took and how long the package took.
	run := func(printed, testElapsed, pkgElapsed string) func(t *testing.T) []byte {
		return func(*testing.T) []byte {
			return []byte(`{"Action":"run","Package":"p","Test":"TestOne"}
{"Action":"output","Package":"p","Test":"TestOne","Output":"` + printed + `\n"}
{"Action":"fail","Package":"p","Test":"TestOne","Elapsed":` + testElapsed + `}
{"Action":"fail","Package":"p","Elapsed":` + pkgElapsed + `}
`)
		}
	}
	const said = "panic: test timed out after 2s"
	for _, c := range []struct {
		name   string
		stream func(t *testing.T) []byte
		limit  time.Duration
		want   bool
	}{
		{"the captured run that hit its 2s limit", named("timeout"), 2 * time.Second, true},
		{"a failing check", named("failing-test"), 2 * time.Second, false},
		{"a panic", named("panic"), 2 * time.Second, false},
		{"a passing run", named("pass"), 2 * time.Second, false},
		{"a test that prints the text and fails inside the limit", run(said, "0.01", "0.2"), 2 * time.Second, false},
		{"a run that took the limit and never said so", run("--- FAIL: TestOne", "2.4", "2.5"), 2 * time.Second, false},
		{"the text, with only the test's own time at the limit", run(said, "2.5", "0.2"), 2 * time.Second, false},
		{"a package that took exactly the limit", run(said, "2", "2"), 2 * time.Second, true},
		{"the text of another limit", named("timeout"), 2 * time.Minute, false},
		{"no limit to compare with", named("timeout"), 0, false},
		{"no limit, and the text for none", run("panic: test timed out after 0s", "0", "0"), 0, false},
	} {
		t.Run(c.name, func(t *testing.T) {
			events, err := ParseEvents(c.stream(t))
			if err != nil {
				t.Fatal(err)
			}
			if got := TimedOut(events, c.limit); got != c.want {
				t.Errorf("TimedOut %v, want %v", got, c.want)
			}
		})
	}
}

// inline is a stream written out in the test, one event per line.
func inline(events ...string) func(t *testing.T) []byte {
	return func(*testing.T) []byte { return []byte(strings.Join(events, "\n") + "\n") }
}

func TestVerdictSaysWhenThePackageWasSkipped(t *testing.T) {
	events, err := ParseEvents(stream(t, "no-test-files"))
	if err != nil {
		t.Fatal(err)
	}

	_, err = Verdict(events, 0)

	if err == nil || !strings.Contains(err.Error(), "skipped the package") {
		t.Errorf("the verdict is %v, want it to name the skip", err)
	}
}
