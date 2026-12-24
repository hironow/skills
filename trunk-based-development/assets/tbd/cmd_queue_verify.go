package main

import (
	"fmt"
	"io"
	"os"
	"slices"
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
		return reportStale(root, os.Getenv("GITHUB_REF_NAME"), stdout, stderr)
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
	res, err := evalCheckCommits(root, os.Getenv("GITHUB_REPOSITORY"), cfg, newGHClient(), []string{trunk + ".." + sha}, false, stdout)
	if err != nil {
		fmt.Fprintf(stderr, "tbd queue-verify: %v\n", err)
		return core.ExitConfigError
	}
	awaiting := res.ExitCode == core.ExitAwaiting
	if awaiting || res.ExitCode == core.ExitOK {
		if code := verifyExternalCheck(root, cfg, sha, stdout, stderr); code != core.ExitOK {
			return code
		}
	}
	writeCheckCommitsResult(res, stdout)
	if awaiting {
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

// reportStale asks GitHub first whether the entry is still in the queue: tbd land submits a stale change again, and
// a change that was withdrawn must not come back. This job has no rights for git.
func reportStale(root, branch string, stdout, stderr io.Writer) int {
	slug, err := resolveRepoSlug(root)
	if err != nil {
		fmt.Fprintf(stderr, "tbd queue-verify: %v\n", err)
		return core.ExitConfigError
	}
	refs, err := newGHClient().matchingHeadRefs(slug, branch)
	if err != nil {
		fmt.Fprintf(stderr, "✗ TBD: trunk が先に進んだが、%s が queue にあるか分からない: %v\n", branch, err)
		return core.ExitNoResult
	}
	if !slices.ContainsFunc(refs, func(r ghMatchingRef) bool { return r.Ref == "refs/heads/"+branch }) {
		fmt.Fprintf(stderr, "✗ TBD: %s は queue に無い（取り下げたか、別の run が反映した）\n", branch)
		return core.ExitViolation
	}
	fmt.Fprintln(stdout, "TBD-STALE: trunk が先に進んでいる。tbd land が rebase して出し直す")
	return core.ExitViolation
}

// verifyExternalCheck reads the check of the other GitHub App once. A run that waits for it uses no runner:
// approve-requeue starts the run again when the check has ended.
func verifyExternalCheck(root string, cfg *core.Config, sha string, stdout, stderr io.Writer) int {
	check := cfg.ExternalCheck
	if check.AppID == 0 || !evalBuildNeeded(root, cfg, core.StageVerify, "").Needed {
		return core.ExitOK
	}
	slug, err := resolveRepoSlug(root)
	if err != nil {
		fmt.Fprintf(stderr, "tbd queue-verify: %v\n", err)
		return core.ExitConfigError
	}
	runs, err := newGHClient().listCheckRuns(slug, sha, check.Name, check.AppID)
	if err != nil {
		fmt.Fprintf(stderr, "✗ TBD: %s を読めない（job の checks: read を確かめる）。結果が出ていないとして扱う: %v\n", check.Name, err)
		return core.ExitNoResult
	}
	res := core.EvalExternalCheck(check.AppID, check.Name, runs)
	if !res.Done {
		_ = writeGitHubOutput(map[string]string{"waiting": "true"})
		fmt.Fprintf(stdout, "⏳ %s の結果を待つ（今は %s）。結果が出たら検証をやり直す\n", check.Name, res.State)
		return core.ExitNoResult
	}
	fmt.Fprintln(stdout, res.Message)
	return res.ExitCode
}
