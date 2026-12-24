package main

import (
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/hironow/skills/trunk-based-development/assets/tbd/core"
)

func TestSetupDropsTheV1LastGreenFetch(t *testing.T) {
	t.Parallel()
	repo := initTestRepo(t)
	writeFile(t, filepath.Join(repo, ".tbd/config.yaml"), "schema_version: 1\ntrunk: main\nmode: queue\n", 0o644)
	runGitOut(t, repo, "add", ".")
	runGitOut(t, repo, "commit", "-m", "chore: init #1")
	runGitOut(t, repo, "push", "origin", "main")
	keep := []string{
		"+refs/heads/*:refs/remotes/origin/*",
		"+refs/tags/last-green-of-mine*:refs/tags/last-green-of-mine*",
		"+refs/notes/*:refs/notes/*",
	}
	for _, line := range []string{
		"+refs/tags/last-green:refs/tags/last-green",
		keep[1],
		"+refs/tags/last-green*:refs/tags/last-green*",
		keep[2],
	} {
		runGitOut(t, repo, "config", "--add", "remote.origin.fetch", line)
	}

	for _, run := range []string{"first run", "nothing left to drop"} {
		if rc, _, errOut := (process{dir: repo}).tbd(t, "setup"); rc != core.ExitOK {
			t.Fatalf("%s: rc=%d err=%s", run, rc, errOut)
		}
		got := strings.Split(runGitOut(t, repo, "config", "--get-all", "remote.origin.fetch"), "\n")
		if !slices.Equal(got, keep) {
			t.Fatalf("%s: remote.origin.fetch = %q, want %q", run, got, keep)
		}
	}
	runGitOut(t, repo, "fetch")
}
