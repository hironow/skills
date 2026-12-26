package main

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/hironow/skills/trunk-based-development/assets/tbd/core"
)

// refuseMain adds a rule to the remote that lets nobody push to main.
func (r *trainRepo) refuseMain(t *testing.T, why string) {
	t.Helper()
	r.refuseMainUnless(t, "false", why)
}

func (r *trainRepo) refuseMainUnless(t *testing.T, allowed, why string) {
	t.Helper()
	writeFile(t, filepath.Join(r.bare, "hooks/update"), "#!/bin/sh\n[ \"$1\" != refs/heads/main ] || "+allowed+" || { echo '"+why+"' >&2; exit 1; }\n", 0o755)
}

// checkedByAJob gives commits a tbd-verify that a job started. GitHub does not count it as the required one: main takes only a
// commit with a commit status.
func (r *trainRepo) checkedByAJob(t *testing.T, conclusion string, shas ...string) {
	t.Helper()
	writeFile(t, filepath.Join(filepath.Dir(r.calls), "checked"), strings.Join(shas, "\n"), 0o600)
	writeFile(t, r.checkRuns, fmt.Sprintf(`{"check_runs":[{"id":5,"status":"completed","conclusion":%q,"app":{"id":%d}}]}`, conclusion, core.GitHubActionsAppID), 0o600)
	statuses := filepath.ToSlash(filepath.Join(filepath.Dir(r.calls), "statuses"))
	r.refuseMainUnless(t, `grep -qsx "$3" '`+statuses+`'`, `Required status check "tbd-verify" is expected.`)
}

func (r *trainRepo) turnRed(t *testing.T) {
	t.Helper()
	writeFile(t, filepath.Join(filepath.Dir(r.calls), "red"), `[{"number":9}]`, 0o600)
}

func (r *trainRepo) queueBranch(number int) string {
	return "queue/" + core.SubmissionName(number, r.shas[number-1])
}

// pushUnnumberedCommit puts a commit on main into the queue the way tbd on-red does.
func (r *trainRepo) pushUnnumberedCommit(t *testing.T) (branch, sha string) {
	t.Helper()
	runGitOut(t, r.dir, "checkout", "--quiet", "--detach", r.base)
	runGitOut(t, r.dir, "commit", "--allow-empty", "-m", "revert: a change #2")
	sha = headOf(t, r.dir)
	runGitOut(t, r.dir, "push", "--quiet", "origin", sha+":refs/heads/queue/"+sha[:12])
	return "queue/" + sha[:12], sha
}

