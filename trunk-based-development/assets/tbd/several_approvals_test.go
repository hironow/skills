package main

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/hironow/skills/trunk-based-development/assets/tbd/core"
)

// commentAgo is a comment on issue 2 that somebody wrote so long ago.
func commentAgo(ago time.Duration, login, kind, app, body string) string {
	return fmt.Sprintf(`{"user":{"login":%q,"type":%q},"performed_via_github_app":%s,"created_at":%[4]q,"updated_at":%[4]q,"body":%q}`,
		login, kind, app, time.Now().Add(-ago).UTC().Format(time.RFC3339), body)
}

func approvedAgo(ago time.Duration, sha string) string {
	return commentAgo(ago, "owner", "User", "null", "/tbd "+"approve "+sha)
}

func askedAgo(ago time.Duration, sha string) string {
	return commentAgo(ago, "github-actions[bot]", "Bot", `{"id":2}`, core.BuildApprovalPlans(sha+" 2", "")[0].Request("commit", "queue/x", "run"))
}

// twoCommits makes a change whose second attempt began ten minutes ago and stopped for an approval. The first commit is on issue 2.
func twoCommits(t *testing.T, gh submissionGH, message string) (r submittedRepo, first, second string) {
	t.Helper()
	r = newSubmittedRepo(t, gh, "1-%s")
	first = r.verified
	r = r.withOneMore(t, message)
	return r, first, r.verified
}

// withOneMore puts another commit on top of the change.
func (r submittedRepo) withOneMore(t *testing.T, message string) submittedRepo {
	t.Helper()
	runGitOut(t, r.dir, "checkout", "--quiet", "--detach", r.verified)
	runGitOut(t, r.dir, "commit", "--quiet", "--allow-empty", "-m", message)
	r.verified = headOf(t, r.dir)
	r.branch = "queue/" + core.SubmissionName(1, r.verified)
	runGitOut(t, r.dir, "push", "--quiet", "origin", "HEAD:refs/heads/"+r.branch)
	r.setRun(t, "completed", "failure")
	writeFile(t, r.run, fmt.Sprintf(`{"id":7,"status":"completed","conclusion":"failure","run_attempt":2,"run_started_at":%q,"head_sha":%q,"head_branch":%q}`,
		time.Now().Add(-10*time.Minute).UTC().Format(time.RFC3339), r.verified, r.branch), 0o600)
	return r
}

const secondAttemptEnded = "completed 7 2"

// startsAgain tells whether the run starts again after an event, with these comments on issue 2. Without an event it is the one of setEvent.
func (r submittedRepo) startsAgain(t *testing.T, event string, comments ...string) (starts bool, out string) {
	t.Helper()
	r.updateLine(t, func(l core.Line) core.Line {
		l.Changes = []core.LineChange{{Number: 1, Patch: "one", SHA: r.verified, Base: r.base, Result: core.ResultAsked}}
		return l
	})
	writeFile(t, r.calls, "", 0o600)
	writeFile(t, r.approvals, "["+strings.Join(comments, ",")+"]", 0o600)
	code, out, errOut := r.tbd(t, append([]string{"approve-requeue"}, strings.Fields(event)...)...)
	if code != core.ExitOK {
		t.Fatalf("exit %d\nout=%s\nerr=%s", code, out, errOut)
	}
	return r.called(t, "/rerun-failed-jobs"), out
}

