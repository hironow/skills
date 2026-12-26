package main

import (
	"fmt"
	"io"
	"os"
	"time"

	"github.com/hironow/skills/trunk-based-development/assets/tbd/core"
)

func runAskApproval(args []string, stdout, stderr io.Writer) int {
	if len(args) != 0 {
		fmt.Fprintln(stderr, "usage: tbd ask-approval")
		return core.ExitConfigError
	}
	s, err := jobSettler(stdout, stderr)
	if err != nil {
		fmt.Fprintf(stderr, "tbd ask-approval: %v\n", err)
		return core.ExitConfigError
	}
	server := core.FirstNonEmpty(os.Getenv("GITHUB_SERVER_URL"), "https://github.com")
	branch, runURL := os.Getenv("GITHUB_REF_NAME"), currentRunURL(s.slug)
	plans := core.BuildApprovalPlans(os.Getenv("APPROVE"), os.Getenv("REASONS"))
	c, code := s.changeOf(branch, os.Getenv("GITHUB_SHA")), core.ExitOK
	if err := s.record(c, func(l core.Line) core.Line { return l.Ask(c, plans) }); err != nil {
		fmt.Fprintf(stderr, "✗ TBD: %v\n", err)
		code = core.ExitViolation
	}
	for _, p := range plans {
		failed := s.requestApproval(p, p.Request(server+"/"+s.slug+"/commit/"+p.SHA, branch, runURL))
		if p.RequestedNowhere(failed) {
			fmt.Fprintf(stderr, "✗ TBD: %s の承認の依頼を、どの issue にも書けなかった。やり直しても続くなら、コメントを書ける issue の番号を本文に足して出し直す\n", p.SHA)
			code = core.ExitViolation
		}
	}
	return code
}

// requestApproval writes the request on every issue of the commit, and returns on how many it could not. Some numbers take no
// comment, such as an old pull request where pull requests are disabled.
func (s settler) requestApproval(p core.ApprovalPlan, request string) int {
	failed := 0
	for _, n := range p.Issues {
		comments, err := s.gh.issueComments(s.slug, n)
		if err == nil && !p.Requested(comments, time.Now()) {
			err = s.gh.createIssueComment(s.slug, n, request)
		}
		if err != nil {
			fmt.Fprintf(s.stderr, "! TBD: #%d に承認の依頼を書けない: %v\n", n, err)
			failed++
		}
	}
	return failed
}
