package main

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

var protectionGH = newFakeGH("protection", func(c ghCall) {
	if strings.HasSuffix(c.endpoint(), "/protection") {
		c.fail(c.read("protection"))
	}
	fmt.Print("[]")
})

func TestDetectClassicProtectionAnswers(t *testing.T) {
	t.Parallel()
	unavailable := []string{"gh-unavailable classic-required-check", "gh-unavailable classic-blocks-fast-forward"}
	for _, tc := range []struct {
		name, stderr string
		want         []string
	}{
		{"the trunk has no classic protection", "gh: Branch not protected (HTTP 404)", nil},
		{"no permission to read it", "gh: Not Found (HTTP 404)", unavailable},
		{"GitHub is down", "gh: Server Error (HTTP 502)", unavailable},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			gh := newGHClient()
			ghDir := protectionGH.install(t)
			writeFile(t, filepath.Join(ghDir, "protection"), tc.stderr, 0o600)
			gh.bin = filepath.Join(ghDir, "gh")
			var got []string
			detectGitHub(gh, "owner/repo", "main", true, func(id, detail string) { got = append(got, id+" "+detail) })
			if !slices.Equal(got, tc.want) {
				t.Errorf("findings = %q, want %q", got, tc.want)
			}
		})
	}
}

func TestDetectNamesTheHooksThatTBDReplaces(t *testing.T) {
	t.Parallel()
	repo := initTestRepo(t)
	for name, mode := range map[string]os.FileMode{
		".githooks/pre-push": 0o644, "lefthook.yml": 0o644,
		".git/hooks/pre-commit": 0o755, ".git/hooks/pre-push.sample": 0o755, ".git/hooks/lib/common.sh": 0o755,
	} {
		writeFile(t, filepath.Join(repo, filepath.FromSlash(name)), "", mode)
	}
	addGitConfig(t, repo, "[core]\n\thooksPath = .myhooks\n")
	root := filepath.FromSlash(runGitOut(t, repo, "rev-parse", "--show-toplevel"))
	var got []string
	detectHooks(root, func(id, detail string) { got = append(got, id+" "+detail) })
	want := []string{
		"hook-overlap .githooks/pre-push", "hook-overlap lefthook.yml", "hook-overlap core.hooksPath=.myhooks",
		"hook-overlap " + filepath.Join(root, ".git", "hooks", "pre-commit"),
	}
	if !slices.Equal(got, want) {
		t.Errorf("findings = %q, want %q", got, want)
	}
}
