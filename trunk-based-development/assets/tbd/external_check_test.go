package main

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/hironow/skills/trunk-based-development/assets/tbd/core"
)

const externalCheckConfig = "schema_version: 1\ntrunk: main\nmode: queue\nexternal_check:\n  app_id: 99\n  name: ci\n"

func checkRun(status, conclusion string) string {
	return fmt.Sprintf(`{"check_runs":[{"id":5,"status":%q,"conclusion":%q,"app":{"id":99}}]}`, status, conclusion)
}

func TestQueueVerifyReadsTheExternalCheckOnce(t *testing.T) {
	repo := initTestRepo(t)
	writeFile(t, filepath.Join(repo, ".tbd/config.yaml"), externalCheckConfig, 0o644)
	runGitOut(t, repo, "add", ".")
	runGitOut(t, repo, "commit", "-m", "chore: init (Refs #1)")
	runGitOut(t, repo, "push", "-u", "origin", "main")
	withCWD(t, repo)
	t.Setenv("TBD_AGENT", "")
	t.Setenv("GITHUB_REPOSITORY", "owner/repo")
	answer := filepath.Join(t.TempDir(), "check-runs")
	t.Setenv("PATH", buildFakeGH(t, fmt.Sprintf(`package main

import (
	"fmt"
	"os"
	"strings"
)

func main() {
	if !strings.Contains(strings.Join(os.Args, " "), "/check-runs?") {
		fmt.Print("[]")
		return
	}
	data, err := os.ReadFile(%q)
	if err != nil {
		os.Exit(1)
	}
	fmt.Print(string(data))
}
`, answer))+string(os.PathListSeparator)+os.Getenv("PATH"))

	const notThere = `{"check_runs":[]}`
	const code, protected, broken = "feat: a (Refs #1)", ".github/workflows/ci.yaml", "feat: no issue"
	for _, tc := range []struct {
		name, answer, path, message string
		wantCode                    int
		wantOutput                  string
	}{
		{"not there", notThere, "app.go", code, core.ExitNoResult, "waiting=true\n"},
		{"running", checkRun("in_progress", ""), "app.go", code, core.ExitNoResult, "waiting=true\n"},
		{"passed", checkRun("completed", "success"), "app.go", code, core.ExitOK, ""},
		{"passed, and a person has to approve", checkRun("completed", "success"), protected, code, core.ExitAwaiting, "awaiting=true\njudged=true\n"},
		{"not there, and a person has to approve", notThere, protected, code, core.ExitNoResult, "waiting=true\n"},
		{"failed, and a person has to approve", checkRun("completed", "failure"), protected, code, core.ExitViolation, "judged=true\n"},
		{"timed out", checkRun("completed", "timed_out"), "app.go", code, core.ExitViolation, "judged=true\n"},
		{"cancelled", checkRun("completed", "cancelled"), protected, code, core.ExitNoResult, ""},
		{"cannot be read", "", "app.go", code, core.ExitNoResult, ""},
		{"not there, and the commit breaks a rule", notThere, "app.go", broken, core.ExitViolation, "judged=true\n"},
		{"not there, and the change needs no build", notThere, "README.md", code, core.ExitOK, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if err := os.RemoveAll(answer); err != nil {
				t.Fatal(err)
			}
			if tc.answer != "" {
				writeFile(t, answer, tc.answer, 0o600)
			}
			runGitOut(t, repo, "checkout", "--quiet", "--detach", "origin/main")
			writeFile(t, filepath.Join(repo, tc.path), "x\n", 0o644)
			runGitOut(t, repo, "add", ".")
			runGitOut(t, repo, "commit", "-m", tc.message)
			code, output := runWithGitHubOutput(t, "queue-verify")
			var got strings.Builder
			for line := range strings.Lines(output) {
				if strings.HasPrefix(line, "waiting=") || strings.HasPrefix(line, "awaiting=") || strings.HasPrefix(line, "judged=") {
					got.WriteString(line)
				}
			}
			if code != tc.wantCode || got.String() != tc.wantOutput {
				t.Errorf("exit %d, output %q, want exit %d, output %q", code, got.String(), tc.wantCode, tc.wantOutput)
			}
		})
	}
}