func TestLandNumbered(t *testing.T) {
	t.Parallel()
	gh := newSubmissionGH(t)
	const passed = core.ResultPassed
	for _, tc := range []struct {
		name    string
		results []core.Result
		number  int
		arrange func(*testing.T, *trainRepo)
		// landed is how many of the commits are on main, and left are the changes that keep their submission.
		landed            int
		left              []int
		says, wantErr     string
		notices, comments int
		// comment is a part of what the comments say.
		comment   string
		postlands int
		// confirms is how often the job asked for tbd-verify, and how often it wrote a commit status.
		confirms [2]int
		moved    bool // main is at a commit of somebody else
	}{
		{name: "nothing is before it", results: []core.Result{"", ""}, number: 1, landed: 1, left: []int{2}, says: "変更 1 を trunk に反映した", postlands: 1},
		{name: "it was the last one that the others waited for", results: []core.Result{"", passed}, number: 1, landed: 2, says: "変更 2 を trunk に反映した", postlands: 1},
		{name: "another one is before it", results: []core.Result{"", ""}, number: 2, left: []int{1, 2}, says: "次を待つ: 先に出した変更 1 の結果"},
		{name: "the trunk is frozen", results: []core.Result{"", ""}, number: 1, arrange: func(t *testing.T, r *trainRepo) { r.write(t, "freeze") }, left: []int{1, 2}, says: "次を待つ: trunk は凍結中", notices: 1},
		{name: "the trunk is frozen, and another run of it passes first", results: []core.Result{""}, number: 1, arrange: func(t *testing.T, r *trainRepo) {
			r.updateLine(t, freezeLine)
			r.writeLineDuringThePush(t, func(l core.Line) core.Line { return l.Pass(core.LineChange{Number: 1, SHA: r.shas[0]}, 2) })
		}, left: []int{1}, says: "次を待つ: trunk は凍結中"},
		{name: "the trunk is frozen, and another one is before it", results: []core.Result{"", ""}, number: 2, arrange: func(t *testing.T, r *trainRepo) { r.write(t, "freeze") }, left: []int{1, 2}, says: "次を待つ: trunk は凍結中"},
		{name: "somebody deleted its branch", results: []core.Result{""}, number: 1, arrange: func(t *testing.T, r *trainRepo) {
			runGitOut(t, r.bare, "update-ref", "-d", "refs/heads/"+r.queueBranch(1))
		}, wantErr: "取り下げ済み"},
		{name: "somebody deletes its branch during the push", results: []core.Result{"", passed}, number: 1, arrange: func(t *testing.T, r *trainRepo) {
			r.duringThePush(t, "[ -e deleted ] && git update-ref -d refs/heads/"+r.queueBranch(1)+"\n: > deleted")
		}, left: []int{2}, wantErr: "取り下げ済み"},
		{name: "a freeze begins during the push", results: []core.Result{passed}, number: 1, arrange: func(t *testing.T, r *trainRepo) {
			r.writeLineDuringThePush(t, freezeLine)
		}, left: []int{1}, says: "次を待つ: trunk は凍結中", notices: 1},
		{name: "a newer commit of the change is in the queue", results: []core.Result{""}, number: 1, arrange: func(t *testing.T, r *trainRepo) {
			line := core.NewLine()
			line, _, _ = line.Join("p1", "w", nil, 0)
			line = line.Stack(1, core.Submission{SHA: r.other, Base: r.base})
			if out, err := pushWithLine(r.dir, "queue/", r.state(t).Commit, line, ":heads/"+r.queueBranch(1), r.other+":refs/heads/queue/"+core.SubmissionName(1, r.other)); err != nil {
				t.Fatalf("%v: %s", err, out)
			}
		}, left: []int{1}},
		{name: "main moved", results: []core.Result{"*"}, number: 1, arrange: func(t *testing.T, r *trainRepo) { r.moveMain(t) }, left: []int{1}, says: "積み直した（trunk が先に進んだ）", moved: true},
		{name: "main moves during the push", results: []core.Result{"*"}, number: 1, arrange: func(t *testing.T, r *trainRepo) {
			r.duringThePush(t, "grep -q ' refs/heads/main$' && git update-ref refs/heads/main "+r.other)
		}, left: []int{1}, says: "積み直した（trunk が先に進んだ）", moved: true},
		{name: "a rule refuses it", results: []core.Result{""}, number: 1, arrange: func(t *testing.T, r *trainRepo) {
			r.checkedByAJob(t, "success", r.shas[0])
			r.refuseMain(t, "GH013: a rule")
		}, left: []int{1}, wantErr: "変更 1 は人を待つ", comments: 1, comment: "管理者が規則を確かめてから"},
		{name: "its required check has failed in another run", results: []core.Result{""}, number: 1, arrange: func(t *testing.T, r *trainRepo) {
			r.refuseMain(t, `Required status check "tbd-verify" is failing.`)
		}, left: []int{1}, wantErr: "変更 1 は人を待つ", comments: 1, comment: "tbd-verify が、別の実行で失敗のまま", confirms: [2]int{1, 0}},
		{name: "a job started its checks", results: []core.Result{""}, number: 1, arrange: func(t *testing.T, r *trainRepo) {
			r.checkedByAJob(t, "success", r.shas[0])
		}, landed: 1, says: "変更 1 を trunk に反映した", postlands: 1, confirms: [2]int{1, 1}},
		{name: "a job started its checks and those of the one that waited for it", results: []core.Result{"", passed}, number: 1, arrange: func(t *testing.T, r *trainRepo) {
			r.checkedByAJob(t, "success", r.shas...)
		}, landed: 2, says: "変更 2 を trunk に反映した", postlands: 1, confirms: [2]int{2, 2}},
		{name: "a job started the checks of the one that waited for it", results: []core.Result{"", passed}, number: 1, arrange: func(t *testing.T, r *trainRepo) {
			r.checkedByAJob(t, "success", r.shas[0])
		}, landed: 1, left: []int{2}, comments: 1, postlands: 1, confirms: [2]int{2, 1}},
		{name: "a job started its checks, and the newest one failed", results: []core.Result{""}, number: 1, arrange: func(t *testing.T, r *trainRepo) {
			r.checkedByAJob(t, "failure", r.shas[0])
		}, left: []int{1}, wantErr: "変更 1 は人を待つ", comments: 1, comment: "tbd-verify が、別の実行で失敗のまま", confirms: [2]int{1, 0}},
		{name: "a job started its checks, and this job may not write a commit status", results: []core.Result{""}, number: 1, arrange: func(t *testing.T, r *trainRepo) {
			r.checkedByAJob(t, "success", r.shas[0])
			writeFile(t, filepath.Join(filepath.Dir(r.calls), "no-status"), "", 0o600)
		}, left: []int{1}, wantErr: "変更 1 は人を待つ", comments: 1, comment: "statuses: write", confirms: [2]int{1, 1}},
		{name: "nobody can write the line", results: []core.Result{""}, number: 1, arrange: func(t *testing.T, r *trainRepo) {
			writeFile(t, filepath.Join(r.bare, "hooks/update"), "#!/bin/sh\n[ \"$1\" != "+testLineRef+" ]\n", 0o755)
		}, left: []int{1}, wantErr: "列に書けない"},
		{name: "the workflows after it do not start", results: []core.Result{""}, number: 1, arrange: func(t *testing.T, r *trainRepo) {
			writeFile(t, filepath.Join(filepath.Dir(r.calls), "no-dispatch"), "", 0o600)
		}, landed: 1, wantErr: "tbd-trunk.yaml を起動できなかった", comments: 1, postlands: 1},
		{name: "it landed, and its job runs again", results: []core.Result{passed}, number: 1, arrange: func(t *testing.T, r *trainRepo) {
			runGitOut(t, r.bare, "update-ref", "refs/heads/main", r.shas[0])
			runGitOut(t, r.bare, "update-ref", "-d", "refs/heads/"+r.queueBranch(1))
			r.updateLine(t, func(l core.Line) core.Line { l.Changes = nil; return l })
		}, landed: 1, postlands: 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			r := newTrainRepo(t, gh, tc.results...)
			if tc.arrange != nil {
				tc.arrange(t, r)
			}
			err := r.land(r.queueBranch(tc.number), r.shas[tc.number-1])
			if says := r.out.String(); (err == nil) != (tc.wantErr == "") || err != nil && !strings.Contains(err.Error(), tc.wantErr) || !strings.Contains(says, tc.says) {
				t.Fatalf("err = %v, want %q, and %q in\n%s%s", err, tc.wantErr, tc.says, says, r.errOut)
			}
			trunk := append([]string{r.base}, r.shas...)[tc.landed]
			if tc.moved {
				trunk = r.other
			}
			if got := r.remoteRef(t, "refs/heads/main"); got != trunk {
				t.Errorf("main is %s, want %s", got, trunk)
			}
			if got := r.submitted(t); !slices.Equal(got, tc.left) {
				t.Errorf("left in the queue: %v, want %v", got, tc.left)
			}
			notices := r.callsTo(t, "/issues/9/comments\n")
			got := [3]int{notices, r.callsTo(t, "/comments\n") - notices, r.callsTo(t, "/deploy.yaml/dispatches\n")}
			if want := [3]int{tc.notices, tc.comments, tc.postlands}; got != want {
				t.Errorf("comments on the incident, on commits, and starts of the workflows after a landing: got %v, want %v", got, want)
			}
			if got := [2]int{r.callsTo(t, "/check-runs?"), r.callsTo(t, "/statuses/")}; got != tc.confirms {
				t.Errorf("asked for tbd-verify, and wrote a commit status: got %v, want %v", got, tc.confirms)
			}
			if tc.comment != "" && !strings.Contains(r.bodies(t), tc.comment) {
				t.Errorf("the comments do not say %q:\n%s", tc.comment, r.bodies(t))
			}
		})
	}
}

func TestTwoRunsOfACommitAskOnceForDesignation(t *testing.T) {
	t.Parallel()
	r := newTrainRepo(t, newSubmissionGH(t), "")
	r.write(t, "freeze")
	another := r.settler
	another.job++
	for _, s := range []settler{r.settler, another} {
		if err := s.land(r.queueBranch(1), r.shas[0]); err != nil {
			t.Fatalf("%v\n%s%s", err, r.out, r.errOut)
		}
	}
	if got := r.callsTo(t, "/issues/9/comments\n"); got != 1 {
		t.Errorf("asked %d times, want once\n%s", got, r.out)
	}
	if err := r.land(r.queueBranch(1), r.shas[0]); err != nil {
		t.Fatal(err)
	}
	if got := r.callsTo(t, "/issues/9/comments\n"); got != 2 {
		t.Errorf("asked %d times after somebody started the first run again, want twice", got)
	}
}

