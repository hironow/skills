package main

import (
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/hironow/skills/trunk-based-development/assets/tbd/core"
)

// refuseMain adds a rule to the remote that lets nobody push to main.
func (r *trainRepo) refuseMain(t *testing.T) {
	t.Helper()
	writeFile(t, filepath.Join(r.bare, "hooks/update"), "#!/bin/sh\n[ \"$1\" != refs/heads/main ] || { echo 'GH013: a rule' >&2; exit 1; }\n", 0o755)
}

func (r *trainRepo) turnRed(t *testing.T) {
	t.Helper()
	writeFile(t, filepath.Join(filepath.Dir(r.calls), "red"), `[{"number":9}]`, 0o600)
}

func (r *trainRepo) queueBranch(number int) string {
	return "queue/" + core.SubmissionName(number, r.shas[number-1])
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
		postlands         int
	}{
		{name: "nothing is before it", results: []core.Result{"", ""}, number: 1, landed: 1, left: []int{2}, says: "変更 1 を trunk に反映した", postlands: 1},
		{name: "it was the last one that the others waited for", results: []core.Result{"", passed}, number: 1, landed: 2, says: "変更 2 を trunk に反映した", postlands: 1},
		{name: "another one is before it", results: []core.Result{"", ""}, number: 2, left: []int{1, 2}, says: "次を待つ: 先に出した変更 1 の結果"},
		{name: "the trunk is frozen", results: []core.Result{"", ""}, number: 1, arrange: func(t *testing.T, r *trainRepo) { r.write(t, "freeze") }, left: []int{1, 2}, says: "次を待つ: trunk は凍結中", notices: 1},
		{name: "the trunk is frozen, and another one is before it", results: []core.Result{"", ""}, number: 2, arrange: func(t *testing.T, r *trainRepo) { r.write(t, "freeze") }, left: []int{1, 2}, says: "次を待つ: trunk は凍結中"},
		{name: "somebody deleted its branch", results: []core.Result{""}, number: 1, arrange: func(t *testing.T, r *trainRepo) {
			runGitOut(t, r.bare, "update-ref", "-d", "refs/heads/"+r.queueBranch(1))
		}, wantErr: "取り下げ済み"},
		{name: "main moved", results: []core.Result{"*"}, number: 1, arrange: func(t *testing.T, r *trainRepo) { r.moveMain(t) }, says: "出し直しになる", comments: 1},
		{name: "a rule refuses it", results: []core.Result{""}, number: 1, arrange: func(t *testing.T, r *trainRepo) { r.refuseMain(t) }, left: []int{1}, wantErr: "変更 1 は人を待つ", comments: 1},
		{name: "nobody can write the line", results: []core.Result{""}, number: 1, arrange: func(t *testing.T, r *trainRepo) {
			writeFile(t, filepath.Join(r.bare, "hooks/update"), "#!/bin/sh\n[ \"$1\" != "+core.LineRef+" ]\n", 0o755)
		}, left: []int{1}, wantErr: "列に書けない"},
		{name: "the workflows after it do not start", results: []core.Result{""}, number: 1, arrange: func(t *testing.T, r *trainRepo) {
			writeFile(t, filepath.Join(filepath.Dir(r.calls), "no-dispatch"), "", 0o600)
		}, landed: 1, wantErr: "tbd-trunk.yaml を起動できなかった", comments: 1},
		{name: "it landed, and its job runs again", results: []core.Result{passed}, number: 1, arrange: func(t *testing.T, r *trainRepo) {
			runGitOut(t, r.bare, "update-ref", "refs/heads/main", r.shas[0])
			runGitOut(t, r.bare, "update-ref", "-d", "refs/heads/"+r.queueBranch(1))
			r.updateLine(t, func(l core.Line) core.Line { return l.Leave(1, r.shas[0]) })
		}, landed: 1, postlands: 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			r := newTrainRepo(t, gh, tc.results...)
			if tc.arrange != nil {
				tc.arrange(t, r)
			}
			trunk := append([]string{r.base}, r.shas...)[tc.landed]
			if r.remoteRef(t, "refs/heads/main") == r.other {
				trunk = r.other
			}
			err := r.land(r.queueBranch(tc.number), r.shas[tc.number-1])
			if says := r.out.String(); (err == nil) != (tc.wantErr == "") || err != nil && !strings.Contains(err.Error(), tc.wantErr) || !strings.Contains(says, tc.says) {
				t.Fatalf("err = %v, want %q, and %q in\n%s%s", err, tc.wantErr, tc.says, says, r.errOut)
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
		})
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
	}{
		{name: "before the others", landed: true, says: "✓ trunk に反映した"},
		{name: "somebody writes the line during the push", arrange: func(t *testing.T, r *trainRepo, _ string) {
			r.writeLineDuringThePush(t, func(l core.Line) core.Line { return l.Report(1, r.shas[0], core.ResultPassed) })
		}, landed: true},
		{name: "main moved", arrange: func(t *testing.T, r *trainRepo, _ string) { r.moveMain(t) }, says: "trunk が先に進んだ"},
		{name: "somebody deleted its branch", arrange: func(t *testing.T, r *trainRepo, sha string) {
			runGitOut(t, r.bare, "update-ref", "-d", "refs/heads/queue/"+sha[:12])
		}, says: "取り下げ済み"},
		{name: "the trunk is frozen", arrange: func(t *testing.T, r *trainRepo, _ string) { r.write(t, "freeze") }, kept: true, says: "⏸ trunk は凍結中", notices: 1},
		{name: "it is designated", arrange: func(t *testing.T, r *trainRepo, sha string) { r.write(t, "freeze", "designate "+sha) }, landed: true},
		{name: "the trunk is red", arrange: func(t *testing.T, r *trainRepo, _ string) { r.turnRed(t) }, kept: true, says: "trunk が赤い"},
		{name: "a rule refuses it", arrange: func(t *testing.T, r *trainRepo, _ string) { r.refuseMain(t) }, kept: true, says: "GH013: a rule"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			r := newTrainRepo(t, gh, "")
			runGitOut(t, r.dir, "checkout", "--quiet", "--detach", r.base)
			runGitOut(t, r.dir, "commit", "--allow-empty", "-m", "revert: a change #2")
			sha := runGitOut(t, r.dir, "rev-parse", "HEAD")
			branch := "queue/" + sha[:12]
			runGitOut(t, r.dir, "push", "--quiet", "origin", sha+":refs/heads/"+branch)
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
			if dropped := state.line.Changes[0].SHA == ""; dropped != tc.landed {
				t.Errorf("the change in the line has to be submitted again: %v, want %v", dropped, tc.landed)
			}
			got := [2]int{r.callsTo(t, "/issues/9/comments\n"), r.callsTo(t, "/deploy.yaml/dispatches\n")}
			if want := [2]int{tc.notices, map[bool]int{true: 1}[tc.landed]}; got != want {
				t.Errorf("comments on the incident, and starts of the workflows after a landing: got %v, want %v", got, want)
			}
		})
	}
}
