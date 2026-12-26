package main

import (
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/hironow/skills/trunk-based-development/assets/tbd/core"
)

func (t terminal) land() int {
	c, err := t.readChange()
	for err == nil {
		var sub core.LineChange
		if sub, err = t.submit(&c); err != nil {
			break
		}
		c.number = sub.Number
		branch := t.branchOf(sub)
		fmt.Fprintf(t.stdout, "変更 %d として queue に出した。取り下げる時は bash .tbd/bin/tbd withdraw %d\n", sub.Number, sub.Number)
		if t.noWait {
			fmt.Fprintf(t.stdout, "queue の枝: %s（結果: gh run list --workflow tbd-queue.yaml --commit %s）\n", branch, sub.SHA)
			return core.ExitOK
		}
		fmt.Fprintf(t.stdout, "▶ CI の判定を待つ: %s\n", branch)
		code, again := t.follow(c, sub)
		if !again {
			return code
		}
		fmt.Fprintf(t.stdout, "… 番号 %d のまま、手元のコミットで出し直す\n", sub.Number)
		c.checked = false
	}
	return t.explain(err)
}

func (t terminal) explain(err error) int {
	if exit, ok := errors.AsType[errExit](err); ok {
		return int(exit)
	}
	switch {
	case errors.Is(err, errNothingToLand):
		fmt.Fprintln(t.stdout, "✓ "+err.Error())
		return core.ExitOK
	case errors.Is(err, errRebaseConflict), errors.Is(err, errOtherWording), errors.Is(err, errWithdrawn):
		fmt.Fprintln(t.stderr, "✗ TBD: "+err.Error())
		return core.ExitViolation
	default:
		fmt.Fprintf(t.stderr, "✗ TBD: queue に出せない: %v\n", err)
		return core.ExitConfigError
	}
}

// follower watches the line for one change and does the part of a job of CI that died.
type follower struct {
	terminal
	since map[string]time.Time
	// looked is when the follower read the runs last. GitHub limits such requests, but not how often git reads the line.
	looked time.Time
	said   map[string]bool
}

func (t terminal) follower() *follower {
	return &follower{terminal: t, since: map[string]time.Time{}, said: map[string]bool{}}
}

// follow waits until the submission landed or cannot land. again means that the change has to be submitted again.
func (t terminal) follow(c change, sub core.LineChange) (code int, again bool) {
	f := t.follower()
	for ; ; t.pause() {
		state, err := t.readLine(t.failures)
		if err != nil {
			fmt.Fprintf(t.stderr, "✗ TBD: 列を読めず、結果が分からない。%s は queue に残してあるので出し直さない: %v\n", t.branchOf(sub), err)
			return core.ExitConfigError, false
		}
		var fate core.Fate
		switch sub, fate = state.line.Fate(sub); fate {
		case core.FateReturned:
			fmt.Fprintf(t.stdout, "… 変更 %d は差し戻された（%s）\n", sub.Number, sub.WhyReturned())
			return core.ExitOK, true
		case core.FateRestacked:
			fmt.Fprintf(t.stdout, "… 変更 %d は積み直された（%s）。続けて待つ: %s\n", sub.Number, sub.Reason.Words(), t.branchOf(sub))
			continue
		case core.FateGone:
			return t.explainGone(c, t.lastKnown(state, sub)), false
		case core.FateWithdrawn:
			return t.explain(errWithdrawn), false
		case core.FateNeedsPerson:
			run, failed, err := t.readFailedRun(sub)
			if t.changedSince(sub) {
				continue
			}
			return t.explainWait(sub, run, failed, err), false
		case core.FateWaits:
		}
		if wait := state.line.WaitsFor(sub.Number); wait != "" {
			f.sayOnce("⏸ 検査は終わった。次を待つ: " + wait)
		}
		if stuck := f.standIn(state, sub); stuck.SHA != "" && t.stopWaiting(sub) {
			return t.explainStuck(stuck), false
		}
	}
}

// changedSince reports whether sub got another result while the terminal read about its run: somebody can approve it then.
func (t terminal) changedSince(sub core.LineChange) bool {
	state, err := readLine(t.root, t.cfg.QueuePrefix)
	if err != nil {
		return false
	}
	now, fate := state.line.Fate(sub)
	return fate != core.FateNeedsPerson || now.Result != sub.Result
}

// stopWaiting notes that nobody waits for sub any more, so that a job tells its author when it has to be submitted again. It
// reports false when sub is not in the queue any more, and there is something to do right now.
func (t terminal) stopWaiting(sub core.LineChange) bool {
	fate := core.FateWaits
	err := updateLine(t.root, t.cfg.QueuePrefix, func(l core.Line) core.Line {
		l, fate = l.Unwatch(sub)
		return l
	})
	if err != nil {
		fmt.Fprintf(t.stderr, "! TBD: 端末が待つのをやめることを列に書けなかった: %v\n", err)
	}
	return fate == core.FateWaits
}

func (f *follower) sayOnce(text string) {
	if !f.said[text] {
		fmt.Fprintln(f.stdout, text)
		f.said[text] = true
	}
}

