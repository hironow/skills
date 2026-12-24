package main

import (
	"os"
	"path/filepath"
	"testing"
)

type queueLandRepo struct {
	dir, bare             string
	base, verified, other string
}

// newQueueLandRepo has a verified commit in queue/x and another commit on the same base that can overtake it.
func newQueueLandRepo(t *testing.T) queueLandRepo {
	t.Helper()
	r := queueLandRepo{dir: initTestRepo(t)}
	r.bare = runGitOut(t, r.dir, "remote", "get-url", "origin")
	writeFile(t, filepath.Join(r.dir, ".tbd/config.yaml"), "schema_version: 1\ntrunk: main\nmode: queue\npostland_workflows: [deploy.yaml]\n", 0o644)
	runGitOut(t, r.dir, "add", ".")
	runGitOut(t, r.dir, "commit", "-m", "chore: init #1")
	r.base = runGitOut(t, r.dir, "rev-parse", "HEAD")
	runGitOut(t, r.dir, "commit", "--allow-empty", "-m", "feat: other #3")
	r.other = runGitOut(t, r.dir, "rev-parse", "HEAD")
	runGitOut(t, r.dir, "reset", "--hard", r.base)
	runGitOut(t, r.dir, "commit", "--allow-empty", "-m", "feat: verified #2")
	r.verified = runGitOut(t, r.dir, "rev-parse", "HEAD")
	runGitOut(t, r.dir, "push", "origin", r.base+":refs/heads/main", r.other+":refs/heads/queue/other", r.verified+":refs/heads/queue/x")
	return r
}

// copy gives a test its own repository in less time than the git commands that make one.
func (r queueLandRepo) copy(t *testing.T) queueLandRepo {
	t.Helper()
	return r.copyTo(t, filepath.Join(t.TempDir(), "work"), filepath.Join(t.TempDir(), "remote.git"))
}

func (r queueLandRepo) copyTo(t *testing.T, dir, bare string) queueLandRepo {
	t.Helper()
	for from, to := range map[string]string{r.dir: dir, r.bare: bare} {
		if err := os.CopyFS(to, os.DirFS(from)); err != nil {
			t.Fatal(err)
		}
	}
	runGitOut(t, dir, "remote", "set-url", "origin", bare)
	r.dir, r.bare = dir, bare
	return r
}

func (r queueLandRepo) remoteRef(t *testing.T, ref string) string {
	t.Helper()
	return runGitOut(t, r.bare, "for-each-ref", "--format=%(objectname)", ref)
}

// duringThePush runs a script when the remote has the commits of a push and has not moved a ref yet. git forbids a hook to
// write refs at that moment, and knows a hook by GIT_QUARANTINE_PATH.
func (r queueLandRepo) duringThePush(t *testing.T, script string) {
	t.Helper()
	writeFile(t, filepath.Join(r.bare, "hooks/pre-receive"), "#!/bin/sh\nunset GIT_QUARANTINE_PATH\n"+script+"\nexit 0\n", 0o755)
}
