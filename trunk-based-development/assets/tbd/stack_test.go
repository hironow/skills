package main

import (
	"errors"
	"slices"
	"strings"
	"testing"
)

func TestStack(t *testing.T) {
	t.Parallel()
	r := revertRepo{process: process{dir: initTestRepo(t)}}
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
	got, err := gitStack(r.dir, trunk, mine, below)
	if err != nil {
		t.Fatal(err)
	}
	gotContents, gotErr := gitContents(r.dir, below+".."+got)
	wantContents, wantErr := gitContents(r.dir, below+".."+want)
	if gotErr != nil || wantErr != nil || len(gotContents) != 2 || !slices.Equal(gotContents, wantContents) {
		t.Errorf("stacked: %q %v\nwant what cherry-pick makes: %q %v", gotContents, gotErr, wantContents, wantErr)
	}
	if head, status := runGitOut(t, r.dir, "rev-parse", "HEAD"), runGitOut(t, r.dir, "status", "--porcelain"); head != mine || status != "" {
		t.Errorf("the working tree changed: HEAD %s, want %s; %s", head, mine, status)
	}
	if same, err := gitStack(r.dir, trunk, mine, trunk); same != mine || err != nil {
		t.Errorf("on its own base: %s %v, want the same commit %s", same, err, mine)
	}
	for name, head := range map[string]string{"a conflict": conflict, "nothing left to add": again} {
		if sha, err := gitStack(r.dir, trunk, head, below); !errors.Is(err, errNotStackable) {
			t.Errorf("%s: %q %v, want errNotStackable", name, sha, err)
		}
	}
	if sha, err := gitStack(r.dir, trunk, mine, strings.Repeat("1", 40)); err == nil || errors.Is(err, errNotStackable) {
		t.Errorf("on a commit that is missing: %q %v, want another error", sha, err)
	}
	runGitOut(t, r.dir, "config", "commit.gpgSign", "true")
	runGitOut(t, r.dir, "config", "gpg.program", "no-such-program")
	if sha, err := gitStack(r.dir, trunk, mine, below); err == nil || errors.Is(err, errNotStackable) {
		t.Errorf("the person signs commits: %q %v, want the error of the signing program", sha, err)
	}
}
