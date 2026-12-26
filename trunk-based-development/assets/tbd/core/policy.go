package core

import (
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

const (
	ExitOK           = 0
	ExitViolation    = 1
	ExitConfigError  = 2
	ExitAwaiting     = 3
	ExitNoResult     = 4
	ZeroSHA          = "0000000000000000000000000000000000000000"
	ZeroSHA256       = "0000000000000000000000000000000000000000000000000000000000000000"
	sensitiveListMax = 120
)

const (
	patIssueRef         = `(?m)(^|[^[:alnum:]_./-])#([0-9]+)`
	patApprovalLine     = `^[[:space:]]*/tbd +approve +([0-9A-Fa-f]{1,40})([^0-9A-Za-z_]|$)`
	patRevertTarget     = `This reverts commit ([0-9a-f]{7,40})`
	patGitHubSlugURL    = `github\.com[:/]([^/\s]+)/([^/\s]+)`
	patFixupPrefix      = `^(fixup|squash|amend)!`
	patPlaceholderAngle = `(?i)<(名前|メール|name|email|mail)>`
	patSignature        = `(?m)^gpgsig(-sha256)? \S`
)

func IsAgent(tbdAgent, claudeCode string) bool {
	return tbdAgent != "" || claudeCode == "1"
}

func IsZeroSHA(sha string) bool {
	return sha == ZeroSHA || sha == ZeroSHA256
}

func HasTrailer(key, msg string) bool {
	prefix := key + ":"
	for line := range strings.SplitSeq(msg, "\n") {
		rest, ok := strings.CutPrefix(strings.TrimRight(line, "\r"), prefix)
		if !ok {
			continue
		}
		if strings.TrimLeft(rest, " ") != "" {
			return true
		}
	}
	return false
}

func HasReviewedBy(msg string) bool {
	rePlaceholderAngle := regexp.MustCompile(patPlaceholderAngle)
	for line := range strings.SplitSeq(msg, "\n") {
		rest, ok := strings.CutPrefix(strings.TrimRight(line, "\r"), "Reviewed-by:")
		if !ok {
			continue
		}
		val := strings.TrimSpace(rest)
		if val != "" && !rePlaceholderAngle.MatchString(val) {
			return true
		}
	}
	return false
}

func StripCommentLines(msg string) string {
	var kept []string
	for line := range strings.SplitSeq(msg, "\n") {
		if strings.HasPrefix(line, "#") {
			continue
		}
		kept = append(kept, line)
	}
	return strings.Join(kept, "\n")
}

func FirstLine(s string) string {
	line, _, _ := strings.Cut(s, "\n")
	return strings.TrimRight(line, "\r")
}

func IssuesOf(msg string) []int {
	matches := regexp.MustCompile(patIssueRef).FindAllStringSubmatch(msg, -1)
	if len(matches) == 0 {
		return nil
	}
	seen := make(map[int]bool, len(matches))
	var out []int
	for _, m := range matches {
		n, err := strconv.Atoi(m[2])
		if err != nil || seen[n] {
			continue
		}
		seen[n] = true
		out = append(out, n)
	}
	slices.Sort(out)
	return out
}

// ApprovalSHA reads a comment that begins with an approval. The words stand on one line with spaces between them: the
// guard against agents sees a line break in JSON as text.
func ApprovalSHA(body string) string {
	m := regexp.MustCompile(patApprovalLine).FindStringSubmatch(body)
	if m == nil {
		return ""
	}
	return strings.ToLower(m[1])
}

type IssueComment struct {
	ID        int64
	Issue     int
	UserLogin string
	UserType  string
	// App is set when the comment came through a GitHub App: an agent in the cloud writes that way, as the person who started it.
	App       *struct{}
	CreatedAt string
	UpdatedAt string
	Body      string
}

func (c IssueComment) byPerson(agentLogins []string) bool {
	return c.UserType == "User" && c.UserLogin != "" && c.App == nil && !slices.ContainsFunc(agentLogins, func(l string) bool { return strings.EqualFold(l, c.UserLogin) })
}

func CanApprovePermission(perm string) bool {
	return perm == "admin" || perm == "maintain"
}

// saysRevert reports whether subject has a form that git revert writes. Since
// git 2.43 the revert of a revert is named Reapply.
func saysRevert(subject string) bool {
	return strings.HasPrefix(subject, "Revert") || strings.HasPrefix(subject, `Reapply "`)
}

func RevertTargets(subject, body string) []string {
	if !saysRevert(subject) {
		return nil
	}
	matches := regexp.MustCompile(patRevertTarget).FindAllStringSubmatch(body, -1)
	if len(matches) == 0 {
		return nil
	}
	targets := make([]string, 0, len(matches))
	for _, m := range matches {
		targets = append(targets, m[1])
	}
	return targets
}

// HasSignature reports whether a commit, as git keeps it, has a signature. It does not tell whose it is.
func HasSignature(commit string) bool {
	header, _, _ := strings.Cut(commit, "\n\n")
	return regexp.MustCompile(patSignature).MatchString(header)
}

func ParseRepoSlug(remoteURL string) string {
	m := regexp.MustCompile(patGitHubSlugURL).FindStringSubmatch(strings.TrimSpace(remoteURL))
	if m == nil {
		return ""
	}
	repo := strings.TrimSuffix(m[2], ".git")
	if m[1] == "" || repo == "" {
		return ""
	}
	return m[1] + "/" + repo
}

type CommitMsgResult struct {
	OK     bool
	Errors []string
}

func CheckCommitMsg(raw string, isAgent bool, issueRe *regexp.Regexp) CommitMsgResult {
	cleaned := StripCommentLines(raw)
	subject := FirstLine(cleaned)
	isRevert := saysRevert(subject)
	var errs []string
	if isAgent {
		if !isRevert && !HasTrailer("Assisted-by", cleaned) {
			errs = append(errs, "エージェントのコミットには Assisted-by: トレーラーが必要")
		}
		if HasTrailer("Reviewed-by", cleaned) {
			errs = append(errs, "Reviewed-by: は人が付ける。エージェントは付けない")
		}
		if HasTrailer("TBD-Large-Change", cleaned) {
			errs = append(errs, "TBD-Large-Change: は人が付ける。エージェントは付けない")
		}
	}
	if !isRevert && issueRe != nil && !issueRe.MatchString(cleaned) {
		errs = append(errs, "コミットメッセージにこのリポジトリの issue 参照（#123）が必要")
	}
	return CommitMsgResult{OK: len(errs) == 0, Errors: errs}
}

type NumstatEntry struct {
	Path    string
	Added   int
	Deleted int
	Binary  bool
}

type CommitRecord struct {
	SHA                 string
	Parents             []string
	AuthorEmail         string
	Subject             string
	Body                string
	Signed              bool
	IsGenuineRevert     bool
	ApprovedBy          string
	Numstat             []NumstatEntry
	ChangedFiles        []string
	DeletedFiles        []string
	AddedTestLines      []string
	CommitCfg           *Config
	CommitConfigInvalid bool
}

type CheckCommitsInput struct {
	CurrentCfg        *Config
	BaseCfg           *Config
	BaseConfigInvalid bool
	Commits           []CommitRecord
	DeferApproval     bool
}

// AgentLogins returns the accounts that may not approve: a commit that takes one off the list does not free it yet.
func (in CheckCommitsInput) AgentLogins() []string {
	configs := []*Config{in.CurrentCfg, in.BaseCfg}
	for _, c := range in.Commits {
		configs = append(configs, c.CommitCfg)
	}
	var logins []string
	for _, cfg := range configs {
		if cfg != nil {
			logins = append(logins, cfg.Policy.AgentLogins...)
		}
	}
	return logins
}

// RequiresSignature reports whether people have to sign their commits between base and now. A change that takes the setting away does
// not free itself yet.
func RequiresSignature(now, base *Config) bool {
	requires := func(cfg *Config) bool { return cfg != nil && cfg.Policy.RequireSignedCommits }
	return requires(now) || requires(base)
}

type CheckCommitsResult struct {
	ExitCode      int
	Lines         []string
	NeedsApproval []string
	Reasons       []string
	HardFails     int
	SoftFails     int
}

func CheckCommits(in CheckCommitsInput) CheckCommitsResult {
	res := CheckCommitsResult{}
	cfg := in.CurrentCfg
	needsSet := make(map[string]bool)
	reasonSet := make(map[string]bool)

	needsPerson := false
	needsHuman := func(c CommitRecord, id, msg string, issues []int) {
		if c.ApprovedBy != "" {
			res.Lines = append(res.Lines, fmt.Sprintf("✓ %s: %s — @%s が GitHub で承認済み", shortSHA(c.SHA), msg, c.ApprovedBy))
			return
		}
		needsPerson = true
		if in.DeferApproval {
			res.Lines = append(res.Lines, fmt.Sprintf("⏳ %s: %s（承認待ち: queue で確認）", shortSHA(c.SHA), msg))
			return
		}
		res.SoftFails++
		res.Lines = append(res.Lines, fmt.Sprintf("✗ %s: %s", shortSHA(c.SHA), msg))
		parts := make([]string, len(issues))
		for i, n := range issues {
			parts[i] = strconv.Itoa(n)
		}
		needsSet["TBD-NEEDS-APPROVAL "+c.SHA+" "+strings.Join(parts, " ")] = true
		reasonSet["TBD-APPROVAL-REASON "+c.SHA+" "+id] = true
	}

	hardFail := func(sha, msg string) {
		res.HardFails++
		res.Lines = append(res.Lines, fmt.Sprintf("✗ %s: %s", shortSHA(sha), msg))
	}

	reFixupPrefix := regexp.MustCompile(patFixupPrefix)
	for _, c := range in.Commits {
		if len(c.Parents) > 1 {
			hardFail(c.SHA, "マージコミットは禁止（rebase で直線にする）")
			continue
		}
		if reFixupPrefix.MatchString(c.Subject) {
			hardFail(c.SHA, "fixup!/squash!/amend! コミットは統合前にスカッシュする")
		}
		byBot := strings.Contains(c.AuthorEmail, "github-actions[bot]")
		if RequiresSignature(cfg, in.BaseCfg) && !c.Signed && (!byBot || !c.IsGenuineRevert) {
			hardFail(c.SHA, "署名が無い（policy.require_signed_commits）。git rebase --no-ff --gpg-sign origin/"+cfg.Trunk+" で付ける")
		}
		if c.IsGenuineRevert {
			continue
		}
		issues := IssuesOf(c.Body)
		needsPerson = false
		checkCommitSize(cfg, c, issues, &res, needsHuman)
		checkTestTampering(cfg, c, hardFail)
		checkSensitivePaths(in, c, issues, needsHuman)
		// A person is asked on an issue of this repository, and answers there.
		if (!byBot && !cfg.IssuePatternRe.MatchString(c.Body)) || (needsPerson && len(issues) == 0) {
			hardFail(c.SHA, "issue 参照（#123）が必要")
		}
	}

	if res.HardFails == 0 && res.SoftFails == 0 {
		res.ExitCode = ExitOK
		res.Lines = append(res.Lines, "✓ TBD commit policy OK")
		return res
	}
	if res.HardFails == 0 {
		res.ExitCode = ExitAwaiting
		res.NeedsApproval = sortedKeys(needsSet)
		res.Reasons = sortedKeys(reasonSet)
		return res
	}
	res.ExitCode = ExitViolation
	return res
}

func checkCommitSize(cfg *Config, c CommitRecord, issues []int, res *CheckCommitsResult, needsHuman func(CommitRecord, string, string, []int)) {
	lines := 0
	files := 0
	for _, ns := range c.Numstat {
		if ns.Binary || MatchesAny(cfg.SizeExcludeRes, ns.Path) {
			continue
		}
		if ns.Added > 0 {
			lines += ns.Added + ns.Deleted
			files++
		}
	}
	if lines <= cfg.Limits.MaxLines && files <= cfg.Limits.MaxFiles {
		return
	}
	hasLarge := HasTrailer("TBD-Large-Change", c.Body)
	hasAssisted := HasTrailer("Assisted-by", c.Body)
	hasReviewed := HasReviewedBy(c.Body)
	if hasLarge && (!hasAssisted || hasReviewed) {
		res.Lines = append(res.Lines, fmt.Sprintf("! %s: 大きな変更（%d 行 / %d ファイル）を TBD-Large-Change: で許可", shortSHA(c.SHA), lines, files))
		return
	}
	msg := fmt.Sprintf("変更が大きすぎる（%d 行 / %d ファイル、上限 %d 行 / %d ファイル）", lines, files, cfg.Limits.MaxLines, cfg.Limits.MaxFiles)
	needsHuman(c, "approval-size", msg, issues)
}

func checkTestTampering(cfg *Config, c CommitRecord, hardFail func(string, string)) {
	if HasTrailer("TBD-Test-Change", c.Body) {
		return
	}
	touchedTest := false
	for _, p := range c.ChangedFiles {
		if MatchesAny(cfg.TestPathRes, p) {
			touchedTest = true
			break
		}
	}
	if !touchedTest {
		return
	}
	for _, p := range c.DeletedFiles {
		if MatchesAny(cfg.TestPathRes, p) {
			hardFail(c.SHA, "テストファイル "+p+" を削除するには TBD-Test-Change: が必要")
			return
		}
	}
	for _, line := range c.AddedTestLines {
		if MatchesAny(cfg.SkipPatternRes, line) {
			hardFail(c.SHA, "テストの skip/only/xfail 追加には TBD-Test-Change: が必要")
			return
		}
	}
}

func checkSensitivePaths(in CheckCommitsInput, c CommitRecord, issues []int, needsHuman func(CommitRecord, string, string, []int)) {
	if HasReviewedBy(c.Body) {
		return
	}
	protectAll := in.BaseConfigInvalid || c.CommitConfigInvalid
	union := UnionSensitivePatterns(in.CurrentCfg, in.BaseCfg, c.CommitCfg)
	quarantine := false
	var others []string
	for _, p := range c.ChangedFiles {
		if !protectAll && !MatchesAny(union, p) {
			continue
		}
		if p == ".tbd/quarantine" {
			quarantine = true
		} else {
			others = append(others, p)
		}
	}
	if quarantine {
		needsHuman(c, "approval-quarantine", ".tbd/quarantine の変更には人の承認が必要", issues)
	}
	if len(others) > 0 {
		joined := TruncateRunes(strings.Join(others, ", "), sensitiveListMax)
		needsHuman(c, "approval-sensitive-path", "保護パス（"+joined+"）の変更には人の承認が必要", issues)
	}
}

type RedGateResult struct {
	OK      bool
	Message string
}

func EvalRedGate(openIssues []int, commits []CommitRecord) RedGateResult {
	if len(openIssues) == 0 {
		return RedGateResult{OK: true}
	}
	for _, c := range commits {
		if c.IsGenuineRevert {
			continue
		}
		if referencesAnyIssue(c.Body, openIssues) {
			continue
		}
		labels := make([]string, len(openIssues))
		for i, n := range openIssues {
			labels[i] = "#" + strconv.Itoa(n)
		}
		return RedGateResult{
			OK:      false,
			Message: fmt.Sprintf("trunk が赤（%s）。git revert のままのコミットか、該当 issue を参照するコミットだけ許可。衝突を手で直した revert も issue を参照する（違反: %s）", strings.Join(labels, ", "), shortSHA(c.SHA)),
		}
	}
	return RedGateResult{OK: true}
}

func referencesAnyIssue(body string, openIssues []int) bool {
	for _, n := range openIssues {
		needle := "#" + strconv.Itoa(n)
		idx := 0
		for {
			pos := strings.Index(body[idx:], needle)
			if pos < 0 {
				break
			}
			end := idx + pos + len(needle)
			if end == len(body) || body[end] < '0' || body[end] > '9' {
				return true
			}
			idx += pos + 1
		}
	}
	return false
}

type PrePushRef struct {
	LocalRef  string
	LocalSHA  string
	RemoteRef string
	RemoteSHA string
}

func ParsePrePushStdin(data string) ([]PrePushRef, error) {
	var out []PrePushRef
	for raw := range strings.SplitSeq(data, "\n") {
		line := strings.TrimSpace(raw)
		if line == "" {
			continue
		}
		fields := strings.Fields(line)
		if len(fields) != 4 {
			return nil, fmt.Errorf("pre-push: expected 4 fields, got %d", len(fields))
		}
		out = append(out, PrePushRef{
			LocalRef:  fields[0],
			LocalSHA:  fields[1],
			RemoteRef: fields[2],
			RemoteSHA: fields[3],
		})
	}
	return out, nil
}

type PrePushAction int

const (
	PrePushSkip PrePushAction = iota
	PrePushCheck
	PrePushReject
)

type PrePushDecision struct {
	Action        PrePushAction
	DeferApproval bool
	Reason        string
}

func ClassifyPrePushRef(cfg *Config, ref PrePushRef, adminLand, releaseManager bool) PrePushDecision {
	if strings.HasPrefix(ref.RemoteRef, "refs/tags/") {
		return PrePushDecision{Action: PrePushSkip}
	}
	if line := LineBranch(cfg.QueuePrefix); ref.RemoteRef == "refs/heads/"+line {
		if IsZeroSHA(ref.LocalSHA) {
			return PrePushDecision{Action: PrePushReject, Reason: line + " は列の状態なので削除できない"}
		}
		return PrePushDecision{Action: PrePushSkip}
	}
	queueHead := "refs/heads/" + cfg.QueuePrefix
	if strings.HasPrefix(ref.RemoteRef, queueHead) {
		if cfg.Mode != "queue" {
			return PrePushDecision{Action: PrePushReject, Reason: "mode が queue ではないため " + cfg.QueuePrefix + "* へは push できない"}
		}
		if IsZeroSHA(ref.LocalSHA) {
			return PrePushDecision{Action: PrePushSkip}
		}
		return PrePushDecision{Action: PrePushCheck, DeferApproval: true}
	}
	trunkHead := "refs/heads/" + cfg.Trunk
	if ref.RemoteRef == trunkHead {
		if cfg.Mode != "direct" && !adminLand {
			return PrePushDecision{Action: PrePushReject, Reason: cfg.Trunk + " への直接 push は禁止（queue モード。tbd land を使う）"}
		}
		if IsZeroSHA(ref.LocalSHA) {
			return PrePushDecision{Action: PrePushReject, Reason: cfg.Trunk + " は削除できない"}
		}
		return PrePushDecision{Action: PrePushCheck}
	}
	releaseHead := "refs/heads/" + cfg.ReleasePrefix
	if strings.HasPrefix(ref.RemoteRef, releaseHead) {
		if !releaseManager {
			return PrePushDecision{Action: PrePushReject, Reason: cfg.ReleasePrefix + "* の操作には TBD_RELEASE_MANAGER=1 が必要"}
		}
		return PrePushDecision{Action: PrePushSkip}
	}
	if IsZeroSHA(ref.LocalSHA) {
		return PrePushDecision{Action: PrePushSkip}
	}
	return PrePushDecision{Action: PrePushReject, Reason: "許可されていないブランチ " + ref.RemoteRef + " へは push できない"}
}

func ParseAddedDiffLines(diff string) []string {
	var out []string
	for line := range strings.SplitSeq(diff, "\n") {
		if strings.HasPrefix(line, "+") && !strings.HasPrefix(line, "+++ ") {
			out = append(out, line[1:])
		}
	}
	return out
}

func TruncateRunes(s string, limit int) string {
	r := []rune(s)
	if len(r) <= limit {
		return s
	}
	if limit <= 1 {
		return string(r[:limit])
	}
	return string(r[:limit-1]) + "…"
}

func shortSHA(sha string) string {
	return sha[:min(7, len(sha))]
}

func sortedKeys(m map[string]bool) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	slices.Sort(out)
	return out
}

