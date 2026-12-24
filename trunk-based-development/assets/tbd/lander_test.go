package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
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
	cfg              *core.Config
	stderr           *lockedBuffer
	// beforeLanding runs when a commit was checked. When it returns false, the run ends without landing it.
	beforeLanding func(sub submission) bool
	landed        []int
}

type lockedBuffer struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (b *lockedBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.Write(p)
}

func (b *lockedBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.String()
}

func newFakeQueue(t *testing.T) *fakeQueue {
	t.Helper()
	q := &fakeQueue{seed: initTestRepo(t), runs: t.TempDir(), stderr: &lockedBuffer{}, beforeLanding: func(submission) bool { return true }}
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
	t.Setenv("PATH", buildFakeGH(t, fmt.Sprintf(`package main

import (
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"strings"
)

func main() {
	endpoint, _ := url.Parse(os.Args[len(os.Args)-1])
	read := func(name string) string {
		data, _ := os.ReadFile(filepath.Join(%q, name))
		return string(data)
	}
	id := endpoint.Query().Get("branch")
	if id != "" {
		fmt.Printf("{\"workflow_runs\":[%%s]}", read(strings.ReplaceAll(id, "/", "_")))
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
`, q.runs))+string(os.PathListSeparator)+os.Getenv("PATH"))
	return q
}

// terminal is a clone with one commit to land.
func (q *fakeQueue) terminal(t *testing.T, name string) lander {
	t.Helper()
	dir := filepath.Join(t.TempDir(), name)
	runGitOut(t, "", "clone", "--quiet", q.bare, dir)
	runGitOut(t, dir, "config", "user.name", name)
	runGitOut(t, dir, "config", "user.email", name+"@example.com")
	writeFile(t, filepath.Join(dir, name+".txt"), name+"\n", 0o644)
	runGitOut(t, dir, "add", ".")
	runGitOut(t, dir, "commit", "-m", "feat: "+name+" #2")
	return lander{root: dir, slug: "owner/repo", cfg: q.cfg, gh: newGHClient(), poll: 100 * time.Millisecond, stdout: &lockedBuffer{}, stderr: q.stderr}
}

func (q *fakeQueue) line(t *testing.T) lineState {
	t.Helper()
	state, err := readLine(q.seed, "queue/")
	if err != nil {
		t.Fatal(err)
	}
	return state
}

// work checks and lands the queue's commits one after the other until stop is closed.
func (q *fakeQueue) work(t *testing.T, stop <-chan struct{}) {
	t.Helper()
	done := map[string]bool{}
	for id := 7; ; {
		select {
		case <-stop:
			return
		case <-time.After(50 * time.Millisecond):
		}
		for _, name := range q.line(t).queued {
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
	run := func(status, conclusion string) string {
		raw, _ := json.Marshal(map[string]any{"id": id, "status": status, "conclusion": conclusion, "head_sha": sub.sha, "head_branch": sub.branch})
		return string(raw)
	}
	key := strconv.Itoa(id)
	writeFile(t, filepath.Join(q.runs, key), run("in_progress", ""), 0o600)
	writeFile(t, filepath.Join(q.runs, strings.ReplaceAll(sub.branch, "/", "_")), run("in_progress", ""), 0o600)
	conclusion, log := "success", ""
	if q.beforeLanding(sub) {
		result, err := sub.land()
		if err != nil {
			t.Error(err)
		}
		if result.landed {
			q.landed = append(q.landed, sub.number)
			sub.drop()
		} else {
			conclusion, log = "failure", "TBD-STALE: "+result.stale
			sub.overtaken(result.stale, newGHClient(), "owner/repo", q.stderr)
		}
	} else {
		conclusion, log = "failure", "--- FAIL: TestExample"
		sub.record(q.stderr, func(l core.Line, _ int64) core.Line { return l.Leave(sub.number, sub.sha) })
		sub.drop()
	}
	writeFile(t, filepath.Join(q.runs, key+"jobs"), landJobs(failedBuild, rejectDropped), 0o600)
	writeFile(t, filepath.Join(q.runs, "1logs"), jobLogLines(log, "##[error]Process completed with exit code 1."), 0o600)
	writeFile(t, filepath.Join(q.runs, key), run("completed", conclusion), 0o600)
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

func TestAChangeLandsThroughTheQueue(t *testing.T) {
	q := newFakeQueue(t)
	if codes := q.land(t, q.terminal(t, "a")); codes[0] != core.ExitOK {
		t.Fatalf("exit code = %v\n%s", codes, q.stderr)
	}
	if got := runGitOut(t, q.bare, "show", "main:a.txt"); got != "a" {
		t.Errorf("on the trunk: %q", got)
	}
}
