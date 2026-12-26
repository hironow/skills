package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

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

func TestWhyAChangeIsRestackedOrReturned(t *testing.T) {
	t.Parallel()
	gh := newSubmissionGH(t)
	const passed, failed = core.ResultPassed, core.ResultFailed
	// put gives change 2 a commit with this file on top of the one of change 1.
	put := func(file, content string) func(*testing.T, *trainRepo) {
		return func(t *testing.T, r *trainRepo) {
			runGitOut(t, r.dir, "checkout", "--quiet", "--detach", r.shas[0])
			writeFile(t, filepath.Join(r.dir, file), content, 0o644)
			runGitOut(t, r.dir, "add", ".")
			runGitOut(t, r.dir, "commit", "-m", "feat: change 2 #2")
			r.shas[1] = headOf(t, r.dir)
			runGitOut(t, r.dir, "push", "--quiet", "origin", r.shas[1]+":refs/heads/"+r.queueBranch(2))
			r.updateLine(t, func(l core.Line) core.Line {
				l.Changes = append(l.Changes[:1:1], core.LineChange{Number: 2, Patch: "p2", SHA: r.shas[1], Base: r.shas[0]})
				return l
			})
		}
	}
	for _, tc := range []struct {
		name    string
		results []core.Result
		arrange func(*testing.T, *trainRepo)
		number  int
		want    core.Reason
		detail  string
		queued  bool
		comment string
	}{
		{name: "the trunk moved", results: []core.Result{""}, number: 1, arrange: func(t *testing.T, r *trainRepo) { r.moveMain(t) }, want: core.ReasonTrunkMoved, queued: true},
		{name: "the one below failed", results: []core.Result{failed, passed}, number: 2, want: core.ReasonBelowChanged, queued: true},
		{name: "it passed alone while others were on their way", results: []core.Result{""}, number: 2, arrange: func(t *testing.T, r *trainRepo) {
			runGitOut(t, r.dir, "checkout", "--quiet", "--detach", r.base)
			writeFile(t, filepath.Join(r.dir, "alone.txt"), "x\n", 0o644)
			runGitOut(t, r.dir, "add", ".")
			runGitOut(t, r.dir, "commit", "-m", "feat: alone #2")
			sha := headOf(t, r.dir)
			runGitOut(t, r.dir, "push", "--quiet", "origin", sha+":refs/heads/queue/"+core.SubmissionName(2, sha))
			r.updateLine(t, func(l core.Line) core.Line {
				l, _, _ = l.Join("alone", "w", nil, time.Now().Unix())
				return l.Stack(2, core.Submission{SHA: sha, Base: r.base, Alone: true}).Report(2, sha, passed)
			})
		}, want: core.ReasonBehindTrain, queued: true},
		{name: "it needs what the rejected one added", results: []core.Result{failed, ""}, arrange: put("change-1.txt", "y\n"), number: 2, want: core.ReasonConflictTrunk, detail: "trunk の", comment: "trunk と衝突する"},
		{name: "its author can change it", results: []core.Result{failed, ""}, arrange: put("change-1.txt", "y\n"), number: 2, want: core.ReasonConflictTrunk, comment: "変更 2 が「差し戻した」のままなら、`tbd withdraw 2`"},
		{name: "the trunk is red", results: []core.Result{failed, ""}, arrange: func(t *testing.T, r *trainRepo) { r.turnRed(t) }, number: 2, want: core.ReasonTrunkRed, comment: "trunk が赤い"},
		{name: "GitHub does not let a job push it", results: []core.Result{failed, ""}, arrange: func(t *testing.T, r *trainRepo) {
			writeFile(t, filepath.Join(r.bare, "hooks/update"), "#!/bin/sh\ncase $1 in refs/heads/queue/2-*) [ \"$3\" = 0000000000000000000000000000000000000000 ] || exit 1 ;; esac\n", 0o755)
		}, number: 2, want: core.ReasonPushRefused, detail: "hook declined", comment: "GitHub が、CI からの push を拒否した"},
		{name: "a job cannot sign it", results: []core.Result{failed, ""}, arrange: func(t *testing.T, r *trainRepo) { r.requireSignatures(t) }, number: 2, want: core.ReasonNeedsSignature, comment: "署名済みコミットが必須"},
		{name: "it makes signatures required", results: []core.Result{failed, ""}, arrange: put(configRelPath, signedCommits), number: 2, want: core.ReasonNeedsSignature},
		{name: "the one below takes that away", results: []core.Result{"", "", ""}, arrange: func(t *testing.T, r *trainRepo) {
			r.requireSignatures(t)
			r.updateLine(t, func(l core.Line) core.Line {
				l.Changes[0].Base, l.Changes[1].Withdrawn = r.remoteRef(t, "refs/heads/main"), true
				return l
			})
		}, number: 3, want: core.ReasonNeedsSignature},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			r := newTrainRepo(t, gh, tc.results...)
			if tc.arrange != nil {
				tc.arrange(t, r)
			}
			if err := r.settle(); err != nil {
				t.Fatalf("%v\n%s", err, r.errOut)
			}
			state := r.state(t)
			for _, c := range state.line.Changes {
				if c.Number == tc.number && (c.Reason != tc.want || !strings.Contains(c.Detail, tc.detail) || (c.SHA != "") != tc.queued) {
					t.Errorf("change %d is %+v, want the reason %s, with %q, in the queue: %v", c.Number, c, tc.want, tc.detail, tc.queued)
				}
			}
			if bodies := r.bodies(t); !strings.Contains(bodies, tc.comment) {
				t.Errorf("nobody says %q in\n%s", tc.comment, bodies)
			}
			if got := r.submitted(t); (len(got) > 0 && got[len(got)-1] == tc.number) != tc.queued {
				t.Errorf("left in the queue: %v", got)
			}
		})
	}
}

func TestAFailingNetworkReturnsNothing(t *testing.T) {
	t.Parallel()
	r := newTrainRepo(t, newSubmissionGH(t), "")
	r.moveMain(t)
	runGitOut(t, r.dir, "config", "remote.origin.receivepack", "echo 'the line is dead' >&2; false")
	if err := r.settle(); err == nil || !strings.Contains(err.Error(), "the line is dead") {
		t.Errorf("err = %v, want what the remote said", err)
	}
	if c := r.state(t).line.Changes[0]; c.SHA != r.shas[0] {
		t.Errorf("the change is %+v, want its old commit", c)
	}
	runGitOut(t, r.dir, "config", "--unset", "remote.origin.receivepack")
	if err := r.settle(); err != nil {
		t.Fatal(err)
	}
	if c := r.state(t).line.Changes[0]; c.SHA == "" || c.SHA == r.shas[0] {
		t.Errorf("the change is %+v, want a new commit", c)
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
