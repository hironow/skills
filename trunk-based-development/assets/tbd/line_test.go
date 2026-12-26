package main

import (
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/hironow/skills/trunk-based-development/assets/tbd/core"
)

// testLineRef is where the line is with the queue prefix of the tests.
const testLineRef = "refs/heads/queue/line"

const lineTestSHA = "0123456789abcdef0123456789abcdef01234567"

// newLineRepo has no git identity, like a runner.
func newLineRepo(t *testing.T) (repo, bare string) {
	t.Helper()
	repo = initTestRepo(t)
	runGitOut(t, repo, "commit", "--allow-empty", "-m", "chore: init #1")
	runGitOut(t, repo, "push", "--quiet", "origin", "HEAD:refs/heads/main", "HEAD:refs/heads/queue/0123456789ab", "HEAD:refs/heads/queue/revert-0123456789ab")
	path := filepath.Join(repo, ".git/config")
	config, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	writeFile(t, path, strings.NewReplacer("name = Test User", "useConfigOnly = true", "email = test@example.com", "").Replace(string(config)), 0o600)
	return repo, runGitOut(t, repo, "remote", "get-url", "origin")
}

func submitAt(patch string) func(core.Line) core.Line {
	return func(l core.Line) core.Line {
		l, c, _ := l.Join(patch, "w", nil, 1000)
		return l.Stack(c.Number, core.Submission{SHA: patch})
	}
}

func patchesOf(l core.Line) []string {
	var patches []string
	for _, c := range l.Changes {
		patches = append(patches, c.Patch)
	}
	return patches
}

func TestTheCommitOfTheLineHasATitle(t *testing.T) {
	t.Parallel()
	repo, bare := newLineRepo(t)
	if err := updateLine(repo, "queue/", func(l core.Line) core.Line { l, _, _ = l.Join("a", "w", nil, 1000); return l.Lend(1, 5) }); err != nil {
		t.Fatal(err)
	}
	if got, want := runGitOut(t, bare, "log", "-1", "--format=%s", testLineRef), "変更 1: これから queue に出す"; got != want {
		t.Errorf("title: got %q, want %q", got, want)
	}
	state, err := readLine(repo, "queue/")
	if err != nil || !slices.Equal(patchesOf(state.line), []string{"a"}) || state.line.Title != "" {
		t.Fatalf("got %+v, %v", state.line, err)
	}
	if err := updateLine(repo, "queue/", func(l core.Line) core.Line { l.Title = "変更 1: 何も変わらない"; return l }); err != nil {
		t.Fatal(err)
	}
	if got := runGitOut(t, bare, "rev-parse", testLineRef); got != state.Commit {
		t.Errorf("a title alone made the commit %s", got)
	}
}

func TestReadLineBeforeAnybodyWroteIt(t *testing.T) {
	t.Parallel()
	repo, _ := newLineRepo(t)
	got, err := readLine(repo, "queue/")
	if err != nil || got.Commit != "" || got.line.Next != 1 {
		t.Fatalf("got %+v, %v", got, err)
	}
	if want := []string{"0123456789ab", "revert-0123456789ab"}; !slices.Equal(got.Queued, want) {
		t.Errorf("queued: got %q, want %q", got.Queued, want)
	}
}

func TestUpdateLineKeepsWhatOtherWritersWroteMeanwhile(t *testing.T) {
	t.Parallel()
	repo, bare := newLineRepo(t)
	if err := updateLine(repo, "queue/", submitAt("first")); err != nil {
		t.Fatal(err)
	}
	// Each writer needs one git process at its moment: the commits of the others are there before.
	const others = 6
	want, commits := []string{"first"}, []string{runGitOut(t, bare, "rev-parse", testLineRef)}
	line := submitAt("first")(core.NewLine())
	for i := range others {
		want = append(want, "other "+strconv.Itoa(i+1))
		line = submitAt(want[i+1])(line)
		commit, err := commitLine(bare, commits[i], line)
		if err != nil {
			t.Fatal(err)
		}
		commits = append(commits, commit)
	}
	calls := 0
	err := updateLine(repo, "queue/", func(l core.Line) core.Line {
		if calls++; calls <= others {
			runGitOut(t, bare, "update-ref", testLineRef, commits[calls], commits[calls-1])
		}
		return submitAt("second")(l)
	})
	if err != nil || calls != others+1 {
		t.Fatalf("calls = %d, err = %v", calls, err)
	}
	got, err := readLine(repo, "queue/")
	if err != nil {
		t.Fatal(err)
	}
	if want = append(want, "second"); !slices.Equal(patchesOf(got.line), want) {
		t.Errorf("got %q, want %q", patchesOf(got.line), want)
	}
	if n := runGitOut(t, bare, "rev-list", "--count", testLineRef); n != strconv.Itoa(others+2) {
		t.Errorf("want one commit for each write, got %s", n)
	}
}

func TestUpdateLineWritesNothingWhenNothingChanges(t *testing.T) {
	t.Parallel()
	repo, bare := newLineRepo(t)
	if err := updateLine(repo, "merge-queue/", func(l core.Line) core.Line { return l.Report(1, lineTestSHA, core.ResultPassed) }); err != nil {
		t.Fatal(err)
	}
	if refs := runGitOut(t, bare, "for-each-ref", "refs/tbd"); refs != "" {
		t.Errorf("got %s", refs)
	}
}

func TestUpdateLineReportsAPushThatIsNotARace(t *testing.T) {
	t.Parallel()
	repo, bare := newLineRepo(t)
	writeFile(t, filepath.Join(bare, "hooks/update"), "#!/bin/sh\necho 'no right to write' >&2\nexit 1\n", 0o755)
	calls := 0
	err := updateLine(repo, "queue/", func(l core.Line) core.Line {
		calls++
		return submitAt("a")(l)
	})
	if err == nil || !strings.Contains(err.Error(), "no right to write") || calls != 1 {
		t.Fatalf("calls = %d, err = %v", calls, err)
	}
}

func TestALineWithTheFieldsOfALaterVersionIsRead(t *testing.T) {
	t.Parallel()
	line, err := parseLine(`{"version": 2, "next": 2, "changes": [{"number": 1, "patch": "a", "later": ["x"]}], "later": {}}`)
	if err != nil || line.CheckVersion() != nil || !slices.Equal(patchesOf(line), []string{"a"}) {
		t.Errorf("got %+v, %v", line, err)
	}
}

func TestReadLineRefusesAStateItDoesNotKnow(t *testing.T) {
	t.Parallel()
	for name, tt := range map[string]struct{ message, want string }{
		"newer": {`{"version":3,"next":1,"changes":[]}`, "tbd を更新"},
		"other": {"not json", testLineRef},
	} {
		repo, _ := newLineRepo(t)
		commit := runGitOut(t, repo, "-c", "user.name=t", "-c", "user.email=t@example.com", "commit-tree", "HEAD^{tree}", "-m", tt.message)
		runGitOut(t, repo, "push", "--quiet", "origin", commit+":"+testLineRef)
		if _, err := readLine(repo, "queue/"); err == nil || !strings.Contains(err.Error(), tt.want) {
			t.Errorf("%s: got %v, want an error with %q", name, err, tt.want)
		}
	}
}
