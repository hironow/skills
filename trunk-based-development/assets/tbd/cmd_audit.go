package main

import (
	"fmt"
	"io"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/hironow/skills/trunk-based-development/assets/tbd/core"
)

func runAudit(args []string, stdout, stderr io.Writer) int {
	if len(args) != 0 {
		fmt.Fprintln(stderr, "usage: tbd audit")
		return core.ExitConfigError
	}
	root, err := currentRepoRoot()
	if err != nil {
		fmt.Fprintf(stderr, "tbd audit: %v\n", err)
		return core.ExitConfigError
	}
	cfg, err := loadConfig(root)
	if err != nil {
		fmt.Fprintf(stderr, "tbd audit: %v\n", err)
		return core.ExitConfigError
	}
	slug, err := resolveRepoSlug(root)
	if err != nil {
		fmt.Fprintf(stderr, "tbd audit: %v\n", err)
		return core.ExitConfigError
	}
	if _, err := gitRun(gitFetchTimeout, root, "fetch", "--quiet", "--tags", "--force", "origin", "+refs/heads/*:refs/remotes/origin/*"); err != nil {
		fmt.Fprintln(stderr, "tbd audit: fetch failed")
		return core.ExitConfigError
	}

	releaseMaxAge := core.ParseReleaseMaxAgeDays(os.Getenv("RELEASE_MAX_AGE_DAYS"))
	now := time.Now().UTC()
	today := now.Format("2006-01-02")
	todayDays, _ := core.ParseDateDays(today)
	weekAgo := now.AddDate(0, 0, -7)
	trunk := "origin/" + cfg.Trunk
	gh := newGHClient()

	var report []string
	add := func(s string) { report = append(report, s) }
	addHuman := func(id, s string) { report = append(report, core.FormatAuditHuman(id, s)) }

	auditBranches(root, cfg, trunk, now.Unix(), releaseMaxAge, add)
	auditOpenPRs(gh, slug, addHuman)
	auditFlagsAndQuarantine(root, cfg, todayDays, add)
	auditInProgressIssues(root, gh, slug, trunk, now, add)
	auditOpenRedAndFlaky(gh, slug, now, add)
	auditExceptionTrailers(root, gh, slug, trunk, weekAgo, add)

	median, hasMedian, runsOK := auditQueueMedian(gh, slug, weekAgo)
	if msg, ok := core.QueueMedianFinding(median, hasMedian); ok {
		add(msg)
	}

	metrics := buildAuditMetrics(root, gh, slug, trunk, weekAgo, median, hasMedian, runsOK)
	_ = writeGitHubStepSummary(metrics)
	fmt.Fprintln(stdout, metrics)

	syncAuditIssue(gh, slug, today, metrics, report, stdout)
	return core.ExitOK
}

func auditOpenPRs(gh *ghClient, slug string, addHuman func(string, string)) {
	prs, err := gh.listOpenPRs(slug)
	if err != nil {
		return
	}
	for _, pr := range prs {
		addHuman("audit-open-pr", fmt.Sprintf("- [ ] open な PR #%d %s → trunk 直コミットに切り替えて閉じる", pr.Number, pr.Title))
	}
}

func auditOpenRedAndFlaky(gh *ghClient, slug string, now time.Time, add func(string)) {
	reds, redsErr := gh.listIssues(slug, "trunk-red", "open")
	flakies, flakyErr := gh.listIssues(slug, "flaky-test", "open")
	if redsErr == nil {
		recs := make([]core.RedIssueRecord, len(reds))
		for i, it := range reds {
			recs[i] = core.RedIssueRecord{Number: it.Number, CreatedAt: it.CreatedAt, ClosedAt: it.ClosedAt}
		}
		for _, msg := range core.OpenRedFindings(recs, now) {
			add(msg)
		}
	}
	if flakyErr == nil {
		for _, it := range flakies {
			add(fmt.Sprintf("- [ ] 不安定なテストの報告が未対応（#%d）→ 直すか期限付きで隔離する", it.Number))
		}
	}
}

