package main

import (
	"flag"
	"fmt"
	"io"
	"strings"

	"github.com/goccy/go-json"

	"github.com/hironow/skills/trunk-based-development/assets/tbd/core"
)

const statusUsage = "usage: tbd status [--json] [<number> | <sha>]"

// runStatus reads only git: a cloud session that ended before its change landed can ask later what became of it.
func runStatus(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("status", flag.ContinueOnError)
	fs.SetOutput(stderr)
	asJSON := fs.Bool("json", false, "print JSON")
	if err := fs.Parse(args); err != nil || fs.NArg() > 1 {
		fmt.Fprintln(stderr, statusUsage)
		return core.ExitConfigError
	}
	root, err := currentRepoRoot()
	if err != nil {
		fmt.Fprintf(stderr, "tbd status: %v\n", err)
		return core.ExitConfigError
	}
	cfg, err := loadConfig(root)
	if err != nil {
		fmt.Fprintf(stderr, "tbd status: %v\n", err)
		return core.ExitConfigError
	}
	changes, err := readStatus(root, cfg, fs.Arg(0))
	if err != nil {
		fmt.Fprintf(stderr, "✗ TBD: %v\n", err)
		return core.ExitConfigError
	}
	if *asJSON {
		raw, err := json.MarshalIndentWithOption(changes, "", "  ", json.DisableHTMLEscape())
		if err != nil {
			fmt.Fprintf(stderr, "tbd status: %v\n", err)
			return core.ExitConfigError
		}
		fmt.Fprintln(stdout, string(raw))
	} else {
		for _, c := range changes {
			fmt.Fprintln(stdout, c)
		}
	}
	if len(changes) == 0 && fs.NArg() > 0 {
		fmt.Fprintf(stderr, "✗ TBD: 変更 %s は、列にも、その履歴にも無い\n", fs.Arg(0))
		return core.ExitViolation
	}
	return core.ExitOK
}

// readStatus tells about one change, or about all in the line and those that left it in the last week.
func readStatus(root string, cfg *core.Config, name string) ([]core.ChangeStatus, error) {
	state, err := readLine(root, cfg.QueuePrefix)
	if err != nil || state.Commit == "" {
		return []core.ChangeStatus{}, err
	}
	var since []string
	if name == "" {
		since = []string{"--since=7.days"}
	}
	past, err := pastLines(root, state.Commit, since...)
	if err != nil {
		return nil, err
	}
	trunk, err := gitFetchBranch(root, "origin", cfg.Trunk)
	if err != nil {
		return nil, err
	}
	shallow, err := gitRun(defaultCmdTimeout, root, "rev-parse", "--is-shallow-repository")
	if err != nil {
		return nil, gitFailure("rev-parse --is-shallow-repository", shallow, err)
	}
	undoing, err := gitRun(gitFetchTimeout, root, "log", "--no-show-signature", "-z", "--format=%H%n%B", "--grep=^This reverts commit ", trunk)
	if err != nil {
		return nil, gitFailure("log "+trunk, undoing, err)
	}
	reverts := core.ReadReverts(string(undoing.stdout))
	here, gone := state.line.Named(name, past)
	changes := make([]core.ChangeStatus, 0, len(here)+len(gone))
	for _, c := range here {
		changes = append(changes, state.line.Status(c, state.Heads[cfg.Trunk]))
	}
	for _, c := range gone {
		changes = append(changes, state.line.Ended(c, past, gitIsAncestor(root, c.SHA, trunk), strings.TrimSpace(string(shallow.stdout)) == "true", reverts))
	}
	return changes, nil
}
