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
	expired := expiredBefore(now)
	var approvals []Approval
	for _, c := range comments {
		a := Approval{SHA: ApprovalSHA(c.Body), By: c.UserLogin}
		if a.SHA == "" || c.CreatedAt < since || c.UserType != "User" {
			continue
		}
		switch {
		case c.App != nil:
			a.Why = "GitHub App を通したコメントは、本人のアカウントでも人の承認と数えない。GitHub の画面で書く"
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

// CommitApproval is what is known about the approval of one commit.
type CommitApproval struct {
	SHA string
	// Requested means that the queue has asked people for it, and that the request has not expired.
	Requested bool
	// By is the person who approved it.
	By string
	// Unread means that something could not be read, for example an issue: there can be an approval all the same.
	Unread bool
}

// MissingApproval returns the first commit that people were asked about and did not approve: without it the next attempt of a run only
// stops again. It leaves out a commit whose request has expired, because nobody but the next attempt asks again.
func MissingApproval(commits []CommitApproval) string {
	for _, c := range commits {
		if c.isMissing() {
			return c.SHA
		}
	}
	return ""
}

func (c CommitApproval) isMissing() bool { return c.Requested && c.By == "" && !c.Unread }

// NoteApprovals records which commits of c still have no valid approval, as long as its run waits for them. A commit that was listed stays
// until its approval is there, also when nobody can read it, or when the request has expired.
func (l Line) NoteApprovals(c LineChange, commits []CommitApproval) Line {
	return l.write(c.Number, c.SHA, "承認を待つコミットが変わった", func(c *LineChange) {
		if c.Result != ResultAsked {
			return
		}
		var awaiting []string
		for _, a := range commits {
			if a.isMissing() || a.By == "" && slices.Contains(c.AwaitingApproval, a.SHA) {
				awaiting = append(awaiting, a.SHA)
			}
		}
		slices.Sort(awaiting)
		c.AwaitingApproval = awaiting
	})
}

func expiredBefore(now time.Time) string { return now.Add(-ApprovalLife).UTC().Format(time.RFC3339) }

func IsWholeSHA(sha string) bool { return len(sha) == wholeSHALen }

// rewritten reports whether the comment was edited: everybody with write access can edit the comments of others.
func (c IssueComment) rewritten() bool { return c.UpdatedAt != c.CreatedAt }

// Request asks for the approval. It ends with the line that the person copies.
func (p ApprovalPlan) Request(commitURL, branch, runURL string) string {
	return fmt.Sprintf("%s\nコミット: %s （queue: `%s`、検証: %s）\n理由（id は .tbd/checkpoints.txt）:\n%s\n"+
		"admin / maintain の人が差分を確認し、承認するなら、次の 1 行だけをそのままコピーして、この issue にコメントする。queue の検証をやり直して trunk に入る。承認は 24 時間有効で、積み直しや出し直しの後も、中身が同じなら引き継ぐ。\n```\n%s\n```",
		p.title(), commitURL, branch, runURL, p.Why, p.command())
}

// Requested reports whether the queue asked for the approval already. An answer to an older request would have expired.
func (p ApprovalPlan) Requested(comments []IssueComment, now time.Time) bool {
	expired := expiredBefore(now)
	return slices.ContainsFunc(comments, func(c IssueComment) bool {
		return c.UserType == "Bot" && c.CreatedAt >= expired && !c.rewritten() && strings.HasPrefix(c.Body, p.title()) && slices.Contains(strings.Split(c.Body, "\n"), p.command())
	})
}

// RequestedNowhere reports whether nobody is asked, because the request could not be written on so many of the issues.
func (p ApprovalPlan) RequestedNowhere(failed int) bool {
	return failed > 0 && failed == len(p.Issues)
}

func (p ApprovalPlan) title() string {
	return "⏳ 人の承認待ち（TBD-AWAITING-APPROVAL " + p.Short + "）"
}

func (p ApprovalPlan) command() string { return "/tbd approve " + p.SHA }
