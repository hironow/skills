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

func TestSetupNamesTheHooksThatGitIgnores(t *testing.T) {
	t.Parallel()
	home, repo := t.TempDir(), initTestRepo(t)
	writeFile(t, filepath.Join(repo, ".tbd", "config.yaml"), "schema_version: 1\ntrunk: main\nmode: queue\n", 0o644)
	setup := func() string {
		t.Helper()
		rc, out, errOut := process{dir: repo, env: map[string]string{"HOME": home}}.tbd(t, "setup")
		if rc != core.ExitOK || !strings.Contains(out, "setup done") {
			t.Fatalf("rc=%d\n%s%s", rc, out, errOut)
		}
		return errOut
	}
	addGitConfig(t, repo, "[hook \"mine\"]\n\tevent = pre-commit\n\tcommand = true\n")
	if got := setup(); got != "" {
		t.Errorf("git runs every hook, but setup says\n%s", got)
	}

	hook := filepath.Join(filepath.FromSlash(runGitOut(t, repo, "rev-parse", "--show-toplevel")), ".git", "hooks", "pre-commit")
	writeFile(t, hook, "#!/bin/sh\n", 0o755)
	writeFile(t, filepath.Join(home, ".gitconfig"), "[core]\n\thooksPath = ~/hooks\n", 0o644)
	runGitOut(t, repo, "config", "core.hooksPath", ".husky/_")
	for _, want := range [][]string{
		{"core.hooksPath=~/hooks", "core.hooksPath=.husky/_", hook},
		{"core.hooksPath=~/hooks", hook}, // the first run replaced the other value
	} {
		message, hooks, _ := strings.Cut(setup(), "\n")
		if !strings.Contains(message, "build.local_cmd") || hooks != strings.Join(want, "\n")+"\n" {
			t.Errorf("setup says %q about\n%swant %q", message, hooks, want)
		}
	}

	runGitOut(t, repo, "config", "core.hooksPath", ".husky/_")
	runGitOut(t, repo, "config", "--add", "pull.rebase", "false")
	if rc, _, errOut := (process{dir: repo}).tbd(t, "setup"); rc != core.ExitConfigError || !strings.Contains(errOut, "core.hooksPath=.husky/_\n") {
		t.Errorf("setup cannot write a setting after core.hooksPath: rc=%d\n%s", rc, errOut)
	}
}

func TestSetupFailsWhereAnotherSettingWinsOverTheHooksOfTBD(t *testing.T) {
	t.Parallel()
	const remove = "git config --worktree --unset-all core.hooksPath"
	repo, worktree := initTestRepo(t), filepath.Join(t.TempDir(), "wt")
	writeFile(t, filepath.Join(repo, ".tbd", "config.yaml"), "schema_version: 1\ntrunk: main\nmode: queue\n", 0o644)
	runGitOut(t, repo, "add", ".")
	runGitOut(t, repo, "commit", "-qm", "chore: init #1")
	runGitOut(t, repo, "worktree", "add", "-q", "--detach", worktree)
	runGitOut(t, repo, "config", "extensions.worktreeConfig", "true")
	runGitOut(t, worktree, "config", "--worktree", "core.hooksPath", ".mine")

	rc, out, errOut := process{dir: worktree}.tbd(t, "setup")
	if rc != core.ExitConfigError || strings.Contains(out, "✓") || !strings.Contains(errOut, "config.worktree\t.mine\n") || !strings.Contains(errOut, remove) {
		t.Errorf("git runs the hooks in .mine: rc=%d\n%s%s", rc, out, errOut)
	}
	if alias := runGitOut(t, worktree, "config", "alias.sync"); alias != "pull --rebase" {
		t.Errorf("the other settings are missing: alias.sync=%q", alias)
	}
	if mine := runGitOut(t, worktree, "config", "--worktree", "core.hooksPath"); mine != ".mine" {
		t.Errorf("setup changed the setting of the worktree to %q", mine)
	}
	if rc, out, errOut := (process{dir: repo}).tbd(t, "setup"); rc != core.ExitOK || !strings.Contains(out, "✓") {
		t.Errorf("the clone itself uses .githooks: rc=%d\n%s%s", rc, out, errOut)
	}

	runGitOut(t, worktree, strings.Fields(remove)[1:]...)
	if rc, out, errOut := (process{dir: worktree}).tbd(t, "setup"); rc != core.ExitOK || !strings.Contains(out, "✓") {
		t.Errorf("the setting is gone: rc=%d\n%s%s", rc, out, errOut)
	}
}
