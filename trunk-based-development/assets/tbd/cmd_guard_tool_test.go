package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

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
