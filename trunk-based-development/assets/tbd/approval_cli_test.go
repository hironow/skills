package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/hironow/skills/trunk-based-development/assets/tbd/core"
)

const protectedConfig = "schema_version: 1\ntrunk: main\nmode: queue\npolicy:\n  agent_logins: [robot]\n"

// waitingCommit is the working tree of a job that checks a commit in the queue which needs an approval on issue 2. The fake gh
// answers with the comments and the role in these files, and writes the endpoints it is called with to calls.
type waitingCommit struct{ sha, comments, role, calls string }

func newWaitingCommit(t *testing.T) waitingCommit {
	t.Helper()
	repo, files := initTestRepo(t), t.TempDir()
	c := waitingCommit{comments: filepath.Join(files, "comments"), role: filepath.Join(files, "role"), calls: filepath.Join(files, "calls")}
	config := filepath.Join(repo, ".tbd/config.yaml")
	writeFile(t, config, protectedConfig, 0o644)
	runGitOut(t, repo, "add", ".")
	runGitOut(t, repo, "commit", "-m", "chore: init (Refs #1)")
	runGitOut(t, repo, "push", "-u", "origin", "main")
	writeFile(t, config, strings.Replace(protectedConfig, "[robot]", "[]", 1), 0o644)
	runGitOut(t, repo, "commit", "-am", "ci: take an account off the list (Refs #2)")
	c.sha = runGitOut(t, repo, "rev-parse", "HEAD")
	writeFile(t, c.comments, "[]", 0o600)
	writeFile(t, c.role, "admin", 0o600)
	bin := buildFakeGH(t, fmt.Sprintf(`package main

import (
	"fmt"
	"os"
	"strings"
)

func main() {
	endpoint := os.Args[len(os.Args)-1]
	for _, a := range os.Args {
		if strings.HasPrefix(a, "repos/") {
			endpoint = a
		}
	}
	f, _ := os.OpenFile(%q, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
	_, _ = fmt.Fprintln(f, endpoint)
	_ = f.Close()
	switch {
	case strings.Contains(endpoint, "/comments?"):
		data, _ := os.ReadFile(%q)
		fmt.Print(string(data))
	case strings.HasSuffix(endpoint, "/permission"):
		data, _ := os.ReadFile(%q)
		fmt.Printf("{\"permission\":%%q}", data)
	case strings.Contains(endpoint, "/matching-refs/"):
		fmt.Printf("[{\"ref\":\"refs/heads/queue/x\",\"object\":{\"sha\":%%q}}]", %q)
	case strings.Contains(endpoint, "/tbd-queue.yaml/runs"):
		fmt.Print("{\"workflow_runs\":[]}")
	default:
		fmt.Print("{}")
	}
}
`, c.calls, c.comments, c.role, c.sha))
	withCWD(t, repo)
	for name, value := range map[string]string{
		"TBD_AGENT": "", "GITHUB_REPOSITORY": "owner/repo", "GITHUB_REF_NAME": "queue/x", "GITHUB_SHA": c.sha,
		"PATH": bin + string(os.PathListSeparator) + os.Getenv("PATH"),
	} {
		t.Setenv(name, value)
	}
	return c
}

func (c waitingCommit) called(t *testing.T, endpoint string) bool {
	t.Helper()
	raw, err := os.ReadFile(c.calls)
	if err != nil && !os.IsNotExist(err) {
		t.Fatal(err)
	}
	return strings.Contains(string(raw), endpoint)
}

func TestTheApprovalIsRequestedOnce(t *testing.T) {
	c := newWaitingCommit(t)
	t.Setenv("APPROVE", c.sha+" 2")
	request := core.BuildApprovalPlans(c.sha+" 2", "")[0].Request("commit", "queue/x", "run")
	for _, tc := range []struct {
		name, comments string
		wantPost       bool
		wantCode       int
	}{
		{"nobody asked", "[]", true, core.ExitOK},
		{"asked before", fmt.Sprintf(`[{"user":{"login":"github-actions[bot]","type":"Bot"},"created_at":"x","updated_at":"x","body":%q}]`, request), false, core.ExitOK},
		{"nobody can tell", "not json", false, core.ExitViolation},
	} {
		writeFile(t, c.calls, "", 0o600)
		writeFile(t, c.comments, tc.comments, 0o600)
		code, _ := runWithGitHubOutput(t, "ask-approval")
		if got := c.called(t, "/issues/2/comments\n"); got != tc.wantPost || code != tc.wantCode {
			t.Errorf("%s: posted %v, exit %d, want %v and %d", tc.name, got, code, tc.wantPost, tc.wantCode)
		}
	}
}