func auditQueueMedian(gh *ghClient, slug string, weekAgo time.Time) (int64, bool, bool) {
	q := url.Values{}
	q.Set("created", ">="+weekAgo.Format("2006-01-02"))
	q.Set("per_page", "100")
	runs, err := gh.listWorkflowRuns(slug, "tbd-queue.yaml", q)
	if err != nil {
		return 0, false, false
	}
	recs := make([]core.RunTimestamps, len(runs))
	for i, r := range runs {
		recs[i] = core.RunTimestamps{Conclusion: r.Conclusion, CreatedAt: r.CreatedAt, UpdatedAt: r.UpdatedAt}
	}
	median, hasMedian := core.MedianInt64(core.ParseQueueRunDurations(recs))
	return median, hasMedian, true
}

func syncAuditIssue(gh *ghClient, slug, today, metrics string, report []string, stdout io.Writer) {
	_ = gh.ensureLabel(slug, core.LabelSpec{Name: "tbd-audit", Color: "FBCA04", Description: "TBD 監査"})
	openAudits, _ := gh.listIssues(slug, "tbd-audit", "open")
	openExists := len(openAudits) > 0
	var existing ghIssue
	if openExists {
		existing = openAudits[0]
	}
	plan := core.PlanAuditIssueSync(openExists, existing.Title, existing.Body, today, metrics, report)
	switch plan.Action {
	case core.AuditSyncClose:
		_, _ = gh.createIssueComment(slug, existing.Number, plan.Comment)
		_ = gh.patchIssue(slug, existing.Number, map[string]any{"state": "closed"})
		fmt.Fprintln(stdout, "✓ TBD audit: no findings")
		return
	case core.AuditSyncNone:
		fmt.Fprintln(stdout, "✓ TBD audit: no findings")
		return
	case core.AuditSyncCreate:
		_, _ = gh.createIssue(slug, plan.Title, plan.Body, []string{"tbd-audit"}, nil)
	case core.AuditSyncUpdate:
		if plan.Patch {
			_ = gh.patchIssue(slug, existing.Number, map[string]any{"title": plan.Title, "body": plan.Body})
		}
		if plan.AddComment {
			_, _ = gh.createIssueComment(slug, existing.Number, plan.Comment)
		}
	}
	for _, line := range report {
		fmt.Fprintln(stdout, line)
	}
}

func auditBranches(root string, cfg *core.Config, trunk string, nowUnix, releaseMaxAge int64, add func(string)) {
	res, err := gitRun(defaultCmdTimeout, root, "for-each-ref", "--format=%(refname:lstrip=3)", "refs/remotes/origin")
	if err != nil {
		return
	}
	var inputs []core.AuditBranchInput
	for _, b := range core.FilterAuditBranchNames(string(res.stdout), cfg.Trunk) {
		ts, err := gitCommitTimestamp(root, "origin/"+b)
		if err != nil {
			continue
		}
		in := core.AuditBranchInput{Name: b, NowUnix: nowUnix, CommitTS: ts, ReleaseMaxAge: releaseMaxAge}
		if strings.HasPrefix(b, cfg.ReleasePrefix) {
			if mbRes, err := gitRun(defaultCmdTimeout, root, "merge-base", "origin/"+b, trunk); err == nil {
				if mbTS, err := gitCommitTimestamp(root, strings.TrimSpace(string(mbRes.stdout))); err == nil {
					in.HasMergeBase = true
					in.MergeBaseTS = mbTS
				}
			}
		} else if !strings.HasPrefix(b, cfg.QueuePrefix) {
			crRes, _ := gitRun(defaultCmdTimeout, root, "log", "-1", "--format=%cr", "origin/"+b)
			in.RelativeAge = string(crRes.stdout)
		}
		inputs = append(inputs, in)
	}
	for _, in := range inputs {
		if msg, ok := core.ClassifyAuditBranch(cfg, in); ok {
			add(msg)
		}
	}
}

func auditFlagsAndQuarantine(root string, cfg *core.Config, todayDays int, add func(string)) {
	flagsRaw, flagsErr := os.ReadFile(filepath.Join(root, ".tbd", "flags"))               //nolint:gosec // G304: fixed repo-relative path
	qRaw, qErr := os.ReadFile(filepath.Join(root, filepath.FromSlash(quarantineRelPath))) //nolint:gosec // G304: fixed repo-relative path
	for _, msg := range core.AuditFlagsAndQuarantine(flagsRaw, flagsErr == nil, qRaw, qErr == nil, todayDays, cfg.Limits.ReleaseFlagMaxDays) {
		add(msg)
	}
}

