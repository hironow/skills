package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/goccy/go-json"

	"github.com/hironow/skills/trunk-based-development/assets/tbd/core"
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
	r.base = headOf(t, r.dir)
	runGitOut(t, r.dir, "commit", "--allow-empty", "-m", "feat: other #3")
	r.other = headOf(t, r.dir)
	runGitOut(t, r.dir, "reset", "--hard", r.base)
	runGitOut(t, r.dir, "commit", "--allow-empty", "-m", "feat: verified #2")
	r.verified = headOf(t, r.dir)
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
	config := filepath.Join(dir, ".git", "config")
	settings, err := os.ReadFile(config)
	if err != nil {
		t.Fatal(err)
	}
	moved := strings.Replace(string(settings), `"`+filepath.ToSlash(r.bare)+`"`, `"`+filepath.ToSlash(bare)+`"`, 1)
	if moved == string(settings) {
		t.Fatalf("%s does not name the remote %s", config, r.bare)
	}
	writeFile(t, config, moved, 0o600)
	r.dir, r.bare = dir, bare
	return r
}

func (r queueLandRepo) remoteRef(t *testing.T, ref string) string {
	t.Helper()
	return runGitOut(t, r.bare, "for-each-ref", "--format=%(objectname)", ref)
}

// readLine reads the line where it is, without the questions to the remote that the tool asks.
func (r queueLandRepo) readLine(t *testing.T) (commit string, line core.Line) {
	t.Helper()
	line = core.NewLine()
	commit, message, found := strings.Cut(runGitOut(t, r.bare, "for-each-ref", "--format=%(objectname) %(contents)", testLineRef), " ")
	if found {
		if err := json.Unmarshal([]byte(core.StateOf(message)), &line); err != nil {
			t.Fatal(err)
		}
	}
	return commit, line
}

// updateLine writes the line on the remote as somebody else would, and tries again when a job or a terminal was faster. The
// working repository gets the commit too: no git process has to fetch it.
func (r queueLandRepo) updateLine(t *testing.T, change func(core.Line) core.Line) {
	t.Helper()
	for range lineWriteTries {
		before, line := r.readLine(t)
		after, err := commitLine(r.bare, before, change(line))
		if err != nil {
			t.Fatal(err)
		}
		object := filepath.Join("objects", after[:2], after[2:])
		data, err := os.ReadFile(filepath.Join(r.bare, object))
		if err != nil {
			t.Fatal(err)
		}
		writeFile(t, filepath.Join(r.dir, ".git", object), string(data), 0o600)
		if _, err := gitRun(defaultCmdTimeout, r.bare, "update-ref", testLineRef, after, before); err == nil {
			return
		}
	}
	t.Fatal("somebody else always writes the line first")
}

// duringThePush runs a script when the remote has the commits of a push and has not moved a ref yet. git forbids a hook to
// write refs at that moment, and knows a hook by GIT_QUARANTINE_PATH.
func (r queueLandRepo) duringThePush(t *testing.T, script string) {
	t.Helper()
	writeFile(t, filepath.Join(r.bare, "hooks/pre-receive"), "#!/bin/sh\nunset GIT_QUARANTINE_PATH\n"+script+"\nexit 0\n", 0o755)
}
