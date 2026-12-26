package main

import (
	"errors"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func TestStack(t *testing.T) {
	t.Parallel()
	r := revertRepo{process: process{dir: initTestRepo(t)}}
	var owner committer
	trunk := r.commit(t, "app.go", "a\nb\nc\nd\ne\n", "chore: init #1")
	below := r.commit(t, "app.go", "A\nb\nc\nd\ne\n", "feat: below #2")

	r.put(t, trunk)
	r.commit(t, "app.go", "a\nb\nc\nd\nE\n", "feat: first #3", "# not a comment\n\n\ntext  ", "Assisted-by: x")
	runGitOut(t, r.dir, "commit", "--amend", "--no-edit", "--cleanup=verbatim", "--author", "Ä B <ab@example.com>", "--date", "1700000000 +0900")
	mine := r.commit(t, "new.go", "x\n", "feat: second #3")
	want := r.put(t, below, trunk+".."+mine)
	r.put(t, trunk)
	conflict := r.commit(t, "app.go", "Z\nb\nc\nd\ne\n", "feat: the same line #4")
	r.put(t, trunk)
	again := r.commit(t, "app.go", "A\nb\nc\nd\ne\n", "feat: the same content #5")

	r.put(t, mine)
	got, err := owner.gitStack(r.dir, trunk, mine, below)
	if err != nil {
		t.Fatal(err)
	}
	gotContents, gotErr := gitContents(r.dir, below+".."+got)
	wantContents, wantErr := gitContents(r.dir, below+".."+want)
	if gotErr != nil || wantErr != nil || len(gotContents) != 2 || !slices.Equal(gotContents, wantContents) {
		t.Errorf("stacked: %q %v\nwant what cherry-pick makes: %q %v", gotContents, gotErr, wantContents, wantErr)
	}
	if head, status := headOf(t, r.dir), runGitOut(t, r.dir, "status", "--porcelain"); head != mine || status != "" {
		t.Errorf("the working tree changed: HEAD %s, want %s; %s", head, mine, status)
	}
	if same, err := owner.gitStack(r.dir, trunk, mine, trunk); same != mine || err != nil {
		t.Errorf("on its own base: %s %v, want the same commit %s", same, err, mine)
	}
	for name, head := range map[string]string{"a conflict": conflict, "nothing left to add": again} {
		if sha, err := owner.gitStack(r.dir, trunk, head, below); !errors.Is(err, errNotStackable) {
			t.Errorf("%s: %q %v, want errNotStackable", name, sha, err)
		}
	}
	if sha, err := owner.gitStack(r.dir, trunk, mine, strings.Repeat("1", 40)); err == nil || errors.Is(err, errNotStackable) {
		t.Errorf("on a commit that is missing: %q %v, want another error", sha, err)
	}
	runGitOut(t, r.dir, "config", "commit.gpgSign", "true")
	runGitOut(t, r.dir, "config", "gpg.program", "no-such-program")
	if sha, err := owner.gitStack(r.dir, trunk, mine, below); err == nil || errors.Is(err, errNotStackable) {
		t.Errorf("the person signs commits: %q %v, want the error of the signing program", sha, err)
	}
	runGitOut(t, r.dir, "config", "user.useConfigOnly", "true")
	runGitOut(t, r.dir, "config", "--unset", "user.email")
	bot, err := committer{name: "bot", email: "bot@example.com"}.gitStack(r.dir, trunk, mine, below)
	if err != nil {
		t.Fatal(err)
	}
	if got := runGitOut(t, r.dir, "log", "-2", "--format=%an, %cn <%ce>", bot); got != "Test User, bot <bot@example.com>\nÄ B, bot <bot@example.com>" {
		t.Errorf("the bot made commits of %q", got)
	}
}

func TestTheOwnerSignsWhatTheRepositoryWantsSigned(t *testing.T) {
	t.Parallel()
	owner := committer{signs: true}
	for name, move := range map[string]func(r revertRepo, base, mine string) (string, error){
		"on top of a change that waits": func(r revertRepo, base, mine string) (string, error) {
			return owner.gitStack(r.dir, base, mine, "origin/main")
		},
		"on a newer trunk": func(r revertRepo, _, _ string) (string, error) { return owner.gitRebaseOn(r.dir, "origin/main") },
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			r := revertRepo{process: process{dir: initTestRepo(t)}}
			base := r.commit(t, "app.go", "a\n", "chore: init #1")
			r.commit(t, "theirs.go", "theirs\n", "feat: theirs #2")
			runGitOut(t, r.dir, "push", "--quiet", "origin", "HEAD:refs/heads/main")
			r.put(t, base)
			r.commit(t, "mine.go", "1\n", "feat: first #3")
			mine := r.commit(t, "mine.go", "2\n", "feat: second #3")

			signsWith(t, r.dir, "echo 'no secret key' >&2; exit 1")
			if head, err := move(r, base, mine); err == nil || !strings.Contains(err.Error(), "no secret key") {
				t.Errorf("without a key: %q, %v, want what the program says", head, err)
			}
			if gitIsRebasing(r.dir) {
				runGitOut(t, r.dir, "rebase", "--abort")
			}
			signsWith(t, r.dir, signing)
			head, err := move(r, base, mine)
			if err != nil {
				t.Fatal(err)
			}
			for _, sha := range []string{head, head + "^"} {
				if signed, err := gitIsSigned(r.dir, sha); !signed || err != nil {
					t.Errorf("%s is signed: %v, %v", runGitOut(t, r.dir, "log", "-1", "--format=%s", sha), signed, err)
				}
			}
		})
	}
}

