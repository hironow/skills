package main

import (
	"errors"
	"fmt"
	"io"
	"os"
	"strings"

	"github.com/hironow/skills/trunk-based-development/assets/tbd/core"
)

func runOnRed(args []string, stderr io.Writer) int {
	if len(args) == 1 && args[0] == "no-result" {
		return reportNoTrunkResult(stderr)
	}
	if len(args) != 0 {
		fmt.Fprintln(stderr, "usage: tbd on-red [no-result]")
		return core.ExitConfigError
	}
	root, err := currentRepoRoot()
	if err != nil {
		fmt.Fprintf(stderr, "tbd on-red: %v\n", err)
		return core.ExitConfigError
	}
	cfg, err := loadConfig(root)
	if err != nil {
		fmt.Fprintf(stderr, "tbd on-red: %v\n", err)
		return core.ExitConfigError
	}
	slug, err := resolveRepoSlug(root)
	if err != nil {
		fmt.Fprintf(stderr, "tbd on-red: %v\n", err)
		return core.ExitConfigError
	}
	ev, _ := loadGitHubEvent()
	redSHA := core.FirstNonEmpty(os.Getenv("RED_SHA"), os.Getenv("GITHUB_SHA"))
	refName := os.Getenv("GITHUB_REF_NAME")
	before := core.FirstNonEmpty(os.Getenv("BEFORE"), ev.Before)
	autoRevert := os.Getenv("AUTO_REVERT") != "false"
	runURL := currentRunURL(slug)
	if redSHA == "" || refName == "" {
		fmt.Fprintln(stderr, "tbd on-red: RED_SHA/GITHUB_SHA and GITHUB_REF_NAME are required")
		return core.ExitConfigError
	}

	_, _ = gitRun(defaultCmdTimeout, root, "config", "user.name", core.BotUserName)
	_, _ = gitRun(defaultCmdTimeout, root, "config", "user.email", core.BotUserEmail)

	gh := newGHClient()
	_ = gh.ensureLabel(slug, core.LabelSpec{Name: "trunk-red", Color: "B60205", Description: "trunk のビルドが赤"})
	login := gh.commitAuthorLogin(slug, redSHA)
	_, authorEmail, redSubject, _, _ := gitCommitMeta(root, redSHA)
	authorNameRes, _ := gitRun(defaultCmdTimeout, root, "log", "-1", "--format=%an", redSHA)
	who := strings.TrimSpace(string(authorNameRes.stdout))
	if login != "" {
		who = "@" + login
	}
	short := redSHA[:min(7, len(redSHA))]
	note := fmt.Sprintf("<!-- tbd-red-sha: %s -->\n🔴 `%s` が赤: `%s` %s\n作者: %s ／ ビルド: %s\n修正か revert 以外は入れない（push も queue も止まる）。ローカル作業は last-green を基点にする: `git fetch origin %s '+refs/tbd/*:refs/tbd/*' && git rebase --onto refs/tbd/last-green origin/%s`\n目標は 10 分以内に緑へ戻すこと。直すより先に戻す。",
		redSHA, refName, short, redSubject, who, runURL, cfg.Trunk, cfg.Trunk)

	issue, err := ensureRedIssue(gh, slug, refName, short, login, note)
	if err != nil {
		fmt.Fprintf(stderr, "tbd on-red: create issue: %v\n", err)
		return core.ExitViolation
	}
	comment := func(msg string) { _ = gh.createIssueComment(slug, issue, msg) }

	if ok, reason := core.ShouldAutoRevert(refName, cfg.Trunk, autoRevert, authorEmail, redSubject); !ok {
		comment(reason)
		return core.ExitOK
	}

	if _, err := gitRun(gitFetchTimeout, root, "fetch", "--quiet", "--force", "origin", cfg.Trunk, "+refs/tbd/*:refs/tbd/*"); err != nil {
		fmt.Fprintf(stderr, "tbd on-red: fetch failed\n")
		return core.ExitViolation
	}
	if _, err := gitRun(defaultCmdTimeout, root, "checkout", "--quiet", "-B", cfg.Trunk, "origin/"+cfg.Trunk); err != nil {
		fmt.Fprintf(stderr, "tbd on-red: checkout failed\n")
		return core.ExitViolation
	}

	base, ok := resolveRevertBase(root, newestGreen(root, gh, slug, cfg.Trunk, stderr), redSHA, before, comment)
	if !ok {
		return core.ExitOK
	}

	alreadyRes, _ := gitRun(defaultCmdTimeout, root, "log", "--format=%B", redSHA+"..HEAD", "--")
	candRes, err := gitRun(defaultCmdTimeout, root, "rev-list", "--no-merges", base+".."+redSHA, "--")
	if err != nil {
		fmt.Fprintf(stderr, "tbd on-red: rev-list failed\n")
		return core.ExitViolation
	}
	candidates := core.ParseNonEmptyLines(string(candRes.stdout))
	pending := core.PendingReverts(candidates, string(alreadyRes.stdout))
	if len(pending) == 0 {
		comment("ℹ️ 既に revert 済み")
		return core.ExitOK
	}

	rev, exitCode := createAutoRevertCommit(root, short, issue, pending, comment)
	if rev == "" {
		return exitCode
	}
	return publishAutoRevert(root, slug, rev, cfg, gh, pending, comment)
}

