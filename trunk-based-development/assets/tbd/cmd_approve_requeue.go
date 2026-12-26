package main

import (
	"errors"
	"fmt"
	"io"
	"os"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/hironow/skills/trunk-based-development/assets/tbd/core"
)

func runApproveRequeue(args []string, stdout, stderr io.Writer) int {
	s, err := jobSettler(stdout, stderr)
	if err != nil {
		fmt.Fprintf(stderr, "tbd approve-requeue: %v\n", err)
		return core.ExitConfigError
	}

	if len(args) == 0 {
		ev, err := loadGitHubEvent()
		if err != nil {
			fmt.Fprintf(stderr, "tbd approve-requeue: %v\n", err)
			return core.ExitConfigError
		}
		if os.Getenv("GITHUB_EVENT_NAME") == "delete" {
			return s.clearAfterDelete()
		}
		if os.Getenv("GITHUB_EVENT_NAME") == "status" {
			return s.requeueAnnounced(ev.SHA)
		}
		if os.Getenv("GITHUB_EVENT_NAME") == "workflow_run" && ev.WorkflowRun != nil {
			return s.requeueCompleted(ev.WorkflowRun.ID, ev.WorkflowRun.RunAttempt)
		}
		body, issue := "", 0
		if ev.Comment != nil {
			body = ev.Comment.Body
		}
		if ev.Issue != nil {
			issue = ev.Issue.Number
		}
		if verb, _ := core.ParseFreezeCommand(body); verb != "" && issue != 0 {
			return s.obeyFreezeCommand(issue, ev.Comment.ID)
		}
		return s.requeueApproved(body, issue)
	}
	switch args[0] {
	case "comment":
		body := os.Getenv("BODY")
		if body == "" {
			if ev, err := loadGitHubEvent(); err == nil && ev.Comment != nil {
				body = ev.Comment.Body
			}
		}
		return s.requeueApproved(body, 0)
	case "completed":
		if len(args) != 3 {
			fmt.Fprintln(stderr, "usage: tbd approve-requeue completed <run-id> <attempt>")
			return core.ExitConfigError
		}
		runID, err1 := strconv.ParseInt(args[1], 10, 64)
		attempt, err2 := strconv.Atoi(args[2])
		if err1 != nil || err2 != nil {
			fmt.Fprintln(stderr, "tbd approve-requeue: run-id and attempt must be integers")
			return core.ExitConfigError
		}
		return s.requeueCompleted(runID, attempt)
	default:
		fmt.Fprintln(stderr, "usage: tbd approve-requeue [comment | completed <run-id> <attempt>]")
		return core.ExitConfigError
	}
}

// clearAfterDelete lets the other changes go on when somebody withdrew one: no run ends then, so nobody else does it.
func (s settler) clearAfterDelete() int {
	if err := s.settle(); err != nil {
		fmt.Fprintf(s.stderr, "✗ TBD: %v\n", err)
		return core.ExitViolation
	}
	return core.ExitOK
}

func (s settler) requeueApproved(body string, issue int) int {
	approved := core.ApprovalSHA(body)
	if approved == "" {
		fmt.Fprintln(s.stdout, "::notice::「/tbd approve <コミットの 40 桁の sha>」の形で書く")
		return core.ExitOK
	}
	if !core.IsWholeSHA(approved) {
		const answer = "SHA の先頭だけでは承認できない。承認の依頼にある 40 桁の 1 行を、そのままコピーしてコメントする"
		fmt.Fprintln(s.stdout, "::notice::"+answer)
		if issue == 0 {
			return core.ExitOK
		}
		if err := s.gh.createIssueComment(s.slug, issue, "✗ "+answer); err != nil {
			fmt.Fprintf(s.stderr, "tbd approve-requeue: %v\n", err)
			return core.ExitViolation
		}
		return core.ExitOK
	}
	refs, err := s.queueHeads()
	if err != nil {
		fmt.Fprintf(s.stderr, "tbd approve-requeue: %v\n", err)
		return core.ExitViolation
	}
	code, found := core.ExitOK, false
	for _, r := range refs {
		branch := strings.TrimPrefix(r.Ref, "refs/heads/")
		covers, err := approvalCovers(s.root, s.cfg.Trunk, approved, r.Object.SHA)
		if err != nil {
			fmt.Fprintf(s.stderr, "✗ TBD: %s の承認が %s に効くか確かめられない（SHA の書き間違いか、一時的な失敗。変更は queue で待っている）: %v\n", approved, branch, err)
			code = core.ExitViolation
		}
		if !covers {
			continue
		}
		found = true
		code = max(code, s.requeueEntry(branch, r.Object.SHA))
	}
	if !found && code == core.ExitOK {
		fmt.Fprintf(s.stdout, "::notice::%s も、中身が同じコミットも、queue に無い（取り下げ済みか、出し直した時に中身が変わった）\n", approved)
	}
	return code
}

