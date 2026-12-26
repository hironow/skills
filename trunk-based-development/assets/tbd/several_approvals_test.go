package main

import (
	"errors"
	"fmt"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/goccy/go-json"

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

// awaiting returns the commits that wait for an approval, as other programs read them from the line and from tbd status.
func (r submittedRepo) awaiting(t *testing.T) (inLine, inStatus []string) {
	t.Helper()
	type change struct {
		AwaitingApproval []string `json:"awaitingApproval"`
	}
	var line struct {
		Changes []change `json:"changes"`
	}
	var status []change
	code, out, errOut := r.tbd(t, "status", "--json", "1")
	err := errors.Join(json.Unmarshal([]byte(core.StateOf(runGitOut(t, r.bare, "log", "-1", "--format=%B", testLineRef))), &line), json.Unmarshal([]byte(out), &status))
	if err != nil || code != core.ExitOK || len(line.Changes) != 1 || len(status) != 1 {
		t.Fatalf("exit %d, %v, %+v\nout=%s\nerr=%s", code, err, line, out, errOut)
	}
	return line.Changes[0].AwaitingApproval, status[0].AwaitingApproval
}

func TestTheLineListsTheCommitsThatWaitForAnApproval(t *testing.T) {
	t.Parallel()
	r, first, second := twoCommits(t, newSubmissionGH(t), "feat: the second commit #2")
	r.updateLine(t, func(l core.Line) core.Line {
		l.Changes = []core.LineChange{{Number: 1, Patch: "one", SHA: r.verified, Base: r.base}}
		return l
	})
	r.env["GITHUB_REF_NAME"], r.env["GITHUB_SHA"], r.env["APPROVE"] = r.branch, r.verified, first+" 2\n"+second+" 2"
	asked := askedAgo(5*time.Minute, first) + "," + askedAgo(5*time.Minute, second)
	rewritten := strings.Replace(approvedAgo(2*time.Minute, first), `"updated_at":"`, `"updated_at":"9`, 1)
	for _, step := range []struct {
		name, command, comments string
		// approved is the commit whose approval arrives.
		approved string
		want     []string
		// same means that nobody writes the line.
		same bool
	}{
		{name: "the run asks", command: "ask-approval", want: slices.Sorted(slices.Values([]string{first, second}))},
		{name: "one is approved", command: "approve-requeue", approved: first, comments: asked + "," + approvedAgo(2*time.Minute, first), want: []string{second}},
		{name: "it is approved again", command: "approve-requeue", approved: first, comments: asked + "," + approvedAgo(2*time.Minute, first) + "," + approvedAgo(0, first), want: []string{second}, same: true},
		{name: "its comment was rewritten, and the other one is approved", command: "approve-requeue", approved: second, comments: asked + "," + rewritten + "," + approvedAgo(time.Minute, second), want: []string{first}},
		{name: "both are approved", command: "approve-requeue", approved: first, comments: asked + "," + approvedAgo(time.Minute, second) + "," + approvedAgo(0, first)},
	} {
		writeFile(t, r.approvals, "["+step.comments+"]", 0o600)
		r.setEvent(t, "issue_comment", fmt.Sprintf(`{"issue":{"number":2},"comment":{"id":2,"body":%q}}`, "/tbd "+"approve "+step.approved))
		before := r.remoteRef(t, testLineRef)
		code, out, errOut := r.tbd(t, step.command)
		inLine, inStatus := r.awaiting(t)
		if code != core.ExitOK || !slices.Equal(inLine, step.want) || !slices.Equal(inStatus, step.want) {
			t.Fatalf("%s: exit %d, the line lists %q and the status %q, want %q\nout=%s\nerr=%s", step.name, code, inLine, inStatus, step.want, out, errOut)
		}
		if same := r.remoteRef(t, testLineRef) == before; same != step.same {
			t.Errorf("%s: nobody wrote the line = %v, want %v", step.name, same, step.same)
		}
	}
	if !r.called(t, "/rerun-failed-jobs") {
		t.Error("the run does not start again after both approvals")
	}
}

func TestAnApprovalThatComesDuringTheWriteStaysKnown(t *testing.T) {
	t.Parallel()
	r, first, second := twoCommits(t, newSubmissionGH(t), "feat: the second commit #2")
	r = r.withOneMore(t, "feat: the third commit #2")
	list := func(commits ...string) func(core.Line) core.Line {
		return func(l core.Line) core.Line {
			l.Changes = []core.LineChange{{Number: 1, Patch: "one", SHA: r.verified, Base: r.base, Result: core.ResultAsked, AwaitingApproval: slices.Sorted(slices.Values(commits))}}
			return l
		}
	}
	r.updateLine(t, list(first, second, r.verified))
	later := filepath.Join(filepath.Dir(r.calls), "later")
	comments := askedAgo(time.Hour, first) + "," + askedAgo(time.Hour, second) + "," + askedAgo(time.Hour, r.verified) + "," + approvedAgo(time.Minute, first)
	writeFile(t, r.approvals, "["+comments+"]", 0o600)
	writeFile(t, later, "["+comments+","+approvedAgo(0, second)+"]", 0o600)
	// The job of the second approval writes the line while that of the first one pushes.
	r.writeLineDuringThePush(t, list(r.verified), "cp '"+filepath.ToSlash(later)+"' '"+filepath.ToSlash(r.approvals)+"'")
	code, out, errOut := r.tbd(t, append([]string{"approve-requeue"}, strings.Fields(secondAttemptEnded)...)...)
	if got, _ := r.awaiting(t); code != core.ExitOK || !slices.Equal(got, []string{r.verified}) {
		t.Errorf("exit %d, the line lists %q, want only %s\nout=%s\nerr=%s", code, got, r.verified, out, errOut)
	}
}

func TestTheJobFailsWhenItCannotWriteWhatWaits(t *testing.T) {
	t.Parallel()
	r, first, second := twoCommits(t, newSubmissionGH(t), "feat: the second commit #2")
	r.updateLine(t, func(l core.Line) core.Line {
		l.Changes = []core.LineChange{{Number: 1, Patch: "one", SHA: r.verified, Base: r.base, Result: core.ResultAsked, AwaitingApproval: []string{first, second}}}
		return l
	})
	noLine(t, r)
	writeFile(t, r.approvals, "["+askedAgo(time.Hour, first)+","+askedAgo(time.Hour, second)+","+approvedAgo(time.Minute, first)+"]", 0o600)
	code, out, errOut := r.tbd(t, append([]string{"approve-requeue"}, strings.Fields(secondAttemptEnded)...)...)
	if code != core.ExitViolation || !strings.Contains(errOut, "承認を待つコミットを列に書けない") || r.called(t, "/rerun-failed-jobs") {
		t.Errorf("exit %d, want %d and no run\nout=%s\nerr=%s", code, core.ExitViolation, out, errOut)
	}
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
		if got, _ := r.awaiting(t); !slices.Equal(got, strings.Fields(tc.missing)) {
			t.Errorf("%s: the line lists %q, want %q", tc.name, got, tc.missing)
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
