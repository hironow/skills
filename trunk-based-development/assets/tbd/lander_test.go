package main

import (
	"bytes"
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
		queued := state.queued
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

func TestTerminalsLandInTheOrderOfTheirNumbers(t *testing.T) {
	t.Parallel()
	q := newFakeQueue(t)
	terminals := []lander{q.terminal(t, "a"), q.terminal(t, "b"), q.terminal(t, "c")}
	checking := 0
	q.beforeLanding = func(submission) bool {
		if n := len(q.line(t).queued); n != 1 {
			t.Errorf("%d commits are checked at once, want 1", n)
		}
		checking++
		return true
	}
	if codes := q.land(t, terminals...); !slices.Equal(codes, []int{0, 0, 0}) {
		t.Fatalf("exit codes = %v\n%s", codes, q.stderr)
	}
	if want := []int{1, 2, 3}; !slices.Equal(q.landed, want) || checking != 3 {
		t.Errorf("landed %v after %d checks, want %v after 3", q.landed, checking, want)
	}
	if left := q.line(t); len(left.line.Changes) != 0 || len(left.queued) != 0 {
		t.Errorf("left behind: %+v", left)
	}
}

func TestAnOvertakenChangeLandsWithItsNumber(t *testing.T) {
	t.Parallel()
	q := newFakeQueue(t)
	first := q.terminal(t, "a")
	checks := 0
	q.beforeLanding = func(submission) bool {
		if checks++; checks <= 3 {
			runGitOut(t, q.bare, "update-ref", "refs/heads/main", q.commitOnMain(t))
		}
		return true
	}
	if codes := q.land(t, first); codes[0] != core.ExitOK {
		t.Fatalf("exit code = %v\n%s", codes, q.stderr)
	}
	if !slices.Equal(q.landed, []int{1}) || checks != 4 {
		t.Errorf("landed %v after %d checks, want 1 after 4", q.landed, checks)
	}
}

func TestTheTerminalGivesUpAStaleCommitWhenTheRunCouldNot(t *testing.T) {
	t.Parallel()
	q := newFakeQueue(t)
	q.cannotGiveUp = true
	checks := 0
	q.beforeLanding = func(submission) bool {
		if checks++; checks == 1 {
			runGitOut(t, q.bare, "update-ref", "refs/heads/main", q.commitOnMain(t))
		}
		return true
	}
	if codes := q.land(t, q.terminal(t, "a")); codes[0] != core.ExitOK || checks != 2 || !slices.Equal(q.landed, []int{1}) {
		t.Fatalf("exit code = %v after %d checks, landed %v\n%s", codes, checks, q.landed, q.stderr)
	}
}

func TestOnlyOneTerminalOfAChangeSubmitsItAgain(t *testing.T) {
	t.Parallel()
	for name, stale := range map[string]bool{"its own commit was given up": true, "it still waited for its turn": false} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			q := newFakeQueue(t)
			l := q.terminal(t, "a")
			first, err := l.join(0, submission{})
			if err != nil {
				t.Fatal(err)
			}
			mine, last := l.submission(first), submission{}
			if stale {
				last = mine
			}
			const other = "0123456789abcdef"
			if err := mine.updateLine(func(line core.Line, now int64) core.Line {
				return line.Overtaken(1, mine.sha, false, now).Submit(1, other, now)
			}); err != nil {
				t.Fatal(err)
			}
			if again, err := l.join(1, last); err != nil || again.Outcome != core.JoinTaken {
				t.Errorf("outcome %v, error %v", again.Outcome, err)
			}
			if left := q.line(t); !left.line.Submitted(1, other) {
				t.Errorf("the other terminal lost its submission: %+v", left)
			}
		})
	}
}

func TestAWithdrawnChangeIsNotSubmittedAgain(t *testing.T) {
	t.Parallel()
	q := newFakeQueue(t)
	checks := 0
	q.beforeLanding = func(submission) bool {
		if checks++; checks == 1 {
			runGitOut(t, q.bare, "update-ref", "refs/heads/main", q.commitOnMain(t))
		}
		return true
	}
	q.beforeGivingUp = func(sub submission) { runGitOut(t, q.bare, "update-ref", "-d", "refs/heads/"+sub.branch) }
	terminal := q.terminal(t, "a")
	if codes := q.land(t, terminal); codes[0] != core.ExitViolation || checks != 1 || q.landed != nil {
		t.Fatalf("exit code = %v after %d checks, landed %v\n%s", codes, checks, q.landed, q.stderr)
	}
	if !strings.Contains(q.stderr.String(), "取り下げ") {
		t.Errorf("nobody says that the change was withdrawn:\n%s", q.stderr)
	}
}

