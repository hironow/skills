package core

import (
	"slices"
	"strings"
	"testing"
	"time"
)

func TestCalledChecksAndExternalCheck(t *testing.T) {
	if res := EvalCalledChecks("false", []string{"skipped", "success"}); !res.Judged || !res.Passed {
		t.Fatalf("expected skipped ok when build=false: %+v", res)
	}
	if res := EvalCalledChecks("true", []string{"skipped"}); res.Judged || res.Passed {
		t.Fatalf("expected skipped unjudged when build=true: %+v", res)
	}
	if res := EvalCalledChecks("true", []string{"failure"}); !res.Judged || res.Passed {
		t.Fatalf("expected failure judged=true passed=false: %+v", res)
	}

	if err := ValidateExternalCheckArgs(GitHubActionsAppID, "ci", 5, 10); err == nil {
		t.Fatal("expected GitHub Actions app ID 15368 to be rejected")
	}
	runs := []CheckRun{
		{ID: 1, AppID: 99, Status: "completed", Conclusion: "failure"},
		{ID: 2, AppID: 15368, Status: "completed", Conclusion: "success"},
		{ID: 3, AppID: 99, Status: "completed", Conclusion: "success"},
	}
	if res := EvalExternalCheck(99, "ci", runs); !res.Done || !res.Judged || res.ExitCode != ExitOK {
		t.Fatalf("expected newest app 99 run (id 3) to pass: %+v", res)
	}
}

func TestReasonToWait(t *testing.T) {
	for _, tc := range []struct {
		name                       string
		noResult, ask, waitForPart string
		want                       WaitReason
	}{
		{"asked for an approval", "skipped", "success", "skipped", WaitsForApproval},
		{"asked for an approval, from a workflow without the external check", "skipped", "success", "", WaitsForApproval},
		{"the external check has not ended", "skipped", "skipped", "success", WaitsForResult},
		{"no result", "success", "skipped", "skipped", WaitsForNothing},
		{"no result from one part, and asked", "success", "success", "skipped", WaitsForNothing},
		{"rejected", "skipped", "skipped", "skipped", WaitsForNothing},
		{"the reject job did not run", "", "", "", WaitsForNothing},
	} {
		job := WorkflowJob{Name: RejectJobName, Steps: []JobStep{{NoResultStepName, tc.noResult}, {AskStepName, tc.ask}, {WaitStepName, tc.waitForPart}}}
		if got := ReasonToWait([]WorkflowJob{{Name: "build"}, job}); got != tc.want {
			t.Errorf("%s: got %v, want %v", tc.name, got, tc.want)
		}
	}
	land := WorkflowJob{Name: LandJobName, Steps: []JobStep{{FreezeStepName, "success"}}}
	if got := ReasonToWait([]WorkflowJob{{Name: "build"}, land}); got != WaitsForFreeze {
		t.Errorf("the freeze stopped the land job: got %v", got)
	}
	if got := ReasonToWait(nil); got != WaitsForNothing {
		t.Errorf("no jobs: got %v", got)
	}
}

func TestResultIsOverdue(t *testing.T) {
	now := time.Date(2026, 12, 23, 10, 0, 0, 0, time.UTC)
	for createdAt, want := range map[string]bool{
		"2026-12-23T09:01:00Z": false, "2026-12-23T09:00:00Z": true, "2026-12-23T08:00:00Z": true, "": true,
	} {
		if got := ResultIsOverdue(createdAt, 60, now); got != want {
			t.Errorf("created at %q: got %v, want %v", createdAt, got, want)
		}
	}
}

