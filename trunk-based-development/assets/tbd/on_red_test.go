package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/hironow/skills/trunk-based-development/assets/tbd/core"
)

func TestOnRedNoResultOnlyTellsPeople(t *testing.T) {
	t.Parallel()
	repo := initTestRepo(t)
	writeFile(t, filepath.Join(repo, ".tbd/config.yaml"), "schema_version: [\n", 0o644)
	runGitOut(t, repo, "add", ".")
	runGitOut(t, repo, "commit", "-m", "feat: a (Refs #1)")
	runGitOut(t, repo, "push", "-u", "origin", "main")
	sha := runGitOut(t, repo, "rev-parse", "HEAD")
	refsBefore := runGitOut(t, repo, "ls-remote", "origin")

	calls := filepath.Join(t.TempDir(), "calls")
	refuse := filepath.Join(t.TempDir(), "refuse")
	fakeGH := buildFakeGH(t, fmt.Sprintf(`package main

import (
	"fmt"
	"io"
	"os"
)

func main() {
	body, _ := io.ReadAll(os.Stdin)
	f, _ := os.OpenFile(%q, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
	_, _ = fmt.Fprintf(f, "%%s %%s\n", os.Args[len(os.Args)-1], body)
	_ = f.Close()
	if _, err := os.Stat(%q); err == nil {
		os.Exit(1)
	}
	fmt.Print("{}")
}
`, calls, refuse))
	p := process{dir: repo, env: map[string]string{
		"PATH": pathWith(fakeGH), "GITHUB_REPOSITORY": "owner/repo", "GITHUB_REF_NAME": "main", "GITHUB_SHA": sha, "GITHUB_RUN_ID": "77",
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

	writeFile(t, refuse, "", 0o644)
	if code, _, _ := p.tbd(t, "on-red", "no-result"); code != core.ExitViolation {
		t.Errorf("exit %d when the comment fails, want %d", code, core.ExitViolation)
	}
	if code, _, _ := p.tbd(t, "on-red", "other"); code != core.ExitConfigError {
		t.Errorf("exit %d for an unknown argument, want %d", code, core.ExitConfigError)
	}
}
