package core

import (
	"fmt"
	"slices"
	"strings"
	"time"
)

const wholeSHALen = 40

// Approval is what a person wrote about one commit. Why says why it cannot be used; it is empty when it can.
type Approval struct{ SHA, By, Why string }

// Approvals reads what people approved on an issue since a time. Only a whole SHA names a commit: somebody can make
// another commit with the same beginning.
func Approvals(comments []IssueComment, since string, now time.Time, agentLogins []string) []Approval {
	expired := now.Add(-ApprovalLife).UTC().Format(time.RFC3339)
	var approvals []Approval
	for _, c := range comments {
		a := Approval{SHA: ApprovalSHA(c.Body), By: c.UserLogin}
		if a.SHA == "" || c.CreatedAt < since || c.UserType != "User" {
			continue
		}
		switch {
		case !c.byPerson(agentLogins):
			a.Why = "agent のアカウントは承認できない"
		case c.rewritten():
			a.Why = "書き直されたコメントは使えない。新しいコメントで承認する"
		case !IsWholeSHA(a.SHA):
			a.Why = "SHA の先頭だけでは承認できない。40 桁で書く"
		case c.CreatedAt < expired:
			a.Why = fmt.Sprintf("書いてから %.0f 時間を過ぎた。もう一度承認する", ApprovalLife.Hours())
		}
		approvals = append(approvals, a)
	}
	return approvals
}

func IsWholeSHA(sha string) bool { return len(sha) == wholeSHALen }

// rewritten reports whether the comment was edited: everybody with write access can edit the comments of others.
func (c IssueComment) rewritten() bool { return c.UpdatedAt != c.CreatedAt }

// Request asks for the approval. It ends with the line that the person copies.
func (p ApprovalPlan) Request(commitURL, branch, runURL string) string {
	return fmt.Sprintf("%s\nコミット: %s （queue: `%s`、検証: %s）\n理由（id は .tbd/checkpoints.txt）:\n%s\n"+
		"admin / maintain の人が差分を確認し、承認するなら、次の 1 行だけをそのままコピーして、この issue にコメントする。queue の検証をやり直して trunk に入る。\n```\n%s\n```",
		p.title(), commitURL, branch, runURL, p.Why, p.command())
}

// Requested reports whether the queue asked for the approval already.
func (p ApprovalPlan) Requested(comments []IssueComment) bool {
	return slices.ContainsFunc(comments, func(c IssueComment) bool {
		return c.UserType == "Bot" && !c.rewritten() && strings.HasPrefix(c.Body, p.title()) && slices.Contains(strings.Split(c.Body, "\n"), p.command())
	})
}

func (p ApprovalPlan) title() string {
	return "⏳ 人の承認待ち（TBD-AWAITING-APPROVAL " + p.Short + "）"
}

func (p ApprovalPlan) command() string { return "/tbd approve " + p.SHA }