func auditInProgressIssues(root string, gh *ghClient, slug, trunk string, now time.Time, add func(string)) {
	issues, err := gh.listIssues(slug, "in-progress", "open")
	if err != nil {
		return
	}
	for _, it := range issues {
		events, err := gh.issueEvents(slug, it.Number)
		if err != nil {
			continue
		}
		recs := make([]core.IssueEventRecord, len(events))
		for i, ev := range events {
			recs[i] = core.IssueEventRecord{Event: ev.Event, LabelName: ev.Label.Name, CreatedAt: ev.CreatedAt}
		}
		if !core.IsStaleInProgress(core.InProgressLabeledAt(recs), now) {
			continue
		}
		pattern := fmt.Sprintf("#%d([^0-9]|$)", it.Number)
		res, _ := gitRun(defaultCmdTimeout, root, "log", trunk, "--since=24 hours ago", "-E", "--grep="+pattern, "--format=%h")
		if strings.TrimSpace(string(res.stdout)) == "" {
			logins := make([]string, len(it.Assignees))
			for i, a := range it.Assignees {
				logins[i] = a.Login
			}
			add(core.FormatStaleInProgress(it.Number, logins))
		}
	}
}

func auditExceptionTrailers(root string, gh *ghClient, slug, trunk string, weekAgo time.Time, add func(string)) {
	closed, closedErr := gh.listIssues(slug, "tbd-audit", "closed")
	res, err := gitRun(defaultCmdTimeout, root, "log", trunk, "--since=7 days ago", "-E", "--grep=^TBD-(Large|Test)-Change:", "--format=%H %h %s（%an）")
	if err != nil {
		return
	}
	var closedRecs []core.ClosedIssueBody
	if closedErr == nil {
		closedRecs = make([]core.ClosedIssueBody, len(closed))
		for i, it := range closed {
			closedRecs[i] = core.ClosedIssueBody{ClosedAt: it.ClosedAt, Body: it.Body}
		}
	}
	checked := core.ExtractAuditCheckedSHAs(core.RecentClosedAuditBodies(closedRecs, weekAgo))
	for _, msg := range core.FilterExceptionTrailerLines(string(res.stdout), checked) {
		add(msg)
	}
}

func buildAuditMetrics(root string, gh *ghClient, slug, trunk string, weekAgo time.Time, median int64, hasMedian, runsOK bool) string {
	landed := 0
	if res, err := gitRun(defaultCmdTimeout, root, "rev-list", "--count", "--no-merges", "--since=7 days ago", trunk); err == nil {
		landed, _ = strconv.Atoi(strings.TrimSpace(string(res.stdout)))
	}
	bodiesRes, bodiesErr := gitRun(defaultCmdTimeout, root, "log", trunk, "--since=7 days ago", "--no-merges", "--format=%B")
	subjRes, subjErr := gitRun(defaultCmdTimeout, root, "log", trunk, "--since=7 days ago", "--format=%s")
	reds, redsErr := gh.listIssues(slug, "trunk-red", "all")
	var bodiesLog, subjLog string
	if bodiesErr == nil {
		bodiesLog = string(bodiesRes.stdout)
	}
	if subjErr == nil {
		subjLog = string(subjRes.stdout)
	}
	assisted, reverts, autoReverts := core.SummarizeAuditGitMetrics(bodiesLog, subjLog)
	redCount, redOK := 0, redsErr == nil
	var redMinutes int64
	if redOK {
		recs := make([]core.RedIssueRecord, len(reds))
		for i, it := range reds {
			recs[i] = core.RedIssueRecord{Number: it.Number, CreatedAt: it.CreatedAt, ClosedAt: it.ClosedAt}
		}
		redCount, redMinutes = core.SummarizeRedIssues(recs, weekAgo)
	}
	return core.FormatAuditMetrics(landed, assisted, reverts, autoReverts, redCount, redMinutes, redOK, median, hasMedian, runsOK)
}
