package core

import (
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
)

const (
	patRedSHAMarker   = `tbd-red-sha: ([0-9a-f]{7,40})`
	patCherryPickFrom = `(?m)^\(cherry picked from commit ([0-9a-f]{7,40})\)$`
	patAuditChecked   = `例外トレーラー付き ([0-9a-f]{7,40})`
)

func ExtractLastRedSHA(texts []string) string {
	reRedSHAMarker := regexp.MustCompile(patRedSHAMarker)
	last := ""
	for _, t := range texts {
		for _, m := range reRedSHAMarker.FindAllStringSubmatch(t, -1) {
			last = m[1]
		}
	}
	return last
}

func ExtractCherryPickSource(body string) string {
	matches := regexp.MustCompile(patCherryPickFrom).FindAllStringSubmatch(body, -1)
	if len(matches) == 0 {
		return ""
	}
	return matches[len(matches)-1][1]
}

func ExtractAuditCheckedSHAs(bodies []string) []string {
	reAuditChecked := regexp.MustCompile(patAuditChecked)
	var out []string
	for _, b := range bodies {
		for _, m := range reAuditChecked.FindAllStringSubmatch(b, -1) {
			out = append(out, m[1])
		}
	}
	return out
}

func IsAlreadyAudited(fullSHA string, checked []string) bool {
	for _, h := range checked {
		if strings.HasPrefix(fullSHA, h) {
			return true
		}
	}
	return false
}

func MedianInt64(vals []int64) (int64, bool) {
	if len(vals) == 0 {
		return 0, false
	}
	cp := make([]int64, len(vals))
	copy(cp, vals)
	slices.Sort(cp)
	return cp[len(cp)/2], true
}

func PendingReverts(candidates []string, alreadyMessages string) []string {
	var pending []string
	for _, sha := range candidates {
		if !strings.Contains(alreadyMessages, "This reverts commit "+sha) {
			pending = append(pending, sha)
		}
	}
	return pending
}

func ShouldAutoRevert(refName, trunk string, autoRevert bool, redAuthorEmail, redSubject string) (bool, string) {
	if refName != trunk {
		return false, "ℹ️ release ブランチは自動 revert しない。release manager が修正（trunk で直して cherry-pick）か revert を入れる"
	}
	if !autoRevert {
		return false, "ℹ️ 自動 revert は無効（リポジトリ変数 TBD_AUTO_REVERT=false）。build cop が revert を land する"
	}
	if redAuthorEmail == BotUserEmail && strings.HasPrefix(redSubject, "Revert") {
		return false, "⚠️ 自動 revert のあとも赤。build cop が手動対応すること"
	}
	return true, ""
}

const auditMetricsHeading = "### 直近 7 日の推移"

func ExtractAuditFindings(body string) string {
	normalized := strings.ReplaceAll(body, "\r\n", "\n")
	_, afterHeader, ok := strings.Cut(normalized, "\n\n")
	if !ok {
		return strings.TrimSpace(normalized)
	}
	beforeMetrics, _, _ := strings.Cut(afterHeader, "\n\n"+auditMetricsHeading)
	return strings.TrimSpace(beforeMetrics)
}

func FormatAuditHuman(checkpointID, text string) string {
	return text + " <!-- TBD-HUMAN-CHECK " + checkpointID + " -->"
}

func FormatAuditMetrics(landed, assisted, reverts, autoReverts, redCount int, redMinutes int64, redOK bool, medianSec int64, hasMedian, runsOK bool) string {
	redText := "取得できず"
	if redOK {
		redText = fmt.Sprintf("%d 回 / 合計 %d 分", redCount, redMinutes)
	}
	medianText := "取得できず"
	if runsOK {
		medianText = "データなし"
		if hasMedian {
			medianText = strconv.FormatInt(medianSec/60, 10) + " 分"
		}
	}
	return fmt.Sprintf(`%s（傾向を見るためのもので、目標にはしない）
- trunk に入ったコミット: %d（うちエージェント関与 %d）
- revert: %d（うち自動 %d）
- trunk が赤: %s
- queue の所要時間の中央値: %s`, auditMetricsHeading, landed, assisted, reverts, autoReverts, redText, medianText)
}

func ParseReleaseMaxAgeDays(raw string) int64 {
	if n, err := strconv.ParseInt(raw, 10, 64); err == nil && n > 0 {
		return n
	}
	return 90
}

func QueueMedianFinding(median int64, hasMedian bool) (string, bool) {
	if !hasMedian || median <= 600 {
		return "", false
	}
	return fmt.Sprintf("- [ ] queue の所要時間の中央値が %d 分（目安 10 分以内）→ 速い段と遅い段（postland_cmd）に分けるか影響範囲テストを入れる", median/60), true
}