func TestLandUnnumbered(t *testing.T) {
	t.Parallel()
	gh := newSubmissionGH(t)
	for _, tc := range []struct {
		name    string
		arrange func(t *testing.T, r *trainRepo, sha string)
		// landed says that the commit is on main, and kept that its branch is still there.
		landed, kept bool
		says         string
		notices      int
		comment      string // a part of the comment on the commit
	}{
		{name: "before the others", landed: true, says: "✓ trunk に反映した"},
		{name: "a job started its checks", arrange: func(t *testing.T, r *trainRepo, sha string) { r.checkedByAJob(t, "success", sha) }, landed: true},
		{name: "somebody writes the line during the push", arrange: func(t *testing.T, r *trainRepo, _ string) {
			r.writeLineDuringThePush(t, func(l core.Line) core.Line { return l.Report(1, r.shas[0], core.ResultPassed) })
		}, landed: true},
		{name: "main moved", arrange: func(t *testing.T, r *trainRepo, _ string) { r.moveMain(t) }, says: "trunk が先に進んだ"},
		{name: "somebody deleted its branch", arrange: func(t *testing.T, r *trainRepo, sha string) {
			runGitOut(t, r.bare, "update-ref", "-d", "refs/heads/queue/"+sha[:12])
		}, says: "取り下げ済み"},
		{name: "somebody deletes its branch during the push", arrange: func(t *testing.T, r *trainRepo, sha string) {
			r.duringThePush(t, "git update-ref -d refs/heads/queue/"+sha[:12])
		}, says: "取り下げ済み"},
		{name: "a freeze begins during the push", arrange: func(t *testing.T, r *trainRepo, _ string) {
			r.writeLineDuringThePush(t, freezeLine)
		}, kept: true, says: "⏸ trunk は凍結中", notices: 1},
		{name: "the trunk is frozen", arrange: func(t *testing.T, r *trainRepo, _ string) { r.write(t, "freeze") }, kept: true, says: "⏸ trunk は凍結中", notices: 1},
		{name: "it is designated", arrange: func(t *testing.T, r *trainRepo, sha string) { r.write(t, "freeze", "designate "+sha) }, landed: true},
		{name: "the trunk is red", arrange: func(t *testing.T, r *trainRepo, _ string) { r.turnRed(t) }, kept: true, says: "trunk が赤い"},
		{name: "a rule refuses it", arrange: func(t *testing.T, r *trainRepo, _ string) { r.refuseMain(t, "GH013: a rule") }, kept: true, says: "GH013: a rule", comment: "管理者が規則を確かめてから"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			r := newTrainRepo(t, gh, "")
			branch, sha := r.pushUnnumberedCommit(t)
			if tc.arrange != nil {
				tc.arrange(t, r, sha)
			}
			err := r.land(branch, sha)
			says := r.out.String() + r.errOut.String()
			if err != nil {
				says += err.Error()
			}
			if !strings.Contains(says, tc.says) || tc.landed && err != nil {
				t.Fatalf("err = %v, want %q in\n%s", err, tc.says, says)
			}
			state := r.state(t)
			if landed, kept := state.Heads["main"] == sha, state.Heads[branch] != ""; landed != tc.landed || kept != tc.kept {
				t.Errorf("landed %v, want %v; its branch is kept: %v, want %v\n%s", landed, tc.landed, kept, tc.kept, says)
			}
			if restacked, want := state.line.Changes[0].Base == sha, tc.landed && state.line.Freeze == nil; restacked != want {
				t.Errorf("the change in the line is on top of it: %v, want %v", restacked, want)
			}
			if got := r.callsTo(t, "/commits/"+sha+"/comments\n"); got != min(len(tc.comment), 1) || !strings.Contains(r.bodies(t), tc.comment) {
				t.Errorf("%d comments on the commit, want %q in\n%s", got, tc.comment, r.bodies(t))
			}
			got := [2]int{r.callsTo(t, "/issues/9/comments\n"), r.callsTo(t, "/deploy.yaml/dispatches\n")}
			if want := [2]int{tc.notices, map[bool]int{true: 1}[tc.landed]}; got != want {
				t.Errorf("comments on the incident, and starts of the workflows after a landing: got %v, want %v", got, want)
			}
		})
	}
}

// A person or tbd land can take a change out of the queue at any time.
func TestNothingLandsThatLeftTheQueueAfterTheJobReadIt(t *testing.T) {
	t.Parallel()
	gh := newSubmissionGH(t)
	check := func(t *testing.T, r *trainRepo, err error) {
		t.Helper()
		if got := r.remoteRef(t, "refs/heads/main"); got != r.base || !errors.Is(err, errLineMoved) {
			t.Errorf("main = %s, want %s; err = %v", got, r.base, err)
		}
	}
	t.Run("with a number", func(t *testing.T) {
		t.Parallel()
		r := newTrainRepo(t, gh, core.ResultPassed)
		state, line, now, err := r.read()
		if err != nil {
			t.Fatal(err)
		}
		runGitOut(t, r.bare, "update-ref", "-d", "refs/heads/"+r.queueBranch(1))
		_, err = r.push(state, line, now)
		check(t, r, err)
	})
	t.Run("without a number", func(t *testing.T) {
		t.Parallel()
		r := newTrainRepo(t, gh)
		branch, sha := r.pushUnnumberedCommit(t)
		bare, answer := filepath.ToSlash(r.bare), filepath.Join(t.TempDir(), "answer")
		writeFile(t, answer, "#!/bin/sh\n\"$@\" || exit\ngit --git-dir='"+bare+"' update-ref -d refs/heads/"+branch+"\n", 0o755)
		runGitOut(t, r.dir, "config", "remote.origin.uploadpack", "'"+filepath.ToSlash(answer)+"' git-upload-pack")
		_, err := r.pushUnnumbered(branch, sha)
		check(t, r, err)
	})
}

func TestNothingLeavesTheQueueWithoutATrunk(t *testing.T) {
	t.Parallel()
	gh := newSubmissionGH(t)
	for name, do := range map[string]func(*testing.T, *trainRepo) error{
		"a terminal or a job clears the line": func(_ *testing.T, r *trainRepo) error { return r.settle() },
		"the first one failed":                func(_ *testing.T, r *trainRepo) error { return r.reject(r.queueBranch(1), r.shas[0]) },
		"the first one passed":                func(_ *testing.T, r *trainRepo) error { return r.land(r.queueBranch(1), r.shas[0]) },
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			r := newTrainRepo(t, gh, "", "")
			runGitOut(t, r.bare, "update-ref", "-d", "refs/heads/main")
			if err := do(t, r); err == nil || !strings.Contains(err.Error(), "main") {
				t.Errorf("err = %v, want one about main\n%s", err, r.out)
			}
			if left := r.submitted(t); !slices.Equal(left, []int{1, 2}) {
				t.Errorf("left in the queue: %v, want both\n%s", left, r.out)
			}
			if got := r.callsTo(t, "/comments\n") + r.callsTo(t, "/cancel\n"); got != 0 {
				t.Errorf("%d comments and cancelled runs, want none", got)
			}
		})
	}
}

