package main

import (
	"fmt"
	"io"

	"github.com/hironow/skills/trunk-based-development/assets/tbd/core"
)

// approverOf returns who approved the commit on one of the issues, and prints why it cannot use other approvals or read an issue.
func approverOf(gh *ghClient, slug, sha string, issues []int, since string, agentLogins []string, out io.Writer) string {
	for _, n := range issues {
		comments, err := gh.issueComments(slug, n)
		if err != nil {
			fmt.Fprintf(out, "! #%d のコメントを読めない: %v\n", n, err)
			continue
		}
		for _, a := range core.Approvals(comments, since, agentLogins) {
			if a.Why == "" && a.SHA != sha {
				continue
			}
			if a.Why == "" {
				a.Why = gh.whyMayNotApprove(slug, a.By)
			}
			if a.Why == "" {
				return a.By
			}
			fmt.Fprintf(out, "! @%s の %s への承認は使えない: %s\n", a.By, a.SHA, a.Why)
		}
	}
	return ""
}

func (c *ghClient) whyMayNotApprove(slug, login string) string {
	role, err := c.collaboratorPermission(slug, login)
	if err != nil {
		return err.Error()
	}
	if !core.CanApprovePermission(role) {
		return "役割が admin でも maintain でもない"
	}
	return ""
}
