package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/hironow/skills/trunk-based-development/assets/tbd/core"
)

// noRuns makes GitHub answer that no commit has a run.
func (r *trainRepo) noRuns(t *testing.T) {
	t.Helper()
	writeFile(t, r.run, "", 0o600)
}

func TestAJobRestacksWhatIsOnTopOfARejectedChange(t *testing.T) {
	t.Parallel()
	r := newTrainRepo(t, newSubmissionGH(t), core.ResultFailed, "", core.ResultPassed)
	r.noRuns(t)
	runGitOut(t, r.dir, "config", "user.useConfigOnly", "true")
	runGitOut(t, r.dir, "config", "--unset-all", "user.email")
	author := runGitOut(t, r.dir, "log", "-1", "--format=%an <%ae> %ad", r.shas[1])
	if err := r.settle(); err != nil {
		t.Fatal(err)
	}
	state := r.state(t)
	if len(state.line.Changes) != 2 || len(state.Queued) != 2 {
		t.Fatalf("the line is %+v, with the branches %q", state.line.Changes, state.Queued)
	}
	base := r.base
	for i, c := range state.line.Changes {
		n := i + 2
		if c.Number != n || c.Base != base || c.Result != "" || !c.Restacked || c.Reason != core.ReasonBelowChanged || c.SHA == r.shas[n-1] {
			t.Errorf("change %d is %+v, want a new commit on %s", n, c, base)
		}
		if got := runGitOut(t, r.bare, "show", "--format=%P", "--name-only", c.SHA); got != base+"\n\nchange-"+strconv.Itoa(n)+".txt" {
			t.Errorf("the commit of change %d is %q", n, got)
		}
		if got := r.remoteRef(t, "refs/heads/queue/"+core.SubmissionName(n, c.SHA)); got != c.SHA {
			t.Errorf("the branch of change %d is at %q", n, got)
		}
		base = c.SHA
	}
	if got := runGitOut(t, r.bare, "log", "-1", "--format=%an <%ae> %ad", state.line.Changes[0].SHA); got != author {
		t.Errorf("the author is %q, want %q", got, author)
	}
	if got := strings.Count(r.bodies(t), `"ref":"queue/`); got != 2 {
		t.Errorf("%d runs started, want one for each of the two:\n%s", got, r.bodies(t))
	}
}

func TestTheNextJobDoesWhatADeadOneLeftUndone(t *testing.T) {
	t.Parallel()
	gh := newSubmissionGH(t)
	for name, tc := range map[string]struct {
		arrange func(*testing.T, *trainRepo)
		runs    int
		wantErr string
	}{
		"its commit has no run": {arrange: func(t *testing.T, r *trainRepo) { r.noRuns(t) }, runs: 1},
		"its commit has a run":  {arrange: func(*testing.T, *trainRepo) {}},
		"GitHub does not start a run": {arrange: func(t *testing.T, r *trainRepo) {
			r.noRuns(t)
			writeFile(t, filepath.Join(filepath.Dir(r.calls), "no-dispatch"), "", 0o600)
		}, runs: 1, wantErr: "変更 1 の検証を起動できない"},
		"a terminal does not start a run": {arrange: func(t *testing.T, r *trainRepo) { r.noRuns(t); r.job = 0 }},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			r := newTrainRepo(t, gh, "", "")
			r.updateLine(t, func(l core.Line) core.Line { l.Changes[0].Restacked = true; return l })
			tc.arrange(t, r)
			if err := r.settle(); (err == nil) != (tc.wantErr == "") || err != nil && !strings.Contains(err.Error(), tc.wantErr) {
				t.Errorf("err = %v, want %q", err, tc.wantErr)
			}
			if got := r.callsTo(t, "/tbd-queue.yaml/dispatches\n"); got != tc.runs {
				t.Errorf("%d runs started, want %d", got, tc.runs)
			}
		})
	}
}

func TestOnlyAJobDeletesBranches(t *testing.T) {
	t.Parallel()
	r := newTrainRepo(t, newSubmissionGH(t), core.ResultFailed, "")
	branch, _ := r.pushUnnumberedCommit(t)
	left := "refs/heads/" + r.queueBranch(1)
	r.job = 0
	if err := r.settle(); err != nil {
		t.Fatal(err)
	}
	if got := r.remoteRef(t, left); got != r.shas[0] {
		t.Errorf("the terminal deleted %s", left)
	}
	r.job = 1
	if err := r.settle(); err != nil {
		t.Fatal(err)
	}
	state := r.state(t)
	if want := core.SubmissionName(2, state.line.Changes[0].SHA); len(state.Queued) != 2 || state.Heads["queue/"+want] == "" || state.Heads[branch] == "" {
		t.Errorf("in the queue: %q, want %s and %s", state.Queued, want, branch)
	}
}

func TestNobodyStartsTheRunOfACommitThatLeftTheLine(t *testing.T) {
	t.Parallel()
	gh := newSubmissionGH(t)
	for name, tc := range map[string]struct {
		event string
		args  []string
		want  int
	}{
		"somebody approved it": {event: "issue_comment", args: []string{"approve-requeue"}, want: 1},
		"its run ended":        {event: "workflow_run", args: []string{"approve-requeue", "completed", "7", "1"}},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			r := newSubmittedRepo(t, gh, "1-%s")
			before := r.submittedBefore(t, "feat: verified #2")
			left := "queue/" + core.SubmissionName(1, before)
			runGitOut(t, r.dir, "push", "--quiet", "origin", before+":refs/heads/"+left)
			r.approveCommit(t, before)
			writeFile(t, r.run, fmt.Sprintf(`{"id":7,"status":"completed","conclusion":"failure","run_attempt":1,"head_sha":%q,"head_branch":%q}`, before, left), 0o600)
			writeFile(t, r.refs, fmt.Sprintf(`[{"ref":"refs/heads/%s","object":{"sha":%q}},{"ref":"refs/heads/%s","object":{"sha":%q}}]`, left, before, r.branch, r.verified), 0o600)
			r.setEvent(t, tc.event, fmt.Sprintf(`{"issue":{"number":2},"comment":{"id":1,"body":%q}}`, "/tbd "+"approve "+before))
			if code, out, errOut := r.tbd(t, tc.args...); code != core.ExitOK {
				t.Fatalf("exit = %d\nout=%s\nerr=%s", code, out, errOut)
			}
			raw, err := os.ReadFile(r.calls)
			if err != nil {
				t.Fatal(err)
			}
			if got := strings.Count(string(raw), "/rerun-failed-jobs"); got != tc.want {
				t.Errorf("%d runs started again, want %d\n%s", got, tc.want, raw)
			}
			if got := r.remoteRef(t, "refs/heads/"+left); got != "" {
				t.Error("the job left the line as it was")
			}
		})
	}
}