func TestClassifyLandFailure(t *testing.T) {
	logged := func(text string) FailedRun {
		return FailedRun{Logs: []JobLog{{Job: "queue-build", Text: "setup\n" + text + "\n##[error]Process completed with exit code 1.\ncleanup\n"}}}
	}
	// ran adds a reject job that ran the given steps and skipped the others.
	ran := func(f FailedRun, steps ...string) FailedRun {
		job := WorkflowJob{Name: RejectJobName}
		for _, name := range []string{NoResultStepName, AskStepName, WaitStepName} {
			conclusion := "skipped"
			if slices.Contains(steps, name) {
				conclusion = "success"
			}
			job.Steps = append(job.Steps, JobStep{Name: name, Conclusion: conclusion})
		}
		f.Jobs = []WorkflowJob{{Name: "queue-build"}, job}
		return f
	}
	brokenReject := func(f FailedRun) FailedRun {
		f = ran(f)
		f.Jobs[1].Steps = append([]JobStep{{Name: "Ensure gh", Conclusion: "failure"}}, f.Jobs[1].Steps...)
		return f
	}
	refused := func(f FailedRun) FailedRun {
		f.Jobs = []WorkflowJob{{Name: LandJobName, Steps: []JobStep{{FreezeStepName, "success"}}}}
		return f
	}
	lost := FailedRun{Logs: []JobLog{{Job: "queue-build", Text: "TBD-STALE: x\ncleanup\n"}}}
	unread := FailedRun{Unread: []string{"queue-build: HTTP 404"}}
	awaiting, stale, boom := logged("TBD-AWAITING-APPROVAL: x\nTBD-NEEDS-APPROVAL abc 2"), logged("TBD-STALE: x"), logged("boom")

	for _, tc := range []struct {
		name                 string
		failed               FailedRun
		conclusion           string
		queueExists, onTrunk bool
		want                 LandOutcome
	}{
		{"asked for approval", ran(awaiting, AskStepName), "failure", true, false, LandAwaiting},
		{"asked for approval, log unread", ran(unread, AskStepName), "failure", true, false, LandAwaiting},
		{"asked for approval, another part gave no result", ran(awaiting, NoResultStepName, AskStepName), "failure", true, false, LandAwaiting},
		{"awaiting, the reject job did not run", awaiting, "failure", true, false, LandAwaiting},
		{"no result", ran(boom, NoResultStepName), "failure", true, false, LandNoResult},
		{"no result, log unread", ran(unread, NoResultStepName), "failure", true, false, LandNoResult},
		{"no result, the queue looks empty", ran(boom, NoResultStepName), "failure", false, false, LandNoResult},
		{"no result, the reject job did not run", boom, "failure", true, false, LandNoResult},
		{"cancelled, log unread", unread, "cancelled", true, false, LandNoResult},
		{"waits for the external check", ran(boom, WaitStepName), "failure", true, false, LandWaitsForResult},
		{"waits for the external check, log unread", ran(unread, WaitStepName), "failure", true, false, LandWaitsForResult},
		{"refused by the freeze", refused(boom), "failure", true, false, LandFrozen},
		{"refused by the freeze, log unread", refused(unread), "failure", true, false, LandFrozen},
		{"dropped", ran(boom), "failure", false, false, LandFailed},
		{"dropped, the ref stayed", ran(boom), "failure", true, false, LandFailed},
		{"dropped, a test prints the stale marker", ran(logged("TBD-STALE: x\n--- FAIL: TestStale")), "failure", false, false, LandFailed},
		{"dropped, a test prints the awaiting marker", ran(awaiting), "failure", false, false, LandFailed},
		{"dropped as stale", ran(stale), "failure", false, false, LandStale},
		{"dropped as stale, the ref stayed", ran(stale), "failure", true, false, LandStale},
		{"awaiting, the reject job broke", brokenReject(awaiting), "failure", true, false, LandAwaiting},
		{"rejected, the reject job broke", brokenReject(boom), "failure", true, false, LandNoResult},
		{"no result, a lost test printed the stale marker", ran(lost, NoResultStepName), "failure", true, false, LandNoResult},
		{"dropped, log unread", ran(unread), "failure", true, false, LandUnread},
		{"stale in the land job", stale, "failure", false, false, LandStale},
		{"landed, log read", boom, "failure", false, true, LandPostWarn},
		{"landed, log unread, the ref stayed", unread, "failure", true, true, LandPostWarn},
		{"log unread, still queued", unread, "failure", true, false, LandUnread},
		{"log unread, no longer queued", unread, "failure", false, false, LandUnread},
		{"cancelled, log unread, no longer queued", unread, "cancelled", false, false, LandUnread},
		{"log read, no longer queued", boom, "failure", false, false, LandFailed},
	} {
		if got := ClassifyLandFailure(tc.failed, tc.conclusion, tc.queueExists, tc.onTrunk); got != tc.want {
			t.Errorf("%s: got %v, want %v", tc.name, got, tc.want)
		}
	}
}

