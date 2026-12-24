package main

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"
)

// actAsTBD makes the test program behave like tbd. So a test can run a command in a process with its own directory and
// environment, and the cases can run side by side.
const actAsTBD = "TBD_TEST_ACT_AS_TBD"

// TestMain tells git to leave out the upkeep of repositories that live for seconds: starting a git process takes about a
// tenth of a second on Windows, and the tests start thousands.
func TestMain(m *testing.M) {
	if os.Getenv(actAsTBD) != "" {
		main()
	}
	os.Exit(func() int {
		dir, err := os.MkdirTemp("", "tbd-test-")
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			return 1
		}
		defer func() { _ = os.RemoveAll(dir) }()
		config := "[maintenance]\n\tauto = false\n[receive]\n\tautogc = false\n"
		if err := os.MkdirAll(filepath.Join(dir, "git"), 0o700); err != nil {
			fmt.Fprintln(os.Stderr, err)
			return 1
		}
		if err := os.WriteFile(filepath.Join(dir, "git", "config"), []byte(config), 0o600); err != nil {
			fmt.Fprintln(os.Stderr, err)
			return 1
		}
		if err := os.Setenv("XDG_CONFIG_HOME", dir); err != nil {
			fmt.Fprintln(os.Stderr, err)
			return 1
		}
		return m.Run()
	}())
}
