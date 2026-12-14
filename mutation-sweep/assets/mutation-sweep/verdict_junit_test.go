package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/hironow/skills/mutation-sweep/assets/mutation-sweep/testrun"
)

const (
	// Captured from Bun 1.4.5 (`bun test --bail --reporter=junit`) and
	// pytest 9.2.0 (`pytest -x --junit-xml=...`) on 2026-12-08.
	bunPassXML = `<?xml version="1.0" encoding="UTF-8"?>
<testsuites name="bun test" tests="1" assertions="1" failures="0" skipped="0" time="0.017837">
  <testsuite name="pass.test.ts" tests="1" assertions="1" failures="0" skipped="0" time="0.005813">
    <testcase name="passes" classname="" time="0.0004" />
  </testsuite>
</testsuites>`

	bunFailXML = `<?xml version="1.0" encoding="UTF-8"?>
<testsuites name="bun test" tests="1" assertions="1" failures="1" skipped="0" time="0.006669">
  <testsuite name="fail.test.ts" tests="1" assertions="1" failures="1" skipped="0" time="0.003525">
    <testcase name="fails" classname="" time="0.002864">
      <failure type="AssertionError" message="Expected: 3">AssertionError</failure>
    </testcase>
  </testsuite>
</testsuites>`

	bunSkipXML = `<?xml version="1.0" encoding="UTF-8"?>
<testsuites name="bun test" tests="1" assertions="0" failures="0" skipped="1" time="0.004077">
  <testsuite name="skip.test.ts" tests="1" assertions="0" failures="0" skipped="1" time="0.000699">
    <testcase name="skipped" classname="" time="0">
      <skipped />
    </testcase>
  </testsuite>
</testsuites>`

	bunTimeoutXML = `<?xml version="1.0" encoding="UTF-8"?>
<testsuites name="bun test" tests="1" assertions="0" failures="1" skipped="0" time="2.05">
  <testsuite name="timeout.test.ts" tests="1" assertions="0" failures="1" skipped="0" time="2.00">
    <testcase name="hangs" classname="" time="2.00">
      <failure type="TimeoutError" message="test timed out" />
    </testcase>
  </testsuite>
</testsuites>`

	pytestPassXML = `<?xml version="1.0" encoding="utf-8"?><testsuites name="pytest tests"><testsuite name="pytest" errors="0" failures="0" skipped="0" tests="1" time="0.276"><testcase classname="test_pass" name="test_passes" time="0.000" /></testsuite></testsuites>`

	pytestFailXML = `<?xml version="1.0" encoding="utf-8"?><testsuites name="pytest tests"><testsuite name="pytest" errors="0" failures="1" skipped="0" tests="1" time="0.091"><testcase classname="test_fail" name="test_fails" time="0.000"><failure message="assert 2 == 3">AssertionError</failure></testcase></testsuite></testsuites>`

	pytestFixtureErrorXML = `<?xml version="1.0" encoding="utf-8"?><testsuites name="pytest tests"><testsuite name="pytest" errors="1" failures="0" skipped="0" tests="1" time="0.050"><testcase classname="test_err" name="test_boom" time="0.000"><error message="fixture boom">RuntimeError</error></testcase></testsuite></testsuites>`

	pytestCollectionErrorXML = `<?xml version="1.0" encoding="utf-8"?><testsuites name="pytest tests"><testsuite name="pytest" errors="1" failures="0" skipped="0" tests="1" time="0.154"><testcase classname="" name="test_syntax" time="0.000"><error message="collection failure">SyntaxError: invalid syntax</error></testcase></testsuite></testsuites>`

	pytestEmptyXML = `<?xml version="1.0" encoding="utf-8"?><testsuites name="pytest tests"><testsuite name="pytest" errors="0" failures="0" skipped="0" tests="0" time="0.068" /></testsuites>`

	singleSuitePassXML = `<?xml version="1.0" encoding="utf-8"?><testsuite name="pytest" errors="0" failures="0" skipped="0" tests="2" time="0.010"><testcase name="a" /><testcase name="b" /></testsuite>`

	bunNestedDescribePassXML = `<?xml version="1.0" encoding="UTF-8"?>
<testsuites name="bun test" tests="3" assertions="3" failures="0" skipped="0" time="0.020">
  <testsuite name="lease.test.ts" tests="0" assertions="0" failures="0" skipped="0" time="0.018">
    <testcase name="direct pass" classname="" time="0.001" />
    <testsuite name="renewable" tests="2" assertions="2" failures="0" skipped="0" time="0.015">
      <testcase name="allows" classname="renewable" time="0.001" />
      <testcase name="rejects" classname="renewable" time="0.001" />
    </testsuite>
  </testsuite>
</testsuites>`

	nestedCollectionThenPassXML = `<?xml version="1.0" encoding="UTF-8"?>
<testsuites name="pytest">
  <testsuite name="bad">
    <testsuite name="inner_bad" tests="1" errors="1">
      <testcase name="collect"><error message="collection failure">SyntaxError</error></testcase>
    </testsuite>
  </testsuite>
  <testsuite name="good">
    <testsuite name="inner_good" tests="1" errors="0" failures="0">
      <testcase name="ok" />
    </testsuite>
  </testsuite>
</testsuites>`

	bunNestedDescribeTimeoutXML = `<?xml version="1.0" encoding="UTF-8"?>
<testsuites name="bun test" tests="2" assertions="1" failures="1" skipped="0" time="2.04">
  <testsuite name="lease.test.ts" tests="2" assertions="1" failures="1" skipped="0" time="2.02">
    <testcase name="direct pass" classname="" time="0.01" />
    <testsuite name="nested" tests="1" assertions="0" failures="1" skipped="0" time="2.01">
      <testcase name="hangs" classname="nested" time="2.01">
        <failure type="TimeoutError" message="test timed out" />
      </testcase>
    </testsuite>
  </testsuite>
</testsuites>`

	bunNestedDirectFailXML = `<?xml version="1.0" encoding="UTF-8"?>
<testsuites name="bun test" tests="2" assertions="2" failures="1" skipped="0" time="0.02">
  <testsuite name="lease.test.ts" tests="2" assertions="2" failures="1" skipped="0" time="0.02">
    <testcase name="direct fails" classname="" time="0.001">
      <failure type="AssertionError" message="Expected: 3">AssertionError</failure>
    </testcase>
    <testsuite name="nested" tests="1" assertions="1" failures="0" skipped="0" time="0.01">
      <testcase name="passes" classname="nested" time="0.001" />
    </testsuite>
  </testsuite>
</testsuites>`

	bunNestedMixedSkipXML = `<?xml version="1.0" encoding="UTF-8"?>
<testsuites name="bun test" tests="2" assertions="0" failures="0" skipped="2" time="0.01">
  <testsuite name="lease.test.ts" tests="0" assertions="0" failures="0" skipped="0" time="0.01">
    <testcase name="direct skipped" classname="" time="0"><skipped /></testcase>
    <testsuite name="nested" tests="1" assertions="0" failures="0" skipped="1" time="0.01">
      <testcase name="nested skipped" classname="nested" time="0"><skipped /></testcase>
    </testsuite>
  </testsuite>
</testsuites>`
)

