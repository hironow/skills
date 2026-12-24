package main

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net/url"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/hironow/skills/trunk-based-development/assets/tbd/core"
)

// lineRenewEvery is less than the time that is left when core.Line.Renew starts to write.
const lineRenewEvery = 4 * time.Minute

// maxLineFailures in a row end the wait for the turn.
const maxLineFailures = 60

var (
	errNothingToLand  = errors.New("trunk に入れるコミットはない")
	errWithdrawn      = errors.New("この変更は queue から取り下げられた。入れるなら、もう一度 tbd land を実行する")
	errRebaseConflict = errors.New("rebase が衝突した。解いて git rebase --continue してから再実行する")
)

// lander takes the commits of one working tree through the line, the queue, and its checks.
type lander struct {
	root, slug     string
	cfg            *core.Config
	gh             *ghClient
	poll           time.Duration
	renewEvery     time.Duration
	noWait, urgent bool
	stdout, stderr io.Writer
}

func (l lander) land() int {
	lastRun, last := int64(0), submission{}
	for {
		sub, code := l.enter(last)
		if sub == nil {
			return code
		}
		if l.noWait {
			fmt.Fprintf(l.stdout, "queue に出した: %s（結果: gh run list --workflow tbd-queue.yaml --commit %s）\n", sub.branch, sub.sha)
			return core.ExitOK
		}
		fmt.Fprintf(l.stdout, "▶ CI の判定を待つ: %s\n", sub.branch)
		runID := l.waitForQueueRun(*sub, lastRun)
		if runID == 0 {
			fmt.Fprintf(l.stderr, "✗ TBD: tbd-queue の実行が見つからない。%s は queue に残してあるので出し直さない\n", sub.branch)
			return core.ExitNoResult
		}
		if code, stale := l.watch(*sub, runID); !stale {
			return code
		}
		lastRun, last = runID, *sub
		fmt.Fprintf(l.stdout, "… 先に別の変更が入った。番号 %d のまま、rebase して出し直す\n", sub.number)
	}
}

// enter waits until it is the change's turn and pushes it to the queue. Without a submission the exit code says why.
// last is the submission of this terminal that could not land.
func (l lander) enter(last submission) (*submission, int) {
	joined, told, failures := last, "", 0
	for {
		entry, err := l.join(joined.number, last)
		switch {
		case err == nil:
			joined, failures = l.submission(entry), 0
		case errors.Is(err, errLineMoved):
			continue
		case errors.Is(err, errNothingToLand):
			fmt.Fprintln(l.stdout, "✓ "+err.Error())
			joined.release(l.stderr)
			return nil, core.ExitOK
		case errors.Is(err, errWithdrawn):
			fmt.Fprintln(l.stderr, "✗ TBD: "+err.Error())
			return nil, core.ExitViolation
		case errors.Is(err, errRebaseConflict):
			fmt.Fprintln(l.stderr, "✗ TBD: "+err.Error())
			joined.release(l.stderr)
			return nil, core.ExitViolation
		case joined.number == 0 || failures == maxLineFailures:
			fmt.Fprintf(l.stderr, "✗ TBD: queue に出せない: %v\n", err)
			return nil, core.ExitConfigError
		default:
			fmt.Fprintf(l.stderr, "! TBD: 順番を確かめられない。もう一度試す: %v\n", err)
			failures++
			l.pause()
			continue
		}

		switch entry.Outcome {
		case core.JoinFoundRun:
			return &joined, core.ExitOK
		case core.JoinTaken:
			fmt.Fprintf(l.stderr, "✗ TBD: 同じ変更（番号 %d）の別のコミットを検証中。その結果を待ってから実行する\n", entry.Number)
			return nil, core.ExitViolation
		case core.JoinTurn:
			return l.push(joined)
		case core.JoinWaiting:
		}
		if l.noWait {
			joined.release(l.stderr)
			fmt.Fprintf(l.stderr, "✗ TBD: queue に出さなかった: %s。番号 %d は残る。--no-wait を付けずに実行すると、順番を待つ\n", entry.Why, entry.Number)
			return nil, core.ExitViolation
		}
		if entry.Why != told {
			fmt.Fprintf(l.stdout, "▶ 順番を待つ: 番号 %d（%s）\n", entry.Number, entry.Why)
			told = entry.Why
		}
		l.pause()
	}
}