func TestTheSameCommitIsSubmittedAgainAfterAnEarlierChangeLeft(t *testing.T) {
	t.Parallel()
	q := newFakeQueue(t)
	setEarlier := func(change func(core.Line, int64) core.Line) {
		if err := updateLine(q.seed, "queue/", func(l core.Line, _ []string) core.Line { return change(l, time.Now().Unix()) }); err != nil {
			t.Error(err)
		}
	}
	setEarlier(func(l core.Line, now int64) core.Line {
		l, _, _ = l.Join("earlier", "", now, nil)
		return l.Release(1, "", now)
	})
	checks := 0
	q.beforeLanding = func(submission) bool {
		if checks++; checks == 1 {
			setEarlier(func(l core.Line, now int64) core.Line { l, _, _ = l.Join("earlier", "", now, nil); return l })
			time.AfterFunc(2*time.Second, func() { setEarlier(func(l core.Line, _ int64) core.Line { return l.Leave(1, "") }) })
		}
		return true
	}
	terminal := q.terminal(t, "a")
	if codes := q.land(t, terminal); codes[0] != core.ExitOK || checks != 2 || !slices.Equal(q.landed, []int{2}) {
		t.Fatalf("exit code = %v after %d checks, landed %v\n%s", codes, checks, q.landed, q.stderr)
	}
	if out := fmt.Sprint(terminal.stdout); strings.Count(out, "出し直す") != 1 {
		t.Errorf("want the old run read once:\n%s", out)
	}
}

func TestPatchIDTellsChangesApart(t *testing.T) {
	t.Parallel()
	repo := initTestRepo(t)
	file := filepath.Join(repo, "f")
	commit := func(content, date string) string {
		writeFile(t, file, content, 0o644)
		runGitOut(t, repo, "add", ".")
		runGitOut(t, repo, "commit", "--quiet", "--allow-empty", "--date", date, "-m", "x")
		return runGitOut(t, repo, "rev-parse", "HEAD")
	}
	base := commit("old\na\nb\nc\nd\nold\n", "2026-01-01T00:00:00Z")
	id := func(content, date string) string {
		runGitOut(t, repo, "checkout", "--quiet", "--detach", base)
		got, err := gitPatchID(repo, base, commit(content, date))
		if err != nil {
			t.Fatal(err)
		}
		return got
	}
	first := id("new\na\nb\nc\nd\nold\n", "2026-01-02T00:00:00Z")
	if got := id("new\na\nb\nc\nd\nold\n", "2026-01-02T00:00:00Z"); got != first {
		t.Errorf("the same change: %s and %s", first, got)
	}
	for name, got := range map[string]string{
		"the same words in another place": id("old\na\nb\nc\nd\nnew\n", "2026-01-03T00:00:00Z"),
		"other spaces":                    id("n ew\na\nb\nc\nd\nold\n", "2026-01-02T00:00:00Z"),
		"no file":                         id("old\na\nb\nc\nd\nold\n", "2026-01-02T00:00:00Z"),
	} {
		if got == first {
			t.Errorf("%s: got the same id", name)
		}
	}
}

func TestARejectedChangeLetsTheNextOneIn(t *testing.T) {
	t.Parallel()
	q := newFakeQueue(t)
	q.beforeLanding = func(sub submission) bool { return sub.number != 1 }
	codes := q.land(t, q.terminal(t, "a"), q.terminal(t, "b"))
	slices.Sort(codes)
	if !slices.Equal(codes, []int{core.ExitOK, core.ExitViolation}) || !slices.Equal(q.landed, []int{2}) {
		t.Fatalf("exit codes = %v, landed %v\n%s", codes, q.landed, q.stderr)
	}
}

func TestTheTerminalKeepsTheLineWhileTheRunGoesOn(t *testing.T) {
	t.Parallel()
	q := newFakeQueue(t)
	terminal := q.terminal(t, "a")
	terminal.renewEvery = 0
	q.beforeLanding = func(sub submission) bool {
		almostOver := time.Now().Add(time.Minute).Unix()
		sub.record(q.stderr, func(l core.Line, _ int64) core.Line {
			l.Changes = slices.Clone(l.Changes)
			l.Changes[0].Until = almostOver
			return l
		})
		for range 100 {
			if q.line(t).line.Changes[0].Until > almostOver {
				return true
			}
			time.Sleep(100 * time.Millisecond)
		}
		t.Error("nobody renewed the change's time in the line")
		return true
	}
	if codes := q.land(t, terminal); codes[0] != core.ExitOK {
		t.Fatalf("exit code = %v\n%s", codes, q.stderr)
	}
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
	if len(state.queued) != 0 || len(state.line.Changes) != 2 || state.line.Ahead(3, time.Now().Unix(), nil)[0] != 1 {
		t.Errorf("want nothing in the queue, and number 2 kept without holding the line: %+v", state)
	}
	if err := updateLine(q.seed, "queue/", func(l core.Line, _ []string) core.Line { return l.Leave(1, "") }); err != nil {
		t.Fatal(err)
	}
	if code := terminal.land(); code != core.ExitOK || !strings.HasPrefix(strings.Join(q.line(t).queued, ","), "2-") {
		t.Errorf("its turn: exit code = %d, queue %q", code, q.line(t).queued)
	}
}

type writerFunc func(string)

func (f writerFunc) Write(p []byte) (int, error) { f(string(p)); return len(p), nil }