func TestARunStartsAgainWhenNoOtherApprovalIsMissing(t *testing.T) {
	t.Parallel()
	r, first, second := twoCommits(t, newSubmissionGH(t), "feat: the second commit #2")
	r.verified = first
	beforeTheRebase := r.submittedBefore(t, "feat: verified #2")
	r.verified = second
	const before, during = 20 * time.Minute, time.Minute // the attempt began between them
	for _, tc := range []struct {
		name     string
		comments []string
		missing  string // the commit whose approval the run still waits for
	}{
		{"one is approved twice", []string{askedAgo(time.Hour, first), askedAgo(time.Hour, second), approvedAgo(before, first), approvedAgo(during, first)}, second},
		{"one is approved", []string{askedAgo(time.Hour, first), askedAgo(time.Hour, second), approvedAgo(during, second)}, first},
		{"an agent approved the other one", []string{
			askedAgo(time.Hour, first), askedAgo(time.Hour, second), approvedAgo(during, second),
			commentAgo(during, "owner", "User", `{"id":1}`, "/tbd "+"approve "+first),
		}, first},
		{"the other one was approved before the attempt", []string{askedAgo(time.Hour, first), askedAgo(time.Hour, second), approvedAgo(before, first), approvedAgo(during, second)}, ""},
		{"the other one was approved before a rebase", []string{askedAgo(time.Hour, first), askedAgo(time.Hour, second), approvedAgo(before, beforeTheRebase), approvedAgo(during, second)}, ""},
		{"nobody was asked about the other one", []string{askedAgo(time.Hour, second), approvedAgo(during, second)}, ""},
		{"only a new attempt asks again about the other one", []string{askedAgo(25*time.Hour, first), approvedAgo(24*time.Hour+time.Minute, first), askedAgo(time.Hour, second), approvedAgo(during, second)}, ""},
	} {
		if starts, out := r.startsAgain(t, secondAttemptEnded, tc.comments...); starts != (tc.missing == "") || !strings.Contains(out, tc.missing) {
			t.Errorf("%s: the run starts = %v, want that it waits for %q\n%s", tc.name, starts, tc.missing, out)
		}
	}
}

func TestAnApprovalThatNobodyCanReadHoldsNoRun(t *testing.T) {
	t.Parallel()
	r, first, second := twoCommits(t, newSubmissionGH(t), "feat: the second commit #2, #404")
	if starts, out := r.startsAgain(t, secondAttemptEnded, askedAgo(time.Hour, first), askedAgo(time.Hour, second), approvedAgo(time.Minute, first)); !starts {
		t.Errorf("the run waits, and the approval can be on the issue that cannot be read\n%s", out)
	}
}

func TestAnAgentAccountApprovesNoOtherCommitOfTheChange(t *testing.T) {
	t.Parallel()
	r, first, second := twoCommits(t, newSubmissionGH(t), "feat: the second commit #2")
	r.agentsUseOwner(t)
	byAPerson := commentAgo(time.Minute, "alice", "User", "null", "/tbd "+"approve "+second)
	if starts, out := r.startsAgain(t, secondAttemptEnded, askedAgo(time.Hour, first), askedAgo(time.Hour, second), approvedAgo(time.Minute, first), byAPerson); starts || !strings.Contains(out, "@alice") || !strings.Contains(out, first) {
		t.Errorf("the run starts = %v, want that it waits for a person who approves %s\n%s", starts, first, out)
	}
}

func TestASecondApprovalOfACommitIsNotTheOneOfTheOther(t *testing.T) {
	t.Parallel()
	r, first, second := twoCommits(t, newSubmissionGH(t), "feat: the second commit #2")
	r.setEvent(t, "issue_comment", fmt.Sprintf(`{"issue":{"number":2},"comment":{"id":2,"body":%q}}`, "/tbd "+"approve "+first))
	if starts, out := r.startsAgain(t, "", askedAgo(time.Hour, first), askedAgo(time.Hour, second), approvedAgo(20*time.Minute, first), approvedAgo(0, first)); starts || !strings.Contains(out, second) {
		t.Errorf("the run starts = %v, want that it waits for %s\n%s", starts, second, out)
	}
}

func TestASecondApprovalOfACommitStartsNothing(t *testing.T) {
	t.Parallel()
	r := newSubmittedRepo(t, newSubmissionGH(t), "1-%s")
	writeFile(t, r.approvals, "["+approvedAgo(20*time.Minute, r.verified)+","+approvedAgo(0, r.verified)+"]", 0o600)
	r.setEvent(t, "issue_comment", fmt.Sprintf(`{"issue":{"number":2},"comment":{"id":2,"body":%q}}`, "/tbd "+"approve "+r.verified))
	for _, tc := range []struct{ name, status, conclusion, says string }{
		{"the check goes on", "in_progress", "", "まだ検証している"},
		{"the check has passed", "completed", "success", "承認を見て通っている"},
		{"the change has left the queue", "", "", "queue に無い"},
	} {
		r.setRun(t, tc.status, tc.conclusion)
		if tc.status == "" {
			writeFile(t, r.refs, "[]", 0o600)
		}
		code, out, errOut := r.tbd(t, "approve-requeue")
		if code != core.ExitOK || !strings.Contains(out, tc.says) || r.called(t, "/rerun-failed-jobs") || r.called(t, "/dispatches") {
			t.Errorf("%s: exit %d, want %q and no run\nout=%s\nerr=%s", tc.name, code, tc.says, out, errOut)
		}
	}
}
