package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/hironow/skills/trunk-based-development/assets/tbd/core"
)

var (
	errNothingToLand  = errors.New("trunk に入れるコミットはない")
	errRebaseConflict = errors.New("rebase が衝突した。解いて git rebase --continue してから再実行する")
)

// lander takes the commits of one working tree through the queue and its checks.
type lander struct {
	root, slug     string
	cfg            *core.Config
	gh             *ghClient
	poll           time.Duration
	noWait         bool
	stdout, stderr io.Writer
}

func (l lander) land() int {
	for attempt := 1; attempt <= 3; attempt++ {
		sha, err := l.rebase()
		switch {
		case err == nil:
		case errors.Is(err, errNothingToLand):
			fmt.Fprintln(l.stdout, "✓ "+err.Error())
			return core.ExitOK
		case errors.Is(err, errRebaseConflict):
			fmt.Fprintln(l.stderr, "✗ TBD: "+err.Error())
			return core.ExitViolation
		default:
			fmt.Fprintf(l.stderr, "✗ TBD: queue に出せない: %v\n", err)
			return core.ExitConfigError
		}
		sub := submission{root: l.root, branch: l.cfg.QueuePrefix + sha[:min(12, len(sha))], sha: sha, cfg: l.cfg}
		if !l.push(sub) {
			return core.ExitViolation
		}
		if l.noWait {
			fmt.Fprintf(l.stdout, "queue に出した: %s（結果: gh run list --workflow tbd-queue.yaml --commit %s）\n", sub.branch, sub.sha)
			return core.ExitOK
		}
		fmt.Fprintf(l.stdout, "▶ CI の判定を待つ: %s\n", sub.branch)
		code, stale := l.watch(sub)
		if !stale {
			return code
		}
		fmt.Fprintf(l.stdout, "… trunk が先に進んだので rebase して出し直す（%d/3）\n", attempt)
	}
	fmt.Fprintln(l.stderr, "✗ TBD: 3 回続けて trunk に追い越された。少し待ってから再実行する")
	return core.ExitViolation
}

// rebase puts the commits on the newest trunk and returns their head.
func (l lander) rebase() (string, error) {
	trunk := "origin/" + l.cfg.Trunk
	if res, err := gitRun(gitFetchTimeout, l.root, "fetch", "--quiet", "origin", l.cfg.Trunk); err != nil {
		return "", gitFailure("fetch "+l.cfg.Trunk, res, err)
	}
	if _, err := gitRun(defaultCmdTimeout, l.root, "rebase", "--quiet", trunk); err != nil {
		return "", errRebaseConflict
	}
	shas, err := gitRevListReverse(l.root, []string{trunk + "..HEAD"})
	if err != nil {
		return "", err
	}
	if len(shas) == 0 {
		return "", errNothingToLand
	}
	return shas[len(shas)-1], nil
}

func (l lander) push(sub submission) bool {
	ctx, cancel := context.WithTimeout(context.Background(), queuePushTimeout)
	defer cancel()
	output, err := gitPushQueueRef(ctx, l.root, sub.branch)
	if err != nil {
		reportFailedPush(output, err, l.stderr)
	}
	return err == nil
}

// watch waits for the end of the run. stale means that the commit was overtaken and has to be submitted again.
func (l lander) watch(sub submission) (code int, stale bool) {
	runID := l.waitForQueueRun(sub)
	if runID == 0 {
		fmt.Fprintf(l.stderr, "✗ TBD: tbd-queue の実行が見つからない。%s は queue に残してあるので出し直さない\n", sub.branch)
		return core.ExitNoResult, false
	}
	runInfo := l.waitForRunCompletion(runID)
	trunk := "origin/" + l.cfg.Trunk
	_, _ = gitRun(gitFetchTimeout, l.root, "fetch", "--quiet", "origin", l.cfg.Trunk)
	onTrunk := gitIsAncestor(l.root, sub.sha, trunk)
	if runInfo.Conclusion == "success" && onTrunk {
		_, _ = gitRun(defaultCmdTimeout, l.root, "rebase", "--quiet", trunk)
		res, _ := gitRun(defaultCmdTimeout, l.root, "log", "-1", "--format=%h %s", sub.sha)
		fmt.Fprintf(l.stdout, "✓ trunk に入った: %s\n", strings.TrimSpace(string(res.stdout)))
		return core.ExitOK, false
	}

	failed := l.gh.failedRun(l.slug, runID)
	for _, reason := range failed.Unread {
		fmt.Fprintf(l.stderr, "! TBD: ログを取れなかった: %s\n", reason)
	}
	lsRemote, _ := gitRun(defaultCmdTimeout, l.root, "ls-remote", "--exit-code", "origin", "refs/heads/"+sub.branch)
	queueExists := lsRemote.exitCode != lsRemoteNoMatch

	switch core.ClassifyLandFailure(failed, runInfo.Conclusion, queueExists, onTrunk) {
	case core.LandAwaiting:
		printAwaitingSummary(failed.LogText(), sub.branch, l.stdout, l.stderr)
		if !core.IsAwaitingOnly(failed.Jobs) {
			fmt.Fprintln(l.stdout, core.FormatApprovalNextHint("false", strconv.FormatInt(runID, 10)))
		}
		return core.ExitAwaiting, false
	case core.LandStale:
		return core.ExitViolation, true
	case core.LandNoResult:
		printFailedSteps(failed.Logs, l.stderr)
		fmt.Fprintf(l.stderr, "! TBD: 検証か、その後の処理が途中で止まった。不合格とは限らない（上のログ）。%s は queue に残してある\n", sub.branch)
		fmt.Fprintf(l.stderr, "! TBD: 人が原因を確かめてから gh run rerun %d --failed で検証をやり直す（出し直さない）\n", runID)
		fmt.Fprintf(l.stdout, "TBD-NO-RESULT %d\n", runID)
		return core.ExitNoResult, false
	case core.LandPostWarn:
		printFailedSteps(failed.Logs, l.stderr)
		fmt.Fprintf(l.stderr, "! TBD: trunk には入った（%s）。ただし queue の後処理が失敗した\n", sub.sha[:min(7, len(sub.sha))])
		return core.ExitOK, false
	case core.LandUnread:
		printFailedSteps(failed.Logs, l.stderr)
		fmt.Fprintf(l.stderr, "✗ TBD: ログを取れず、結果が分からない。gh run view %d で確かめる（確かめるまで出し直さない）\n", runID)
		return core.ExitConfigError, false
	default:
		printFailedSteps(failed.Logs, l.stderr)
		fmt.Fprintln(l.stderr, "✗ TBD: queue で不合格（上記）。ローカルで直し、ビルドが通ってから再実行する")
		return core.ExitViolation, false
	}
}

func (l lander) waitForQueueRun(sub submission) int64 {
	q := url.Values{}
	q.Set("branch", sub.branch)
	q.Set("head_sha", sub.sha)
	q.Set("per_page", "1")
	for range 60 {
		if runs, err := l.gh.listWorkflowRuns(l.slug, "tbd-queue.yaml", q); err == nil && len(runs) > 0 {
			return runs[0].ID
		}
		l.pause()
	}
	return 0
}

func (l lander) waitForRunCompletion(runID int64) ghWorkflowRun {
	for {
		r, err := l.gh.getWorkflowRun(l.slug, runID)
		if err == nil && r.Status == "completed" {
			return r
		}
		if l.poll == 0 {
			return r
		}
		l.pause()
	}
}

func (l lander) pause() { time.Sleep(l.poll) }
