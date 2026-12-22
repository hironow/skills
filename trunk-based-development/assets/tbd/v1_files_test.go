package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/hironow/skills/trunk-based-development/assets/tbd/core"
)

func v1Repo(t *testing.T) string {
	t.Helper()
	repo := initTestRepo(t)
	for _, name := range append(core.V1Files(), ".githooks/pre-push", ".tbd/bin/mine.sh") {
		writeFile(t, filepath.Join(repo, filepath.FromSlash(name)), "v1\n", 0o644)
	}
	runGitOut(t, repo, "add", ".")
	runGitOut(t, repo, "commit", "-qm", "v1 (Refs #1)")
	withCWD(t, repo)
	return repo
}

func runInitQueue(t *testing.T) (int, string) {
	t.Helper()
	var out bytes.Buffer
	return runInit([]string{"--mode", "queue"}, &out, &out), out.String()
}

func TestInitRemovesTheFilesOfV1(t *testing.T) {
	repo := v1Repo(t)
	runGitOut(t, repo, "rm", "-q", ".tbd/bin/land.sh")
	if err := os.Remove(filepath.Join(repo, ".tbd", "bin", "lib.sh")); err != nil {
		t.Fatal(err)
	}
	rc, out := runInitQueue(t)
	if rc != core.ExitOK || !strings.Contains(out, "git show HEAD:.tbd/config") {
		t.Fatalf("rc=%d\n%s", rc, out)
	}
	for _, name := range core.V1Files() {
		if _, err := os.Lstat(filepath.Join(repo, filepath.FromSlash(name))); !os.IsNotExist(err) {
			t.Errorf("%s is still there (%v)", name, err)
		}
	}
	if got, err := os.ReadFile(filepath.Join(repo, ".tbd", "bin", "mine.sh")); err != nil || string(got) != "v1\n" {
		t.Errorf("the repository's own script: %q, %v", got, err)
	}
}

func TestInitKeepsUncommittedWorkWhenItReplacesV1(t *testing.T) {
	for edited, wantStatus := range map[string]string{
		".tbd/config": "M .tbd/config", ".githooks/pre-push": "M .githooks/pre-push", ".githooks/commit-msg": "?? .githooks/commit-msg",
	} {
		t.Run(edited, func(t *testing.T) {
			repo := v1Repo(t)
			writeFile(t, filepath.Join(repo, filepath.FromSlash(edited)), "edited\n", 0o644)
			rc, out := runInitQueue(t)
			if rc != core.ExitViolation || !strings.Contains(out, edited) {
				t.Fatalf("rc=%d\n%s", rc, out)
			}
			if status := runGitOut(t, repo, "status", "--porcelain"); strings.TrimSpace(status) != wantStatus {
				t.Errorf("init changed something:\n%s", status)
			}
		})
	}
}

func TestInitWithoutV1SaysNothingAboutIt(t *testing.T) {
	withCWD(t, initTestRepo(t))
	if rc, out := runInitQueue(t); rc != core.ExitOK || strings.Contains(out, "v1") {
		t.Fatalf("rc=%d\n%s", rc, out)
	}
}