// reportNoTrunkResult does not load the config: an unreadable config is one reason for no result.
func reportNoTrunkResult(stderr io.Writer) int {
	root, err := currentRepoRoot()
	if err != nil {
		fmt.Fprintf(stderr, "tbd on-red: %v\n", err)
		return core.ExitConfigError
	}
	slug, err := resolveRepoSlug(root)
	if err != nil {
		fmt.Fprintf(stderr, "tbd on-red: %v\n", err)
		return core.ExitConfigError
	}
	sha := os.Getenv("GITHUB_SHA")
	body := fmt.Sprintf("⚠ `%s` に入ったあとの検査が、結果を出す前に止まった（準備の失敗、時間切れ、ランナーが落ちた、など）。赤ではないので revert しない。人が原因を確かめて、次のコミットを入れる前に `gh run rerun %s` でやり直す: %s", os.Getenv("GITHUB_REF_NAME"), os.Getenv("GITHUB_RUN_ID"), currentRunURL(slug))
	if err := newGHClient().createCommitComment(slug, sha, body); err != nil {
		fmt.Fprintf(stderr, "tbd on-red: comment on %s: %v\n", sha, err)
		return core.ExitViolation
	}
	return core.ExitOK
}

func ensureRedIssue(gh *ghClient, slug, refName, short, login, note string) (int, error) {
	openNums, _ := gh.openIssuesByLabel(slug, "trunk-red")
	if len(openNums) > 0 {
		_ = gh.createIssueComment(slug, openNums[0], note)
		return openNums[0], nil
	}
	title := fmt.Sprintf("🔴 %s is red (%s)", refName, short)
	var assignees []string
	if login != "" {
		assignees = []string{login}
	}
	issue, err := gh.createIssue(slug, title, note, []string{"trunk-red"}, assignees)
	if err != nil {
		issue, err = gh.createIssue(slug, title, note, []string{"trunk-red"}, nil)
	}
	return issue, err
}

// newestGreen returns the newest commit of the trunk whose check passed, or nothing when there is no last-green yet. last-green can be
// older: see errWorkflowsOfNoBranch.
func newestGreen(root string, gh *ghClient, slug, trunk string, stderr io.Writer) string {
	lastGreen, err := gitRevParse(root, core.LastGreenRef+"^{commit}")
	if err != nil {
		return ""
	}
	landed, err := gitRevListReverse(root, []string{lastGreen + "..origin/" + trunk})
	passed, unread := gh.passedCommits(slug, trunkCheck)
	if err := errors.Join(err, unread); err != nil {
		fmt.Fprintf(stderr, "! TBD: last-green の後に緑だったコミットを読めないので、last-green を基点にする: %v\n", err)
	}
	return core.NewestGreen(lastGreen, landed, passed)
}

func resolveRevertBase(root, green, redSHA, before string, comment func(string)) (string, bool) {
	hasGreen := green != ""
	var redInGreen, beforeInGreen bool
	if hasGreen {
		redInGreen = gitIsAncestor(root, redSHA, green)
		if !redInGreen && before != "" && before != core.ZeroSHA && before != core.ZeroSHA256 {
			beforeInGreen = gitIsAncestor(root, before, green)
		}
	}
	base, msg, ok := core.DecideRevertBase(before, green, hasGreen, redInGreen, beforeInGreen)
	if !ok {
		comment(msg)
	}
	return base, ok
}