func FilterAuditBranchNames(refsOut, trunk string) []string {
	var out []string
	for line := range strings.SplitSeq(refsOut, "\n") {
		b := strings.TrimSpace(line)
		if b == "" || b == "HEAD" || b == trunk {
			continue
		}
		out = append(out, b)
	}
	return out
}

type AuditBranchInput struct {
	Name          string
	NowUnix       int64
	CommitTS      int64
	HasMergeBase  bool
	MergeBaseTS   int64
	ReleaseMaxAge int64
	RelativeAge   string
}

func ClassifyAuditBranch(cfg *Config, in AuditBranchInput) (string, bool) {
	ageMin := (in.NowUnix - in.CommitTS) / 60
	switch {
	case in.Name == LineBranch(cfg.QueuePrefix):
		return "", false
	case strings.HasPrefix(in.Name, cfg.QueuePrefix):
		if ageMin > 60 {
			hint := "承認待ちなら /tbd approve <sha>"
			if cfg.ExternalCheck.AppID != 0 {
				hint += "、" + cfg.ExternalCheck.Name + " の結果が出ていないなら検査の側を確かめて run をやり直す"
			}
			return FormatAuditHuman("audit-queue-stale", fmt.Sprintf("- [ ] queue `%s` が %d 分残っている（%s、不要なら削除）", in.Name, ageMin, hint)), true
		}
		return "", false
	case strings.HasPrefix(in.Name, cfg.ReleasePrefix):
		if !in.HasMergeBase {
			return "", false
		}
		days := (in.NowUnix - in.MergeBaseTS) / 86400
		if days > in.ReleaseMaxAge {
			return FormatAuditHuman("audit-release-branch", fmt.Sprintf("- [ ] release ブランチ `%s` が %d 日経過。不要なら `tbd release retire %s`", in.Name, days, in.Name)), true
		}
		return "", false
	default:
		return FormatAuditHuman("audit-stray-branch", fmt.Sprintf("- [ ] 野良ブランチ `%s`（最終コミット %s）→ trunk に載せて削除", in.Name, strings.TrimSpace(in.RelativeAge))), true
	}
}

func AuditFlagsAndQuarantine(flagsRaw []byte, hasFlags bool, qRaw []byte, hasQ bool, todayDays, releaseMaxDays int) []string {
	var out []string
	if hasFlags {
		entries, parseErr := ParseFlags(string(flagsRaw))
		if parseErr != nil {
			out = append(out, "- [ ] .tbd/flags の書式エラー: "+parseErr.Error())
		} else {
			for _, msg := range FlagAuditIssues(entries, todayDays, releaseMaxDays) {
				out = append(out, "- [ ] "+msg)
			}
		}
	}
	if hasQ {
		entries, parseErr := ParseQuarantine(string(qRaw))
		if parseErr != nil {
			out = append(out, "- [ ] .tbd/quarantine の書式エラー: "+parseErr.Error())
		} else {
			for _, msg := range QuarantineAuditIssues(entries, todayDays) {
				out = append(out, "- [ ] "+msg)
			}
		}
	}
	return out
}

type RedIssueRecord struct {
	Number    int
	CreatedAt string
	ClosedAt  string
}

func OpenRedFindings(issues []RedIssueRecord, now time.Time) []string {
	var out []string
	for _, it := range issues {
		if created, err := time.Parse(time.RFC3339, it.CreatedAt); err == nil && now.Sub(created) > 10*time.Minute {
			mins := int64(now.Sub(created).Minutes())
			out = append(out, fmt.Sprintf("- [ ] trunk が赤のまま %d 分（#%d）→ 直すより先に revert", mins, it.Number))
		}
	}
	return out
}

func SummarizeRedIssues(issues []RedIssueRecord, weekAgo time.Time) (int, int64) {
	count := 0
	var minutes int64
	for _, it := range issues {
		cAt, err := time.Parse(time.RFC3339, it.CreatedAt)
		if err != nil || cAt.Before(weekAgo) {
			continue
		}
		count++
		if clAt, err := time.Parse(time.RFC3339, it.ClosedAt); err == nil {
			minutes += max(0, int64(clAt.Sub(cAt).Minutes()))
		}
	}
	return count, minutes
}

type RunTimestamps struct {
	Conclusion string
	CreatedAt  string
	UpdatedAt  string
}

func ParseQueueRunDurations(runs []RunTimestamps) []int64 {
	var durations []int64
	for _, r := range runs {
		if r.Conclusion != "success" {
			continue
		}
		cAt, err1 := time.Parse(time.RFC3339, r.CreatedAt)
		uAt, err2 := time.Parse(time.RFC3339, r.UpdatedAt)
		if err1 == nil && err2 == nil && !uAt.Before(cAt) {
			durations = append(durations, int64(uAt.Sub(cAt).Seconds()))
		}
	}
	return durations
}

type IssueEventRecord struct {
	Event     string
	LabelName string
	CreatedAt string
}

