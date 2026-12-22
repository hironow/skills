package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/hironow/skills/trunk-based-development/assets/tbd/core"
)

const protectedPath = ".github/workflows/ci.yaml"

// revertRepo is a repository whose main has two commits to undo, and whose side
// line loosened the protected file and restored it without reaching main.
type revertRepo struct {
	dir               string
	protected, app    string
	loosened, tighten string
}

func newRevertRepo(t *testing.T) revertRepo {
	t.Helper()
	r := revertRepo{dir: initTestRepo(t)}
	t.Setenv("GITHUB_REPOSITORY", "")
	withCWD(t, r.dir)
	writeFile(t, filepath.Join(r.dir, ".tbd/config.yaml"), "schema_version: 1\ntrunk: main\nmode: queue\n", 0o644)
	r.commit(t, protectedPath, "strict\n", "chore: init #1")
	r.protected = r.commit(t, protectedPath, "strict\nmore\n", "ci: add a step #1")
	r.app = r.commit(t, "app.txt", "one\n", "feat: add the app #1")
	runGitOut(t, r.dir, "push", "origin", "main")
	runGitOut(t, r.dir, "checkout", "--detach", "origin/main")
	r.loosened = r.commit(t, protectedPath, "loose\n", "ci: loosen #1")
	r.tighten = r.commit(t, protectedPath, "strict\nmore\n", "ci: tighten #1")
	return r
}

func (r revertRepo) commit(t *testing.T, path, content string, paragraphs ...string) string {
	t.Helper()
	writeFile(t, filepath.Join(r.dir, path), content, 0o644)
	args := []string{"commit"}
	for _, p := range paragraphs {
		args = append(args, "-m", p)
	}
	runGitOut(t, r.dir, "add", ".")
	runGitOut(t, r.dir, args...)
	return runGitOut(t, r.dir, "rev-parse", "HEAD")
}

func (r revertRepo) revert(t *testing.T, sha string) {
	t.Helper()
	runGitOut(t, r.dir, "revert", "--no-edit", sha)
}

func TestOnlyARevertOfAnEarlierCommitSkipsThePolicy(t *testing.T) {
	r := newRevertRepo(t)
	loosenAsRevertOf := func(target string) func(*testing.T) {
		return func(t *testing.T) {
			r.commit(t, protectedPath, "loose\n", `Revert "ci: tighten"`, "This reverts commit "+target+".", "Refs #3")
		}
	}
	for _, tc := range []struct {
		name   string
		change func(*testing.T)
		want   int
	}{
		{"a protected path", func(t *testing.T) { r.commit(t, protectedPath, "loose\n", "ci: loosen #3") }, core.ExitAwaiting},
		{"a revert of a commit on main", func(t *testing.T) { r.revert(t, r.protected) }, core.ExitOK},
		{"a revert of a commit that is not on main", loosenAsRevertOf(r.tighten), core.ExitAwaiting},
		{"the same with a short sha", loosenAsRevertOf(r.tighten[:12]), core.ExitAwaiting},
		{"a revert of a commit that does not exist", loosenAsRevertOf(strings.Repeat("12345678", 5)), core.ExitAwaiting},
		{"a change and its revert", func(t *testing.T) {
			r.revert(t, r.commit(t, protectedPath, "loose\n", "ci: loosen #3"))
		}, core.ExitAwaiting},
		{"a revert of a revert, as git 2.43 names it", func(t *testing.T) {
			r.revert(t, r.protected)
			undone := runGitOut(t, r.dir, "rev-parse", "HEAD")
			r.commit(t, protectedPath, "strict\nmore\n", `Reapply "ci: add a step #1"`, "This reverts commit "+undone+".")
		}, core.ExitOK},
		{"the automatic revert", func(t *testing.T) {
			if rev, code := createAutoRevertCommit(r.dir, r.app[:7], 9, []string{r.app, r.protected}, func(string) {}); rev == "" {
				t.Fatalf("no revert commit, exit %d", code)
			}
		}, core.ExitOK},
	} {
		t.Run(tc.name, func(t *testing.T) {
			runGitOut(t, r.dir, "checkout", "--detach", "origin/main")
			tc.change(t)
			var out, errOut bytes.Buffer
			if code := run([]string{"check-commits", "origin/main..HEAD"}, nil, &out, &errOut); code != tc.want {
				t.Errorf("exit %d, want %d\n%s%s", code, tc.want, out.String(), errOut.String())
			}
		})
	}
}

func TestRedTrunkAcceptsOnlyRealRevertsAndFixes(t *testing.T) {
	r := newRevertRepo(t)
	fakeGH := buildFakeGH(t, `package main

import "fmt"

func main() { fmt.Print("[{\"number\":9}]") }
`)
	t.Setenv("PATH", fakeGH+string(os.PathListSeparator)+os.Getenv("PATH"))
	t.Setenv("GITHUB_REPOSITORY", "owner/repo")
	for _, tc := range []struct {
		name   string
		change func(*testing.T)
		want   int
	}{
		{"a feature", func(t *testing.T) { r.commit(t, "app.txt", "two\n", "feat: more #3") }, core.ExitViolation},
		{"a feature with the subject of a revert", func(t *testing.T) { r.commit(t, "app.txt", "two\n", "Revert to two #3") }, core.ExitViolation},
		{"more than the revert it names", func(t *testing.T) {
			r.commit(t, "app.txt", "two\n", `Revert "feat: add the app"`, "This reverts commit "+r.app+".")
		}, core.ExitViolation},
		{"a revert", func(t *testing.T) { r.revert(t, r.app) }, core.ExitOK},
		{"the automatic revert", func(t *testing.T) {
			if rev, code := createAutoRevertCommit(r.dir, r.app[:7], 9, []string{r.app, r.protected}, func(string) {}); rev == "" {
				t.Fatalf("no revert commit, exit %d", code)
			}
		}, core.ExitOK},
		{"a fix", func(t *testing.T) { r.commit(t, "app.txt", "two\n", "fix: the app #9") }, core.ExitOK},
	} {
		t.Run(tc.name, func(t *testing.T) {
			runGitOut(t, r.dir, "checkout", "--detach", "origin/main")
			tc.change(t)
			var out, errOut bytes.Buffer
			if code := run([]string{"red-gate", "origin/main..HEAD"}, nil, &out, &errOut); code != tc.want {
				t.Errorf("exit %d, want %d\n%s%s", code, tc.want, out.String(), errOut.String())
			}
		})
	}
}
