package core

import (
	"cmp"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
)

type CalledChecksResult struct {
	Judged bool
	Passed bool
	Lines  []string
}

func EvalCalledChecks(build string, results []string) CalledChecksResult {
	res := CalledChecksResult{Judged: true, Passed: true}
	label := build
	if label == "" {
		label = "なし"
	}
	for _, r := range results {
		switch r {
		case "success":
		case "failure":
			res.Passed = false
		case "skipped":
			if build != "false" {
				res.Judged = false
				res.Passed = false
			}
		default:
			res.Judged = false
			res.Passed = false
		}
		res.Lines = append(res.Lines, fmt.Sprintf("呼んだ workflow: %s（build=%s）", r, label))
	}
	return res
}

type CheckRun struct {
	ID         int64
	AppID      int64
	Status     string
	Conclusion string
}

type ExternalCheckResult struct {
	Done     bool
	Judged   bool
	ExitCode int
	State    string
	Message  string
}

func ValidateExternalCheckArgs(appID int64, name string, minutes, pollSeconds int) error {
	if appID <= 0 {
		return fmt.Errorf("app id must be a positive GitHub App id, got %d", appID)
	}
	if appID == GitHubActionsAppID {
		return fmt.Errorf("app id %d is GitHub Actions and cannot be used for external-check", GitHubActionsAppID)
	}
	if strings.TrimSpace(name) == "" {
		return errors.New("check name is required")
	}
	if minutes < 0 || pollSeconds < 0 {
		return errors.New("minutes and poll seconds must be >= 0")
	}
	return nil
}

func EvalExternalCheck(appID int64, name string, runs []CheckRun) ExternalCheckResult {
	ofApp := slices.DeleteFunc(slices.Clone(runs), func(r CheckRun) bool { return r.AppID != appID })
	if len(ofApp) == 0 {
		return ExternalCheckResult{State: "none"}
	}
	newest := slices.MaxFunc(ofApp, func(a, b CheckRun) int { return cmp.Compare(a.ID, b.ID) })
	if newest.Status != "completed" {
		return ExternalCheckResult{State: newest.Status}
	}
	switch newest.Conclusion {
	case "success":
		return ExternalCheckResult{Done: true, Judged: true, ExitCode: ExitOK, State: "completed success", Message: "✓ " + name + ": success"}
	case "failure", "timed_out":
		return ExternalCheckResult{Done: true, Judged: true, ExitCode: ExitViolation, State: "completed " + newest.Conclusion, Message: "✗ " + name + ": " + newest.Conclusion}
	default:
		return ExternalCheckResult{Done: true, Judged: false, ExitCode: ExitNoResult, State: "completed " + newest.Conclusion, Message: "✗ " + name + ": " + newest.Conclusion + "（結果が出ていないとして扱う）"}
	}
}

type JobStep struct {
	Name       string
	Conclusion string
}

type WorkflowJob struct {
	ID    int64
	Name  string
	Steps []JobStep
}

// WaitReason is what a failed queue run waits for. It is one thing at a time, so that whatever comes starts the run again.
type WaitReason int

const (
	WaitsForNothing WaitReason = iota
	WaitsForApproval
	WaitsForResult
	WaitsForFreeze
)

func ReasonToWait(jobs []WorkflowJob) WaitReason {
	run := FailedRun{Jobs: jobs}
	switch {
	case run.stepOf(LandJobName, FreezeStepName) == "success":
		return WaitsForFreeze
	case run.rejectStep(NoResultStepName) != "skipped":
		return WaitsForNothing
	case run.rejectStep(AskStepName) == "success":
		return WaitsForApproval
	case run.rejectStep(WaitStepName) == "success":
		return WaitsForResult
	}
	return WaitsForNothing
}

// VerifyJobID returns the job that checks the policy, or 0.
func VerifyJobID(jobs []WorkflowJob) int64 {
	if i := slices.IndexFunc(jobs, func(j WorkflowJob) bool { return j.Name == VerifyCheckContext }); i >= 0 {
		return jobs[i].ID
	}
	return 0
}

// ResultIsOverdue says whether a run that was created at createdAt has waited long enough for the external check.
func ResultIsOverdue(createdAt string, waitMinutes int, now time.Time) bool {
	created, err := time.Parse(time.RFC3339, createdAt)
	return err != nil || !now.Before(created.Add(time.Duration(waitMinutes)*time.Minute))
}

func StripJobLogPrefix(raw string) string {
	var b strings.Builder
	for line := range strings.SplitSeq(raw, "\n") {
		line = strings.TrimPrefix(line, "\xef\xbb\xbf")
		if _, after, ok := strings.Cut(line, " "); ok && len(line) > 20 && strings.Contains(line[:20], "T") && strings.Contains(line[:20], "-") {
			line = after
		}
		b.WriteString(line)
		b.WriteByte('\n')
	}
	return b.String()
}

