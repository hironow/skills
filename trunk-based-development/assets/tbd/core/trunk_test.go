package core

import (
	"slices"
	"strings"
	"testing"
	"time"
)

var auditTime = time.Date(2026, 12, 23, 12, 0, 0, 0, time.UTC)

func ago(d time.Duration) string { return auditTime.Add(-d).Format(time.RFC3339) }

func TestPendingRevertsLeavesOutWhatIsAlreadyReverted(t *testing.T) {
	got := PendingReverts([]string{"aaaaaaa", "bbbbbbb"}, "Revert x\n\nThis reverts commit aaaaaaa.\n")
	if !slices.Equal(got, []string{"bbbbbbb"}) {
		t.Errorf("got %q", got)
	}
}

func TestShouldAutoRevert(t *testing.T) {
	for _, tc := range []struct {
		name, author, subject string
		on, want              bool
	}{
		{"a person's commit", "a@example.com", "feat: x", true, true},
		{"switched off", "a@example.com", "feat: x", false, false},
		{"a person's revert", "a@example.com", "Revert x", true, true},
		{"another commit of the bot", BotUserEmail, "chore: x", true, true},
		{"the bot's own revert", BotUserEmail, "Revert x", true, false},
	} {
		if got, why := ShouldAutoRevert("main", "main", tc.on, tc.author, tc.subject); got != tc.want || (why == "") != tc.want {
			t.Errorf("%s: got %v, %q", tc.name, got, why)
		}
	}
}

func TestAReleaseBranchMayLiveForADayAtLeast(t *testing.T) {
	for raw, want := range map[string]int64{"1": 1, "0": 90, "x": 90} {
		if got := ParseReleaseMaxAgeDays(raw); got != want {
			t.Errorf("%q: got %d, want %d", raw, got, want)
		}
	}
}

func TestAnAuditFindingNeedsMoreThanTheLimit(t *testing.T) {
	cfg := &Config{QueuePrefix: "queue/", ReleasePrefix: "release/"}
	const day = 86400
	for _, tc := range []struct {
		name string
		in   AuditBranchInput
		want bool
	}{
		{"a queue entry of 60 minutes", AuditBranchInput{Name: "queue/a", NowUnix: 60 * 60}, false},
		{"a queue entry of 61 minutes", AuditBranchInput{Name: "queue/a", NowUnix: 61 * 60}, true},
		{"a release branch of 90 days", AuditBranchInput{Name: "release/1", NowUnix: 90 * day, HasMergeBase: true, ReleaseMaxAge: 90}, false},
		{"the branch that keeps the line", AuditBranchInput{Name: "queue/line", NowUnix: 91 * day}, false},
		{"a release branch of 91 days", AuditBranchInput{Name: "release/1", NowUnix: 91 * day, HasMergeBase: true, ReleaseMaxAge: 90}, true},
		{"a release branch without a common commit", AuditBranchInput{Name: "release/1", NowUnix: 91 * day, ReleaseMaxAge: 90}, false},
	} {
		if msg, got := ClassifyAuditBranch(cfg, tc.in); got != tc.want {
			t.Errorf("%s: got %v, %q", tc.name, got, msg)
		}
	}
	for _, tc := range []struct {
		created string
		want    int
	}{{ago(10 * time.Minute), 0}, {ago(11 * time.Minute), 1}, {"not a time", 0}} {
		if got := OpenRedFindings([]RedIssueRecord{{Number: 1, CreatedAt: tc.created}}, auditTime); len(got) != tc.want {
			t.Errorf("a trunk red since %s: got %q", tc.created, got)
		}
	}
	for labeled, want := range map[string]bool{ago(24 * time.Hour): false, ago(25 * time.Hour): true, "": false} {
		if got := IsStaleInProgress(labeled, auditTime); got != want {
			t.Errorf("in progress since %q: got %v", labeled, got)
		}
	}
}

func TestTheWeekIncludesItsFirstMoment(t *testing.T) {
	const week = 7 * 24 * time.Hour
	weekAgo := auditTime.Add(-week)
	reds := []RedIssueRecord{
		{CreatedAt: ago(week), ClosedAt: ago(week - 10*time.Minute)},
		{CreatedAt: ago(week + time.Second), ClosedAt: ago(week)},
		{CreatedAt: "not a time", ClosedAt: ago(time.Hour)},
		{CreatedAt: ago(time.Hour)},
		{CreatedAt: ago(time.Hour), ClosedAt: ago(2 * time.Hour)},
	}
	if count, minutes := SummarizeRedIssues(reds, weekAgo); count != 3 || minutes != 10 {
		t.Errorf("got %d red issues and %d minutes, want 3 and 10", count, minutes)
	}
	bodies := RecentClosedAuditBodies([]ClosedIssueBody{
		{ClosedAt: ago(week), Body: "first"}, {ClosedAt: ago(week + time.Second), Body: "too old"}, {ClosedAt: "", Body: "open"},
	}, weekAgo)
	if !slices.Equal(bodies, []string{"first"}) {
		t.Errorf("got %q", bodies)
	}
}