// longSince reports whether something has been so for as long as the patience lasts.
func (f *follower) longSince(what string) bool {
	now := time.Now()
	if _, known := f.since[what]; !known {
		f.since[what] = now
	}
	return now.Sub(f.since[what]) >= f.patience
}

// standIn writes the result of a run that died, and makes the next move when no job makes it. Only a job can land, so it
// returns the change that could land when nobody lands it. The run of own lands it too, as long as that one goes on.
func (f *follower) standIn(state lineState, own core.LineChange) (stuck core.LineChange) {
	if time.Since(f.looked) >= f.patience/5 {
		f.looked = time.Now()
		for _, c := range state.line.Unreported(own) {
			f.reportSilent(c)
		}
	}
	move := state.line.Settle(state.Heads[f.cfg.Trunk], state.Queued)
	switch {
	case move.Kind == "", !f.longSince(string(move.Kind) + " " + move.Change.SHA):
		return stuck
	case move.Kind == core.MoveLand && own.Unreported():
		return stuck
	case move.Kind == core.MoveLand:
		return move.Change
	}
	if err := f.settler().settle(); err != nil {
		fmt.Fprintf(f.stderr, "! TBD: 列を片付けられなかった: %v\n", err)
	}
	return stuck
}

func (f *follower) reportSilent(c core.LineChange) {
	if !f.endedSilently(c) {
		return
	}
	err := updateLine(f.root, f.cfg.QueuePrefix, func(l core.Line) core.Line { return l.Report(c.Number, c.SHA, core.ResultNone) })
	if err != nil {
		fmt.Fprintf(f.stderr, "! TBD: 変更 %d の結果を列に書けなかった: %v\n", c.Number, err)
	}
}

// endedSilently reports whether the run of c is over and no result will come from it.
func (f *follower) endedSilently(c core.LineChange) bool {
	run, err := f.gh.newestQueueRun(f.slug, f.branchOf(c), c.SHA)
	switch {
	case err != nil:
		return false
	case !run.over():
		return false
	case run.ID == 0:
		return f.longSince("no run of "+c.SHA) && !f.startsLate(c)
	}
	jobs, err := f.gh.listAttemptJobs(f.slug, run.ID, run.RunAttempt)
	if err != nil {
		return false
	}
	if core.ReasonToWait(jobs) != core.WaitsForResult {
		return f.longSince(fmt.Sprintf("run %d attempt %d", run.ID, run.RunAttempt))
	}
	if err := gitFetchCommit(f.root, c.SHA); err != nil {
		return false
	}
	check := externalCheckAt(f.root, c.SHA)
	f.sayOnce(fmt.Sprintf("▶ 変更 %d は %s の結果を待つ（最長 %d 分。runner は使わない）", c.Number, check.Name, check.WaitMinutes))
	return core.ResultIsOverdue(run.CreatedAt, check.WaitMinutes, time.Now())
}

// startsLate starts the run of a commit when the job that pushed it died before that. It tries once.
func (f *follower) startsLate(c core.LineChange) bool {
	try := "start the run of " + c.SHA
	if _, tried := f.since[try]; tried || !c.Restacked {
		return false
	}
	f.since[try] = time.Now()
	delete(f.since, "no run of "+c.SHA)
	if err := f.settler().startRun(c); err != nil {
		fmt.Fprintf(f.stderr, "! TBD: %v\n", err)
	}
	return true
}

// finishedRun waits for the end of the submission's newest run.
func (t terminal) finishedRun(sub core.LineChange) (ghWorkflowRun, error) {
	for failures := 1; ; t.pause() {
		run, err := t.gh.newestQueueRun(t.slug, t.branchOf(sub), sub.SHA)
		switch {
		case err != nil && failures < t.failures:
			failures++
		case err != nil, run.over():
			return run, err
		default:
			failures = 1
		}
	}
}

// lastKnown returns sub as it was before it left the line. It can have got a new base since the terminal looked last.
func (t terminal) lastKnown(state lineState, sub core.LineChange) core.LineChange {
	past, err := pastLines(t.root, state.Commit)
	if err != nil {
		fmt.Fprintf(t.stderr, "! TBD: %v\n", err)
	}
	if last, found := core.LastKnown(past, sub.Number); found {
		return last
	}
	return sub
}

