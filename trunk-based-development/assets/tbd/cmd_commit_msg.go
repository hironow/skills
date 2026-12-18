package main

import (
	"fmt"
	"io"
	"os"

	"github.com/hironow/skills/trunk-based-development/assets/tbd/core"
)

func runCommitMsg(args []string, stderr io.Writer) int {
	if len(args) != 1 || args[0] == "" {
		fmt.Fprintln(stderr, "usage: tbd commit-msg <message-file>")
		return core.ExitConfigError
	}
	root, err := currentRepoRoot()
	if err != nil {
		fmt.Fprintf(stderr, "tbd commit-msg: %v\n", err)
		return core.ExitConfigError
	}
	cfg, err := loadConfig(root)
	if err != nil {
		fmt.Fprintf(stderr, "tbd commit-msg: %v\n", err)
		return core.ExitConfigError
	}
	raw, err := os.ReadFile(args[0]) //nolint:gosec // G304: git commit-msg hook passes message file path
	if err != nil {
		fmt.Fprintf(stderr, "tbd commit-msg: read %s: %v\n", args[0], err)
		return core.ExitConfigError
	}
	isAgent := core.IsAgent(os.Getenv("TBD_AGENT"), os.Getenv("CLAUDECODE"))
	res := core.CheckCommitMsg(string(raw), isAgent, cfg.IssuePatternRe)
	if !res.OK {
		for _, msg := range res.Errors {
			fmt.Fprintln(stderr, "✗ "+msg)
		}
		return core.ExitViolation
	}
	return core.ExitOK
}
