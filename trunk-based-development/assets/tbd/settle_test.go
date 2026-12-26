package main

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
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

// madeTrains has a madeTrain for each row of results.
var madeTrains sync.Map

type madeTrain struct {
	sync.Once
	queueLandRepo
	shas []string
}

// newTrainRepo reports a result for each commit. A star after it means that no terminal waits for that change.
func newTrainRepo(t *testing.T, gh submissionGH, results ...core.Result) *trainRepo {
	t.Helper()
	found, _ := madeTrains.LoadOrStore(fmt.Sprintf("%q", results), &madeTrain{})
	made, _ := found.(*madeTrain)
	made.Do(func() { made.shas = made.queue(t, gh.made, results) })
	if len(made.shas) != len(results) {
		t.Fatal("another test could not make the repository")
	}
	r := &trainRepo{submittedRepo: submissionGH{made: made.queueLandRepo}.repo(t, "%s"), shas: slices.Clone(made.shas), out: &lockedBuffer{}, errOut: &lockedBuffer{}}
	cfg, err := loadConfig(r.dir)
	if err != nil {
		t.Fatal(err)
	}
	client := newGHClient()
	client.bin = filepath.Join(filepath.Dir(r.calls), ghFileName())
	r.settler = settler{root: r.dir, slug: "owner/repo", cfg: cfg, gh: client, job: 1, stdout: r.out, stderr: r.errOut}
	r.setRun(t, "in_progress", "")
	return r
}

// queue makes the repository of newTrainRepo, and returns the commits.
func (m *madeTrain) queue(t *testing.T, from queueLandRepo, results []core.Result) (shas []string) {
	t.Helper()
	dir, err := os.MkdirTemp(sharedDir, "train")
	if err != nil {
		t.Fatal(err)
	}
	r := from.copyTo(t, filepath.Join(dir, "work"), filepath.Join(dir, "remote.git"))
	runGitOut(t, r.bare, "branch", "--delete", "--force", "queue/x", "queue/other")
	runGitOut(t, r.bare, "update-ref", "-d", testLineRef)
	runGitOut(t, r.dir, "checkout", "--quiet", "--detach", r.base)
	line, refs := core.NewLine(), []string(nil)
	for i, result := range results {
		n := i + 1
		writeFile(t, filepath.Join(r.dir, fmt.Sprintf("change-%d.txt", n)), "x\n", 0o644)
		runGitOut(t, r.dir, "add", ".")
		runGitOut(t, r.dir, "commit", "-m", fmt.Sprintf("feat: change %d #2", n))
		sha := headOf(t, r.dir)
		result, unwatched := strings.CutSuffix(string(result), "*")
		line, _, _ = line.Join("p"+strconv.Itoa(n), "w", nil, time.Now().Unix())
		line = line.Stack(n, core.Submission{SHA: sha, Base: line.Tail(r.base), Wording: "w", Unwatched: unwatched}).Report(n, sha, core.Result(result))
		shas, refs = append(shas, sha), append(refs, sha+":refs/heads/queue/"+core.SubmissionName(n, sha))
	}
	if len(results) > 0 {
		if out, err := pushWithLine(r.dir, "queue/", "", line, refs...); err != nil {
			t.Fatalf("%v: %s", err, out)
		}
	}
	m.queueLandRepo = r
	return shas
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
		{name: "the first failed", results: []core.Result{failed, passed, "*"}, left: []int{2, 3}, comments: 1, cancels: 2},
		{name: "the first has no result", results: []core.Result{none, ""}, left: []int{1, 2}, cancels: 1},
		{name: "a person deleted the second branch", results: []core.Result{passed, passed, ""}, arrange: func(t *testing.T, r *trainRepo) {
			runGitOut(t, r.bare, "branch", "--delete", "--force", "queue/"+core.SubmissionName(2, r.shas[1]))
		}, landed: 1, left: []int{3}, cancels: 2, postlands: 1},
		{name: "somebody writes the line during the push", results: []core.Result{passed}, arrange: func(t *testing.T, r *trainRepo) {
			r.writeLineDuringThePush(t, func(l core.Line) core.Line { l, _, _ = l.Join("new", "w", nil, time.Now().Unix()); return l })
		}, landed: 1, postlands: 1},
		{name: "the freeze is only in a comment", results: []core.Result{passed}, arrange: func(t *testing.T, r *trainRepo) { r.write(t, "freeze") }, left: []int{1}},
		{name: "an account of the agents wrote the freeze", results: []core.Result{passed}, arrange: func(t *testing.T, r *trainRepo) {
			r.write(t, "freeze")
			r.cfg.Policy.AgentLogins = []string{"owner"}
		}, landed: 1, postlands: 1},
		{name: "the trunk is red", results: []core.Result{passed, ""}, arrange: func(t *testing.T, r *trainRepo) {
			r.turnRed(t)
		}, cancels: 2, comments: 2},
		{name: "a rule of the trunk refuses the first", results: []core.Result{passed, passed}, arrange: func(t *testing.T, r *trainRepo) {
			r.refuseMain(t, "GH013: a rule")
		}, left: []int{1, 2}, comments: 1, cancels: 1},
		{name: "somebody writes the line between the two pushes to the trunk", results: []core.Result{passed}, arrange: func(t *testing.T, r *trainRepo) {
			r.checkedByAJob(t, "success", r.shas[0])
			before := r.remoteRef(t, testLineRef)
			r.updateLine(t, func(l core.Line) core.Line { l, _, _ = l.Join("new", "w", nil, time.Now().Unix()); return l })
			runGitOut(t, r.bare, "update-ref", "refs/tbd/meanwhile", testLineRef)
			runGitOut(t, r.bare, "update-ref", testLineRef, before)
			writeFile(t, filepath.Join(filepath.Dir(r.calls), "line-moves"), r.bare, 0o600)
		}, landed: 1, postlands: 1},
		{name: "a terminal does not land", results: []core.Result{passed}, arrange: func(_ *testing.T, r *trainRepo) { r.job = 0 }, left: []int{1}},
		{name: "its own run is one of those that it stops", results: []core.Result{failed, ""}, arrange: func(_ *testing.T, r *trainRepo) { r.job = 7 }, left: []int{2}, comments: 1},
		{name: "the runs have ended", results: []core.Result{failed, passed}, arrange: func(t *testing.T, r *trainRepo) { r.setRun(t, "completed", "success") }, left: []int{2}, comments: 1},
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
