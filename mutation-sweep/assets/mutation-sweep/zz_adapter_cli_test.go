// This file sorts after the unit tests: see TestMain.

package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestMainSweepsTypeScriptAndPythonTargetsAndValidatesLangFlags(t *testing.T) {
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("SWEEP_FAKE_RUNNER", "bun")
	tsRoot := t.TempDir()
	if err := os.MkdirAll(filepath.Join(tsRoot, "src"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(tsRoot, "src", "lease.ts"), []byte("export const ok = (n: number): boolean => n > 0;\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	list := filepath.Join(tsRoot, "mutation-survivors.txt")
	if err := os.WriteFile(list, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	var out, errBuf bytes.Buffer
	code := realMain([]string{"-lang", "ts", "-bun", exe, "-module", tsRoot, "-package", "./src", "-survivors", list}, &out, &errBuf)
	if code != exitOK || !strings.Contains(out.String(), "mutants 1, caught 1") {
		t.Errorf("ts sweep exit=%d, out=%s, err=%s", code, out.String(), errBuf.String())
	}

	t.Setenv("SWEEP_FAKE_RUNNER", "pytest")
	pyRoot := t.TempDir()
	if err := os.MkdirAll(filepath.Join(pyRoot, "pkg"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(pyRoot, "pkg", "lease.py"), []byte("def ok(n: int) -> bool:\n    return n > 0\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	out.Reset()
	errBuf.Reset()
	code = realMain([]string{"-lang", "python", "-uv", exe, "-module", pyRoot, "-package", "./pkg", "-survivors", list}, &out, &errBuf)
	if code != exitOK || !strings.Contains(out.String(), "mutants 1, caught 1") {
		t.Errorf("python sweep exit=%d, out=%s, err=%s", code, out.String(), errBuf.String())
	}

	out.Reset()
	errBuf.Reset()
	code = realMain([]string{"-lang", "python", "-python", exe, "-module", pyRoot, "-package", "./pkg", "-survivors", list}, &out, &errBuf)
	if code != exitOK || !strings.Contains(out.String(), "mutants 1, caught 1") {
		t.Errorf("python (-python) sweep exit=%d, out=%s, err=%s", code, out.String(), errBuf.String())
	}

	// Missing runner flags and unknown language fail with exitToolError
	for _, badArgs := range [][]string{
		{"-lang", "ts", "-module", tsRoot, "-package", "./src", "-survivors", list},
		{"-lang", "python", "-module", pyRoot, "-package", "./pkg", "-survivors", list},
		{"-lang", "ruby", "-module", pyRoot, "-package", "./pkg", "-survivors", list},
	} {
		if got := realMain(badArgs, &bytes.Buffer{}, &bytes.Buffer{}); got != exitToolError {
			t.Errorf("args %v gave exit %d, want %d", badArgs, got, exitToolError)
		}
	}
}