func setEvent(t *testing.T, name, payload string) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "event.json")
	writeFile(t, path, payload, 0o600)
	t.Setenv("GITHUB_EVENT_NAME", name)
	t.Setenv("GITHUB_EVENT_PATH", path)
}

func TestARunStartsAgainWhenTheExternalCheckEnded(t *testing.T) {
	gh := newSubmissionGH(t)
	for _, tc := range []struct {
		name, config, checkRuns, run string
		withdrawn, unreachable       bool
		status                       string // the commit of a commit status. Without it, the event is the end of the run.
		wantCode                     int
		wantRerun                    bool
	}{
		{name: "passed before the run ended", checkRuns: checkRun("completed", "success"), wantRerun: true},
		{name: "passed, and the change was withdrawn", checkRuns: checkRun("completed", "success"), withdrawn: true},
		{name: "running when the run ended", checkRuns: checkRun("in_progress", "")},
		{name: "passed after the run ended", checkRuns: checkRun("completed", "success"), status: "SHA", wantRerun: true},
		{name: "failed after the run ended", checkRuns: checkRun("completed", "failure"), status: "SHA", wantRerun: true},
		{name: "a status that announces nothing", checkRuns: checkRun("in_progress", ""), status: "SHA"},
		{name: "passed while the run goes on", checkRuns: checkRun("completed", "success"), run: "in_progress", status: "SHA"},
		{name: "a status on a commit that is not in the queue", checkRuns: checkRun("completed", "success"), status: strings.Repeat("1", 40)},
		{name: "origin does not answer", checkRuns: checkRun("completed", "success"), unreachable: true, wantCode: core.ExitViolation},
		{name: "cannot be read", status: "SHA", wantCode: core.ExitViolation},
		{name: "the commit names no external check", config: "schema_version: 1\n", checkRuns: checkRun("completed", "success"), status: "SHA", wantCode: core.ExitViolation},
	} {
		t.Run(tc.name, func(t *testing.T) {
			// The working tree is the default branch. It does not know the check that the commit in the queue brings.
			r := newSubmittedRepo(t, gh, "1-%s")
			main := runGitOut(t, r.dir, "rev-parse", "HEAD")
			writeFile(t, filepath.Join(r.dir, ".tbd/config.yaml"), core.FirstNonEmpty(tc.config, externalCheckConfig), 0o644)
			runGitOut(t, r.dir, "commit", "-am", "ci: an external check #2")
			r.verified = runGitOut(t, r.dir, "rev-parse", "HEAD")
			runGitOut(t, r.dir, "push", "--quiet", "origin", "HEAD:refs/heads/"+r.branch)
			runGitOut(t, r.dir, "checkout", "--quiet", "--detach", main)
			if tc.withdrawn {
				runGitOut(t, r.dir, "push", "--quiet", "origin", "--delete", "refs/heads/"+r.branch)
				runGitOut(t, r.dir, "update-ref", "refs/remotes/origin/"+r.branch, r.verified) // withdrawn after the checkout
			}
			if tc.unreachable {
				runGitOut(t, r.dir, "remote", "set-url", "origin", filepath.Join(r.dir, "nowhere"))
			}
			r.setRun(t, core.FirstNonEmpty(tc.run, "completed"), "failure")
			writeFile(t, r.jobs, landJobs(rejectWaits), 0o600)
			if tc.checkRuns != "" {
				writeFile(t, r.checkRuns, tc.checkRuns, 0o600)
			}
			name, event := "workflow_run", `{"workflow_run":{"id":7,"run_attempt":1}}`
			if tc.status != "" {
				name, event = "status", fmt.Sprintf(`{"sha":%q}`, strings.ReplaceAll(tc.status, "SHA", r.verified))
			}
			setEvent(t, name, event)
			var out, errBuf bytes.Buffer
			if code := run([]string{"approve-requeue"}, nil, &out, &errBuf); code != tc.wantCode {
				t.Errorf("exit = %d, want %d\nout=%s\nerr=%s", code, tc.wantCode, out.String(), errBuf.String())
			}
			if got := r.called(t, "/rerun-failed-jobs"); got != tc.wantRerun {
				t.Errorf("the run started again = %v, want %v\n%s", got, tc.wantRerun, out.String())
			}
		})
	}
}
