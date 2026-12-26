package main

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/hironow/skills/trunk-based-development/assets/tbd/core"
)

var refusingGH = newFakeGH("refusing", func(c ghCall) {
	body, _ := io.ReadAll(os.Stdin)
	c.add("calls", c.endpoint()+" "+string(body)+"\n")
	if c.has("refuse") {
		os.Exit(1)
	}
	fmt.Print("{}")
})

func TestOnRedNoResultOnlyTellsPeople(t *testing.T) {
	t.Parallel()
	repo := initTestRepo(t)
	writeFile(t, filepath.Join(repo, ".tbd/config.yaml"), "schema_version: [\n", 0o644)
	runGitOut(t, repo, "add", ".")
	runGitOut(t, repo, "commit", "-m", "feat: a (Refs #1)")
	runGitOut(t, repo, "push", "-u", "origin", "main")
	sha := headOf(t, repo)
	refsBefore := runGitOut(t, repo, "ls-remote", "origin")

	ghDir := refusingGH.install(t)
	calls := filepath.Join(ghDir, "calls")
	p := process{dir: repo, env: map[string]string{
		"PATH": pathWith(ghDir), "GITHUB_REPOSITORY": "owner/repo", "GITHUB_REF_NAME": "main", "GITHUB_SHA": sha, "GITHUB_RUN_ID": "77",
	}}

	if code, _, errOut := p.tbd(t, "on-red", "no-result"); code != core.ExitOK {
		t.Fatalf("exit %d: %s", code, errOut)
	}
	raw, err := os.ReadFile(calls)
	if err != nil {
		t.Fatalf("GitHub was not told: %v", err)
	}
	got := strings.TrimSpace(string(raw))
	if strings.Contains(got, "\n") || !strings.HasPrefix(got, "repos/owner/repo/commits/"+sha+"/comments ") || !strings.Contains(got, "`gh run rerun 77`") {
		t.Errorf("GitHub calls = %q, want one comment on %s that names the rerun command", got, sha)
	}
	if refs := runGitOut(t, repo, "ls-remote", "origin"); refs != refsBefore {
		t.Errorf("remote refs changed from %q to %q", refsBefore, refs)
	}

	writeFile(t, filepath.Join(ghDir, "refuse"), "", 0o644)
	if code, _, _ := p.tbd(t, "on-red", "no-result"); code != core.ExitViolation {
		t.Errorf("exit %d when the comment fails, want %d", code, core.ExitViolation)
	}
	if code, _, _ := p.tbd(t, "on-red", "other"); code != core.ExitConfigError {
		t.Errorf("exit %d for an unknown argument, want %d", code, core.ExitConfigError)
	}
}
