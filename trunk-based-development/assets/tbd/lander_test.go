package main

import (
	"encoding/json"
	"fmt"
	"maps"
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

// fakeQueue is a remote, a CI that lands what comes to its queue, and a gh that shows the runs of that CI.
type fakeQueue struct {
	bare, runs, seed string
	gh               *ghClient
	cfg              *core.Config
	stderr           *lockedBuffer
	// beforeLanding runs when a commit was checked. When it returns false, the run ends without landing it.
	beforeLanding func(sub submission) bool
	// beforeGivingUp runs between the verdict that a commit is stale and the push that gives it up.
	beforeGivingUp func(submission)
	// cannotGiveUp means that the runs find commits stale and cannot write it into the line.
	cannotGiveUp bool
	landed       []int
	// waits, when it is set, runs while the first attempt waits for the external check. False means that no result comes.
	waits   func() bool
	attempt int
	// age is how old a run is when the queue starts to work on it.
	age time.Duration
	// people, when it is set, sees the line again and again and may write commands.
	people  func(line core.Line)
	refused map[int]submission
}

var sharedQueueGH struct {
	sync.Once
	bin string
}

// queueGH is a gh that shows the runs in its own directory. The first test builds it.
func queueGH(t *testing.T) string {
	t.Helper()
	sharedQueueGH.Do(func() {
		built, err := filepath.Glob(filepath.Join(buildFakeGH(t, `package main

import (
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"strings"
)

func main() {
	program, _ := os.Executable()
	endpoint, _ := url.Parse(os.Args[len(os.Args)-1])
	read := func(name string) string {
		data, _ := os.ReadFile(filepath.Join(filepath.Dir(program), name))
		return string(data)
	}
	id := endpoint.Query().Get("branch")
	if id != "" {
		fmt.Printf("{\"workflow_runs\":[%s]}", read(strings.ReplaceAll(id, "/", "_")))
		return
	}
	parts := strings.Split(endpoint.Path, "/")
	for i, p := range parts {
		if (p == "runs" || p == "jobs") && i+1 < len(parts) {
			fmt.Print(read(parts[i+1] + strings.Join(parts[i+2:], "-")))
			return
		}
	}
	fmt.Print("[]")
}
`), "gh*"))
		if err != nil || len(built) != 1 {
			t.Fatalf("built %v: %v", built, err)
		}
		bin := filepath.Join(sharedDir, "queue-"+filepath.Base(built[0]))
		if err := os.Rename(built[0], bin); err != nil {
			t.Fatal(err)
		}
		sharedQueueGH.bin = bin
	})
	if sharedQueueGH.bin == "" {
		t.Fatal("another test could not build the fake gh")
	}
	return sharedQueueGH.bin
}

func newFakeQueue(t *testing.T) *fakeQueue {
	t.Helper()
	q := &fakeQueue{seed: initTestRepo(t), runs: t.TempDir(), stderr: &lockedBuffer{}, attempt: 1, refused: map[int]submission{}, beforeLanding: func(submission) bool { return true }}
	q.bare = runGitOut(t, q.seed, "remote", "get-url", "origin")
	writeFile(t, filepath.Join(q.seed, ".tbd/config.yaml"), "schema_version: 1\ntrunk: main\nmode: queue\n", 0o644)
	runGitOut(t, q.seed, "add", ".")
	runGitOut(t, q.seed, "commit", "-m", "chore: init #1")
	runGitOut(t, q.seed, "push", "--quiet", "origin", "main")
	cfg, err := loadConfig(q.seed)
	if err != nil {
		t.Fatal(err)
	}
	q.cfg = cfg
	q.gh = newGHClient()
	q.gh.bin = filepath.Join(q.runs, filepath.Base(queueGH(t)))
	if err := os.Link(queueGH(t), q.gh.bin); err != nil {
		t.Fatal(err)
	}
	return q
}

// terminal is a clone with one commit to land.
func (q *fakeQueue) terminal(t *testing.T, name string) lander {
	t.Helper()
	dir := filepath.Join(t.TempDir(), name)
	runGitOut(t, "", "clone", "--quiet", "--config", "user.name="+name, "--config", "user.email="+name+"@example.com", q.bare, dir)
	writeFile(t, filepath.Join(dir, name+".txt"), name+"\n", 0o644)
	runGitOut(t, dir, "add", ".")
	runGitOut(t, dir, "commit", "-m", "feat: "+name+" #2")
	return lander{root: dir, slug: "owner/repo", cfg: q.cfg, gh: q.gh, poll: 100 * time.Millisecond, renewEvery: time.Hour, stdout: &lockedBuffer{}, stderr: q.stderr}
}

// commitOnMain makes a commit without a number on top of main.
func (q *fakeQueue) commitOnMain(t *testing.T) string {
	t.Helper()
	tree := runGitOut(t, q.bare, "rev-parse", "main^{tree}")
	return runGitOut(t, q.bare, "-c", "user.name=t", "-c", "user.email=t@example.com", "commit-tree", tree, "-p", "main", "-m", "a commit without a number")
}

func (q *fakeQueue) line(t *testing.T) lineState {
	t.Helper()
	state, err := readLine(q.seed, "queue/")
	if err != nil {
		t.Fatal(err)
	}
	return state
}

// refsIn returns something that is different after every push. The queue looks too often to start git each time.
func refsIn(t *testing.T, bare string) string {
	t.Helper()
	var refs strings.Builder
	for _, dir := range []string{"refs", "packed-refs", "reftable"} {
		_ = filepath.WalkDir(filepath.Join(bare, dir), func(path string, d os.DirEntry, err error) error {
			if err == nil && !d.IsDir() && filepath.Ext(path) != ".lock" {
				content, _ := os.ReadFile(path)
				fmt.Fprintf(&refs, "%s %x\n", path, content)
			}
			return nil
		})
	}
	return refs.String()
}

// work checks and lands the queue's commits one after the other until stop is closed.
func (q *fakeQueue) work(t *testing.T, stop <-chan struct{}) {
	t.Helper()
	done := map[string]bool{}
	seen := ""
	for id := 7; ; {
		select {
		case <-stop:
			return
		case <-time.After(50 * time.Millisecond):
		}
		refs := refsIn(t, q.bare)
		if refs == seen {
			continue
		}
		seen = refs
		state := q.line(t)
		if q.people != nil {
			q.people(state.line)
		}
		for id, sub := range q.refused {
			if state.line.WhyFrozen(sub.sha) == "" {
				delete(q.refused, id)
				q.attempt++
				q.finish(t, sub, id)
			}
		}
		queued := state.Queued
		maps.DeleteFunc(done, func(name string, _ bool) bool { return !slices.Contains(queued, name) })
		for _, name := range queued {
			if done[name] {
				continue
			}
			done[name] = true
			branch := "queue/" + name
			sha, _, _ := strings.Cut(runGitOut(t, q.seed, "ls-remote", "origin", "refs/heads/"+branch), "\t")
			q.finish(t, newSubmission(q.seed, q.cfg, branch, sha), id)
			id++
		}
	}
}

func (q *fakeQueue) finish(t *testing.T, sub submission, id int) {
	t.Helper()
	runGitOut(t, q.seed, "fetch", "--quiet", "origin", "refs/heads/"+sub.branch)
	key := strconv.Itoa(id)
	jobs := func(jobs string) {
		writeFile(t, filepath.Join(q.runs, fmt.Sprintf("%dattempts-%d-jobs", id, q.attempt)), jobs, 0o600)
	}
	created := time.Now().Add(-q.age).Format(time.RFC3339)
	run := func(status, conclusion string) {
		raw, _ := json.Marshal(map[string]any{
			"id": id, "status": status, "conclusion": conclusion, "head_sha": sub.sha, "head_branch": sub.branch,
			"run_attempt": q.attempt, "created_at": created,
		})
		writeFile(t, filepath.Join(q.runs, key), string(raw), 0o600)
		writeFile(t, filepath.Join(q.runs, strings.ReplaceAll(sub.branch, "/", "_")), string(raw), 0o600)
	}
	if q.waits != nil {
		jobs(landJobs(failedBuild, rejectWaits))
		writeFile(t, filepath.Join(q.runs, "1logs"), jobLogLines("##[error]Process completed with exit code 4."), 0o600)
		run("completed", "failure")
		if !q.waits() {
			return
		}
		q.attempt++
	}
	run("in_progress", "")
	conclusion, log := "success", ""
	if q.beforeLanding(sub) {
		result, err := sub.land(q.gh, "owner/repo")
		if err != nil {
			t.Error(err)
		}
		if result.frozen != "" {
			jobs(landJobs(landRefused))
			run("completed", "failure")
			q.refused[id] = sub
			return
		}
		if result.landed {
			q.landed = append(q.landed, sub.number)
			sub.drop()
		} else {
			conclusion, log = "failure", "TBD-STALE: "+result.stale
			if q.beforeGivingUp != nil {
				q.beforeGivingUp(sub)
			}
			if !q.cannotGiveUp {
				if _, err := sub.overtaken(result.stale, q.gh, "owner/repo", q.stderr); err != nil {
					t.Error(err)
				}
			}
		}
	} else {
		conclusion, log = "failure", "--- FAIL: TestExample"
		sub.record(q.stderr, func(l core.Line, _ int64) core.Line { return l.Leave(sub.number, sub.sha) })
		sub.drop()
	}
	jobs(landJobs(failedBuild, rejectDropped))
	writeFile(t, filepath.Join(q.runs, "1logs"), jobLogLines(log, "##[error]Process completed with exit code 1."), 0o600)
	run("completed", conclusion)
}

// land runs the terminals at the same time and returns their exit codes.
func (q *fakeQueue) land(t *testing.T, terminals ...lander) []int {
	t.Helper()
	stop, finished := make(chan struct{}), make(chan struct{})
	go func() { defer close(finished); q.work(t, stop) }()
	codes := make([]int, len(terminals))
	var wg sync.WaitGroup
	for i, l := range terminals {
		wg.Go(func() { codes[i] = l.land() })
	}
	wg.Wait()
	close(stop)
	<-finished
	return codes
}

func TestNoWaitDoesNotPassAnEarlierChange(t *testing.T) {
	t.Parallel()
	q := newFakeQueue(t)
	if err := updateLine(q.seed, "queue/", func(l core.Line, _ []string) core.Line {
		l, _, _ = l.Join("earlier", "", time.Now().Unix(), nil)
		return l
	}); err != nil {
		t.Fatal(err)
	}
	terminal := q.terminal(t, "a")
	terminal.noWait = true
	if code := terminal.land(); code != core.ExitViolation || !strings.Contains(q.stderr.String(), "先に入った変更 1") {
		t.Fatalf("exit code = %d\n%s", code, q.stderr)
	}
	state := q.line(t)
	if len(state.Queued) != 0 || len(state.line.Changes) != 2 || state.line.Ahead(3, time.Now().Unix(), nil)[0] != 1 {
		t.Errorf("want nothing in the queue, and number 2 kept without holding the line: %+v", state)
	}
	if err := updateLine(q.seed, "queue/", func(l core.Line, _ []string) core.Line { return l.Leave(1, "") }); err != nil {
		t.Fatal(err)
	}
	if code := terminal.land(); code != core.ExitOK || !strings.HasPrefix(strings.Join(q.line(t).Queued, ","), "2-") {
		t.Errorf("its turn: exit code = %d, queue %q", code, q.line(t).Queued)
	}
}
