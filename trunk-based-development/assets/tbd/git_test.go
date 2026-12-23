package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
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