// approvalCovers reports whether a queue entry has the approved commit, or one that its approval sticks to.
func approvalCovers(root, trunk, approved, head string) (bool, error) {
	if err := gitFetchCommit(root, head); err != nil {
		return false, err
	}
	shas, err := gitRevListReverse(root, []string{"origin/" + trunk + ".." + head})
	if err != nil || slices.Contains(shas, approved) {
		return err == nil, err
	}
	for _, sha := range shas {
		why, err := whyApprovalDoesNotStick(root, approved, sha)
		if err != nil || why == "" {
			return err == nil, err
		}
	}
	return false, nil
}

// requeueEntry starts the newest run of a queue entry again when what it waits for has come.
func (s settler) requeueEntry(branch, sha string) int {
	r, err := s.gh.newestQueueRun(s.slug, branch, sha)
	if err != nil {
		fmt.Fprintf(s.stderr, "tbd approve-requeue: %v\n", err)
		return core.ExitViolation
	}
	if r.ID == 0 {
		fmt.Fprintf(s.stdout, "▶ %s の検証を起動する\n", branch)
		if err := s.gh.dispatchWorkflow(s.slug, "tbd-queue.yaml", branch); err != nil {
			fmt.Fprintf(s.stderr, "tbd approve-requeue: %v\n", err)
			return core.ExitViolation
		}
		return core.ExitOK
	}
	switch core.ClassifyApproveRun(r.Status, r.Conclusion) {
	case core.ApproveRunRequeue:
		return s.requeueIfReady(branch, sha, core.RunAttempt{Run: r.ID, Attempt: r.RunAttempt})
	case core.ApproveRunSucceeded:
		fmt.Fprintf(s.stdout, "::notice::run %d は承認を見て通っている（やり直し不要）\n", r.ID)
		return core.ExitOK
	default:
		fmt.Fprintf(s.stdout, "::notice::run %d はまだ検証している。検証が終わったら tbd-approve が承認を見てやり直す\n", r.ID)
		return core.ExitOK
	}
}

// endOf waits for the end of an attempt: when a run tells its end itself, the job that does so still goes on.
func (s settler) endOf(runID int64, attempt int) (ghWorkflowRun, error) {
	for until := time.Now().Add(s.patience); ; time.Sleep(s.patience / 60) {
		r, err := s.gh.getWorkflowRun(s.slug, runID)
		if err != nil || r.over() || r.RunAttempt != attempt {
			return r, err
		}
		if time.Now().After(until) {
			return r, fmt.Errorf("run %d が %s たっても終わらない", runID, s.patience)
		}
	}
}

func (s settler) requeueCompleted(runID int64, attempt int) int {
	r, err := s.endOf(runID, attempt)
	if err != nil {
		fmt.Fprintf(s.stderr, "tbd approve-requeue: %v\n", err)
		return core.ExitViolation
	}
	if core.IsStaleRunAttempt(r.Status, r.RunAttempt, attempt) {
		fmt.Fprintf(s.stdout, "::notice::run %d はもう次の試行に進んでいる（試行 %d、%s）\n", runID, r.RunAttempt, r.Status)
		return core.ExitOK
	}
	return s.requeueIfReady(r.HeadBranch, r.HeadSHA, core.RunAttempt{Run: runID, Attempt: attempt})
}