func createAutoRevertCommit(root, short string, issue int, pending []string, comment func(string)) (string, int) {
	for _, c := range pending {
		if _, err := gitRun(defaultCmdTimeout, root, "revert", "--no-commit", c); err != nil {
			_, _ = gitRun(defaultCmdTimeout, root, "revert", "--abort")
			_, _ = gitRun(defaultCmdTimeout, root, "reset", "--hard", "--quiet", "HEAD")
			comment(fmt.Sprintf("⚠️ 自動 revert が衝突した。build cop が手動で revert すること: `git revert %s`", strings.Join(pending, " ")))
			return "", core.ExitViolation
		}
	}
	if _, err := gitRun(defaultCmdTimeout, root, "diff", "--cached", "--quiet"); err == nil {
		comment("ℹ️ revert しても差分なし")
		return "", core.ExitOK
	}

	var summaryLines, revertLines []string
	for _, c := range pending {
		r, _ := gitRun(defaultCmdTimeout, root, "log", "-1", "--format=- %h %s", c)
		summaryLines = append(summaryLines, strings.TrimSpace(string(r.stdout)))
		revertLines = append(revertLines, "This reverts commit "+c+".")
	}
	if _, err := gitRun(defaultCmdTimeout, root, "commit", "--quiet",
		"-m", fmt.Sprintf("Revert %s: trunk が赤のため自動 revert", short),
		"-m", strings.Join(summaryLines, "\n"),
		"-m", strings.Join(revertLines, "\n"),
		"-m", fmt.Sprintf("Refs #%d", issue)); err != nil {
		comment("⚠️ 自動 revert コミットの作成に失敗。build cop が手動対応すること")
		return "", core.ExitViolation
	}
	rev, _ := gitRevParse(root, "HEAD")
	return rev, core.ExitOK
}

func publishAutoRevert(root, slug, rev string, cfg *core.Config, gh *ghClient, pending []string, comment func(string)) int {
	count, revShort := len(pending), rev[:min(7, len(rev))]
	notPushed := func(res cmdResult, err error) int {
		comment(fmt.Sprintf("⚠️ 自動 revert を push できなかった。build cop が手動で revert すること: `git revert %s`\n理由: %v", strings.Join(pending, " "), gitFailure("push", res, err)))
		return core.ExitViolation
	}
	if cfg.Mode == "queue" {
		ref := cfg.QueuePrefix + "revert-" + rev[:min(12, len(rev))]
		if res, err := gitRun(gitFetchTimeout, root, "push", "--quiet", "origin", "HEAD:refs/heads/"+ref); err != nil {
			return notPushed(res, err)
		}
		if err := gh.dispatchWorkflow(slug, "tbd-queue.yaml", ref); err != nil {
			comment(fmt.Sprintf("⚠️ 自動 revert `%s`（%d commits）を queue に出したが、検証を起動できなかった（%v）。このままでは trunk に入らない。人が `gh workflow run tbd-queue.yaml --ref %s` で起動する", revShort, count, err, ref))
			return core.ExitViolation
		}
		comment(fmt.Sprintf("↩️ 自動 revert `%s`（%d commits）を queue に出した（`%s`）。検証が通れば trunk に入る。作者はローカルで直して出し直す", revShort, count, ref))
		return core.ExitOK
	}

	var res cmdResult
	var err error
	for range 5 {
		if res, err = gitRun(gitFetchTimeout, root, "push", "--quiet", "origin", "HEAD:"+cfg.Trunk); err == nil {
			break
		}
		if _, err := gitRun(defaultCmdTimeout, root, "pull", "--quiet", "--rebase", "origin", cfg.Trunk); err != nil {
			_, _ = gitRun(defaultCmdTimeout, root, "rebase", "--abort")
			break
		}
	}
	if err != nil {
		return notPushed(res, err)
	}
	finalHead, _ := gitRevParse(root, "HEAD")
	revShort = finalHead[:min(7, len(finalHead))]
	if err := gh.dispatchWorkflow(slug, trunkCheck, cfg.Trunk); err != nil {
		comment(fmt.Sprintf("⚠️ 自動 revert: `%s`（%d commits）を trunk に入れたが、緑に戻ったかの検証を起動できなかった（%v）。人が `gh workflow run %s --ref %s` で起動する", revShort, count, err, trunkCheck, cfg.Trunk))
		return core.ExitViolation
	}
	comment(fmt.Sprintf("↩️ 自動 revert: `%s`（%d commits）。再検証を起動した。作者はローカルで直して再 push する", revShort, count))
	return core.ExitOK
}
