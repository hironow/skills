package main

import (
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

var checkRunsGH = newFakeGH("check-runs", func(c ghCall) {
	switch {
	case !strings.Contains(c.endpoint(), "/check-runs?"):
		fmt.Print("[]")
	case !c.has("check-runs"):
		os.Exit(1)
	default:
		fmt.Print(c.read("check-runs"))
	}
})

func TestQueueVerifyReadsTheExternalCheckOnce(t *testing.T) {
	t.Parallel()
	repo := initTestRepo(t)
	writeFile(t, filepath.Join(repo, ".tbd/config.yaml"), externalCheckConfig, 0o644)
	runGitOut(t, repo, "add", ".")
	runGitOut(t, repo, "commit", "-m", "chore: init (Refs #1)")
	runGitOut(t, repo, "push", "-u", "origin", "main")

	const notThere = `{"check_runs":[]}`
	const code, protected, broken = "feat: a (Refs #1)", ".github/workflows/ci.yaml", "feat: no issue"
	commits := map[string]string{} // the worktree of each commit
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
		dir, isMade := commits[tc.path+tc.message]
		if !isMade {
			dir = filepath.Join(t.TempDir(), "work")
			commits[tc.path+tc.message] = dir
			runGitOut(t, repo, "worktree", "add", "--quiet", "--detach", dir, "origin/main")
			writeFile(t, filepath.Join(dir, tc.path), "x\n", 0o644)
			runGitOut(t, dir, "add", ".")
			runGitOut(t, dir, "commit", "-m", tc.message)
		}
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			ghDir := checkRunsGH.install(t)
			if tc.answer != "" {
				writeFile(t, filepath.Join(ghDir, "check-runs"), tc.answer, 0o600)
			}
			p := process{dir: dir, env: map[string]string{"TBD_AGENT": "", "GITHUB_REPOSITORY": "owner/repo", "PATH": pathWith(ghDir)}}
			code, output := p.tbdOutput(t, "queue-verify")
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

func (r submittedRepo) setEvent(t *testing.T, name, payload string) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "event.json")
	writeFile(t, path, payload, 0o600)
	r.env["GITHUB_EVENT_NAME"], r.env["GITHUB_EVENT_PATH"] = name, path
}