// requeueAnnounced handles a commit status, which only announces that the external check has ended. Anyone who can push
// can write one, so the check itself is read again.
func (s settler) requeueAnnounced(sha string) int {
	refs, err := s.queueHeads()
	if err != nil {
		fmt.Fprintf(s.stderr, "tbd approve-requeue: %v\n", err)
		return core.ExitViolation
	}
	i := slices.IndexFunc(refs, func(r ghMatchingRef) bool { return r.Object.SHA == sha })
	if i < 0 {
		fmt.Fprintf(s.stdout, "::notice::%s は queue に無い\n", sha)
		return core.ExitOK
	}
	branch := strings.TrimPrefix(refs[i].Ref, "refs/heads/")
	r, err := s.gh.newestQueueRun(s.slug, branch, sha)
	if err != nil {
		fmt.Fprintf(s.stderr, "tbd approve-requeue: %v\n", err)
		return core.ExitViolation
	}
	if core.ClassifyApproveRun(r.Status, r.Conclusion) != core.ApproveRunRequeue {
		fmt.Fprintf(s.stdout, "::notice::%s の run は待っていない（まだ検証しているなら、終わった時に結果を読み直す）\n", branch)
		return core.ExitOK
	}
	return s.requeueIfReady(branch, sha, core.RunAttempt{Run: r.ID, Attempt: r.RunAttempt})
}

func rerunCommand(run int64) string { return fmt.Sprintf("gh run rerun %d --failed", run) }

// requeueIfReady runs the failed jobs again when what the run waits for has come.
func (s settler) requeueIfReady(branch, sha string, in core.RunAttempt) int {
	jobs, err := s.gh.listAttemptJobs(s.slug, in.Run, in.Attempt)
	if err != nil {
		fmt.Fprintf(s.stderr, "tbd approve-requeue: %v\n", err)
		return core.ExitViolation
	}
	reason := core.ReasonToWait(jobs)
	if reason == core.WaitsForNothing {
		fmt.Fprintf(s.stdout, "::notice::run %d は何かを待っているのではなく落ちた。自動ではやり直さない\n", in.Run)
		if err := s.finish(branch, sha, in, jobs); err != nil {
			fmt.Fprintf(s.stderr, "tbd approve-requeue: %v\n", err)
			return core.ExitViolation
		}
		return core.ExitOK
	}
	// The branch tells, not the commit: a partial clone fetches a commit that it lacks, also one that was withdrawn.
	state, err := s.readState()
	if err != nil {
		fmt.Fprintf(s.stderr, "tbd approve-requeue: %v\n", err)
		return core.ExitViolation
	}
	if state.Heads[branch] != sha || !state.line.Queues(s.changeOf(branch, sha)) {
		fmt.Fprintf(s.stdout, "::notice::%s の %s は queue に無い（取り下げ済みか、積み直し済み）\n", branch, sha)
		if err := s.settle(); err != nil {
			fmt.Fprintf(s.stderr, "tbd approve-requeue: %v\n", err)
			return core.ExitViolation
		}
		return core.ExitOK
	}
	if reason == core.WaitsForResult {
		return s.requeueIfExternalCheckEnded(branch, sha, in)
	}
	att, err := s.gh.getWorkflowRunAttempt(s.slug, in.Run, in.Attempt)
	if err != nil {
		fmt.Fprintf(s.stderr, "tbd approve-requeue: %v\n", err)
		return core.ExitViolation
	}
	shas, err := gitRevListReverse(s.root, []string{"origin/" + s.cfg.Trunk + ".." + sha})
	if err != nil {
		fmt.Fprintf(s.stderr, "tbd approve-requeue: %v\n", err)
		return core.ExitViolation
	}
	for _, sha := range shas {
		_, _, _, body, err := gitCommitMeta(s.root, sha)
		if err != nil {
			fmt.Fprintf(s.stderr, "tbd approve-requeue: %v\n", err)
			return core.ExitViolation
		}
		who := approverOf(s.root, s.gh, s.slug, sha, core.IssuesOf(body), att.RunStartedAt, s.cfg.Policy.AgentLogins, s.stdout)
		if who == "" {
			continue
		}
		fmt.Fprintf(s.stdout, "▶ @%s の承認（%s 以後）で、run %d をやり直す\n", who, att.RunStartedAt, in.Run)
		return s.requeue(branch, sha, in, core.ResultAsked)
	}
	fmt.Fprintf(s.stdout, "::notice::run %d の試行 %d が始まった後の承認は無い。承認が来たらやり直す\n", in.Run, in.Attempt)
	return core.ExitOK
}

