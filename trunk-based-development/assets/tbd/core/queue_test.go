package core

import (
	"slices"
	"strings"
	"testing"
)

func TestEvalCalledChecks(t *testing.T) {
	for _, tc := range []struct {
		build, result          string
		wantJudged, wantPassed bool
	}{
		{"true", "success", true, true},
		{"true", "failure", true, false},
		{"true", "cancelled", false, false},
		{"", "success", true, true},
		{"", "skipped", false, false},
		{"false", "skipped", true, true},
	} {
		got := EvalCalledChecks(tc.build, []string{tc.result})
		if got.Judged != tc.wantJudged || got.Passed != tc.wantPassed {
			t.Errorf("build %q, %s: got %+v", tc.build, tc.result, got)
		}
		if named := strings.Contains(got.Lines[0], "build=なし"); named != (tc.build == "") {
			t.Errorf("build %q is reported as %q", tc.build, got.Lines[0])
		}
	}
}

func TestValidateExternalCheckArgs(t *testing.T) {
	for _, tc := range []struct {
		name                 string
		app                  int64
		check                string
		minutes, pollSeconds int
		wantOK               bool
	}{
		{"no waiting at all", 1, "ci", 0, 0, true},
		{"no app", 0, "ci", 5, 10, false},
		{"no name", 1, " ", 5, 10, false},
		{"minutes below zero", 1, "ci", -1, 10, false},
		{"poll seconds below zero", 1, "ci", 5, -1, false},
	} {
		if err := ValidateExternalCheckArgs(tc.app, tc.check, tc.minutes, tc.pollSeconds); (err == nil) != tc.wantOK {
			t.Errorf("%s: got %v", tc.name, err)
		}
	}
}

func TestOnlyTheNewestRunOfTheAppCounts(t *testing.T) {
	const app = 99
	pass := CheckRun{ID: 5, AppID: app, Status: "completed", Conclusion: "success"}
	for _, tc := range []struct {
		name     string
		runs     []CheckRun
		wantCode int
		wantDone bool
	}{
		{"another app's success", []CheckRun{{ID: 9, AppID: 1, Status: "completed", Conclusion: "success"}}, 0, false},
		{"another app's newer failure", []CheckRun{pass, {ID: 9, AppID: 1, Status: "completed", Conclusion: "failure"}}, ExitOK, true},
		{"an older failure after it", []CheckRun{pass, {ID: 4, AppID: app, Status: "completed", Conclusion: "failure"}}, ExitOK, true},
		{"a newer failure", []CheckRun{pass, {ID: 6, AppID: app, Status: "completed", Conclusion: "failure"}}, ExitViolation, true},
	} {
		if got := EvalExternalCheck(app, "ci", tc.runs); got.Done != tc.wantDone || got.ExitCode != tc.wantCode {
			t.Errorf("%s: got %+v", tc.name, got)
		}
	}
}

func TestVerifyJobID(t *testing.T) {
	other, verify := WorkflowJob{ID: 1, Name: "queue-build"}, WorkflowJob{ID: 2, Name: VerifyCheckContext}
	for _, jobs := range [][]WorkflowJob{{other, verify}, {verify, other}} {
		if got := VerifyJobID(jobs); got != 2 {
			t.Errorf("%v: got job %d, want 2", jobs, got)
		}
	}
	if got := VerifyJobID([]WorkflowJob{other}); got != 0 {
		t.Errorf("without the job: got %d, want 0", got)
	}
}

func TestAStepBelongsToItsJob(t *testing.T) {
	step := func(conclusion string) []JobStep { return []JobStep{{Name: "Verdict", Conclusion: conclusion}} }
	run := FailedRun{Jobs: []WorkflowJob{{Name: "a", Steps: step("failure")}, {Name: "b"}, {Name: "c", Steps: step("success")}}}
	for job, want := range map[string]string{"a": "failure", "b": "", "c": "success", "d": ""} {
		if got := run.stepOf(job, "Verdict"); got != want {
			t.Errorf("job %s: got %q, want %q", job, got, want)
		}
	}
}

func TestStripJobLogPrefix(t *testing.T) {
	for raw, want := range map[string]string{
		"2026-12-23T04:51:44.1234567Z ok  \ttbd": "ok  \ttbd",
		"\xef\xbb\xbf2026-12-23T04:51:44Z x":     "x",
		"no time in front of this line":          "no time in front of this line",
		"T-1 short":                              "T-1 short",
		"T-1 is exactly 20 ab":                   "T-1 is exactly 20 ab", // as long as a time with nothing behind it
		"The-longest-word-without-any-space":     "The-longest-word-without-any-space",
	} {
		if got := StripJobLogPrefix(raw); got != want+"\n" {
			t.Errorf("%q: got %q", raw, got)
		}
	}
}

func TestReasonsBelongToTheirCommit(t *testing.T) {
	const reasons = "aaaaaaa approval-size\nbbbbbbb approval-quarantine\naaaaaaa\n"
	if got := ReasonsForSHA(reasons, "aaaaaaa"); got != "TBD-APPROVAL-REASON aaaaaaa approval-size" {
		t.Errorf("got %q", got)
	}
}

func TestOnlyACompletedRunHasAConclusion(t *testing.T) {
	for _, conclusion := range []string{"success", "failure", "cancelled"} {
		if got := ClassifyApproveRun("in_progress", conclusion); got != ApproveRunPending {
			t.Errorf("a run in progress with %s: got %v", conclusion, got)
		}
	}
	if got := ClassifyApproveRun("completed", "skipped"); got != ApproveRunPending {
		t.Errorf("a skipped run: got %v", got)
	}
}

func TestIsFinalPolicyVerdict(t *testing.T) {
	for code, want := range map[int]bool{ExitOK: false, ExitViolation: true, ExitAwaiting: true, ExitNoResult: false} {
		if got := IsFinalPolicyVerdict(code); got != want {
			t.Errorf("exit %d: got %v", code, got)
		}
	}
}

func TestTwoCommitsMakeARange(t *testing.T) {
	for _, tc := range []struct{ args, want []string }{
		{[]string{"a", "b"}, []string{"a..b"}},
		{[]string{"a"}, []string{"a"}},
		{[]string{"a..b", "c"}, []string{"a..b", "c"}},
		{[]string{"a", "b..c"}, []string{"a", "b..c"}},
		{[]string{"--not", "a"}, []string{"--not", "a"}},
		{[]string{"a", "--all"}, []string{"a", "--all"}},
		{[]string{"a", "b", "c"}, []string{"a", "b", "c"}},
	} {
		if got, _, ok := ParseCheckCommitsArgs(tc.args, false); !ok || !slices.Equal(got, tc.want) {
			t.Errorf("%q: got %q, %v", tc.args, got, ok)
		}
	}
}

func TestAMergeNeedsNoApprovalOfItsOwn(t *testing.T) {
	for parents, want := range map[int]bool{1: true, 2: false} {
		if got := NeedsApprovalCheck(CommitRecord{Parents: make([]string, parents)}); got != want {
			t.Errorf("%d parents: got %v", parents, got)
		}
	}
}
