package main

import (
	"errors"
	"fmt"
	"io"
	"time"

	"github.com/hironow/skills/trunk-based-development/assets/tbd/core"
)

// approverOf returns who approved the commit, or another one with the same content, and on which of the issues. It prints why it
// cannot use other approvals or read an issue. With an error, nobody knows whether somebody approved.
func approverOf(root string, gh *ghClient, slug, sha string, issues []int, since string, agentLogins []string, out io.Writer) (who string, issue int, unread error) {
	for _, n := range issues {
		comments, err := gh.issueComments(slug, n)
		if err != nil {
			fmt.Fprintf(out, "! #%d のコメントを読めない: %v\n", n, err)
			unread = errors.Join(unread, err)
			continue
		}
		for _, a := range core.Approvals(comments, since, time.Now(), agentLogins) {
			if a.Why == "" && a.SHA != sha {
				a.Why, err = whyApprovalDoesNotStick(root, a.SHA, sha)
			}
			if a.Why == "" && err == nil {
				a.Why, err = gh.whyMayNotApprove(slug, a.By)
			}
			if err != nil {
				a.Why, unread, err = err.Error(), errors.Join(unread, err), nil
			}
			if a.Why == "" {
				return a.By, n, nil
			}
			fmt.Fprintf(out, "! @%s の %s への承認は使えない: %s\n", a.By, a.SHA, a.Why)
		}
	}
	return "", 0, unread
}

func (c *ghClient) whyMayNotApprove(slug, login string) (string, error) {
	role, err := c.collaboratorPermission(slug, login)
	if err != nil {
		return "", err
	}
	if !core.CanApprovePermission(role) {
		return "役割が admin でも maintain でもない", nil
	}
	return "", nil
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
