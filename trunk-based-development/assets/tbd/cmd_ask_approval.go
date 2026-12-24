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
	code := core.ExitOK
	if err := s.report(s.changeOf(branch, os.Getenv("GITHUB_SHA")), core.ResultAsked); err != nil {
		fmt.Fprintf(stderr, "✗ TBD: %v\n", err)
		code = core.ExitViolation
	}
	plans := core.BuildApprovalPlans(os.Getenv("APPROVE"), os.Getenv("REASONS"))
	for _, p := range plans {
		for _, n := range p.Issues {
			comments, err := s.gh.issueComments(s.slug, n)
			if err == nil && !p.Requested(comments, time.Now()) {
				err = s.gh.createIssueComment(s.slug, n, p.Request(server+"/"+s.slug+"/commit/"+p.SHA, branch, runURL))
			}
			if err != nil {
				fmt.Fprintf(stderr, "tbd ask-approval: %v\n", err)
				return core.ExitViolation
			}
		}
	}
	return code
}