// requeue starts the run again. It writes that into the line first: the new run writes there too, and what it writes must stay.
// failure is the result when the run does not start.
func (s settler) requeue(branch, sha string, in core.RunAttempt, failure core.Result) int {
	c := s.changeOf(branch, sha)
	judged, err := s.restart(c, "")
	if err != nil {
		fmt.Fprintf(s.stderr, "✗ TBD: run %d をやり直していない。列に書けない: %v\n", in.Run, err)
		return core.ExitViolation
	}
	code := core.ExitOK
	if !judged {
		if code = s.rerunOnce(in.Run); code == core.ExitOK {
			return code
		}
		judged, err = s.restart(c, failure)
	}
	if judged {
		fmt.Fprintf(s.stdout, "::notice::run %d の新しい試行が、もう結果を出している\n", in.Run)
		return core.ExitOK
	}
	if err = errors.Join(err, s.settle()); err != nil {
		fmt.Fprintf(s.stderr, "! TBD: %v\n", err)
	}
	return code
}

// externalCheckAt reads the setting from the commit in the queue: that commit can be the one that adds it.
func externalCheckAt(root, sha string) core.ExternalCheckConfig {
	cfg, _ := loadConfigAtRev(root, sha)
	if cfg == nil {
		return core.ExternalCheckConfig{}
	}
	return cfg.ExternalCheck
}

func (s settler) requeueIfExternalCheckEnded(branch, sha string, in core.RunAttempt) int {
	check := externalCheckAt(s.root, sha)
	if check.AppID == 0 {
		fmt.Fprintf(s.stderr, "✗ TBD: %s の .tbd/config.yaml から external_check を読めない。人が確かめて %s でやり直す\n", sha, rerunCommand(in.Run))
		return core.ExitViolation
	}
	runs, err := s.gh.listCheckRuns(s.slug, sha, check.Name, check.AppID)
	if err != nil {
		fmt.Fprintf(s.stderr, "✗ TBD: %s の検査 %q を読めない。人が確かめて %s でやり直す: %v\n", sha, check.Name, rerunCommand(in.Run), err)
		return core.ExitViolation
	}
	res := core.EvalExternalCheck(check.AppID, check.Name, runs)
	if !res.Done {
		fmt.Fprintf(s.stdout, "::notice::%s はまだ終わっていない（%s）。終わったらやり直す\n", check.Name, res.State)
		return core.ExitOK
	}
	fmt.Fprintf(s.stdout, "▶ %s が終わった（%s）ので、run %d をやり直す\n", check.Name, res.State, in.Run)
	return s.requeue(branch, sha, in, core.ResultNone)
}

// rerunOnce runs the failed jobs again. It accepts that another event started the run first.
func (s settler) rerunOnce(runID int64) int {
	err := s.gh.rerunFailedJobs(s.slug, runID)
	if err == nil {
		return core.ExitOK
	}
	if cur, curErr := s.gh.getWorkflowRun(s.slug, runID); curErr == nil && cur.Status != "completed" {
		fmt.Fprintf(s.stdout, "::notice::run %d はもうやり直している\n", runID)
		return core.ExitOK
	}
	fmt.Fprintf(s.stderr, "✗ TBD: run %d をやり直せない: %v\n", runID, err)
	return core.ExitViolation
}