func TestAnotherJobLandsTheUnnumberedCommitFirst(t *testing.T) {
	t.Parallel()
	r := newTrainRepo(t, newSubmissionGH(t), "")
	branch, sha := r.pushUnnumberedCommit(t)
	r.duringThePush(t, "git update-ref refs/heads/main "+sha+" && git update-ref -d refs/heads/"+branch)
	if err := r.land(branch, sha); err != nil {
		t.Fatalf("err = %v\n%s%s", err, r.out, r.errOut)
	}
	if got := r.callsTo(t, "/dispatches\n"); got != 0 {
		t.Errorf("started %d workflows, which the other job does", got)
	}
}

func TestWhatARunWithoutSuccessLeavesInTheQueue(t *testing.T) {
	t.Parallel()
	gh := newSubmissionGH(t)
	reject := settler.reject
	stop := func(s settler, branch, sha string) error {
		return s.stopWithoutResult(branch, sha, core.RunAttempt{Run: 7, Attempt: 1})
	}
	for _, tc := range []struct {
		name    string
		results []core.Result
		// number is the change whose run ended, or 0 for a commit without a number.
		number int
		do     func(s settler, branch, sha string) error
		// left are the changes that keep their submission, and queued is the number of queue branches.
		left             []int
		queued, comments int
		// result is the one of the first change that is left.
		result core.Result
	}{
		{name: "the first one failed", results: []core.Result{"", ""}, number: 1, do: reject, left: []int{2}, queued: 1, comments: 1},
		{name: "the second one failed", results: []core.Result{"", ""}, number: 2, do: reject, left: []int{1, 2}, queued: 2},
		{name: "a commit without a number failed", results: []core.Result{""}, do: reject, left: []int{1}, queued: 1, comments: 1},
		{name: "the first one has no result", results: []core.Result{"", ""}, number: 1, do: stop, left: []int{1, 2}, queued: 2, comments: 1, result: core.ResultNone},
		{name: "a commit without a number has no result", results: []core.Result{""}, do: stop, left: []int{1}, queued: 2, comments: 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			r := newTrainRepo(t, gh, tc.results...)
			var branch, sha string
			if tc.number == 0 {
				branch, sha = r.pushUnnumberedCommit(t)
			} else {
				branch, sha = r.queueBranch(tc.number), r.shas[tc.number-1]
			}
			if err := tc.do(r.settler, branch, sha); err != nil {
				t.Fatal(err)
			}
			state := r.state(t)
			submitted := slices.DeleteFunc(state.line.Changes, func(c core.LineChange) bool { return c.SHA == "" })
			var left []int
			for _, c := range submitted {
				left = append(left, c.Number)
			}
			if !slices.Equal(left, tc.left) || len(state.Queued) != tc.queued || len(left) > 0 && submitted[0].Result != tc.result {
				t.Errorf("left in the line %+v, want %v with the result %q; queue branches %q, want %d", submitted, tc.left, tc.result, state.Queued, tc.queued)
			}
			if got := r.callsTo(t, "/commits/"+sha+"/comments\n"); got != tc.comments {
				t.Errorf("%d comments on the commit, want %d", got, tc.comments)
			}
		})
	}
}

// noLine lets nobody write the line.
func noLine(t *testing.T, r submittedRepo) {
	t.Helper()
	writeFile(t, filepath.Join(r.bare, "hooks/update"), "#!/bin/sh\n[ \"$1\" != "+testLineRef+" ]\n", 0o755)
}

func TestTheCommandsOfTheJobsWriteTheLine(t *testing.T) {
	t.Parallel()
	gh := newSubmissionGH(t)
	const asked, none = core.ResultAsked, core.ResultNone
	requeue := []string{"approve-requeue", "completed", "7", "1"}
	for _, tc := range []struct {
		name string
		args []string
		// before is what the line says when the command starts.
		before  core.Result
		arrange func(*testing.T, submittedRepo)
		code    int
		// gone means that the change left the line, and result is what the line says about it otherwise.
		gone   bool
		result core.Result
		called string
		not    string
	}{
		{name: "its checks passed", args: []string{"queue-land"}, gone: true, called: "/tbd-trunk.yaml/dispatches"},
		{name: "its checks passed, and nobody can write the line", args: []string{"queue-land"}, arrange: noLine, code: core.ExitViolation, not: "/dispatches"},
		{name: "it failed", args: []string{"queue-reject", "drop"}, gone: true, called: "/commits/SHA/comments"},
		{name: "it failed, and nobody can write the line", args: []string{"queue-reject", "drop"}, arrange: noLine, code: core.ExitViolation, not: "/comments"},
		{name: "no result", args: []string{"queue-reject", "no-result"}, result: none, called: "/commits/SHA/comments"},
		{name: "no result, and somebody deleted its branch", args: []string{"queue-reject", "no-result"}, arrange: func(t *testing.T, r submittedRepo) {
			runGitOut(t, r.bare, "update-ref", "-d", "refs/heads/"+r.branch)
		}, gone: true, not: "/comments\n"},
		{name: "it needs an approval", args: []string{"ask-approval"}, arrange: func(_ *testing.T, r submittedRepo) { r.env["APPROVE"] = r.verified + " 2" }, result: asked, called: "/issues/2/comments"},
		{name: "it needs an approval, and nobody can write the line", args: []string{"ask-approval"}, arrange: func(t *testing.T, r submittedRepo) {
			r.env["APPROVE"] = r.verified + " 2"
			noLine(t, r)
		}, code: core.ExitViolation, called: "/issues/2/comments"},
		{name: "it needs an approval, and nobody can be asked", args: []string{"ask-approval"}, arrange: func(_ *testing.T, r submittedRepo) { r.env["APPROVE"] = r.verified + " 404" }, code: core.ExitViolation, result: asked},
		{name: "approved", args: requeue, before: asked, arrange: func(t *testing.T, r submittedRepo) { r.approve(t) }, called: "/rerun-failed-jobs"},
		{name: "not approved", args: requeue, before: asked, result: asked, not: "/rerun-failed-jobs"},
		{name: "approved by an account of the agents", args: requeue, before: asked, arrange: func(t *testing.T, r submittedRepo) {
			r.approve(t)
			r.agentsUseOwner(t)
		}, result: asked, not: "/rerun-failed-jobs"},
		{name: "approved through a GitHub App", args: requeue, before: asked, arrange: func(t *testing.T, r submittedRepo) {
			r.approve(t)
			throughAnApp(t, r.approvals)
		}, result: asked, not: "/rerun-failed-jobs"},
		{name: "approved, and a part of the run gave no result", args: requeue, before: asked, arrange: func(t *testing.T, r submittedRepo) {
			r.approve(t)
			writeFile(t, r.jobs, landJobs(rejectAskedNoResult), 0o600)
		}, result: asked, not: "/rerun-failed-jobs"},
		{name: "approved, and the run does not start", args: requeue, before: asked, arrange: func(t *testing.T, r submittedRepo) {
			r.approve(t)
			writeFile(t, filepath.Join(filepath.Dir(r.calls), "no-rerun"), "", 0o600)
		}, code: core.ExitViolation, result: asked, called: "/rerun-failed-jobs"},
		{name: "approved, and nobody can write the line", args: requeue, before: asked, arrange: func(t *testing.T, r submittedRepo) {
			r.approve(t)
			noLine(t, r)
		}, code: core.ExitViolation, result: asked, not: "/rerun-failed-jobs"},
		{name: "somebody deleted its branch", args: []string{"approve-requeue"}, arrange: func(t *testing.T, r submittedRepo) {
			runGitOut(t, r.bare, "update-ref", "-d", "refs/heads/"+r.branch)
			r.setEvent(t, "delete", `{"ref":"`+r.branch+`","ref_type":"branch"}`)
		}, gone: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			r := newSubmittedRepo(t, gh, "1-%s")
			r.updateLine(t, func(l core.Line) core.Line { return l.Report(1, r.verified, tc.before) })
			if tc.arrange != nil {
				tc.arrange(t, r)
			}
			code, out, errOut := r.tbd(t, tc.args...)
			if code != tc.code {
				t.Fatalf("exit %d, want %d\nout=%s\nerr=%s", code, tc.code, out, errOut)
			}
			state, err := readLine(r.dir, "queue/")
			if err != nil {
				t.Fatal(err)
			}
			got, fate := state.line.Fate(core.LineChange{Number: 1, SHA: r.verified})
			if (fate == core.FateGone) != tc.gone || got.Result != tc.result {
				t.Errorf("the line says %+v, want that it is gone: %v, or the result %q", got, tc.gone, tc.result)
			}
			if !r.called(t, strings.ReplaceAll(tc.called, "SHA", r.verified)) || tc.not != "" && r.called(t, tc.not) {
				t.Errorf("want a call of %q and none of %q\nout=%s\nerr=%s", tc.called, tc.not, out, errOut)
			}
		})
	}
}

