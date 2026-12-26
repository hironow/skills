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
	sha := headOf(t, repo)

	runGitOut(t, repo, "config", "uploadpack.allowFilter", "true")
	clone := filepath.Join(t.TempDir(), "clone")
	runGitOut(t, "", "clone", "-q", "--no-checkout", "--filter=blob:none", "file:///"+strings.TrimPrefix(filepath.ToSlash(repo), "/"), clone)
	runGitOut(t, clone, "remote", "set-url", "origin", filepath.Join(repo, "gone"))

	_, email, subject, body, err := gitCommitMeta(clone, sha)
	if err != nil || email != "test@example.com" || subject != "move a file" || !strings.Contains(body, "Refs #2") {
		t.Errorf("gitCommitMeta = %q, %q, %q, %v", email, subject, body, err)
	}
}

// All worktrees of a clone share origin/main, and only one process at a time can write it. The commit arrives all the same.
func TestTheTrunkIsReadWhileAnotherWorktreeWritesIt(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name    string
		arrange func(t *testing.T, repo, remote, sha string)
		branch  string
		fails   string
		// without means that the clone leaves out the contents of the files, also afterwards.
		without bool
	}{
		{name: "nobody else writes it", arrange: func(*testing.T, string, string, string) {}},
		{name: "somebody else writes it", arrange: func(t *testing.T, repo, _, _ string) {
			writeFile(t, filepath.Join(repo, ".git/refs/remotes/origin/main.lock"), "", 0o600)
		}},
		{name: "somebody else writes it, and the clone has no file contents", arrange: func(t *testing.T, repo, remote, _ string) {
			runGitOut(t, remote, "config", "uploadpack.allowFilter", "true")
			addGitConfig(t, repo, "[remote \"origin\"]\n\tpromisor = true\n\tpartialCloneFilter = blob:none\n")
			writeFile(t, filepath.Join(repo, ".git/refs/remotes/origin/main.lock"), "", 0o600)
		}, without: true},
		{name: "another branch has a name that ends like it", arrange: func(t *testing.T, _, remote, _ string) {
			runGitOut(t, remote, "update-ref", "refs/heads/backup/refs/heads/main", "main~1")
		}},
		{name: "only a tag has the name", arrange: func(t *testing.T, _, remote, sha string) { runGitOut(t, remote, "tag", "v1", sha) }, branch: "v1", fails: "v1 が無い"},
		{name: "nothing arrives", arrange: func(t *testing.T, repo, _, _ string) { breakFetch(t, repo) }, fails: "git fetch main"},
		{name: "only the commit arrives", arrange: func(t *testing.T, repo, remote, sha string) {
			breakFetch(t, repo)
			object := filepath.Join("objects", sha[:2], sha[2:])
			raw, err := os.ReadFile(filepath.Join(remote, object))
			if err != nil {
				t.Fatal(err)
			}
			writeFile(t, filepath.Join(repo, ".git", object), string(raw), 0o600)
		}, fails: "git fetch main"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			r := revertRepo{process: process{dir: initTestRepo(t)}}
			base := r.commit(t, "a.txt", "a\n", "chore: init #1")
			runGitOut(t, r.dir, "push", "--quiet", "origin", "HEAD:refs/heads/main")
			remote := filepath.Join(filepath.Dir(r.dir), "remote.git")
			writeFile(t, filepath.Join(remote, "new"), "new\n", 0o600)
			blob := runGitOut(t, remote, "hash-object", "-w", "new")
			runGitOut(t, remote, "update-index", "--add", "--cacheinfo", "100644,"+blob+",new.txt")
			sha := runGitOut(t, remote, "-c", "user.name=x", "-c", "user.email=x@example.com", "commit-tree", "-p", base, "-m", "new", runGitOut(t, remote, "write-tree"))
			runGitOut(t, remote, "update-ref", "refs/heads/main", sha)

			tc.arrange(t, r.dir, remote, sha)
			got, err := gitFetchBranch(r.dir, "origin", core.FirstNonEmpty(tc.branch, "main"))
			if tc.fails != "" {
				if err == nil || !strings.Contains(err.Error(), tc.fails) {
					t.Errorf("gitFetchBranch = %q, %v, want an error about %q", got, err, tc.fails)
				}
				return
			}
			if err != nil || got != sha {
				t.Fatalf("gitFetchBranch = %q, %v, want %s", got, err, sha)
			}
			if missing := runGitOut(t, r.dir, "rev-list", "--objects", "--missing=print", sha); strings.Contains(missing, "?"+blob) != tc.without {
				t.Errorf("the contents of the file are missing: %v, want %v", !tc.without, tc.without)
			}
		})
	}
}

// breakFetch lets every fetch fail that needs an object. The branches of the remote can still be read.
func breakFetch(t *testing.T, repo string) {
	t.Helper()
	runGitOut(t, repo, "config", "remote.origin.uploadpack", "git -c uploadpack.packObjectsHook=false upload-pack")
}

func repairFetch(t *testing.T, repo string) {
	t.Helper()
	runGitOut(t, repo, "config", "--unset", "remote.origin.uploadpack")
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