func TestRebaseOnTellsAStoppedRebaseFromAFailure(t *testing.T) {
	t.Parallel()
	const solution = "both\n"
	try := func(r revertRepo) { _, _ = committer{}.gitRebaseOn(r.dir, "origin/main") }
	stage := func(t *testing.T, r revertRepo) {
		writeFile(t, filepath.Join(r.dir, "app.go"), solution, 0o644)
		runGitOut(t, r.dir, "add", ".")
	}
	for _, tc := range []struct {
		name    string
		arrange func(t *testing.T, r revertRepo)
		stopped bool
	}{
		{"the trunk changed the same line", func(*testing.T, revertRepo) {}, true},
		{"nobody solved the conflict yet", func(_ *testing.T, r revertRepo) { try(r) }, true},
		{"the solution is staged", func(t *testing.T, r revertRepo) {
			try(r)
			stage(t, r)
		}, true},
		{"git staged a solution that it remembers", func(t *testing.T, r revertRepo) {
			mine := headOf(t, r.dir)
			runGitOut(t, r.dir, "config", "rerere.enabled", "true")
			runGitOut(t, r.dir, "config", "rerere.autoupdate", "true")
			try(r)
			stage(t, r)
			runGitOut(t, r.dir, "-c", "core.editor=true", "rebase", "--continue")
			r.put(t, mine)
		}, true},
		{"the apply backend stopped", func(t *testing.T, r revertRepo) { runGitOut(t, r.dir, "config", "rebase.backend", "apply") }, true},
		{"a change that is not committed", func(t *testing.T, r revertRepo) {
			runGitOut(t, r.dir, "config", "rebase.autoStash", "false")
			writeFile(t, filepath.Join(r.dir, "app.go"), "not committed\n", 0o644)
		}, false},
		{"a cherry-pick that is not finished", func(t *testing.T, r revertRepo) {
			runGitOut(t, r.dir, "config", "rebase.autoStash", "false")
			if _, err := gitRun(defaultCmdTimeout, r.dir, "cherry-pick", "origin/main"); err == nil {
				t.Fatal("there is no conflict")
			}
		}, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			r := revertRepo{process: process{dir: initTestRepo(t)}}
			base := r.commit(t, "app.go", "a\n", "chore: init #1")
			r.commit(t, "app.go", "theirs\n", "feat: theirs #2")
			runGitOut(t, r.dir, "push", "--quiet", "origin", "HEAD:refs/heads/main")
			r.put(t, base)
			r.commit(t, "app.go", "mine\n", "feat: mine #3")
			tc.arrange(t, r)
			head, err := committer{}.gitRebaseOn(r.dir, "origin/main")
			if err == nil || errors.Is(err, errRebaseStopped) != tc.stopped {
				t.Errorf("%q, %v; stopped: %v", head, err, tc.stopped)
			}
		})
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
		return headOf(t, repo)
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