func TestAnApprovalStartsTheRunOfACommitWithoutANumber(t *testing.T) {
	t.Parallel()
	r := newSubmittedRepo(t, newSubmissionGH(t), "%s")
	r.approve(t)
	if code, out, errOut := r.tbd(t, "approve-requeue", "completed", "7", "1"); code != core.ExitOK || !r.called(t, "/rerun-failed-jobs") {
		t.Errorf("exit %d, want %d and the run started again\nout=%s\nerr=%s", code, core.ExitOK, out, errOut)
	}
}

// The last job of a run tells the end of that run, so the run still goes on when somebody hears of it.
func TestAJobWaitsForTheEndOfTheRunItHeardOf(t *testing.T) {
	t.Parallel()
	gh := newSubmissionGH(t)
	for _, tc := range []struct {
		name    string
		ends    bool
		attempt int
		code    int
		result  core.Result
		says    string
	}{
		{name: "it ends", ends: true, attempt: 1, result: core.ResultNone, says: "自動ではやり直さない"},
		{name: "it does not end", attempt: 1, code: core.ExitViolation, says: "終わらない"},
		{name: "somebody started it again", attempt: 0, says: "もう次の試行に進んでいる"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			r := newTrainRepo(t, gh, "")
			r.verified, r.branch = r.shas[0], r.queueBranch(1)
			writeFile(t, r.jobs, landJobs(failedBuild), 0o600)
			r.patience = 200 * time.Millisecond
			if tc.ends {
				r.patience = time.Minute
				r.setRun(t, "completed", "failure")
				if err := os.Rename(r.run, filepath.Join(filepath.Dir(r.run), "next-run")); err != nil {
					t.Fatal(err)
				}
			}
			r.setRun(t, "in_progress", "")
			code := r.requeueCompleted(7, tc.attempt)
			if says := r.out.String() + r.errOut.String(); code != tc.code || !strings.Contains(says, tc.says) {
				t.Errorf("exit %d, want %d and %q in\n%s", code, tc.code, tc.says, says)
			}
			if got := r.state(t).line.Changes[0].Result; got != tc.result {
				t.Errorf("the line says %q, want %q", got, tc.result)
			}
		})
	}
}

// The author of an automatic revert is a bot, which reads no comments.
func TestThePeopleOfARedTrunkHearThatTheRevertDidNotLand(t *testing.T) {
	t.Parallel()
	gh := newSubmissionGH(t)
	rejects, followsUp := []string{"queue-reject", "drop"}, []string{"approve-requeue", "completed", "7", "1"}
	for _, tc := range []struct {
		name    string
		jobs    [][]string
		arrange func(*testing.T, *trainRepo)
		says    string
		told    int
	}{
		{name: "its checks failed", jobs: [][]string{rejects, followsUp}, arrange: withoutNumber, says: "不合格のため", told: 1},
		{name: "its run died", jobs: [][]string{followsUp}, arrange: withoutNumber, says: "途中で止まった", told: 1},
		{name: "GitHub refused it", jobs: [][]string{{"queue-land"}, followsUp}, arrange: func(t *testing.T, r *trainRepo) {
			withoutNumber(t, r)
			writeFile(t, filepath.Join(r.bare, "hooks/update"), "#!/bin/sh\n[ \"$1\" != refs/heads/main ]\n", 0o755)
		}, says: "途中で止まった", told: 1},
		{name: "a change with a number failed", jobs: [][]string{rejects, followsUp}, arrange: func(*testing.T, *trainRepo) {}, says: "不合格のため"},
		{name: "the run of a change with a number died", jobs: [][]string{followsUp}, arrange: func(*testing.T, *trainRepo) {}, says: "途中で止まった"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			r := newTrainRepo(t, gh, "")
			r.verified, r.branch = r.shas[0], r.queueBranch(1)
			tc.arrange(t, r)
			r.env["GITHUB_REF_NAME"], r.env["GITHUB_SHA"] = r.branch, r.verified
			r.setRun(t, "completed", "failure")
			writeFile(t, r.jobs, landJobs(failedBuild), 0o600)
			writeFile(t, filepath.Join(filepath.Dir(r.calls), "red"), `[{"number":2}]`, 0o600)
			for _, args := range tc.jobs {
				_, out, errOut := r.tbd(t, args...)
				t.Logf("%v\nout=%s\nerr=%s", args, out, errOut)
			}
			if got := r.callsTo(t, "/issues/2/comments\n"); got != tc.told {
				t.Errorf("%d comments on the issue about the red trunk, want %d", got, tc.told)
			}
			if posted := r.bodies(t); strings.Count(posted, tc.says) != 1+tc.told || tc.told > 0 && !strings.Contains(posted, r.verified[:7]+"`") {
				t.Errorf("posted %s, want %q on the commit, and with the commit on the issue", posted, tc.says)
			}
		})
	}
}