func TestWaitingEndsWhenTheLineCannotBeRead(t *testing.T) {
	t.Parallel()
	q := newFakeQueue(t)
	if err := updateLine(q.seed, "queue/", func(l core.Line, _ []string) core.Line {
		l, _, _ = l.Join("earlier", "", time.Now().Unix(), nil)
		return l
	}); err != nil {
		t.Fatal(err)
	}
	terminal := q.terminal(t, "a")
	terminal.poll = time.Millisecond
	terminal.stdout = writerFunc(func(text string) {
		if strings.Contains(text, "順番を待つ") {
			if err := os.Rename(q.bare, q.bare+".gone"); err != nil {
				t.Error(err)
			}
		}
	})
	if code := terminal.land(); code != core.ExitConfigError {
		t.Errorf("exit code = %d\n%s", code, q.stderr)
	}
}

func TestOnlyAnUrgentChangeLandsDuringAFreeze(t *testing.T) {
	t.Parallel()
	q := newFakeQueue(t)
	write := func(id int64, verb, sha string) {
		if err := updateLine(q.seed, "queue/", func(l core.Line, queued []string) core.Line {
			return l.Obey([]core.FreezeCommand{{ID: id, Issue: 9, Verb: verb, SHA: sha}}, time.Now().Unix(), queued)
		}); err != nil {
			t.Error(err)
		}
	}
	write(1, core.VerbFreeze, "")
	q.people = func(line core.Line) {
		for _, c := range line.Changes {
			if len(line.Changes) == 3 && c.Refused && line.WhyFrozen(c.SHA) != "" {
				write(2, core.VerbDesignate, c.SHA)
			}
		}
		if len(q.landed) == 1 {
			write(3, core.VerbUnfreeze, "")
		}
	}
	terminals := []lander{q.terminal(t, "a"), q.terminal(t, "b"), q.terminal(t, "c")}
	terminals[1].urgent = true
	if codes := q.land(t, terminals...); !slices.Equal(codes, []int{0, 0, 0}) {
		t.Fatalf("exit codes = %v\n%s", codes, q.stderr)
	}
	if first := runGitOut(t, q.seed, "log", "--reverse", "--format=%an", "origin/main"); !strings.HasPrefix(strings.SplitN(first, "\n", 2)[1], "b\n") {
		t.Errorf("the urgent change did not land first: %s", first)
	}
	if len(q.landed) != 3 || q.landed[1] > q.landed[2] {
		t.Errorf("landed %v, want the other two in the order of their numbers", q.landed)
	}
	if out := fmt.Sprint(terminals[0].stdout); !strings.Contains(out, "凍結中（issue #9）") {
		t.Errorf("the waiting terminal does not say why: %s", out)
	}
}

func TestLandWaitsForTheExternalCheck(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name       string
		age        time.Duration
		comes      bool
		unread     bool
		wantCode   int
		wantLanded []int
		wantErr    string
	}{
		{name: "the result comes", comes: true, wantCode: core.ExitOK, wantLanded: []int{1}},
		{name: "no result in time", age: 2 * time.Hour, wantCode: core.ExitNoResult, wantErr: "gh run rerun 7 --failed"},
		{name: "no result in time, and the run cannot be read", age: time.Hour - 5*time.Second, unread: true, wantCode: core.ExitNoResult, wantErr: "gh run rerun 7 --failed"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			q := newFakeQueue(t)
			q.age = tc.age
			terminal := q.terminal(t, "a")
			// The terminal gets to know the check only when it rebases.
			writeFile(t, filepath.Join(q.seed, ".tbd/config.yaml"), externalCheckConfig, 0o644)
			runGitOut(t, q.seed, "commit", "-am", "ci: an external check #1")
			runGitOut(t, q.seed, "push", "--quiet", "origin", "main")
			terminal.renewEvery = 0
			q.waits = func() bool {
				for range 100 {
					if strings.Contains(fmt.Sprint(terminal.stdout), "ci の結果を待つ") {
						if tc.unread {
							writeFile(t, filepath.Join(q.runs, "7"), "", 0o600)
						}
						return tc.comes
					}
					time.Sleep(50 * time.Millisecond)
				}
				return tc.comes
			}
			if codes := q.land(t, terminal); codes[0] != tc.wantCode {
				t.Fatalf("exit code = %v, want %d\n%s%s", codes, tc.wantCode, terminal.stdout, q.stderr)
			}
			if !slices.Equal(q.landed, tc.wantLanded) || !strings.Contains(q.stderr.String(), tc.wantErr) {
				t.Errorf("landed %v, want %v, and stderr with %q:\n%s", q.landed, tc.wantLanded, tc.wantErr, q.stderr)
			}
			state := q.line(t)
			if got := state.line.Ahead(99, time.Now().Unix(), state.queued); got != nil {
				t.Errorf("still in the line: %v", got)
			}
			if kept := len(state.queued) == 1; kept == tc.comes {
				t.Errorf("queue entry kept = %v, want %v", kept, !tc.comes)
			}
		})
	}
}