func TestFailedStepLines(t *testing.T) {
	log := "setup\n--- FAIL: TestExample\n##[error]Process completed with exit code 1.\ncleanup\n"
	want := []string{"--- FAIL: TestExample", "##[error]Process completed with exit code 1."}
	if got := FailedStepLines(log, 2); !slices.Equal(got, want) {
		t.Errorf("got %q, want %q", got, want)
	}
	if got := FailedStepLines("a\nlost here\n", 1); !slices.Equal(got, []string{"lost here"}) {
		t.Errorf("without an error line got %q", got)
	}
}

func TestTrunkHelpers(t *testing.T) {
	if got := ExtractLastRedSHA([]string{"<!-- tbd-red-sha: abcdef1 -->", "<!-- tbd-red-sha: 1234567890 -->"}); got != "1234567890" {
		t.Fatalf("ExtractLastRedSHA = %q", got)
	}
	if got := ExtractCherryPickSource("fix\n\n(cherry picked from commit abcdef1234567)\n"); got != "abcdef1234567" {
		t.Fatalf("ExtractCherryPickSource = %q", got)
	}
	if med, ok := MedianInt64([]int64{300, 100, 200}); !ok || med != 200 {
		t.Fatalf("MedianInt64 = (%d, %v)", med, ok)
	}
	if ok, _ := ShouldAutoRevert("release/1.0", "main", true, "a@b", "fix"); ok {
		t.Fatal("expected release branch not to auto-revert")
	}
	if ok, _ := ShouldAutoRevert("main", "main", true, BotUserEmail, "Revert abc"); ok {
		t.Fatal("expected bot revert not to auto-revert again")
	}
}

func TestDriftEval(t *testing.T) {
	res := EvalDrift(DriftInput{
		LockValid:     true,
		LockVersion:   "0.1.0",
		BinaryVersion: "0.2.0",
		ExtraPaths:    []string{".tbd/bin/custom.sh", ".tbd/bin/stray.sh"},
		RepoFiles:     []string{".tbd/bin/custom.sh"},
	})
	if res.Problems != 2 || res.Fits != 1 {
		t.Fatalf("got problems=%d fits=%d items=%+v", res.Problems, res.Fits, res.Items)
	}
}

func TestAuditMetricsAndFindings(t *testing.T) {
	failed := FormatAuditMetrics(10, 3, 1, 1, 2, 15, true, 0, false, false)
	if !strings.Contains(failed, "trunk が赤: 2 回 / 合計 15 分") || !strings.Contains(failed, "queue の所要時間の中央値: 取得できず") {
		t.Fatalf("unexpected failed metrics:\n%s", failed)
	}
	empty := FormatAuditMetrics(10, 3, 1, 1, 0, 0, false, 0, false, true)
	if !strings.Contains(empty, "trunk が赤: 取得できず") || !strings.Contains(empty, "queue の所要時間の中央値: データなし") {
		t.Fatalf("unexpected empty metrics:\n%s", empty)
	}
	ok := FormatAuditMetrics(10, 3, 1, 1, 0, 0, true, 180, true, true)
	if !strings.Contains(ok, "queue の所要時間の中央値: 3 分") {
		t.Fatalf("unexpected ok metrics:\n%s", ok)
	}

	body := "## TBD 監査 2026-12-18\r\n\r\n- [ ] item 1\r\n- [ ] item 2\r\n\r\n### 直近 7 日の推移（test）\r\n- x: 1\r\n"
	if got := ExtractAuditFindings(body); got != "- [ ] item 1\n- [ ] item 2" {
		t.Fatalf("ExtractAuditFindings = %q", got)
	}
	if got := ExtractAuditFindings(""); got != "" {
		t.Fatalf("ExtractAuditFindings empty = %q", got)
	}
}

func TestClassifyLandPushFailure(t *testing.T) {
	for _, tc := range []struct {
		name            string
		output          string
		trunkIsAncestor bool
		want            LandPushFailure
	}{
		{"the trunk moved", "! [rejected] (fetch first)", false, LandPushOvertaken},
		{"the trunk moved and a check is missing", "Required status check", false, LandPushOvertaken},
		{"a required check has no result", `Required status check "tbd-verify" is expected.`, true, LandPushCheckNotPassed},
		{"a required check failed", `Required status check "tbd-verify" is failing.`, true, LandPushCheckNotPassed},
		{"another rule", "push declined due to repository rule violations", true, LandPushRefused},
	} {
		if got := ClassifyLandPushFailure(tc.output, tc.trunkIsAncestor); got != tc.want {
			t.Errorf("%s: got %d, want %d", tc.name, got, tc.want)
		}
	}
}
