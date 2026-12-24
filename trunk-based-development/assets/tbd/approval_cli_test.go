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
	writeFile(t, c.role, permissionOf("admin"), 0o600)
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
	case strings.Contains(endpoint, "/issues/404/"):
		os.Exit(1)
	case strings.Contains(endpoint, "/comments?"):
		data, _ := os.ReadFile(%q)
		fmt.Print(string(data))
	case strings.HasSuffix(endpoint, "/permission"):
		data, _ := os.ReadFile(%q)
		fmt.Print(string(data))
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

// permissionOf is the answer of GitHub about an account with the role: the older field knows no maintain and no triage.
func permissionOf(role string) string {
	permission := role
	if older, ok := map[string]string{"maintain": "write", "triage": "read"}[role]; ok {
		permission = older
	}
	return fmt.Sprintf(`{"permission":%q,"role_name":%q}`, permission, role)
}

func (c waitingCommit) called(t *testing.T, endpoint string) bool {
	t.Helper()
	raw, err := os.ReadFile(c.calls)
	if err != nil && !os.IsNotExist(err) {
		t.Fatal(err)
	}
	return strings.Contains(string(raw), endpoint)
}

func approvalOf(sha string) string { return strings.Join([]string{"/tbd", "approve", sha}, " ") }

func TestTheQueueTakesOnlyTheApprovalOfAPersonForTheCommit(t *testing.T) {
	c := newWaitingCommit(t)
	other := c.sha[:39] + map[bool]string{true: "1", false: "0"}[c.sha[39] == '0']
	for _, tc := range []struct {
		name, sha, login, role string
		edited                 bool
		want                   int
	}{
		{name: "the whole SHA", sha: c.sha, login: "owner", role: "admin", want: core.ExitOK},
		{name: "in capitals", sha: strings.ToUpper(c.sha), login: "owner", role: "admin", want: core.ExitOK},
		{name: "the beginning of the SHA", sha: c.sha[:7], login: "owner", role: "admin", want: core.ExitAwaiting},
		{name: "another commit with the same beginning", sha: other, login: "owner", role: "admin", want: core.ExitAwaiting},
		{name: "somebody edited the comment", sha: c.sha, login: "owner", role: "admin", edited: true, want: core.ExitAwaiting},
		{name: "the commit takes its author off the list of agents", sha: c.sha, login: "robot", role: "admin", want: core.ExitAwaiting},
		{name: "a maintainer", sha: c.sha, login: "keeper", role: "maintain", want: core.ExitOK},
		{name: "a person who may write", sha: c.sha, login: "guest", role: "write", want: core.ExitAwaiting},
		{name: "a person who may sort issues", sha: c.sha, login: "guest", role: "triage", want: core.ExitAwaiting},
	} {
		t.Run(tc.name, func(t *testing.T) {
			updated := "2026-12-23T00:00:00Z"
			if tc.edited {
				updated = "2026-12-23T00:01:00Z"
			}
			writeFile(t, c.role, permissionOf(tc.role), 0o600)
			writeFile(t, c.comments, fmt.Sprintf(`[{"user":{"login":%q,"type":"User"},"created_at":"2026-12-23T00:00:00Z","updated_at":%q,"body":%q}]`, tc.login, updated, approvalOf(tc.sha)), 0o600)
			if code, _ := runWithGitHubOutput(t, "queue-verify"); code != tc.want {
				t.Errorf("exit %d, want %d", code, tc.want)
			}
		})
	}
}

func TestAnApprovalWithoutTheWholeSHAIsAnswered(t *testing.T) {
	c := newWaitingCommit(t)
	event := filepath.Join(t.TempDir(), "event.json")
	t.Setenv("GITHUB_EVENT_NAME", "issue_comment")
	t.Setenv("GITHUB_EVENT_PATH", event)
	for sha, wantAnswer := range map[string]bool{c.sha[:39]: true, c.sha: false} {
		writeFile(t, c.calls, "", 0o600)
		writeFile(t, event, fmt.Sprintf(`{"issue":{"number":9},"comment":{"body":%q}}`, approvalOf(sha)), 0o600)
		if code, _ := runWithGitHubOutput(t, "approve-requeue"); code != core.ExitOK {
			t.Errorf("%s: exit %d", sha, code)
		}
		if got := c.called(t, "/issues/9/comments"); got != wantAnswer {
			t.Errorf("%s: answered on the issue = %v, want %v", sha, got, wantAnswer)
		}
		if got := c.called(t, "/tbd-queue.yaml/dispatches"); got == wantAnswer {
			t.Errorf("%s: started the queue = %v", sha, got)
		}
	}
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

func TestTheApprovalIsRequestedWhereItCanBe(t *testing.T) {
	c := newWaitingCommit(t)
	for _, tc := range []struct {
		name, approve string
		wantPost      bool
		wantCode      int
	}{
		{"one number takes no comment", c.sha + " 404 2", true, core.ExitOK},
		{"no number takes a comment", c.sha + " 404", false, core.ExitViolation},
		{"no number of another commit takes a comment", strings.Repeat("0", 40) + " 404\n" + c.sha + " 2", true, core.ExitViolation},
	} {
		t.Setenv("APPROVE", tc.approve)
		writeFile(t, c.calls, "", 0o600)
		code, _ := runWithGitHubOutput(t, "ask-approval")
		if got := c.called(t, "/issues/2/comments\n"); got != tc.wantPost || code != tc.wantCode {
			t.Errorf("%s: posted %v, exit %d, want %v and %d", tc.name, got, code, tc.wantPost, tc.wantCode)
		}
	}
}
