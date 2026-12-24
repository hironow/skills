package main

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/hironow/skills/trunk-based-development/assets/tbd/core"
)

// The job that hears of an approval has a clone without file contents, and no credentials to get them. A commit that adds
// a file and removes another tempts git to compare the two.
func TestACommitIsReadWithoutFileContents(t *testing.T) {
	repo := initTestRepo(t)
	writeFile(t, filepath.Join(repo, "old.txt"), "old\n", 0o600)
	runGitOut(t, repo, "add", "-A")
	runGitOut(t, repo, "commit", "-q", "-m", "first")
	if err := os.Remove(filepath.Join(repo, "old.txt")); err != nil {
		t.Fatal(err)
	}
	writeFile(t, filepath.Join(repo, "new.txt"), "new\n", 0o600)
	runGitOut(t, repo, "add", "-A")
	runGitOut(t, repo, "commit", "-q", "-m", "move a file\n\nRefs #2")
	sha := runGitOut(t, repo, "rev-parse", "HEAD")

	runGitOut(t, repo, "config", "uploadpack.allowFilter", "true")
	clone := filepath.Join(t.TempDir(), "clone")
	runGitOut(t, "", "clone", "-q", "--no-checkout", "--filter=blob:none", "file:///"+strings.TrimPrefix(filepath.ToSlash(repo), "/"), clone)
	runGitOut(t, clone, "remote", "set-url", "origin", filepath.Join(repo, "gone"))

	_, email, subject, body, err := gitCommitMeta(clone, sha)
	if err != nil || email != "test@example.com" || subject != "move a file" || !strings.Contains(body, "Refs #2") {
		t.Errorf("gitCommitMeta = %q, %q, %q, %v", email, subject, body, err)
	}
}

// Windows ends a path at 260 characters. Without a last -- git also looks for a file with the name of a range.
func TestARangeOfCommitsIsNoFileName(t *testing.T) {
	t.Setenv("HOME", t.TempDir()) // the settings of a person can allow longer paths
	const longestDir = 190
	r := revertRepo{process: process{dir: initTestRepo(t)}}
	parent := t.TempDir()
	deep := filepath.Join(parent, strings.Repeat("d", max(1, longestDir-len(parent)-1)))
	if err := os.Rename(r.dir, deep); err != nil {
		t.Fatal(err)
	}
	r.dir = deep
	base := r.commit(t, "a.txt", "a\n", "chore: init #1")
	runGitOut(t, r.dir, "push", "--quiet", "origin", "HEAD:refs/heads/main")
	head := r.commit(t, "a.txt", "b\n", "feat: b #2")
	if shas, err := gitRevListReverse(r.dir, []string{base + ".." + head}); err != nil || !slices.Equal(shas, []string{head}) {
		t.Errorf("gitRevListReverse = %q, %v, want %s", shas, err, head)
	}
	if c, err := (terminal{root: r.dir, cfg: &core.Config{Trunk: "main"}}).readChange(); err != nil || c.head != head {
		t.Errorf("readChange = %+v, %v", c, err)
	}
}
