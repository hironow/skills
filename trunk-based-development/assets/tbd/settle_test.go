package main

import (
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

// trainRepo has commits on top of each other in the queue, the first one on main.
type trainRepo struct {
	submittedRepo
	settler
	shas        []string
	out, errOut *lockedBuffer
}

// newTrainRepo reports a result for each commit. A star after it means that no terminal waits for that change.
func newTrainRepo(t *testing.T, gh submissionGH, results ...core.Result) *trainRepo {
	t.Helper()
	r := &trainRepo{submittedRepo: newSubmittedRepo(t, gh, "%s"), out: &lockedBuffer{}, errOut: &lockedBuffer{}}
	runGitOut(t, r.bare, "branch", "--delete", "--force", r.branch, "queue/other")
	runGitOut(t, r.bare, "update-ref", "-d", core.LineRef)
	cfg, err := loadConfig(r.dir)
	if err != nil {
		t.Fatal(err)
	}
	client := newGHClient()
	client.bin = filepath.Join(filepath.Dir(r.calls), filepath.Base(gh.bin))
	r.settler = settler{root: r.dir, slug: "owner/repo", cfg: cfg, gh: client, job: 1, stdout: r.out, stderr: r.errOut}
	r.setRun(t, "in_progress", "")
	runGitOut(t, r.dir, "checkout", "--quiet", "--detach", r.base)
	for i := range results {
		runGitOut(t, r.dir, "commit", "--allow-empty", "-m", fmt.Sprintf("feat: change %d #2", i+1))
		r.shas = append(r.shas, runGitOut(t, r.dir, "rev-parse", "HEAD"))
	}
	refs := []string{"push", "--quiet", "origin"}
	r.updateLine(t, func(l core.Line) core.Line {
		for i, result := range results {
			result, unwatched := strings.CutSuffix(string(result), "*")
			n := i + 1
			l, _, _ = l.JoinTrain("p"+strconv.Itoa(n), "w", time.Now().Unix())
			l = l.Stack(n, core.Submission{SHA: r.shas[i], Base: l.Tail(r.base), Wording: "w", Unwatched: unwatched}).Report(n, r.shas[i], core.Result(result))
			refs = append(refs, r.shas[i]+":refs/heads/queue/"+core.SubmissionName(n, r.shas[i]))
		}
		return l
	})
	if len(results) > 0 {
		runGitOut(t, r.dir, refs...)
	}
	return r
}

func (r *trainRepo) state(t *testing.T) lineState {
	t.Helper()
	state, err := readLine(r.dir, "queue/")
	if err != nil {
		t.Fatal(err)
	}
	return state
}

// submitted returns the numbers of the changes that still have a submission.
func (r *trainRepo) submitted(t *testing.T) []int {
	t.Helper()
	state := r.state(t)
	var numbers []int
	for _, c := range state.line.Changes {
		if c.SHA != "" {
			numbers = append(numbers, c.Number)
		}
	}
	if len(state.Queued) != len(numbers) {
		t.Errorf("queue branches %q, submissions %v", state.Queued, numbers)
	}
	return numbers
}

func (r *trainRepo) callsTo(t *testing.T, endpoint string) int {
	t.Helper()
	raw, err := os.ReadFile(r.calls)
	if err != nil {
		t.Fatal(err)
	}
	return strings.Count(string(raw), endpoint)
}

func TestSettlePushesEveryMove(t *testing.T) {
	t.Parallel()
	gh := newSubmissionGH(t)
	const passed, failed, none = core.ResultPassed, core.ResultFailed, core.ResultNone
	for _, tc := range []struct {
		name    string
		results []core.Result
		arrange func(*testing.T, *trainRepo)
		// landed is how many of the commits are on main, and left are the changes that keep their submission.
		landed                       int
		left                         []int
		comments, cancels, postlands int
		wantErr                      string
	}{
		{name: "lands all that passed", results: []core.Result{passed, passed, ""}, landed: 2, left: []int{3}, postlands: 1},
		{name: "the first failed", results: []core.Result{failed, passed, "*"}, comments: 2, cancels: 2},
		{name: "the first has no result", results: []core.Result{none, ""}, left: []int{1}, cancels: 1},
		{name: "a person deleted the second branch", results: []core.Result{passed, passed, ""}, arrange: func(t *testing.T, r *trainRepo) {
			runGitOut(t, r.bare, "branch", "--delete", "--force", "queue/"+core.SubmissionName(2, r.shas[1]))
		}, landed: 1, cancels: 2, postlands: 1},
		{name: "somebody writes the line during the push", results: []core.Result{passed}, arrange: func(t *testing.T, r *trainRepo) {
			r.writeLineDuringThePush(t, func(l core.Line) core.Line { l, _, _ = l.JoinTrain("new", "w", time.Now().Unix()); return l })
		}, landed: 1, postlands: 1},
		{name: "the freeze is only in a comment", results: []core.Result{passed}, arrange: func(t *testing.T, r *trainRepo) { r.write(t, "freeze") }, left: []int{1}},
		{name: "the trunk is red", results: []core.Result{passed, ""}, arrange: func(t *testing.T, r *trainRepo) {
			writeFile(t, filepath.Join(filepath.Dir(r.calls), "red"), `[{"number":9}]`, 0o600)
		}, cancels: 2},
		{name: "a rule of the trunk refuses the first", results: []core.Result{passed, passed}, arrange: func(t *testing.T, r *trainRepo) {
			writeFile(t, filepath.Join(r.bare, "hooks/update"), "#!/bin/sh\n[ \"$1\" != refs/heads/main ] || { echo 'GH013: a rule' >&2; exit 1; }\n", 0o755)
		}, left: []int{1}, comments: 1, cancels: 1},
		{name: "a terminal does not land", results: []core.Result{passed}, arrange: func(_ *testing.T, r *trainRepo) { r.job = 0 }, left: []int{1}},
		{name: "its own run is one of those that it stops", results: []core.Result{failed, ""}, arrange: func(_ *testing.T, r *trainRepo) { r.job = 7 }, comments: 1},
		{name: "the runs have ended", results: []core.Result{failed, passed}, arrange: func(t *testing.T, r *trainRepo) { r.setRun(t, "completed", "success") }, comments: 1},
		{name: "the comments cannot be read", results: []core.Result{passed}, arrange: func(t *testing.T, r *trainRepo) { writeFile(t, r.comments, "not json", 0o600) }, left: []int{1}, wantErr: "comments"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			r := newTrainRepo(t, gh, tc.results...)
			if tc.arrange != nil {
				tc.arrange(t, r)
			}
			if err := r.settle(); (err == nil) != (tc.wantErr == "") || err != nil && !strings.Contains(err.Error(), tc.wantErr) {
				t.Fatalf("err = %v, want %q\n%s", err, tc.wantErr, r.errOut)
			}
			trunk := append([]string{r.base}, r.shas...)[tc.landed]
			if got := r.remoteRef(t, "refs/heads/main"); got != trunk {
				t.Errorf("main is %s, want %d commits landed\n%s%s", got, tc.landed, r.out, r.errOut)
			}
			if got := r.submitted(t); !slices.Equal(got, tc.left) {
				t.Errorf("left in the queue: %v, want %v", got, tc.left)
			}
			got := [3]int{r.callsTo(t, "/comments\n"), r.callsTo(t, "/cancel\n"), r.callsTo(t, "/dispatches\n") / 2}
			if want := [3]int{tc.comments, tc.cancels, tc.postlands}; got != want {
				t.Errorf("comments, cancelled runs, starts of the workflows after a landing: got %v, want %v\n%s", got, want, r.out)
			}
		})
	}
}