func TestParseQueueRunDurationsSkipsRunsItCannotMeasure(t *testing.T) {
	got := ParseQueueRunDurations([]RunTimestamps{
		{Conclusion: "success", CreatedAt: ago(time.Minute), UpdatedAt: ago(0)},
		{Conclusion: "success", CreatedAt: ago(0), UpdatedAt: ago(0)},
		{Conclusion: "success", CreatedAt: ago(0), UpdatedAt: ago(time.Minute)},
		{Conclusion: "success", CreatedAt: "", UpdatedAt: ago(0)},
		{Conclusion: "success", CreatedAt: ago(time.Minute), UpdatedAt: ""},
		{Conclusion: "cancelled", CreatedAt: ago(time.Minute), UpdatedAt: ago(0)},
	})
	if !slices.Equal(got, []int64{60, 0}) {
		t.Errorf("got %v, want [60 0]", got)
	}
}

func TestInProgressLabeledAtReadsOnlyThatLabel(t *testing.T) {
	got := InProgressLabeledAt([]IssueEventRecord{
		{Event: "labeled", LabelName: "in-progress", CreatedAt: "first"},
		{Event: "labeled", LabelName: "in-progress", CreatedAt: "last"},
		{Event: "unlabeled", LabelName: "in-progress", CreatedAt: "removed"},
		{Event: "labeled", LabelName: "bug", CreatedAt: "another label"},
	})
	if got != "last" {
		t.Errorf("got %q, want the last time", got)
	}
}

func TestSummarizeAuditGitMetricsCountsTrailersOnly(t *testing.T) {
	if got, _, _ := SummarizeAuditGitMetrics("Assisted-by: a\ntext\nIt was Assisted-by: b\n", ""); got != 1 {
		t.Errorf("got %d commits of agents, want 1", got)
	}
}

func TestPlanAuditIssueSyncWritesOnlyWhatChanged(t *testing.T) {
	const metrics = auditMetricsHeading + "\n- ok"
	finding, another := []string{"- [ ] x"}, []string{"- [ ] y"}
	now := PlanAuditIssueSync(false, "", "", "2026-12-23", metrics, finding)
	for _, tc := range []struct {
		name                   string
		today                  string
		report                 []string
		wantPatch, wantComment bool
	}{
		{"nothing changed", "2026-12-23", finding, false, false},
		{"another day", "2026-12-24", finding, true, false},
		{"another finding", "2026-12-23", another, true, true},
	} {
		got := PlanAuditIssueSync(true, now.Title, now.Body, tc.today, metrics, tc.report)
		if got.Patch != tc.wantPatch || got.AddComment != tc.wantComment || strings.Contains(got.Comment, "1 件") != tc.wantComment {
			t.Errorf("%s: got %+v", tc.name, got)
		}
	}
}

func TestNewestGreen(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name            string
		commits, passed []string
		want            string
	}{
		{"nobody landed after it", nil, []string{"green"}, "green"},
		{"none of them passed", []string{"1", "2"}, []string{"green", "0"}, "green"},
		{"the first one passed", []string{"1", "2"}, []string{"1"}, "1"},
		{"two of them passed", []string{"1", "2", "3"}, []string{"1", "2"}, "2"},
	} {
		if got := NewestGreen("green", tc.commits, tc.passed); got != tc.want {
			t.Errorf("%s: got %q, want %q", tc.name, got, tc.want)
		}
	}
}

func TestDecideRevertBaseWithoutAGreenCommit(t *testing.T) {
	for _, tc := range []struct {
		name, before, green string
		hasGreen            bool
		wantBase            string
	}{
		{"last-green is not there", "1111111", "2222222", false, "1111111"},
		{"last-green is empty", "1111111", "", true, "1111111"},
		{"the first push", ZeroSHA, "2222222", true, "2222222"},
	} {
		if base, why, ok := DecideRevertBase(tc.before, tc.green, tc.hasGreen, false, false); !ok || base != tc.wantBase {
			t.Errorf("%s: got %q, %q, %v", tc.name, base, why, ok)
		}
	}
}
