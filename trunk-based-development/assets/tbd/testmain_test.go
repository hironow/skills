package main

import (
	"bytes"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// actAsTBD makes the test program behave like tbd.
const actAsTBD = "TBD_TEST_ACT_AS_TBD"

// process is where a test runs tbd as a program: a directory, and what the test adds to the environment. Tests that share
// neither can run side by side.
type process struct {
	dir   string
	env   map[string]string
	stdin string
}

// sharedDir lasts as long as the test program. What several tests only read or copy is made there once.
var sharedDir string

// TestMain tells git to leave out the sample hooks and the upkeep of repositories that live for seconds: starting a git process
// takes about a tenth of a second on Windows, and the tests start thousands. It also hides the job that runs the tests, because tbd
// reads the variables of its job: a test would fail only in the second attempt of a run.
func TestMain(m *testing.M) {
	playFakeGH()
	if os.Getenv(actAsTBD) != "" {
		main()
	}
	os.Exit(func() int {
		for _, v := range os.Environ() {
			if name, _, _ := strings.Cut(v, "="); strings.HasPrefix(name, "GITHUB_") {
				if err := os.Unsetenv(name); err != nil {
					fmt.Fprintln(os.Stderr, err)
					return 1
				}
			}
		}
		dir, err := os.MkdirTemp(os.Getenv("GOTMPDIR"), "tbd-test-")
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			return 1
		}
		defer func() { _ = os.RemoveAll(dir) }()
		sharedDir = dir
		if err := copyForFakeGHs(dir); err != nil {
			fmt.Fprintln(os.Stderr, err)
			return 1
		}
		config := "[maintenance]\n\tauto = false\n[receive]\n\tautogc = false\n[init]\n\ttemplateDir =\n"
		if err := os.MkdirAll(filepath.Join(dir, "git"), 0o700); err != nil {
			fmt.Fprintln(os.Stderr, err)
			return 1
		}
		if err := os.WriteFile(filepath.Join(dir, "git", "config"), []byte(config), 0o600); err != nil {
			fmt.Fprintln(os.Stderr, err)
			return 1
		}
		// tbd gives git no GIT_ variable, so only another home keeps out the settings of whoever runs the tests: with their
		// signing key, a commit can wait for a passphrase.
		for _, name := range []string{"HOME", "XDG_CONFIG_HOME"} {
			if err := os.Setenv(name, dir); err != nil {
				fmt.Fprintln(os.Stderr, err)
				return 1
			}
		}
		return m.Run()
	}())
}

func TestTheJobThatRunsTheTestsDoesNotReachThem(t *testing.T) {
	for _, v := range os.Environ() {
		if strings.HasPrefix(v, "GITHUB_") {
			t.Errorf("the tests see %s", v)
		}
	}
}

func TestTheGitSettingsOfWhoeverRunsTheTestsDoNotReachThem(t *testing.T) {
	t.Parallel()
	home := t.TempDir()
	writeFile(t, filepath.Join(home, ".gitconfig"), "[commit]\n\tgpgSign = true\n[gpg]\n\tprogram = no-such-program\n", 0o600)
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	// This test program with an argument that is written here.
	// nosemgrep: go.lang.security.audit.dangerous-exec-command.dangerous-exec-command
	cmd := exec.Command(exe, "-test.run=^TestInitSetupDriftDetectRoundTrip$")
	cmd.Env = append(os.Environ(), "HOME="+home)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Errorf("a commit wants the signature of a person: %v\n%s", err, out)
	}
}

func (p process) tbd(t *testing.T, args ...string) (code int, out, errOut string) {
	t.Helper()
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	var stdout, stderr bytes.Buffer
	// This test program with arguments that the tests write themselves.
	// nosemgrep: go.lang.security.audit.dangerous-exec-command.dangerous-exec-command
	cmd := exec.Command(exe, args...)
	cmd.Dir, cmd.Env, cmd.Stdin, cmd.Stdout, cmd.Stderr = p.dir, os.Environ(), strings.NewReader(p.stdin), &stdout, &stderr
	cmd.Env = append(cmd.Env, actAsTBD+"=1")
	for name, value := range p.env {
		cmd.Env = append(cmd.Env, name+"="+value)
	}
	if err := cmd.Run(); err != nil && cmd.ProcessState == nil {
		t.Fatal(err)
	}
	// A panic ends a Go program with 2, and 2 is also the exit code for a config that cannot be read.
	if strings.Contains(stderr.String(), "\ngoroutine ") {
		t.Fatalf("%v panicked:\n%s", args, stderr.String())
	}
	return cmd.ProcessState.ExitCode(), stdout.String(), stderr.String()
}

// tbdOutput returns what tbd writes to GITHUB_OUTPUT.
func (p process) tbdOutput(t *testing.T, args ...string) (code int, output string) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "output")
	writeFile(t, path, "", 0o600)
	p.env["GITHUB_OUTPUT"] = path
	code, out, errOut := p.tbd(t, args...)
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("%v: exit %d\n%s%s", args, code, out, errOut)
	return code, string(raw)
}

// pathWith puts dir in front of the programs of this machine.
func pathWith(dir string) string { return dir + string(os.PathListSeparator) + os.Getenv("PATH") }
