package main

import (
	"fmt"
	"io"
	"time"

	"github.com/hironow/skills/trunk-based-development/assets/tbd/core"
)

// approverOf returns who approved the commit, or another one with the same content, on one of the issues. It prints why it
// cannot use other approvals or read an issue.
func approverOf(root string, gh *ghClient, slug, sha string, issues []int, since string, agentLogins []string, out io.Writer) string {
	for _, n := range issues {
		comments, err := gh.issueComments(slug, n)
		if err != nil {
			fmt.Fprintf(out, "! #%d のコメントを読めない: %v\n", n, err)
			continue
		}
		for _, a := range core.Approvals(comments, since, time.Now(), agentLogins) {
			if a.Why == "" && a.SHA != sha {
				if a.Why, err = whyApprovalDoesNotStick(root, a.SHA, sha); err != nil {
					a.Why = err.Error()
				}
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

// whyApprovalDoesNotStick compares the commits with everything between them. With an error nobody knows whether it sticks.
func whyApprovalDoesNotStick(root, approved, wanted string) (string, error) {
	if err := gitFetchCommit(root, approved); err != nil {
		return "", err
	}
	contents := make([][]string, 4)
	for i, revs := range []string{approved + "^!", wanted + "^!", approved + "^.." + wanted + "^", wanted + "^.." + approved + "^"} {
		var err error
		if contents[i], err = gitContents(root, revs); err != nil {
			return "", err
		}
	}
	return core.WhyApprovalDoesNotStick(contents[0], contents[1], contents[2], contents[3]), nil
}