// join reads the line before it fetches the trunk: a change that is gone from the line is then on the trunk that is fetched.
func (l lander) join(number int, last submission) (landingEntry, error) {
	state, err := readLine(l.root, l.cfg.QueuePrefix)
	if err != nil {
		return landingEntry{}, err
	}
	if state.line.Submitted(last.number, last.sha) {
		return landingEntry{}, l.giveUp(last)
	}
	head, err := l.rebase()
	if err != nil {
		return landingEntry{}, err
	}
	patch, err := gitPatchID(l.root, "origin/"+l.cfg.Trunk, head)
	if err != nil {
		return landingEntry{}, err
	}
	now := time.Now().Unix()
	if state.line.TakenOver(number, now, last.sha, head) {
		return landingEntry{Entry: core.Entry{Number: number, Outcome: core.JoinTaken}}, nil
	}
	entry := state.line.Enter(patch, head, now, state.Queued, l.urgent)
	return landingEntry{Entry: entry, head: head}, pushLine(l.root, l.cfg.QueuePrefix, state, entry.Line)
}

// giveUp does what the run of a stale submission could not do. The error says how to go on.
func (l lander) giveUp(stale submission) error {
	withdrawn, err := stale.overtaken("trunk が先に進んだ", l.gh, l.slug, l.stderr)
	if err != nil {
		return err
	}
	if withdrawn {
		return errWithdrawn
	}
	return errLineMoved
}

// landingEntry is the change's entry in the line and the commit it was made for.
type landingEntry struct {
	core.Entry
	head string
}

func (l lander) submission(e landingEntry) submission {
	return submission{root: l.root, branch: l.cfg.QueuePrefix + core.SubmissionName(e.Number, e.head), sha: e.head, cfg: l.cfg, number: e.Number}
}

func (l lander) rebase() (string, error) { return gitRebaseOn(l.root, l.cfg.Trunk) }

func (l lander) push(sub submission) (*submission, int) {
	ctx, cancel := context.WithTimeout(context.Background(), queuePushTimeout)
	defer cancel()
	if output, err := gitPushQueueRef(ctx, l.root, sub.branch); err != nil {
		sub.abandon(l.stderr)
		reportFailedPush(output, err, l.stderr)
		return nil, core.ExitViolation
	}
	return &sub, core.ExitOK
}

