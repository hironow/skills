package main

import (
	"fmt"
	"io"

	"github.com/hironow/skills/trunk-based-development/assets/tbd/core"
)

func runRedGate(args []string, stderr io.Writer) int {
	root, err := currentRepoRoot()
	if err != nil {
		fmt.Fprintf(stderr, "tbd red-gate: %v\n", err)
		return core.ExitConfigError
	}
	cfg, err := loadConfig(root)
	if err != nil {
		fmt.Fprintf(stderr, "tbd red-gate: %v\n", err)
		return core.ExitConfigError
	}
	revArgs := args
	if len(revArgs) == 0 {
		revArgs = []string{"origin/" + cfg.Trunk + "..HEAD"}
	}
	return runRedGateWithConfig(root, revArgs, core.ExitOK, stderr)
}

func runRedGateWithConfig(root string, revArgs []string, unreadable int, stderr io.Writer) int {
	slug, err := resolveRepoSlug(root)
	if err != nil {
		fmt.Fprintf(stderr, "警告: red-gate を確認できない（%v）\n", err)
		return unreadable
	}
	return redGate(root, slug, newGHClient(), revArgs, unreadable, stderr)
}

// redGate returns unreadable when it cannot find out whether the trunk is red. A terminal may go on without the answer,
// because the queue asks again.
func redGate(root, slug string, gh *ghClient, revArgs []string, unreadable int, stderr io.Writer) int {
	openIssues, err := gh.openIssuesByLabel(slug, "trunk-red")
	if err != nil {
		fmt.Fprintf(stderr, "警告: trunk-red の確認に失敗（%v）\n", err)
		return unreadable
	}
	if len(openIssues) == 0 {
		return core.ExitOK
	}
	shas, err := gitRevListReverse(root, revArgs)
	if err != nil {
		fmt.Fprintf(stderr, "tbd red-gate: %v\n", err)
		return core.ExitConfigError
	}
	commits := make([]core.CommitRecord, 0, len(shas))
	for _, sha := range shas {
		_, _, subject, body, err := gitCommitMeta(root, sha)
		if err != nil {
			fmt.Fprintf(stderr, "tbd red-gate: %v\n", err)
			return core.ExitConfigError
		}
		genuine, err := gitGenuineRevert(root, sha, core.RevertTargets(subject, body))
		if err != nil {
			fmt.Fprintf(stderr, "tbd red-gate: %v\n", err)
			return core.ExitConfigError
		}
		commits = append(commits, core.CommitRecord{SHA: sha, Subject: subject, Body: body, IsGenuineRevert: genuine})
	}
	res := core.EvalRedGate(openIssues, commits)
	if !res.OK {
		fmt.Fprintln(stderr, "✗ "+res.Message)
		return core.ExitViolation
	}
	return core.ExitOK
}