func TestARunStartsAgainWhenTheExternalCheckEnded(t *testing.T) {
	t.Parallel()
	gh := newSubmissionGH(t)
	for _, tc := range []struct {
		name, config, checkRuns, run string
		withdrawn, unreachable       bool
		status                       string // the commit of a commit status. Without it, the event is the end of the run.
		noRerun                      bool
		verdict                      core.Result // of a newer attempt that another event started
		meanwhile                    core.Result // the same, but it comes when the command starts the run
		wantCode                     int
		wantRerun                    bool
		wantResult                   core.Result
		told                         int // the comments on the commit
	}{
		{name: "passed before the run ended", checkRuns: checkRun("completed", "success"), wantRerun: true},
		{name: "passed, and the change was withdrawn", checkRuns: checkRun("completed", "success"), withdrawn: true},
		{name: "running when the run ended", checkRuns: checkRun("in_progress", "")},
		{name: "passed after the run ended", checkRuns: checkRun("completed", "success"), status: "SHA", wantRerun: true},
		{name: "failed after the run ended", checkRuns: checkRun("completed", "failure"), status: "SHA", wantRerun: true},
		{name: "passed, and the run does not start", checkRuns: checkRun("completed", "success"), noRerun: true, wantCode: core.ExitViolation, wantRerun: true, wantResult: core.ResultNone, told: 1},
		{name: "passed, and a newer attempt passed too", checkRuns: checkRun("completed", "success"), noRerun: true, verdict: core.ResultPassed, wantResult: core.ResultPassed},
		{name: "passed, and a newer attempt passes meanwhile", checkRuns: checkRun("completed", "success"), noRerun: true, meanwhile: core.ResultPassed, wantRerun: true, wantResult: core.ResultPassed},
		{name: "a status that announces nothing", checkRuns: checkRun("in_progress", ""), status: "SHA"},
		{name: "passed while the run goes on", checkRuns: checkRun("completed", "success"), run: "in_progress", status: "SHA"},
		{name: "a status on a commit that is not in the queue", checkRuns: checkRun("completed", "success"), status: strings.Repeat("1", 40)},
		{name: "origin does not answer", checkRuns: checkRun("completed", "success"), unreachable: true, wantCode: core.ExitViolation, told: 1},
		{name: "cannot be read", status: "SHA", wantCode: core.ExitViolation},
		{name: "the commit names no external check", config: "schema_version: 1\n", checkRuns: checkRun("completed", "success"), status: "SHA", wantCode: core.ExitViolation},
	} {
		t.Run(tc.name, func(t *testing.T) {
			// The working tree is the default branch. It does not know the check that the commit in the queue brings.
			t.Parallel()
			r := newSubmittedRepo(t, gh, "1-%s")
			main := headOf(t, r.dir)
			writeFile(t, filepath.Join(r.dir, ".tbd/config.yaml"), core.FirstNonEmpty(tc.config, externalCheckConfig), 0o644)
			runGitOut(t, r.dir, "commit", "-am", "ci: an external check #2")
			r.verified = headOf(t, r.dir)
			runGitOut(t, r.bare, "branch", "--delete", "--force", r.branch)
			r.branch = "queue/" + core.SubmissionName(1, r.verified)
			runGitOut(t, r.dir, "push", "--quiet", "origin", "HEAD:refs/heads/"+r.branch)
			runGitOut(t, r.dir, "checkout", "--quiet", "--detach", main)
			r.updateLine(t, func(l core.Line) core.Line {
				l.Changes = []core.LineChange{{Number: 1, Patch: "one", SHA: r.verified, Base: r.base, Result: tc.verdict}}
				return l
			})
			if tc.withdrawn {
				runGitOut(t, r.dir, "push", "--quiet", "origin", "--delete", "refs/heads/"+r.branch)
				runGitOut(t, r.dir, "update-ref", "refs/remotes/origin/"+r.branch, r.verified) // withdrawn after the checkout
			}
			if tc.unreachable {
				runGitOut(t, r.dir, "remote", "set-url", "origin", filepath.Join(r.dir, "nowhere"))
			}
			r.setRun(t, core.FirstNonEmpty(tc.run, "completed"), "failure")
			writeFile(t, r.jobs, landJobs(rejectWaits), 0o600)
			if tc.noRerun {
				writeFile(t, filepath.Join(filepath.Dir(r.calls), "no-rerun"), r.bare, 0o600)
			}
			if tc.meanwhile != "" {
				before := r.remoteRef(t, testLineRef)
				r.updateLine(t, func(l core.Line) core.Line { return l.Report(1, r.verified, tc.meanwhile) })
				runGitOut(t, r.bare, "update-ref", "refs/tbd/meanwhile", testLineRef)
				runGitOut(t, r.bare, "update-ref", testLineRef, before)
			}
			if tc.checkRuns != "" {
				writeFile(t, r.checkRuns, tc.checkRuns, 0o600)
			}
			name, event := "workflow_run", `{"workflow_run":{"id":7,"run_attempt":1}}`
			if tc.status != "" {
				name, event = "status", fmt.Sprintf(`{"sha":%q}`, strings.ReplaceAll(tc.status, "SHA", r.verified))
			}
			r.setEvent(t, name, event)
			code, out, errOut := r.tbd(t, "approve-requeue")
			if code != tc.wantCode {
				t.Errorf("exit = %d, want %d\nout=%s\nerr=%s", code, tc.wantCode, out, errOut)
			}
			if got := r.called(t, "/rerun-failed-jobs"); got != tc.wantRerun {
				t.Errorf("the run started again = %v, want %v\n%s", got, tc.wantRerun, out)
			}
			if posted := r.bodies(t); strings.Count(posted, "`gh run rerun 7 --failed`") != tc.told || r.called(t, "/commits/"+r.verified+"/comments\n") != (tc.told > 0) {
				t.Errorf("posted %s, want the command %d times", posted, tc.told)
			}
			if tc.withdrawn {
				return
			}
			state, err := readLine(r.dir, "queue/")
			if err == nil && (len(state.line.Changes) != 1 || state.line.Changes[0].Result != tc.wantResult) {
				t.Errorf("the line says %+v, want the result %q", state.line.Changes, tc.wantResult)
			}
		})
	}
}
