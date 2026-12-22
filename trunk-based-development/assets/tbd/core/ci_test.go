package core

import (
	"slices"
	"strings"
	"testing"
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

func TestIsAwaitingOnlyAndLandClassify(t *testing.T) {
	jobs := []WorkflowJob{{
		Name: RejectJobName,
		Steps: []JobStep{
			{Name: AskStepName, Conclusion: "success"},
			{Name: NoResultStepName, Conclusion: "skipped"},
		},
	}}
	if !IsAwaitingOnly(jobs) {
		t.Fatal("expected awaiting only")
	}
	jobs[0].Steps[1].Conclusion = "success"
	if IsAwaitingOnly(jobs) {
		t.Fatal("expected not awaiting only when no-result ran")
	}
}

func TestClassifyLandFailure(t *testing.T) {
	logged := func(text string) FailedRun { return FailedRun{Logs: []JobLog{{Job: "queue-build", Text: text}}} }
	rejected := func(step string) []WorkflowJob {
		return []WorkflowJob{{Name: RejectJobName, Steps: []JobStep{{Name: step, Conclusion: "success"}}}}
	}
	unread := []string{"queue-build: HTTP 404"}

	for _, tc := range []struct {
		name                 string
		failed               FailedRun
		conclusion           string
		queueExists, onTrunk bool
		want                 LandOutcome
	}{
		{"awaiting in the log", logged("TBD-AWAITING-APPROVAL"), "failure", true, false, LandAwaiting},
		{"awaiting in the steps, log unread", FailedRun{Jobs: rejected(AskStepName), Unread: unread}, "failure", true, false, LandAwaiting},
		{"stale", logged("TBD-STALE"), "failure", false, false, LandStale},
		{"still queued, log read", logged("boom"), "failure", true, false, LandNoResult},
		{"still queued, no result in the steps, log unread", FailedRun{Jobs: rejected(NoResultStepName), Unread: unread}, "failure", true, false, LandNoResult},
		{"still queued, cancelled, log unread", FailedRun{Unread: unread}, "cancelled", true, false, LandNoResult},
		{"still queued, log unread", FailedRun{Unread: unread}, "failure", true, false, LandUnread},
		{"landed, log unread", FailedRun{Unread: unread}, "failure", false, true, LandPostWarn},
		{"landed, log read", logged("boom"), "failure", false, true, LandPostWarn},
		{"dropped, log unread", FailedRun{Unread: unread}, "failure", false, false, LandUnread},
		{"dropped, cancelled, log unread", FailedRun{Unread: unread}, "cancelled", false, false, LandUnread},
		{"dropped, log read", logged("boom"), "failure", false, false, LandFailed},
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
