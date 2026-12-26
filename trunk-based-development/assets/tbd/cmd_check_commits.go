package main

import (
	"fmt"
	"io"
	"os"
	"slices"

	"github.com/hironow/skills/trunk-based-development/assets/tbd/core"
)

func runCheckCommits(args []string, stdout, stderr io.Writer) int {
	revArgs, deferApproval, ok := core.ParseCheckCommitsArgs(args, os.Getenv("TBD_APPROVAL") == "defer")
	if !ok {
		fmt.Fprintln(stderr, "usage: tbd check-commits [--defer] <range | base head>")
		return core.ExitConfigError
	}
	root, err := currentRepoRoot()
	if err != nil {
		fmt.Fprintf(stderr, "tbd check-commits: %v\n", err)
		return core.ExitConfigError
	}
	cfg, err := loadConfig(root)
	if err != nil {
		fmt.Fprintf(stderr, "tbd check-commits: %v\n", err)
		return core.ExitConfigError
	}
	return runCheckCommitsWithConfig(root, cfg, revArgs, deferApproval, stdout, stderr)
}

func runCheckCommitsWithConfig(root string, cfg *core.Config, revArgs []string, deferApproval bool, stdout, stderr io.Writer) int {
	res, err := evalCheckCommits(root, os.Getenv("GITHUB_REPOSITORY"), cfg, newGHClient(), revArgs, deferApproval, stdout)
	if err != nil {
		fmt.Fprintf(stderr, "tbd check-commits: %v\n", err)
		return core.ExitConfigError
	}
	writeCheckCommitsResult(res, stdout)
	return res.ExitCode
}

// evalCheckCommits looks for approvals on GitHub only when it knows the repository there.
func evalCheckCommits(root, slug string, cfg *core.Config, gh *ghClient, revArgs []string, deferApproval bool, stdout io.Writer) (core.CheckCommitsResult, error) {
	shas, err := gitRevListReverse(root, revArgs)
	if err != nil {
		return core.CheckCommitsResult{}, err
	}
	in := core.CheckCommitsInput{
		CurrentCfg:    cfg,
		DeferApproval: deferApproval,
		Commits:       make([]core.CommitRecord, 0, len(shas)),
	}
	if len(shas) > 0 {
		if parent, err := gitRevParse(root, shas[0]+"^"); err == nil && parent != "" {
			in.BaseCfg, in.BaseConfigInvalid = loadConfigAtRev(root, parent)
		}
	}
	for _, sha := range shas {
		rec, err := collectCommitRecord(root, cfg, sha)
		if err != nil {
			return core.CheckCommitsResult{}, err
		}
		in.Commits = append(in.Commits, rec)
	}
	res := core.CheckCommits(in)
	if !deferApproval && res.SoftFails > 0 && slug != "" {
		resolveApprovals(root, slug, gh, &in, stdout)
		res = core.CheckCommits(in)
	}
	return res, nil
}

func resolveApprovals(root, slug string, gh *ghClient, in *core.CheckCommitsInput, stdout io.Writer) {
	for i := range in.Commits {
		c := &in.Commits[i]
		if !core.NeedsApprovalCheck(*c) {
			continue
		}
		issues := core.IssuesOf(c.Body)
		if len(issues) == 0 {
			continue
		}
		c.ApprovedBy, _, _ = approverOf(root, gh, slug, c.SHA, issues, "", in.AgentLogins(), stdout)
	}
}

func writeCheckCommitsResult(res core.CheckCommitsResult, stdout io.Writer) {
	for _, line := range res.Lines {
		fmt.Fprintln(stdout, line)
	}
	if res.ExitCode == core.ExitAwaiting {
		fmt.Fprintln(stdout, "TBD-AWAITING-APPROVAL: 人の承認が必要なコミットがある")
		for _, line := range res.NeedsApproval {
			fmt.Fprintln(stdout, line)
		}
		for _, line := range res.Reasons {
			fmt.Fprintln(stdout, line)
		}
	}
}

func collectCommitRecord(root string, cfg *core.Config, sha string) (core.CommitRecord, error) {
	parents, email, subject, body, err := gitCommitMeta(root, sha)
	if err != nil {
		return core.CommitRecord{}, err
	}
	signed, err := gitIsSigned(root, sha)
	if err != nil {
		return core.CommitRecord{}, err
	}
	rec := core.CommitRecord{
		SHA:         sha,
		Parents:     parents,
		AuthorEmail: email,
		Subject:     subject,
		Body:        body,
		Signed:      signed,
	}
	if len(parents) > 1 {
		return rec, nil
	}
	if targets := core.RevertTargets(subject, body); len(targets) > 0 {
		rec.IsGenuineRevert, err = gitGenuineRevert(root, sha, targets)
		if err != nil {
			return core.CommitRecord{}, err
		}
		if rec.IsGenuineRevert {
			return rec, nil
		}
	}
	numstat, err := gitCommitNumstat(root, sha)
	if err != nil {
		return core.CommitRecord{}, err
	}
	allFiles, deletedFiles, err := gitCommitChangedFiles(root, sha)
	if err != nil {
		return core.CommitRecord{}, err
	}
	rec.Numstat = numstat
	rec.ChangedFiles = allFiles
	rec.DeletedFiles = deletedFiles

	if !core.HasTrailer("TBD-Test-Change", body) {
		testFiles := core.FilterTestFiles(allFiles, cfg.TestPathRes)
		if len(testFiles) > 0 {
			added, err := gitCommitAddedLines(root, sha, testFiles)
			if err != nil {
				return core.CommitRecord{}, err
			}
			rec.AddedTestLines = added
		}
	}
	if slices.Contains(allFiles, configRelPath) {
		rec.CommitCfg, rec.CommitConfigInvalid = loadConfigAtRev(root, sha)
	}
	return rec, nil
}