type LandOutcome int

const (
	LandSuccess LandOutcome = iota
	LandAwaiting
	LandStale
	LandWaitsForResult
	LandFrozen
	LandNoResult
	LandPostWarn
	LandUnread
	LandFailed
)

type JobLog struct {
	Job  string
	Text string
}

type FailedRun struct {
	Jobs   []WorkflowJob
	Logs   []JobLog
	Unread []string
}

func (f FailedRun) LogText() string {
	var b strings.Builder
	for _, l := range f.Logs {
		b.WriteString(l.Text)
		b.WriteByte('\n')
	}
	return b.String()
}

// ClassifyLandFailure trusts the steps of the queue's reject job first: a build log can print any marker.
func ClassifyLandFailure(failed FailedRun, runConclusion string, queueExists, onTrunk bool) LandOutcome {
	unread := len(failed.Unread) > 0
	dropped := failed.dropped()
	switch {
	case onTrunk:
		return LandPostWarn
	case failed.rejectStep(AskStepName) == "success":
		return LandAwaiting
	case failed.rejectStep(WaitStepName) == "success":
		return LandWaitsForResult
	case failed.stepOf(LandJobName, FreezeStepName) == "success":
		return LandFrozen
	case failed.overtaken():
		return LandStale
	case dropped && !unread:
		return LandFailed
	case dropped:
		return LandUnread
	case failed.rejectStep(NoResultStepName) == "success":
		return LandNoResult
	case strings.Contains("\n"+failed.LogText(), "\nTBD-AWAITING-APPROVAL:"):
		return LandAwaiting
	case queueExists && (!unread || runConclusion == "cancelled"):
		return LandNoResult
	case unread:
		return LandUnread
	}
	return LandFailed
}

type LandPushFailure int

const (
	LandPushOvertaken LandPushFailure = iota
	LandPushCheckNotPassed
	LandPushRefused
)

// ClassifyLandPushFailure names why the trunk refused a verified commit. output is what git push printed.
func ClassifyLandPushFailure(output string, trunkIsAncestor bool) LandPushFailure {
	switch {
	case !trunkIsAncestor:
		return LandPushOvertaken
	case strings.Contains(output, "Required status check"):
		return LandPushCheckNotPassed
	}
	return LandPushRefused
}

// dropped reports whether the reject job ran to its end and neither kept the entry nor asked for approval.
func (f FailedRun) dropped() bool {
	return f.rejectStep(AskStepName) == "skipped" && f.rejectStep(NoResultStepName) == "skipped" &&
		!slices.ContainsFunc(f.Jobs, func(j WorkflowJob) bool {
			return j.Name == RejectJobName && slices.ContainsFunc(j.Steps, func(s JobStep) bool { return IsFailedJobConclusion(s.Conclusion) })
		})
}

func (f FailedRun) rejectStep(step string) (conclusion string) { return f.stepOf(RejectJobName, step) }

func (f FailedRun) stepOf(job, step string) (conclusion string) {
	for _, j := range f.Jobs {
		if i := slices.IndexFunc(j.Steps, func(s JobStep) bool { return s.Name == step }); j.Name == job && i >= 0 {
			return j.Steps[i].Conclusion
		}
	}
	return ""
}

// overtaken looks only at the line before the error: tbd prints TBD-STALE last, a test that prints it goes on.
func (f FailedRun) overtaken() bool {
	return slices.ContainsFunc(f.Logs, func(l JobLog) bool {
		lines := FailedStepLines(l.Text, 2)
		return len(lines) == 2 && strings.HasPrefix(lines[0], "TBD-STALE:") && strings.HasPrefix(lines[1], "##[error]")
	})
}

// FailedStepLines returns the last n lines before the runner's last error line; a job log goes on with cleanup steps.
func FailedStepLines(jobLog string, n int) []string {
	lines := strings.Split(jobLog, "\n")
	for i, line := range slices.Backward(lines) {
		if strings.HasPrefix(line, "##[error]") {
			lines = lines[:i+1]
			break
		}
	}
	return TailNonEmptyLines(strings.Join(lines, "\n"), n)
}

func FormatNeedsApprovalLines(lines []string) []string {
	var out []string
	for _, l := range lines {
		out = append(out, strings.TrimPrefix(l, "TBD-NEEDS-APPROVAL "))
	}
	return out
}

func FormatReasonLines(lines []string) []string {
	var out []string
	for _, l := range lines {
		out = append(out, strings.TrimPrefix(l, "TBD-APPROVAL-REASON "))
	}
	return out
}

func ReasonsForSHA(reasonsText, sha string) string {
	var out []string
	for line := range strings.SplitSeq(reasonsText, "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		if s, _, ok := strings.Cut(line, " "); ok && s == sha {
			out = append(out, "TBD-APPROVAL-REASON "+line)
		}
	}
	return strings.Join(out, "\n")
}