// A person can start a run again after it stopped. The line does not hear of that.
func TestTheAuthorHearsOfEachAttemptThatStops(t *testing.T) {
	t.Parallel()
	gh := newSubmissionGH(t)
	stops, lands, follows := []string{"queue-reject", "no-result"}, []string{"queue-land"}, []string{"approve-requeue", "completed", "7"}
	refuses := func(t *testing.T, r *trainRepo) { r.refuseMain(t, "a rule") }
	for _, tc := range []struct {
		name    string
		arrange func(*testing.T, *trainRepo)
		// attempts has the commands that run in and after each attempt.
		attempts [][][]string
		told     int
	}{
		{name: "its runner died, twice", attempts: [][][]string{{follows}, {follows}}, told: 2},
		{name: "it said so itself, twice", attempts: [][][]string{{stops}, {stops}}, told: 2},
		{name: "it said so itself, and is followed up", attempts: [][][]string{{stops, follows}}, told: 1},
		{name: "it is followed up twice", attempts: [][][]string{{follows, follows}}, told: 1},
		{name: "GitHub refused its landing", arrange: refuses, attempts: [][][]string{{lands, follows}}, told: 1},
		{name: "it stopped, and then GitHub refused its landing", arrange: refuses, attempts: [][][]string{{follows}, {lands, follows}}, told: 2},
		{name: "GitHub refused its landing in the job of another change", arrange: func(t *testing.T, r *trainRepo) {
			refuses(t, r)
			r.job = 99
			r.updateLine(t, func(l core.Line) core.Line { return l.Pass(l.Changes[0], 7) })
			if err := r.settle(); err != nil {
				t.Fatal(err)
			}
		}, attempts: [][][]string{{follows}}, told: 1},
		{name: "a terminal saw it first", arrange: func(t *testing.T, r *trainRepo) {
			r.updateLine(t, func(l core.Line) core.Line { return l.Report(1, r.verified, core.ResultNone) })
		}, attempts: [][][]string{{follows}}, told: 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			r := newTrainRepo(t, gh, "")
			r.verified, r.branch = r.shas[0], r.queueBranch(1)
			r.setRun(t, "completed", "failure")
			writeFile(t, r.jobs, landJobs(failedBuild), 0o600)
			if tc.arrange != nil {
				tc.arrange(t, r)
			}
			r.env["GITHUB_REF_NAME"], r.env["GITHUB_SHA"], r.env["GITHUB_RUN_ID"] = r.branch, r.verified, "7"
			for i, commands := range tc.attempts {
				attempt := strconv.Itoa(i + 1)
				r.env["GITHUB_RUN_ATTEMPT"] = attempt
				writeFile(t, r.run, fmt.Sprintf(`{"id":7,"status":"completed","conclusion":"failure","run_attempt":%s,"head_sha":%q,"head_branch":%q}`, attempt, r.verified, r.branch), 0o600)
				for _, args := range commands {
					if args[0] == follows[0] {
						args = append(slices.Clone(args), attempt)
					}
					_, out, errOut := r.tbd(t, args...)
					t.Logf("attempt %s: %v\nout=%s\nerr=%s", attempt, args, out, errOut)
				}
			}
			if got := r.callsTo(t, "/commits/"+r.verified+"/comments\n"); got != tc.told {
				t.Errorf("told %d times, want %d", got, tc.told)
			}
			if got := r.state(t).line.Changes[0].Result; got != core.ResultNone {
				t.Errorf("the line says %q, want %q", got, core.ResultNone)
			}
		})
	}
}

func TestAJobFinishesWhatADeadRunLeft(t *testing.T) {
	t.Parallel()
	gh := newSubmissionGH(t)
	const passed, none, asked = core.ResultPassed, core.ResultNone, core.ResultAsked
	saidSo := landJobs(failedBuild, rejectAskedNoResult)
	for _, tc := range []struct {
		name    string
		results []core.Result
		jobs    string // of the run of the first change
		arrange func(*testing.T, *trainRepo)
		// landed is how many of the commits are on main, and left are the changes that keep their submission.
		landed              int
		moved               bool // main is at a commit of somebody else
		left                []int
		comments, postlands int
		checked             bool // the check of the trunk was started before
		code                int
	}{
		{name: "before it wrote a result", results: []core.Result{"", ""}, left: []int{1, 2}, comments: 1},
		{name: "before it cleared the line", results: []core.Result{passed, passed}, landed: 2, postlands: 1},
		{name: "after it said that it has no result", results: []core.Result{none}, jobs: saidSo, left: []int{1}},
		{name: "after the landing", results: []core.Result{passed}, arrange: func(t *testing.T, r *trainRepo) {
			runGitOut(t, r.bare, "update-ref", "refs/heads/main", r.shas[0])
			runGitOut(t, r.bare, "update-ref", "-d", "refs/heads/"+r.branch)
			r.updateLine(t, func(l core.Line) core.Line { l.Changes = nil; return l })
		}, landed: 1, postlands: 1},
		{name: "after the landing, and the workflows after it", results: []core.Result{passed}, arrange: func(t *testing.T, r *trainRepo) {
			runGitOut(t, r.bare, "update-ref", "refs/heads/main", r.shas[0])
			runGitOut(t, r.bare, "update-ref", "-d", "refs/heads/"+r.branch)
			r.updateLine(t, func(l core.Line) core.Line { l.Changes = nil; return l })
			writeFile(t, r.trunkRuns, "tbd-trunk.yaml deploy.yaml "+r.shas[0], 0o600)
		}, landed: 1},
		{name: "after the landing, and one of the workflows after it", results: []core.Result{passed}, arrange: func(t *testing.T, r *trainRepo) {
			runGitOut(t, r.bare, "update-ref", "refs/heads/main", r.shas[0])
			runGitOut(t, r.bare, "update-ref", "-d", "refs/heads/"+r.branch)
			r.updateLine(t, func(l core.Line) core.Line { l.Changes = nil; return l })
			writeFile(t, r.trunkRuns, "tbd-trunk.yaml "+r.shas[0], 0o600)
		}, landed: 1, postlands: 1, checked: true},
		{name: "after the landing, and GitHub does not tell which workflows started", results: []core.Result{passed}, arrange: func(t *testing.T, r *trainRepo) {
			runGitOut(t, r.bare, "update-ref", "refs/heads/main", r.shas[0])
			runGitOut(t, r.bare, "update-ref", "-d", "refs/heads/"+r.branch)
			r.updateLine(t, func(l core.Line) core.Line { l.Changes = nil; return l })
			if err := os.Remove(r.trunkRuns); err != nil {
				t.Fatal(err)
			}
		}, landed: 1, code: core.ExitViolation},
		{name: "after it landed another change", results: []core.Result{""}, arrange: func(t *testing.T, r *trainRepo) {
			r.moveMain(t)
			runGitOut(t, r.bare, "update-ref", "-d", "refs/heads/"+r.branch)
			r.updateLine(t, func(l core.Line) core.Line { l.Changes = nil; return l })
		}, moved: true, postlands: 1},
		{name: "before it asked for an approval", results: []core.Result{asked}, left: []int{1}, comments: 1},
		{name: "after somebody withdrew the change", results: []core.Result{""}, arrange: func(t *testing.T, r *trainRepo) {
			runGitOut(t, r.bare, "update-ref", "-d", "refs/heads/"+r.branch)
		}},
		{name: "no number", results: []core.Result{""}, arrange: withoutNumber, left: []int{}, comments: 1},
		{name: "no number, after it said that it has no result", results: []core.Result{""}, jobs: saidSo, arrange: withoutNumber, left: []int{}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			r := newTrainRepo(t, gh, tc.results...)
			r.verified, r.branch = r.shas[0], r.queueBranch(1)
			if tc.arrange != nil {
				tc.arrange(t, r)
			}
			r.setRun(t, "completed", "failure")
			writeFile(t, r.jobs, core.FirstNonEmpty(tc.jobs, landJobs(failedBuild)), 0o600)
			if code, out, errOut := r.tbd(t, "approve-requeue", "completed", "7", "1"); code != tc.code {
				t.Fatalf("exit = %d, want %d\nout=%s\nerr=%s", code, tc.code, out, errOut)
			}
			want := r.base
			if tc.landed > 0 {
				want = r.shas[tc.landed-1]
			}
			if tc.moved {
				want = r.other
			}
			if got := r.remoteRef(t, "refs/heads/main"); got != want {
				t.Errorf("main is %s, want %s", got, want)
			}
			if tc.left == nil || len(tc.left) > 0 {
				if left := r.submitted(t); !slices.Equal(left, tc.left) {
					t.Errorf("left in the queue: %v, want %v", left, tc.left)
				}
			}
			got := [3]int{r.callsTo(t, "/comments\n"), r.callsTo(t, "/deploy.yaml/dispatches\n"), r.callsTo(t, "/tbd-trunk.yaml/dispatches\n")}
			wanted := [3]int{tc.comments, tc.postlands, tc.postlands}
			if tc.checked {
				wanted[2] = 0
			}
			if got != wanted {
				t.Errorf("comments, starts of deploy.yaml and of tbd-trunk.yaml: got %v, want %v", got, wanted)
			}
		})
	}
}

