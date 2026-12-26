// This file sorts last on purpose: see TestMain.

package main

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestTheBinaryLinksNoFake(t *testing.T) {
	out, err := exec.Command("go", "list", "-deps", ".").Output()
	if err != nil {
		t.Fatalf("go list: %v", err)
	}
	for _, pkg := range strings.Fields(string(out)) {
		if strings.HasSuffix(pkg, "/fake") || strings.Contains(pkg, "/fake/") {
			t.Fatalf("the binary links %s", pkg)
		}
	}
}

// sweepTiny runs the whole tool over testdata/tiny with an empty survivor
// list, in a shell that sets the knob testdata/tiny's tests fail on.
func sweepTiny(t *testing.T, extra ...string) (int, string) {
	t.Helper()
	goBin, err := exec.LookPath("go")
	if err != nil {
		t.Skipf("no go on PATH: %v", err)
	}
	t.Setenv("SWEEP_FIXTURE_TINY", "1")
	list := filepath.Join(t.TempDir(), "mutation-survivors.txt")
	if err := os.WriteFile(list, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	args := append([]string{"-go", goBin, "-module", ".", "-package", "./testdata/tiny", "-survivors", list, "-workers", "4"}, extra...)
	var stdout, stderr bytes.Buffer
	code := realMain(args, &stdout, &stderr)
	return code, stdout.String() + stderr.String()
}

func TestMainScrubsThePrefixesItIsGiven(t *testing.T) {
	// given the knob's prefix among the prefixes to scrub
	code, out := sweepTiny(t, "-scrub-env", "UNRELATED_", "-scrub-env", "SWEEP_FIXTURE_")

	// then the baseline passes and the tests catch every mutant
	if code != exitOK {
		t.Fatalf("exit %d, want %d:\n%s", code, exitOK, out)
	}
	if !strings.Contains(out, "survived 0 (listed 0), problems 0") {
		t.Errorf("the summary is missing:\n%s", out)
	}
}

func TestMainScrubsNoKnobByItself(t *testing.T) {
	// given no prefix to scrub
	code, out := sweepTiny(t)

	// then the knob reaches the unchanged package's tests, which fail
	if code != exitToolError {
		t.Fatalf("exit %d, want %d:\n%s", code, exitToolError, out)
	}
}

func TestMainSweepsWhatChangedSinceTheBase(t *testing.T) {
	// given the package itself as its base, then a base without a package
	same, sameOut := sweepTiny(t, "-base", filepath.Join("testdata", "tiny"))
	none, noneOut := sweepTiny(t, "-base", t.TempDir())

	// then the first has nothing to judge, and the second is refused
	if same != exitOK || !strings.Contains(sameOut, "nothing to judge") {
		t.Errorf("exit %d, want %d and nothing to judge:\n%s", same, exitOK, sameOut)
	}
	if none != exitToolError || !strings.Contains(noneOut, "-base") {
		t.Errorf("exit %d, want %d naming -base:\n%s", none, exitToolError, noneOut)
	}
}