// watch waits for the end of the run. stale means that the commit was overtaken and has to be submitted again.
func (l lander) watch(sub submission, runID int64) (code int, stale bool) {
	runInfo := l.waitForRunCompletion(sub, runID)
	trunk := "origin/" + l.cfg.Trunk
	_, _ = gitRun(gitFetchTimeout, l.root, "fetch", "--quiet", "origin", l.cfg.Trunk)
	onTrunk := gitIsAncestor(l.root, sub.sha, trunk)
	if runInfo.Conclusion == "success" && onTrunk {
		_, _ = gitRun(defaultCmdTimeout, l.root, "rebase", "--quiet", trunk)
		res, _ := gitRun(defaultCmdTimeout, l.root, "log", "-1", "--format=%h %s", sub.sha)
		fmt.Fprintf(l.stdout, "✓ trunk に入った: %s\n", strings.TrimSpace(string(res.stdout)))
		return core.ExitOK, false
	}

	failed := l.gh.failedRun(l.slug, runID, runInfo.RunAttempt)
	for _, reason := range failed.Unread {
		fmt.Fprintf(l.stderr, "! TBD: ログを取れなかった: %s\n", reason)
	}
	lsRemote, _ := gitRun(defaultCmdTimeout, l.root, "ls-remote", "--exit-code", "origin", "refs/heads/"+sub.branch)
	queueExists := lsRemote.exitCode != lsRemoteNoMatch

	result := core.ClassifyLandFailure(failed, runInfo.Conclusion, queueExists, onTrunk)
	check := externalCheckAt(l.root, sub.sha)
	var goesOn bool
	switch result {
	case core.LandWaitsForResult:
		fmt.Fprintf(l.stdout, "▶ %s の結果を待つ（最長 %d 分。runner は使わない）\n", check.Name, check.WaitMinutes)
		goesOn = l.waitForNextAttempt(sub, runInfo, func(r ghWorkflowRun) bool {
			return core.ResultIsOverdue(r.CreatedAt, check.WaitMinutes, time.Now())
		})
	case core.LandFrozen:
		fmt.Fprintf(l.stdout, "⏸ %s は検査に通ったが、trunk は凍結中。障害の issue で指定されるか、凍結が解けたら、続きから進む\n", sub.sha)
		goesOn = l.waitForNextAttempt(sub, runInfo, func(ghWorkflowRun) bool { return false })
	}
	if goesOn {
		return l.watch(sub, runID)
	}
	if result != core.LandAwaiting && result != core.LandStale {
		sub.release(l.stderr)
	}
	switch result {
	case core.LandAwaiting:
		printAwaitingSummary(failed.LogText(), sub.branch, l.stdout, l.stderr)
		if core.ReasonToWait(failed.Jobs) != core.WaitsForApproval {
			fmt.Fprintln(l.stdout, core.FormatApprovalNextHint(strconv.FormatInt(runID, 10)))
		}
		return core.ExitAwaiting, false
	case core.LandFrozen:
		return core.ExitAwaiting, false
	case core.LandStale:
		return core.ExitViolation, true
	case core.LandWaitsForResult:
		fmt.Fprintf(l.stderr, "! TBD: %s の結果が %d 分たっても出ない。%s は queue に残してある\n", check.Name, check.WaitMinutes, sub.branch)
		fmt.Fprintf(l.stderr, "! TBD: 人が検査の側を確かめてから gh run rerun %d --failed で検証をやり直す（出し直さない）\n", runID)
		fmt.Fprintf(l.stdout, "TBD-NO-RESULT %d\n", runID)
		return core.ExitNoResult, false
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

// waitForQueueRun returns the newest run that came after lastRun, or 0. A commit that is submitted again without a rebase
// has the same branch and the same SHA, so the run that gave it up is still in the list.
func (l lander) waitForQueueRun(sub submission, lastRun int64) int64 {
	q := url.Values{}
	q.Set("branch", sub.branch)
	q.Set("head_sha", sub.sha)
	q.Set("per_page", "1")
	for range 60 {
		if runs, err := l.gh.listWorkflowRuns(l.slug, "tbd-queue.yaml", q); err == nil && len(runs) > 0 && runs[0].ID > lastRun {
			return runs[0].ID
		}
		l.pause()
	}
	return 0
}

func (l lander) waitForRunCompletion(sub submission, runID int64) ghWorkflowRun {
	return l.pollRun(sub, ghWorkflowRun{ID: runID}, func(r ghWorkflowRun) bool { return r.Status == "completed" })
}

// waitForNextAttempt waits until approve-requeue starts the run again. It returns false when it gives up before.
func (l lander) waitForNextAttempt(sub submission, run ghWorkflowRun, giveUp func(ghWorkflowRun) bool) bool {
	next := l.pollRun(sub, run, func(r ghWorkflowRun) bool { return r.RunAttempt > run.RunAttempt || giveUp(r) })
	return next.RunAttempt > run.RunAttempt
}

// pollRun reads the run until it is done, and keeps the change's place in the line meanwhile. When GitHub does not
// answer, done gets the run as it was last read, so that a deadline still passes.
func (l lander) pollRun(sub submission, run ghWorkflowRun, done func(ghWorkflowRun) bool) ghWorkflowRun {
	renewed := time.Now()
	for {
		r, err := l.gh.getWorkflowRun(l.slug, run.ID)
		if err == nil {
			run = r
		}
		if done(run) {
			return run
		}
		if err == nil && time.Since(renewed) >= l.renewEvery {
			sub.renew(l.stderr)
			renewed = time.Now()
		}
		if l.poll == 0 {
			return run
		}
		l.pause()
	}
}

func (l lander) pause() { time.Sleep(l.poll) }

// gitRebaseOn puts the commits of the working tree on the newest trunk and returns their head.
func gitRebaseOn(root, trunk string) (string, error) {
	if res, err := gitRun(gitFetchTimeout, root, "fetch", "--quiet", "origin", trunk); err != nil {
		return "", gitFailure("fetch "+trunk, res, err)
	}
	trunk = "origin/" + trunk
	if _, err := gitRun(defaultCmdTimeout, root, "rebase", "--quiet", trunk); err != nil {
		return "", errRebaseConflict
	}
	shas, err := gitRevListReverse(root, []string{trunk + "..HEAD"})
	if err != nil {
		return "", err
	}
	if len(shas) == 0 {
		return "", errNothingToLand
	}
	return shas[len(shas)-1], nil
}

// gitPatchID identifies the change that head makes to base. A rebase keeps it. The author's time tells apart two changes
// that replace the same text in two places.
func gitPatchID(root, base, head string) (string, error) {
	diff, err := gitRun(defaultCmdTimeout, root, "diff-tree", "-p", "-U0", "--full-index", "--no-ext-diff", "--no-textconv", "--no-renames", base, head)
	if err != nil {
		return "", gitFailure("diff-tree", diff, err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), defaultCmdTimeout)
	defer cancel()
	id, err := runExec(ctx, "", withoutGitEnv(os.Environ()), bytes.NewReader(diff.stdout), "git", "-C", root, "patch-id", "--verbatim")
	if err != nil {
		return "", gitFailure("patch-id", id, err)
	}
	written, err := gitRun(defaultCmdTimeout, root, "show", "-s", "--format=%at", head, "--")
	if err != nil {
		return "", gitFailure("show", written, err)
	}
	patch, _, _ := strings.Cut(string(id.stdout), " ")
	return patch + "@" + strings.TrimSpace(string(written.stdout)), nil
}
