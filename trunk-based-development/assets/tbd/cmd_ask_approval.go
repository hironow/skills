package main

import (
	"fmt"
	"io"
	"os"

	"github.com/hironow/skills/trunk-based-development/assets/tbd/core"
)

func runAskApproval(args []string, stdout, stderr io.Writer) int {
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
	runID := os.Getenv("GITHUB_RUN_ID")
	runURL := currentRunURL(slug)
	next := core.FormatApprovalNextHint(os.Getenv("JUDGED"), runID)
	plans := core.BuildApprovalPlans(os.Getenv("APPROVE"), os.Getenv("REASONS"))

	sub := newSubmission(root, cfg, refName, os.Getenv("GITHUB_SHA"))
	gh := newGHClient()
	for _, p := range plans {
		for _, n := range p.Issues {
			comments, _ := gh.issueComments(slug, n)
			if core.HasAwaitingMarker(comments, p.Marker) {
				continue
			}
			if who, err := gh.isApproved(slug, p.SHA, p.Issues, "", cfg.Policy.AgentLogins); err == nil && who != "" {
				fmt.Fprintf(stdout, "✓ %s は @%s が承認済み。%s\n", p.Short, who, next)
				continue
			}
			body := fmt.Sprintf("⏳ 人の承認待ち（%s）\nコミット: %s/%s/commit/%s （queue: `%s`、検証: %s）\n理由（id は .tbd/checkpoints.txt）:\n%s\nadmin / maintain の人が差分を確認し、承認するなら次の 1 行だけをこの issue にコメントする。queue の検証をやり直して trunk に入る。\n/tbd approve %s",
				p.Marker, server, slug, p.SHA, refName, runURL, p.Why, p.Short)
			commentID, err := gh.createIssueComment(slug, n, body)
			if err != nil {
				fmt.Fprintf(stderr, "tbd ask-approval: %v\n", err)
				sub.release(stderr)
				return core.ExitViolation
			}
			if commentID != 0 {
				if who, err := gh.isApproved(slug, p.SHA, p.Issues, "", cfg.Policy.AgentLogins); err == nil && who != "" {
					_ = gh.updateIssueComment(slug, commentID, fmt.Sprintf("✓ 承認済み（%s）。%s", p.Marker, next))
				}
			}
		}
	}
	// Last: a hold can last until the answer comes, and nobody answers a request that was not posted.
	sub.record(stderr, func(line core.Line, now int64) core.Line { return line.Ask(sub.number, sub.sha, now) })
	return core.ExitOK
}