func TestJUnitJudge(t *testing.T) {
	tests := []struct {
		name     string
		res      testrun.Result
		limit    time.Duration
		want     Outcome // 0 means tool error
		timedOut bool
	}{
		{"bun pass", testrun.Result{Stream: []byte(bunPassXML), ExitCode: 0}, 2 * time.Second, Survived, false},
		{"bun fail", testrun.Result{Stream: []byte(bunFailXML), ExitCode: 1}, 2 * time.Second, Caught, false},
		{"bun syntax error writes no XML", testrun.Result{Stream: nil, ExitCode: 1}, 2 * time.Second, 0, false},
		{"bun async timeout at exact limit", testrun.Result{
			Stream:   []byte(`<testsuite tests="1" failures="1" time="2"><testcase name="t"><failure type="TimeoutError" /></testcase></testsuite>`),
			ExitCode: 1,
		}, 2 * time.Second, Caught, true},
		{"bun async timeout reached only by the report's total time", testrun.Result{
			Stream:   []byte(`<testsuites time="2"><testsuite tests="1" failures="1" time="0.5"><testcase name="t"><failure type="TimeoutError" /></testcase></testsuite></testsuites>`),
			ExitCode: 1,
		}, 2 * time.Second, Caught, true},
		{"bun async timeout reached only by a parent describe's time", testrun.Result{
			Stream:   []byte(`<testsuites><testsuite tests="1" failures="1" time="2"><testsuite tests="1" failures="1" time="0.5"><testcase name="t"><failure type="TimeoutError" /></testcase></testsuite></testsuite></testsuites>`),
			ExitCode: 1,
		}, 2 * time.Second, Caught, true},
		{"bun async timeout at limit", testrun.Result{Stream: []byte(bunTimeoutXML), ExitCode: 1}, 2 * time.Second, Caught, true},
		{"bun TimeoutError faster than limit is a regular catch", testrun.Result{Stream: []byte(bunTimeoutXML), ExitCode: 1}, 5 * time.Second, Caught, false},
		{"bun TimeoutError with zero limit is a regular catch", testrun.Result{
			Stream:   []byte(`<testsuite tests="1" failures="1" time="0"><testcase name="t"><failure type="TimeoutError" /></testcase></testsuite>`),
			ExitCode: 1,
		}, 0, Caught, false},
		{"runner process timeout without XML", testrun.Result{ExitCode: -1, TimedOut: true}, 2 * time.Second, Caught, true},
		{"pytest pass", testrun.Result{Stream: []byte(pytestPassXML), ExitCode: 0}, 2 * time.Second, Survived, false},
		{"pytest fail", testrun.Result{Stream: []byte(pytestFailXML), ExitCode: 1}, 2 * time.Second, Caught, false},
		{"pytest fixture runtime error", testrun.Result{Stream: []byte(pytestFixtureErrorXML), ExitCode: 1}, 2 * time.Second, Caught, false},
		{"pytest syntax collection failure", testrun.Result{Stream: []byte(pytestCollectionErrorXML), ExitCode: 2}, 2 * time.Second, 0, false},
		{"pytest collection failure even with exit 1", testrun.Result{Stream: []byte(pytestCollectionErrorXML), ExitCode: 1}, 2 * time.Second, 0, false},
		{"pytest zero tests collected", testrun.Result{Stream: []byte(pytestEmptyXML), ExitCode: 5}, 2 * time.Second, 0, false},
		{"single root testsuite element", testrun.Result{Stream: []byte(singleSuitePassXML), ExitCode: 0}, 2 * time.Second, Survived, false},
		{"bun nested describe pass with outer tests=0", testrun.Result{Stream: []byte(bunNestedDescribePassXML), ExitCode: 0}, 2 * time.Second, Survived, false},
		{"bun nested describe timeout with mixed direct testcase", testrun.Result{Stream: []byte(bunNestedDescribeTimeoutXML), ExitCode: 1}, 2 * time.Second, Caught, true},
		{"bun direct testcase fails beside a passing nested describe", testrun.Result{Stream: []byte(bunNestedDirectFailXML), ExitCode: 1}, 2 * time.Second, Caught, false},
		{"nested collection failure before passing sibling suite", testrun.Result{Stream: []byte(nestedCollectionThenPassXML), ExitCode: 2}, 2 * time.Second, 0, false},
		{"all tests skipped still survives for a mutant", testrun.Result{Stream: []byte(bunSkipXML), ExitCode: 0}, 2 * time.Second, Survived, false},
		{"pass XML with failing exit code", testrun.Result{Stream: []byte(bunPassXML), ExitCode: 1}, 2 * time.Second, 0, false},
		{"fail XML with zero exit code", testrun.Result{Stream: []byte(bunFailXML), ExitCode: 0}, 2 * time.Second, 0, false},
		{"malformed XML", testrun.Result{Stream: []byte("<not-closed"), ExitCode: 0}, 2 * time.Second, 0, false},
		{"unknown XML root element", testrun.Result{Stream: []byte("<report />"), ExitCode: 0}, 2 * time.Second, 0, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, timedOut, err := JUnitJudge(tt.res, tt.limit)
			if tt.want == 0 {
				if err == nil {
					t.Fatalf("got %v (timedOut=%v), want a tool error", got, timedOut)
				}
				return
			}
			if err != nil {
				t.Fatalf("got error %v, want %v", err, tt.want)
			}
			if got != tt.want || timedOut != tt.timedOut {
				t.Errorf("got (%v, %v), want (%v, %v)", got, timedOut, tt.want, tt.timedOut)
			}
		})
	}
}

