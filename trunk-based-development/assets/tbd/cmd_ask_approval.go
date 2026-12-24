package main

import (
	"fmt"
	"io"
	"os"
	"time"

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
	cfg, err := loadConfig(root)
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

	sub := newSubmission(root, cfg, refName, os.Getenv("GITHUB_SHA"))
	gh := newGHClient()
	for _, p := range plans {
		for _, n := range p.Issues {
			comments, err := gh.issueComments(slug, n)
			if err == nil && !p.Requested(comments, time.Now()) {
				err = gh.createIssueComment(slug, n, p.Request(server+"/"+slug+"/commit/"+p.SHA, refName, runURL))
			}
			if err != nil {
				fmt.Fprintf(stderr, "tbd ask-approval: %v\n", err)
				sub.release(stderr)
				return core.ExitViolation
			}
		}
	}
	// Last: a hold can last until the answer comes, and nobody answers a request that was not posted.
	sub.record(stderr, func(line core.Line, now int64) core.Line { return line.Ask(sub.number, sub.sha, now) })
	return core.ExitOK
}