func IsAgentPrivileged(tbdAgent, claudeCode, adminLand, releaseManager string) bool {
	return IsAgent(tbdAgent, claudeCode) && (adminLand == "1" || releaseManager == "1")
}

func ClassifyPrePushRefs(cfg *Config, refs []PrePushRef, adminLand, releaseManager bool) []PrePushDecision {
	out := make([]PrePushDecision, len(refs))
	for i, ref := range refs {
		out[i] = ClassifyPrePushRef(cfg, ref, adminLand, releaseManager)
	}
	return out
}

func UnintegratedAgeWarning(nowUnix, oldestTS int64, maxHours int) (string, bool) {
	ageHours := (nowUnix - oldestTS) / 3600
	if ageHours >= int64(maxHours) {
		return fmt.Sprintf("警告: 未統合のコミットが %d 時間経過している（上限目安 %d 時間）", ageHours, maxHours), true
	}
	return "", false
}

type GuardRefKind int

const (
	GuardRefIgnore GuardRefKind = iota
	GuardRefQueue
	GuardRefReleaseBranch
	GuardRefStrayBranch
	GuardRefReleaseTag
)

func ClassifyGuardRef(refType, refName, queuePrefix, releasePrefix string) GuardRefKind {
	if refType == "branch" {
		if strings.HasPrefix(refName, queuePrefix) {
			return GuardRefQueue
		}
		if strings.HasPrefix(refName, releasePrefix) {
			return GuardRefReleaseBranch
		}
		return GuardRefStrayBranch
	}
	if refType == "tag" && strings.HasPrefix(refName, "v") {
		return GuardRefReleaseTag
	}
	return GuardRefIgnore
}

func IsValidReleaseTag(ver string) bool {
	return len(ver) >= 2 && ver[0] == 'v' && ver[1] >= '0' && ver[1] <= '9'
}
