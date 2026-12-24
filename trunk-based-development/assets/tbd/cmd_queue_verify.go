package main

import (
	"fmt"
	"io"
	"strings"

	"github.com/hironow/skills/trunk-based-development/assets/tbd/core"
)

func runQueueVerify(args []string, stdout, stderr io.Writer) (code int) {
	defer func() {
		if core.IsFinalPolicyVerdict(code) {
			_ = writeGitHubOutput(map[string]string{"judged": "true"})
		}
	}()
	if len(args) != 0 {
		fmt.Fprintln(stderr, "usage: tbd queue-verify")
		return core.ExitConfigError
	}
	root, err := currentRepoRoot()
	if err != nil {
		fmt.Fprintf(stderr, "tbd queue-verify: %v\n", err)
		return core.ExitConfigError
	}
	cfg, err := loadConfig(root)
	if err != nil {
		fmt.Fprintf(stderr, "tbd queue-verify: %v\n", err)
		return core.ExitConfigError
	}
	sha, err := gitRevParse(root, "HEAD")
	if err != nil {
		fmt.Fprintf(stderr, "tbd queue-verify: %v\n", err)
		return core.ExitConfigError
	}
	trunk := "origin/" + cfg.Trunk
	upToDate, err := gitCheckAncestor(root, trunk, sha)
	if err != nil {
		fmt.Fprintf(stderr, "tbd queue-verify: %v\n", err)
		return core.ExitConfigError
	}
	if !upToDate {
		fmt.Fprintln(stdout, "TBD-STALE: trunk が先に進んでいる。tbd land が rebase して出し直す")
		return core.ExitViolation
	}
	shas, err := gitRevListReverse(root, []string{trunk + ".." + sha})
	if err != nil {
		fmt.Fprintf(stderr, "tbd queue-verify: %v\n", err)
		return core.ExitConfigError
	}
	if len(shas) == 0 {
		fmt.Fprintln(stdout, "trunk に対して新しいコミットがない")
		return core.ExitViolation
	}
	res, err := evalCheckCommitsWithConfig(root, cfg, []string{trunk + ".." + sha}, false)
	if err != nil {
		fmt.Fprintf(stderr, "tbd queue-verify: %v\n", err)
		return core.ExitConfigError
	}
	writeCheckCommitsResult(res, stdout)
	if res.ExitCode == core.ExitAwaiting {
		_ = writeGitHubOutput(map[string]string{
			"awaiting": "true",
			"approve":  strings.Join(core.FormatNeedsApprovalLines(res.NeedsApproval), "\n"),
			"reasons":  strings.Join(core.FormatReasonLines(res.Reasons), "\n"),
		})
		return core.ExitAwaiting
	}
	if res.ExitCode != core.ExitOK {
		return res.ExitCode
	}
	return runRedGateWithConfig(root, []string{trunk + ".." + sha}, core.ExitNoResult, stderr)
}