// explainGone tells how a submission left the line: it landed, was rejected, or was withdrawn.
func (t terminal) explainGone(c change, sub core.LineChange) int {
	trunk := "origin/" + t.cfg.Trunk
	if res, err := gitRun(gitFetchTimeout, t.root, "fetch", "--quiet", "origin", t.cfg.Trunk); err != nil {
		fmt.Fprintf(t.stderr, "✗ TBD: trunk を読めず、結果が分からない（確かめるまで出し直さない）: %v\n", gitFailure("fetch "+t.cfg.Trunk, res, err))
		return core.ExitConfigError
	}
	if gitIsAncestor(t.root, sub.SHA, trunk) {
		if gitIsAncestor(t.root, c.head, "HEAD") {
			if _, err := gitRun(defaultCmdTimeout, t.root, "rebase", "--quiet", "--onto", trunk, c.head); err != nil {
				fmt.Fprintln(t.stderr, "! TBD: 手元のコミットを trunk に合わせられなかった。未コミットの変更か衝突を片付けて、git pull --rebase で合わせる")
			}
		}
		res, _ := gitRun(defaultCmdTimeout, t.root, "log", "-1", "--format=%h %s", sub.SHA)
		fmt.Fprintf(t.stdout, "✓ trunk に入った: %s\n", strings.TrimSpace(string(res.stdout)))
		return core.ExitOK
	}
	run, failed, err := t.readFailedRun(sub)
	if err != nil {
		fmt.Fprintf(t.stderr, "✗ TBD: run を読めず、結果が分からない（確かめるまで出し直さない）: %v\n", err)
		return core.ExitConfigError
	}
	ending := core.WhyGone(sub, gitIsAncestor(t.root, sub.Base, trunk), failed, run.Conclusion)
	if ending == core.EndWithdrawn {
		return t.explain(errWithdrawn)
	}
	t.printLogs(failed)
	if ending == core.EndUnread {
		fmt.Fprintf(t.stderr, "✗ TBD: ログを取れず、結果が分からない。gh run view %d で確かめる（確かめるまで出し直さない）\n", run.ID)
		return core.ExitConfigError
	}
	fmt.Fprintln(t.stderr, "✗ TBD: queue で不合格（上記）。ローカルで直し、ビルドが通ってから再実行する")
	return core.ExitViolation
}

// explainWait tells what a person has to do for a submission that stays in the queue.
func (t terminal) explainWait(sub core.LineChange, run ghWorkflowRun, failed core.FailedRun, err error) int {
	branch := t.branchOf(sub)
	if err != nil {
		fmt.Fprintf(t.stderr, "! TBD: run を読めない。%s は queue に残してある: %v\n", branch, err)
	}
	switch ending := core.WhyStopped(sub.Result, failed, run.ID, err != nil); ending {
	case core.EndAsked, core.EndAskedStopped:
		printAwaitingSummary(failed.LogText(), branch, t.stdout, t.stderr)
		if ending == core.EndAskedStopped {
			fmt.Fprintln(t.stdout, core.FormatApprovalNextHint(strconv.FormatInt(run.ID, 10)))
		}
		return core.ExitAwaiting
	case core.EndUnread:
		return core.ExitConfigError
	case core.EndNoRun:
		fmt.Fprintf(t.stderr, "✗ TBD: tbd-queue の実行が見つからない。%s は queue に残してあるので出し直さない\n", branch)
		return core.ExitNoResult
	case core.EndOverdue:
		check := externalCheckAt(t.root, sub.SHA)
		fmt.Fprintf(t.stderr, "! TBD: %s の結果が %d 分たっても出ない。%s は queue に残してある\n", check.Name, check.WaitMinutes, branch)
	default:
		t.printLogs(failed)
		fmt.Fprintf(t.stderr, "! TBD: 検証か、その後の処理が途中で止まった。不合格とは限らない（上のログ）。%s は queue に残してある\n", branch)
	}
	return t.askForRerun(run)
}

// explainStuck names the run whose job did not land a change that passed, and keeps others from landing.
func (t terminal) explainStuck(c core.LineChange) int {
	fmt.Fprintf(t.stderr, "! TBD: 検査に通った変更 %d を trunk に反映する job が止まった。%s は queue に残してある\n", c.Number, t.branchOf(c))
	run, err := t.gh.newestQueueRun(t.slug, t.branchOf(c), c.SHA)
	if err == nil && run.ID == 0 {
		err = errors.New("一覧に無い")
	}
	if err != nil {
		fmt.Fprintf(t.stderr, "✗ TBD: その run が分からないので、GitHub の Actions で確かめる: %v\n", err)
		return core.ExitConfigError
	}
	return t.askForRerun(run)
}

func (t terminal) askForRerun(run ghWorkflowRun) int {
	command := fmt.Sprintf("gh run rerun %d", run.ID)
	if run.Conclusion != "success" {
		command += " --failed"
	}
	fmt.Fprintf(t.stderr, "! TBD: 人が原因を確かめてから %s で検証をやり直す（出し直さない）\n", command)
	fmt.Fprintf(t.stdout, "TBD-NO-RESULT %d\n", run.ID)
	return core.ExitNoResult
}

// readFailedRun waits for the end of the submission's run.
func (t terminal) readFailedRun(sub core.LineChange) (ghWorkflowRun, core.FailedRun, error) {
	run, err := t.finishedRun(sub)
	if err != nil || run.ID == 0 {
		return run, core.FailedRun{}, err
	}
	return run, t.gh.failedRun(t.slug, run.ID, run.RunAttempt), nil
}

func (t terminal) printLogs(failed core.FailedRun) {
	for _, reason := range failed.Unread {
		fmt.Fprintf(t.stderr, "! TBD: ログを取れなかった: %s\n", reason)
	}
	printFailedSteps(failed.Logs, t.stderr)
}
