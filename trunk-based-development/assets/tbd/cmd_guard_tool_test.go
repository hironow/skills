package main

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func writeEmptyFiles(t *testing.T, root string, names ...string) {
	t.Helper()
	for _, name := range names {
		file := filepath.Join(root, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(file, nil, 0o600); err != nil {
			t.Fatal(err)
		}
	}
}

func TestProbeRailFilesListsTheGuardRailsOnTheDisk(t *testing.T) {
	root := filepath.ToSlash(t.TempDir())
	writeEmptyFiles(t, root, ".claude/commands/deploy.md", ".claude/projects/a/notes.md", ".claude/worktrees/b/go.mod", ".tbd/flags", ".tbd/bin/tbd", ".github/dependabot.yaml", "docs/a.md")
	want := []string{".tbd/bin/", ".tbd/bin/tbd", ".claude/", ".claude/commands/", ".claude/commands/deploy.md"}
	got := probeRailFiles([]string{root, root + "/none"})
	if !slices.Equal(got[root], want) {
		t.Errorf("probeRailFiles lists %v, want %v", got[root], want)
	}
	if len(got[root+"/none"]) > 0 {
		t.Errorf("probeRailFiles lists %v in a directory that does not exist", got[root+"/none"])
	}
}

func TestProbeRailFilesStopsAtItsLimit(t *testing.T) {
	root := filepath.ToSlash(t.TempDir())
	names := make([]string, maxRailFiles+10)
	for i := range names {
		names[i] = fmt.Sprintf(".claude/skills/%04d.md", i)
	}
	writeEmptyFiles(t, root, names...)
	if got := len(probeRailFiles([]string{root})[root]); got != maxRailFiles {
		t.Errorf("probeRailFiles lists %d files, want %d", got, maxRailFiles)
	}
}

func TestProbeDirsKnowsEachNameOfADirectory(t *testing.T) {
	home := filepath.ToSlash(t.TempDir())
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	for _, dir := range []string{"work/.git", "plain"} {
		if err := os.MkdirAll(filepath.Join(home, dir), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	names := []string{home, "~"}
	if drive, rest, ok := strings.Cut(home, ":"); ok {
		names = append(names, "/"+strings.ToLower(drive)+rest)
	}
	for _, name := range names {
		dirs := []string{name + "/work", name + "/plain", name + "/none"}
		if got := probeDirs(dirs, "/"); !got[dirs[0]] || !got[dirs[1]] || got[dirs[2]] {
			t.Errorf("probeDirs(%v, /) = %v", dirs, got)
		}
		if got := probeDirs(dirs, "/.git"); !got[dirs[0]] || got[dirs[1]] || got[dirs[2]] {
			t.Errorf("probeDirs(%v, /.git) = %v", dirs, got)
		}
	}
}
