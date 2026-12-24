package main

import (
	"fmt"
	"io"
	"os"

	"github.com/hironow/skills/trunk-based-development/assets/tbd/core"
)

func runAskApproval(args []string, stderr io.Writer) int {
	if len(args) != 0 {
		fmt.Fprintln(stderr, "usage: tbd ask-approval")
		return core.ExitConfigError
	}
	root, err := currentRepoRoot()
	if err != nil {
		fmt.Fprintf(stderr, "tbd ask-approval: %v\n", err)
		return core.ExitConfigError
	}
	slug, err := resolveRepoSlug(root)
	if err != nil {
		fmt.Fprintf(stderr, "tbd ask-approval: %v\n", err)
		return core.ExitConfigError
	}
	server := core.FirstNonEmpty(os.Getenv("GITHUB_SERVER_URL"), "https://github.com")
	refName := os.Getenv("GITHUB_REF_NAME")
	runURL := currentRunURL(slug)
	plans := core.BuildApprovalPlans(os.Getenv("APPROVE"), os.Getenv("REASONS"))

	gh := newGHClient()
	code := core.ExitOK
	for _, p := range plans {
		failed := requestApproval(gh, slug, p, p.Request(server+"/"+slug+"/commit/"+p.SHA, refName, runURL), stderr)
		if p.RequestedNowhere(failed) {
			fmt.Fprintf(stderr, "✗ TBD: %s の承認の依頼を、どの issue にも書けなかった。やり直しても続くなら、コメントを書ける issue の番号を本文に足して出し直す\n", p.SHA)
			code = core.ExitViolation
		}
	}
	return code
}

// requestApproval writes the request on every issue of the commit, and returns on how many it could not. Some numbers take no
// comment, such as an old pull request where pull requests are disabled.
func requestApproval(gh *ghClient, slug string, p core.ApprovalPlan, request string, stderr io.Writer) int {
	failed := 0
	for _, n := range p.Issues {
		comments, err := gh.issueComments(slug, n)
		if err == nil && !p.Requested(comments) {
			err = gh.createIssueComment(slug, n, request)
		}
		if err != nil {
			fmt.Fprintf(stderr, "! TBD: #%d に承認の依頼を書けない: %v\n", n, err)
			failed++
		}
	}
	return failed
}