func TestJUnitBaseline(t *testing.T) {
	tests := []struct {
		name string
		res  testrun.Result
		ok   bool
	}{
		{"passing suite", testrun.Result{Stream: []byte(bunPassXML), ExitCode: 0}, true},
		{"nested describe passing suite", testrun.Result{Stream: []byte(bunNestedDescribePassXML), ExitCode: 0}, true},
		{"failing suite", testrun.Result{Stream: []byte(bunFailXML), ExitCode: 1}, false},
		{"all tests skipped", testrun.Result{Stream: []byte(bunSkipXML), ExitCode: 0}, false},
		{"nested mixed direct+child all skipped", testrun.Result{Stream: []byte(bunNestedMixedSkipXML), ExitCode: 0}, false},
		{"timed out baseline", testrun.Result{ExitCode: -1, TimedOut: true}, false},
		{"empty report", testrun.Result{Stream: nil, ExitCode: 0}, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := JUnitBaseline(tt.res)
			if tt.ok && err != nil {
				t.Errorf("baseline refused: %v", err)
			}
			if !tt.ok && err == nil {
				t.Error("baseline accepted")
			}
		})
	}
}

func TestStageWorkspaceIsolatesMutantAndSymlinksDependencies(t *testing.T) {
	// given a project directory with source, .git metadata, and node_modules
	root := t.TempDir()
	srcFile := filepath.Join(root, "src", "lease.ts")
	if err := os.MkdirAll(filepath.Dir(srcFile), 0o755); err != nil {
		t.Fatal(err)
	}
	original := []byte("export const ok = (a: number) => a > 0;\n")
	if err := os.WriteFile(srcFile, original, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(root, ".git"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, ".git", "HEAD"), []byte("ref: refs/heads/main\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	depFile := filepath.Join(root, "node_modules", "pkg", "index.js")
	if err := os.MkdirAll(filepath.Dir(depFile), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(depFile, []byte("module.exports = 1;\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	venvFile := filepath.Join(root, "venv", "pyvenv.cfg")
	if err := os.MkdirAll(filepath.Dir(venvFile), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(venvFile, []byte("home = /usr/bin\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join("src", "lease.ts"), filepath.Join(root, "link.ts")); err != nil {
		t.Fatal(err)
	}

	// when the workspace is staged with one replacement
	mutated := []byte("export const ok = (a: number) => a >= 0;\n")
	work, err := stageWorkspace(root, map[string][]byte{srcFile: mutated})
	if err != nil {
		t.Fatalf("stageWorkspace: %v", err)
	}
	defer func() { _ = os.RemoveAll(work) }()

	// then the staged tree holds the mutant, .git is omitted, symlinks stay
	// symlinks, and the original working tree on disk is untouched
	if linkInfo, err := os.Lstat(filepath.Join(work, "link.ts")); err != nil || linkInfo.Mode()&os.ModeSymlink == 0 {
		t.Errorf("staged file symlink mode = %v, %v", linkInfo, err)
	}
	gotMutated, err := os.ReadFile(filepath.Join(work, "src", "lease.ts"))
	if err != nil || string(gotMutated) != string(mutated) {
		t.Errorf("staged file = %q, %v, want %q", gotMutated, err, mutated)
	}
	gotOrig, err := os.ReadFile(srcFile)
	if err != nil || string(gotOrig) != string(original) {
		t.Errorf("original file on disk changed to %q, %v", gotOrig, err)
	}
	if _, err := os.Stat(filepath.Join(work, ".git")); !os.IsNotExist(err) {
		t.Errorf(".git was copied into staged workspace: %v", err)
	}
	for _, dirName := range []string{"node_modules", "venv"} {
		info, err := os.Lstat(filepath.Join(work, dirName))
		if err != nil || info.Mode()&os.ModeSymlink == 0 {
			t.Errorf("%s mode = %v, %v, want symlink", dirName, info, err)
		}
	}

	// and removing the staged workspace leaves the real node_modules intact
	if err := os.RemoveAll(work); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(depFile); err != nil {
		t.Errorf("removing staged workspace touched real node_modules: %v", err)
	}
}

func TestStageWorkspaceKeepsTheExecutableBitOfEachFile(t *testing.T) {
	// given a script the tests run directly, a plain file, and a mutated script
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, "bin"), 0o755); err != nil {
		t.Fatal(err)
	}
	for name, mode := range map[string]os.FileMode{"bin/helper": 0o755, "bin/mutated": 0o755, "data.txt": 0o644} {
		if err := os.WriteFile(filepath.Join(root, name), []byte("#!/bin/sh\n"), mode); err != nil {
			t.Fatal(err)
		}
		if err := os.Chmod(filepath.Join(root, name), mode); err != nil {
			t.Fatal(err)
		}
	}

	// when the workspace is staged
	work, err := stageWorkspace(root, map[string][]byte{filepath.Join(root, "bin", "mutated"): []byte("#!/bin/sh\nexit 1\n")})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = os.RemoveAll(work) }()

	// then each staged copy is executable exactly when its source is
	executable := func(path string) bool {
		t.Helper()
		info, err := os.Stat(path)
		if err != nil {
			t.Fatal(err)
		}
		return info.Mode().Perm()&0o100 != 0
	}
	for _, name := range []string{"bin/helper", "bin/mutated", "data.txt"} {
		src, staged := executable(filepath.Join(root, name)), executable(filepath.Join(work, name))
		if staged != src {
			t.Errorf("%s: staged copy executable %v, source executable %v", name, staged, src)
		}
	}
}

func TestStageWorkspaceWritesTheMutantOfASymlinkedSource(t *testing.T) {
	// given a source file that is a link to another file of the module
	root := t.TempDir()
	for _, dir := range []string{"shared", "src"} {
		if err := os.MkdirAll(filepath.Join(root, dir), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(root, "shared", "rule.py"), []byte("x = 1\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(root, "src", "rule.py")
	if err := os.Symlink(filepath.Join("..", "shared", "rule.py"), link); err != nil {
		t.Fatal(err)
	}

	// when the workspace is staged with a mutant of the link
	work, err := stageWorkspace(root, map[string][]byte{link: []byte("x = 2\n")})
	if err != nil {
		t.Fatalf("stageWorkspace: %v", err)
	}
	defer func() { _ = os.RemoveAll(work) }()

	// then the link's place holds the mutant and the file it points to does not
	for name, want := range map[string]string{"src/rule.py": "x = 2\n", "shared/rule.py": "x = 1\n"} {
		got, err := os.ReadFile(filepath.Join(work, name))
		if err != nil {
			t.Fatal(err)
		}
		if string(got) != want {
			t.Errorf("%s staged as %q, want %q", name, got, want)
		}
	}
}

func TestStageWorkspaceRefusesAReplacementOutsideTheRoot(t *testing.T) {
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "a.py"), []byte("x = 1\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	outside := filepath.Join(t.TempDir(), "other.py")

	work, err := stageWorkspace(root, map[string][]byte{outside: []byte("x = 2\n")})
	if err == nil || !strings.Contains(err.Error(), "outside") {
		_ = os.RemoveAll(work)
		t.Errorf("stageWorkspace accepted an outside replacement: work=%q, err=%v", work, err)
	}
}