// withoutNumber makes the first change a commit that has no place in the line.
func withoutNumber(t *testing.T, r *trainRepo) {
	t.Helper()
	r.branch = "queue/" + r.shas[0][:12]
	runGitOut(t, r.bare, "branch", "--move", r.queueBranch(1), r.branch)
	r.updateLine(t, func(l core.Line) core.Line { l.Changes = nil; return l })
}

func TestARejectedChangeNamesItsFailedChecks(t *testing.T) {
	t.Parallel()
	gh := newSubmissionGH(t)
	for name, tc := range map[string]struct {
		jobs, says string
		want       []string
	}{
		"GitHub tells":         {jobs: landJobs(failedBuild, `{"id":3,"name":"tbd-verify","conclusion":"failure"}`), want: []string{"queue-build"}},
		"GitHub does not tell": {jobs: "not json", says: "落ちた検査の名前を読めない"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			r := newTrainRepo(t, gh, "", "")
			r.job = 7
			writeFile(t, r.jobs, tc.jobs, 0o600)
			if err := r.reject(r.queueBranch(2), r.shas[1]); err != nil {
				t.Fatal(err)
			}
			if c := r.state(t).line.Changes[1]; c.Result != core.ResultFailed || !slices.Equal(c.FailedChecks, tc.want) || !strings.Contains(r.errOut.String(), tc.says) {
				t.Errorf("the line says %+v, want the checks %q; the log says %s", c, tc.want, r.errOut)
			}
		})
	}
}