func InProgressLabeledAt(events []IssueEventRecord) string {
	var labeledAt string
	for _, ev := range events {
		if ev.Event == "labeled" && ev.LabelName == "in-progress" {
			labeledAt = ev.CreatedAt
		}
	}
	return labeledAt
}

func IsStaleInProgress(labeledAt string, now time.Time) bool {
	t, err := time.Parse(time.RFC3339, labeledAt)
	return err == nil && now.Sub(t) > 24*time.Hour
}

func FormatStaleInProgress(num int, assignees []string) string {
	who := make([]string, len(assignees))
	for i, a := range assignees {
		who[i] = "@" + a
	}
	return fmt.Sprintf("- [ ] #%d（in-progress）に 24 時間 trunk へのコミットがない %s → 未完成でも flag の裏で今日統合する", num, strings.Join(who, " "))
}

type ClosedIssueBody struct {
	ClosedAt string
	Body     string
}

func RecentClosedAuditBodies(issues []ClosedIssueBody, weekAgo time.Time) []string {
	var bodies []string
	for _, it := range issues {
		if t, err := time.Parse(time.RFC3339, it.ClosedAt); err == nil && !t.Before(weekAgo) {
			bodies = append(bodies, it.Body)
		}
	}
	return bodies
}

func FilterExceptionTrailerLines(logOut string, checked []string) []string {
	var out []string
	for line := range strings.SplitSeq(logOut, "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		full, rest, ok := strings.Cut(line, " ")
		if !ok || IsAlreadyAudited(full, checked) {
			continue
		}
		out = append(out, FormatAuditHuman("audit-exception-trailer", "- [ ] 例外トレーラー付き "+rest+" → 妥当だったか人が確認"))
	}
	return out
}

func SummarizeAuditGitMetrics(bodiesLog, subjectsLog string) (assisted, reverts, autoReverts int) {
	for line := range strings.SplitSeq(bodiesLog, "\n") {
		if strings.HasPrefix(line, "Assisted-by:") {
			assisted++
		}
	}
	for line := range strings.SplitSeq(subjectsLog, "\n") {
		if strings.HasPrefix(line, "Revert") {
			reverts++
		}
		if strings.Contains(line, "自動 revert") {
			autoReverts++
		}
	}
	return assisted, reverts, autoReverts
}

type AuditSyncAction int

const (
	AuditSyncNone AuditSyncAction = iota
	AuditSyncClose
	AuditSyncCreate
	AuditSyncUpdate
)

type AuditSyncPlan struct {
	Action     AuditSyncAction
	Title      string
	Body       string
	Patch      bool
	Comment    string
	AddComment bool
}

func PlanAuditIssueSync(openExists bool, existingTitle, existingBody, today, metrics string, report []string) AuditSyncPlan {
	if len(report) == 0 {
		if openExists {
			return AuditSyncPlan{Action: AuditSyncClose, Comment: fmt.Sprintf("✓ 逸脱なし（%s）", today), AddComment: true}
		}
		return AuditSyncPlan{Action: AuditSyncNone}
	}
	findings := strings.Join(report, "\n")
	title := fmt.Sprintf("TBD 監査: 逸脱 %d 件", len(report))
	body := fmt.Sprintf("## TBD 監査 %s\n\n%s\n\n%s\n", today, findings, metrics)
	if !openExists {
		return AuditSyncPlan{Action: AuditSyncCreate, Title: title, Body: body}
	}
	plan := AuditSyncPlan{
		Action:     AuditSyncUpdate,
		Title:      title,
		Body:       body,
		Patch:      existingTitle != title || existingBody != body,
		AddComment: ExtractAuditFindings(existingBody) != findings,
	}
	if plan.AddComment {
		plan.Comment = fmt.Sprintf("更新: %d 件", len(report))
	}
	return plan
}

// NewestGreen returns the newest commit whose check passed: one of those that landed after last-green, or last-green. The oldest one
// comes first in commits.
func NewestGreen(lastGreen string, commits, passed []string) string {
	for _, sha := range slices.Backward(commits) {
		if slices.Contains(passed, sha) {
			return sha
		}
	}
	return lastGreen
}

func DecideRevertBase(before, green string, hasGreen, redInGreen, beforeInGreen bool) (base, comment string, ok bool) {
	if IsZeroSHA(before) {
		before = ""
	}
	if hasGreen && green != "" {
		if redInGreen {
			return "", fmt.Sprintf("🟢 その後の緑ビルド（`%s`）で修正済み。revert しない", shortSHA(green)), false
		}
		if before == "" || beforeInGreen {
			before = green
		} else {
			return "", fmt.Sprintf("ℹ️ この push の時点で trunk は既に赤だった（直前の緑は `%s`）。原因側の revert に任せる", shortSHA(green)), false
		}
	}
	if before == "" {
		return "", "ℹ️ 緑の基準点（last-green）がまだ無いので自動 revert しない。build cop が対応する", false
	}
	return before, "", true
}