func ParseApproveLines(approveText string) map[string][]int {
	out := make(map[string][]int)
	for line := range strings.SplitSeq(approveText, "\n") {
		fields := strings.Fields(line)
		if len(fields) == 0 {
			continue
		}
		sha := fields[0]
		for _, tok := range fields[1:] {
			if n, err := strconv.Atoi(tok); err == nil {
				out[sha] = append(out[sha], n)
			}
		}
	}
	return out
}

func ParsePollSeconds(raw string) int {
	if n, err := strconv.Atoi(raw); err == nil && n >= 0 {
		return n
	}
	return 5
}

func ExtractAwaitingSummary(logText string) (errLines, markers []string) {
	seen := make(map[string]bool)
	for line := range strings.SplitSeq(logText, "\n") {
		if strings.Contains(line, "✗") {
			errLines = append(errLines, line)
		}
		if (strings.HasPrefix(line, "TBD-NEEDS-APPROVAL ") || strings.HasPrefix(line, "TBD-APPROVAL-REASON ")) && !seen[line] {
			seen[line] = true
			markers = append(markers, line)
		}
	}
	slices.Sort(markers)
	return errLines, markers
}

type ApproveRunAction int

const (
	ApproveRunPending ApproveRunAction = iota
	ApproveRunRequeue
	ApproveRunSucceeded
)

func ClassifyApproveRun(status, conclusion string) ApproveRunAction {
	if status == "completed" && (conclusion == "failure" || conclusion == "cancelled") {
		return ApproveRunRequeue
	}
	if status == "completed" && conclusion == "success" {
		return ApproveRunSucceeded
	}
	return ApproveRunPending
}

func IsStaleRunAttempt(status string, curAttempt, wantAttempt int) bool {
	return status != "completed" || curAttempt != wantAttempt
}

type RefHead struct {
	Ref string
	SHA string
}

func MatchQueueRefByPrefix(refs []RefHead, short string) (RefHead, bool) {
	for _, r := range refs {
		if strings.HasPrefix(r.SHA, short) {
			return r, true
		}
	}
	return RefHead{}, false
}

func HasAwaitingMarker(comments []IssueComment, marker string) bool {
	for _, cm := range comments {
		if strings.Contains(cm.Body, marker) {
			return true
		}
	}
	return false
}

func IsFinalPolicyVerdict(exitCode int) bool {
	return exitCode == ExitViolation || exitCode == ExitAwaiting
}

func FormatApprovalNextHint(judged, runID string) string {
	if judged == "true" {
		return "検証の終わりに tbd-approve がやり直す。もう一度承認しなくてよい"
	}
	return fmt.Sprintf("ただし検証が結果を出さずに止まった。人が原因を確かめて `gh run rerun %s --failed` でやり直す", runID)
}

type ApprovalPlan struct {
	SHA    string
	Short  string
	Marker string
	Why    string
	Issues []int
}

func BuildApprovalPlans(approveText, reasonsText string) []ApprovalPlan {
	approveMap := ParseApproveLines(approveText)
	shas := make([]string, 0, len(approveMap))
	for sha := range approveMap {
		shas = append(shas, sha)
	}
	slices.Sort(shas)
	out := make([]ApprovalPlan, 0, len(shas))
	for _, sha := range shas {
		short := shortSHA(sha)
		out = append(out, ApprovalPlan{
			SHA:    sha,
			Short:  short,
			Marker: "TBD-AWAITING-APPROVAL " + short,
			Why:    ReasonsForSHA(reasonsText, sha),
			Issues: approveMap[sha],
		})
	}
	return out
}

func ParseCheckCommitsArgs(args []string, envDefer bool) (revArgs []string, deferApproval, ok bool) {
	deferApproval = envDefer
	for _, a := range args {
		if a == "--defer" {
			deferApproval = true
			continue
		}
		revArgs = append(revArgs, a)
	}
	if len(revArgs) == 0 {
		return nil, deferApproval, false
	}
	if len(revArgs) == 2 && !strings.Contains(revArgs[0], "..") && !strings.Contains(revArgs[1], "..") &&
		!strings.HasPrefix(revArgs[0], "-") && !strings.HasPrefix(revArgs[1], "-") {
		revArgs = []string{revArgs[0] + ".." + revArgs[1]}
	}
	return revArgs, deferApproval, true
}

func FilterTestFiles(allFiles []string, testRes []*regexp.Regexp) []string {
	var out []string
	for _, p := range allFiles {
		if MatchesAny(testRes, p) {
			out = append(out, p)
		}
	}
	return out
}

func NeedsApprovalCheck(c CommitRecord) bool {
	return !c.IsGenuineRevert && len(c.Parents) <= 1 && c.ApprovedBy == ""
}