func TestPeopleHearThatAnApprovalDidNotStartTheRun(t *testing.T) {
	t.Parallel()
	gh := newSubmissionGH(t)
	const rerun, start, again = "`gh run rerun 7 --failed`", "`gh workflow run tbd-queue.yaml --ref queue/1-", "承認をもう一度書く"
	written, ended := []string{"approve-requeue"}, []string{"approve-requeue", "completed", "7", "1"}
	put := func(name, content string) func(*testing.T, submittedRepo) {
		return func(t *testing.T, r submittedRepo) {
			writeFile(t, filepath.Join(filepath.Dir(r.calls), name), content, 0o600)
		}
	}
	for _, tc := range []struct {
		name    string
		args    []string
		format  string // of the queue branch
		arrange func(*testing.T, submittedRepo)
		code    int
		says    string
		// told has the comments on the commit, on the issue with the approval and on the issue of the red trunk.
		told [3]int
		// restarted means that the line expects the result of a new attempt. Otherwise the change waits for a person as before.
		restarted bool
	}{
		{name: "GitHub refuses it", args: written, arrange: put("no-rerun", ""), code: core.ExitViolation, says: rerun, told: [3]int{1, 1, 0}},
		{name: "GitHub refuses it, and the last approval is on another issue", args: written, arrange: func(t *testing.T, r submittedRepo) {
			put("no-rerun", "")(t, r)
			r.setEvent(t, "issue_comment", fmt.Sprintf(`{"issue":{"number":3},"comment":{"id":1,"body":%q}}`, "/tbd "+"approve "+r.verified))
		}, code: core.ExitViolation, says: rerun, told: [3]int{1, 0, 1}},
		{name: "GitHub refuses the first run", args: written, arrange: func(t *testing.T, r submittedRepo) {
			put("no-dispatch", "")(t, r)
			writeFile(t, r.run, "", 0o600)
		}, code: core.ExitViolation, says: start, told: [3]int{1, 1, 0}},
		{name: "the queue cannot be read", args: written, arrange: put("refs", "{"), code: core.ExitViolation, says: again, told: [3]int{0, 1, 0}},
		{name: "the runs cannot be read", args: written, arrange: put("run", "{"), code: core.ExitViolation, says: start, told: [3]int{1, 1, 0}},
		{name: "its jobs cannot be read", args: written, arrange: put("jobs", "{"), code: core.ExitViolation, says: rerun, told: [3]int{1, 1, 0}},
		{name: "the approvals cannot be read", args: written, arrange: put("approvals", "{"), code: core.ExitViolation, says: rerun, told: [3]int{1, 1, 0}},
		{name: "the role of who approved cannot be read", args: written, arrange: put("role", "{"), code: core.ExitViolation, says: rerun, told: [3]int{1, 1, 0}},
		{name: "who approved may not", args: written, arrange: put("role", `"write"`)},
		{name: "nobody can write the line", args: written, arrange: func(t *testing.T, r submittedRepo) {
			writeFile(t, filepath.Join(r.bare, "hooks/update"), "#!/bin/sh\n[ \"$1\" != "+testLineRef+" ]\n", 0o755)
		}, code: core.ExitViolation, says: rerun, told: [3]int{1, 1, 0}},
		{name: "GitHub refuses it for a commit without a number", args: written, format: "%s", arrange: put("no-rerun", ""), code: core.ExitViolation, says: rerun, told: [3]int{1, 1, 1}},
		{name: "approved during the run, and GitHub refuses it at the end", args: ended, arrange: put("no-rerun", ""), code: core.ExitViolation, says: rerun, told: [3]int{1, 1, 0}},
		{name: "a run ended, and its jobs cannot be read", args: ended, arrange: put("jobs", "{"), code: core.ExitViolation},
		{name: "a run ended, and the approvals cannot be read", args: ended, arrange: put("approvals", "{"), code: core.ExitViolation, says: rerun, told: [3]int{1, 0, 0}},
		{name: "a run ended, and nobody knows the approved commit", args: ended, arrange: func(t *testing.T, r submittedRepo) {
			r.approveCommit(t, strings.Repeat("1", 40))
		}, code: core.ExitViolation, says: rerun, told: [3]int{1, 0, 0}},
		{name: "it started", args: written, restarted: true},
		{name: "something else started it first", args: written, arrange: func(t *testing.T, r submittedRepo) {
			put("no-rerun", "")(t, r)
			put("next-run", `{"id":7,"status":"in_progress","run_attempt":2}`)(t, r)
		}, restarted: true},
		{name: "a newer attempt has ended, and waits too", args: written, arrange: func(t *testing.T, r submittedRepo) {
			put("no-rerun", "")(t, r)
			put("next-run", `{"id":7,"status":"completed","conclusion":"failure","run_attempt":2}`)(t, r)
		}},
		{name: "a newer attempt has passed meanwhile", args: written, arrange: func(t *testing.T, r submittedRepo) {
			put("no-rerun", r.bare)(t, r)
			before := r.remoteRef(t, testLineRef)
			r.updateLine(t, func(l core.Line) core.Line { return l.Report(1, r.verified, core.ResultPassed) })
			runGitOut(t, r.bare, "update-ref", "refs/tbd/meanwhile", testLineRef)
			runGitOut(t, r.bare, "update-ref", testLineRef, before)
		}, restarted: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			r := newSubmittedRepo(t, gh, core.FirstNonEmpty(tc.format, "1-%s"))
			r.updateLine(t, func(l core.Line) core.Line { return l.Report(1, r.verified, core.ResultAsked) })
			r.approve(t)
			r.setEvent(t, "issue_comment", fmt.Sprintf(`{"issue":{"number":2},"comment":{"id":1,"body":%q}}`, "/tbd "+"approve "+r.verified))
			put("red", `[{"number":3}]`)(t, r)
			if tc.arrange != nil {
				tc.arrange(t, r)
			}
			code, out, errOut := r.tbd(t, tc.args...)
			if code != tc.code {
				t.Errorf("exit %d, want %d", code, tc.code)
			}
			calls, err := os.ReadFile(r.calls)
			if err != nil {
				t.Fatal(err)
			}
			var told [3]int
			for i, where := range []string{"/commits/" + r.verified, "/issues/2", "/issues/3"} {
				told[i] = strings.Count(string(calls), where+"/comments\n")
			}
			if posted := r.bodies(t); told != tc.told || tc.says != "" && strings.Count(posted, tc.says) != told[0]+told[1]+told[2] {
				t.Errorf("told %v, want %v with %q: %s", told, tc.told, tc.says, posted)
			}
			state, err := readLine(r.dir, "queue/")
			if err != nil {
				t.Fatal(err)
			}
			if got, _ := state.line.Fate(core.LineChange{Number: 1, SHA: r.verified}); tc.format == "" && (got.Result != core.ResultAsked) != tc.restarted {
				t.Errorf("the line says %+v, want that it was started again: %v", got, tc.restarted)
			}
			if t.Failed() {
				t.Logf("out=%s\nerr=%s", out, errOut)
			}
		})
	}
}

func TestAnApprovalOfOneCommitIsForTheWholeChange(t *testing.T) {
	t.Parallel()
	gh := newSubmissionGH(t)
	for name, tc := range map[string]struct {
		refused bool
		code    int
		result  core.Result
	}{
		"its run started":   {},
		"GitHub refuses it": {refused: true, code: core.ExitViolation, result: core.ResultAsked},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			r := newSubmittedRepo(t, gh, "1-%s")
			approved := r.verified
			runGitOut(t, r.dir, "checkout", "--quiet", "--detach", approved)
			runGitOut(t, r.dir, "commit", "--quiet", "--allow-empty", "-m", "feat: the second commit #2")
			r.verified = headOf(t, r.dir)
			r.branch = "queue/" + core.SubmissionName(1, r.verified)
			runGitOut(t, r.dir, "push", "--quiet", "origin", "HEAD:refs/heads/"+r.branch)
			r.updateLine(t, func(l core.Line) core.Line {
				l.Changes = []core.LineChange{{Number: 1, Patch: "one", SHA: r.verified, Base: r.base, Result: core.ResultAsked}}
				return l
			})
			r.setRun(t, "completed", "failure")
			r.approveCommit(t, approved)
			r.setEvent(t, "issue_comment", fmt.Sprintf(`{"issue":{"number":2},"comment":{"id":1,"body":%q}}`, "/tbd "+"approve "+approved))
			if tc.refused {
				writeFile(t, filepath.Join(filepath.Dir(r.calls), "no-rerun"), "", 0o600)
			}
			code, out, errOut := r.tbd(t, "approve-requeue")
			if code != tc.code || r.called(t, "/commits/"+r.verified+"/comments\n") != tc.refused || r.called(t, "/commits/"+approved+"/comments\n") {
				t.Errorf("exit %d, want %d, and a comment on the last commit only: %v\nout=%s\nerr=%s", code, tc.code, tc.refused, out, errOut)
			}
			state, err := readLine(r.dir, "queue/")
			if err != nil {
				t.Fatal(err)
			}
			if got := state.line.Changes[0]; got.SHA != r.verified || got.Result != tc.result || got.Alone != tc.refused {
				t.Errorf("the line says %+v, want %s with the result %q, and that no other change waits for it: %v", got, r.verified, tc.result, tc.refused)
			}
		})
	}
}
