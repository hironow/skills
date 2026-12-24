package main

import (
	"os"
	"path/filepath"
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
	q := &fakeQueue{seed: initTestRepo(t), runs: t.TempDir(), stderr: &lockedBuffer{}}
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

func (q *fakeQueue) line(t *testing.T) lineState {
	t.Helper()
	state, err := readLine(q.seed, "queue/")
	if err != nil {
		t.Fatal(err)
	}
	return state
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
