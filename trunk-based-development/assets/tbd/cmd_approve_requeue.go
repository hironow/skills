package main

import (
	"fmt"
	"io"
	"os"
	"slices"
	"strconv"
	"strings"

	"github.com/hironow/skills/trunk-based-development/assets/tbd/core"
)

func runApproveRequeue(args []string, stdout, stderr io.Writer) int {
	root, err := currentRepoRoot()
	if err != nil {
		fmt.Fprintf(stderr, "tbd approve-requeue: %v\n", err)
		return core.ExitConfigError
	}
	cfg, err := loadConfig(root)
	if err != nil {
		fmt.Fprintf(stderr, "tbd approve-requeue: %v\n", err)
		return core.ExitConfigError
	}
	slug, err := resolveRepoSlug(root)
	if err != nil {
		fmt.Fprintf(stderr, "tbd approve-requeue: %v\n", err)
		return core.ExitConfigError
	}
	gh := newGHClient()

	if len(args) == 0 {
		ev, err := loadGitHubEvent()
		if err != nil {
			fmt.Fprintf(stderr, "tbd approve-requeue: %v\n", err)
			return core.ExitConfigError
		}
		if os.Getenv("GITHUB_EVENT_NAME") == "status" {
			return requeueAnnounced(root, cfg, gh, slug, ev.SHA, stdout, stderr)
		}
		if os.Getenv("GITHUB_EVENT_NAME") == "workflow_run" && ev.WorkflowRun != nil {
			return approveRequeueCompleted(root, cfg, gh, slug, ev.WorkflowRun.ID, ev.WorkflowRun.RunAttempt, stdout, stderr)
		}
		body, issue := "", 0
		if ev.Comment != nil {
			body = ev.Comment.Body
		}
		if ev.Issue != nil {
			issue = ev.Issue.Number
		}
		if verb, _ := core.ParseFreezeCommand(body); verb != "" && issue != 0 {
			return obeyFreezeCommand(root, cfg, gh, slug, issue, ev.Comment.ID, stdout, stderr)
		}
		return approveRequeueComment(root, cfg, gh, slug, body, issue, stdout, stderr)
	}
	switch args[0] {
	case "comment":
		body := os.Getenv("BODY")
		if body == "" {
			if ev, err := loadGitHubEvent(); err == nil && ev.Comment != nil {
				body = ev.Comment.Body
			}
		}
		return approveRequeueComment(root, cfg, gh, slug, body, 0, stdout, stderr)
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
		return approveRequeueCompleted(root, cfg, gh, slug, runID, attempt, stdout, stderr)
	default:
		fmt.Fprintln(stderr, "usage: tbd approve-requeue [comment | completed <run-id> <attempt>]")
		return core.ExitConfigError
	}
}

func approveRequeueComment(root string, cfg *core.Config, gh *ghClient, slug, body string, issue int, stdout, stderr io.Writer) int {
	approved := core.ApprovalSHA(body)
	if approved == "" {
		fmt.Fprintln(stdout, "::notice::「/tbd approve <コミットの 40 桁の sha>」の形で書く")
		return core.ExitOK
	}
	if !core.IsWholeSHA(approved) {
		const answer = "SHA の先頭だけでは承認できない。承認の依頼にある 40 桁の 1 行を、そのままコピーしてコメントする"
		fmt.Fprintln(stdout, "::notice::"+answer)
		if issue == 0 {
			return core.ExitOK
		}
		if err := gh.createIssueComment(slug, issue, "✗ "+answer); err != nil {
			fmt.Fprintf(stderr, "tbd approve-requeue: %v\n", err)
			return core.ExitViolation
		}
		return core.ExitOK
	}
	refs, err := gh.matchingHeadRefs(slug, cfg.QueuePrefix)
	if err != nil {
		fmt.Fprintf(stderr, "tbd approve-requeue: %v\n", err)
		return core.ExitViolation
	}
	code, found := core.ExitOK, false
	for _, r := range refs {
		if !approvalCovers(root, cfg.Trunk, approved, r.Object.SHA) {
			continue
		}
		found = true
		code = max(code, requeueEntry(newSubmission(root, cfg, strings.TrimPrefix(r.Ref, "refs/heads/"), r.Object.SHA), gh, slug, stdout, stderr))
	}
	if !found {
		fmt.Fprintf(stdout, "::notice::%s も、中身が同じコミットも、queue に無い（取り下げ済みか、出し直した時に中身が変わった）\n", approved)
	}
	return code
}

// approvalCovers reports whether a queue entry has the approved commit, or one that its approval sticks to.
func approvalCovers(root, trunk, approved, head string) bool {
	if gitFetchCommit(root, head) != nil {
		return false
	}
	shas, err := gitRevListReverse(root, []string{"origin/" + trunk + ".." + head})
	return err == nil && slices.ContainsFunc(shas, func(sha string) bool {
		return sha == approved || whyApprovalDoesNotStick(root, approved, sha) == ""
	})
}

// requeueEntry starts the newest run of a queue entry again when what it waits for has come.
func requeueEntry(sub submission, gh *ghClient, slug string, stdout, stderr io.Writer) int {
	r, err := gh.newestQueueRun(slug, sub.branch, sub.sha)
	if err != nil {
		fmt.Fprintf(stderr, "tbd approve-requeue: %v\n", err)
		return core.ExitViolation
	}
	if r.ID == 0 {
		fmt.Fprintf(stdout, "▶ %s の検証を起動する\n", sub.branch)
		if err := gh.dispatchWorkflow(slug, "tbd-queue.yaml", sub.branch); err != nil {
			fmt.Fprintf(stderr, "tbd approve-requeue: %v\n", err)
			return core.ExitViolation
		}
		return core.ExitOK
	}
	switch core.ClassifyApproveRun(r.Status, r.Conclusion) {
	case core.ApproveRunRequeue:
		return requeueIfReady(sub, gh, slug, r.ID, r.RunAttempt, stdout, stderr)
	case core.ApproveRunSucceeded:
		fmt.Fprintf(stdout, "::notice::run %d は承認を見て通っている（やり直し不要）\n", r.ID)
		return core.ExitOK
	default:
		fmt.Fprintf(stdout, "::notice::run %d はまだ検証している。検証が終わったら tbd-approve が承認を見てやり直す\n", r.ID)
		return core.ExitOK
	}
}

func approveRequeueCompleted(root string, cfg *core.Config, gh *ghClient, slug string, runID int64, attempt int, stdout, stderr io.Writer) int {
	r, err := gh.getWorkflowRun(slug, runID)
	if err != nil {
		fmt.Fprintf(stderr, "tbd approve-requeue: %v\n", err)
		return core.ExitViolation
	}
	if core.IsStaleRunAttempt(r.Status, r.RunAttempt, attempt) {
		fmt.Fprintf(stdout, "::notice::run %d はもう次の試行に進んでいる（試行 %d、%s）\n", runID, r.RunAttempt, r.Status)
		return core.ExitOK
	}
	return requeueIfReady(newSubmission(root, cfg, r.HeadBranch, r.HeadSHA), gh, slug, runID, attempt, stdout, stderr)
}

// requeueAnnounced handles a commit status, which only announces that the external check has ended. Anyone who can push
// can write one, so the check itself is read again.
func requeueAnnounced(root string, cfg *core.Config, gh *ghClient, slug, sha string, stdout, stderr io.Writer) int {
	refs, err := gh.matchingHeadRefs(slug, cfg.QueuePrefix)
	if err != nil {
		fmt.Fprintf(stderr, "tbd approve-requeue: %v\n", err)
		return core.ExitViolation
	}
	i := slices.IndexFunc(refs, func(r ghMatchingRef) bool { return r.Object.SHA == sha })
	if i < 0 {
		fmt.Fprintf(stdout, "::notice::%s は queue に無い\n", sha)
		return core.ExitOK
	}
	branch := strings.TrimPrefix(refs[i].Ref, "refs/heads/")
	r, err := gh.newestQueueRun(slug, branch, sha)
	if err != nil {
		fmt.Fprintf(stderr, "tbd approve-requeue: %v\n", err)
		return core.ExitViolation
	}
	if core.ClassifyApproveRun(r.Status, r.Conclusion) != core.ApproveRunRequeue {
		fmt.Fprintf(stdout, "::notice::%s の run は待っていない（まだ検証しているなら、終わった時に結果を読み直す）\n", branch)
		return core.ExitOK
	}
	return requeueIfReady(newSubmission(root, cfg, branch, sha), gh, slug, r.ID, r.RunAttempt, stdout, stderr)
}

// requeueIfReady runs the failed jobs again when what the run waits for has come.
func requeueIfReady(sub submission, gh *ghClient, slug string, runID int64, attempt int, stdout, stderr io.Writer) int {
	jobs, err := gh.listAttemptJobs(slug, runID, attempt)
	if err != nil {
		fmt.Fprintf(stderr, "tbd approve-requeue: %v\n", err)
		return core.ExitViolation
	}
	reason := core.ReasonToWait(jobs)
	if reason == core.WaitsForNothing {
		fmt.Fprintf(stdout, "::notice::run %d は何かを待っているのではなく落ちた。自動ではやり直さない\n", runID)
		return core.ExitOK
	}
	// The branch tells, not the commit: a partial clone fetches a commit that it lacks, also one that was withdrawn.
	head, err := gitRun(defaultCmdTimeout, sub.root, "ls-remote", "origin", "refs/heads/"+sub.branch)
	if err != nil {
		fmt.Fprintf(stderr, "tbd approve-requeue: %v\n", err)
		return core.ExitViolation
	}
	if !strings.HasPrefix(string(head.stdout), sub.sha+"\t") {
		fmt.Fprintf(stdout, "::notice::%s の %s は queue に無い（取り下げ済み）\n", sub.branch, sub.sha)
		return core.ExitOK
	}
	if reason == core.WaitsForFreeze {
		return requeueIfFreezeLetsPass(sub, gh, slug, runID, core.VerifyJobID(jobs), stdout, stderr)
	}
	if reason == core.WaitsForResult {
		return requeueIfExternalCheckEnded(sub, gh, slug, runID, stdout, stderr)
	}
	att, err := gh.getWorkflowRunAttempt(slug, runID, attempt)
	if err != nil {
		fmt.Fprintf(stderr, "tbd approve-requeue: %v\n", err)
		return core.ExitViolation
	}
	shas, err := gitRevListReverse(sub.root, []string{"origin/" + sub.cfg.Trunk + ".." + sub.sha})
	if err != nil {
		fmt.Fprintf(stderr, "tbd approve-requeue: %v\n", err)
		return core.ExitViolation
	}
	for _, sha := range shas {
		_, _, _, body, err := gitCommitMeta(sub.root, sha)
		if err != nil {
			continue
		}
		who := approverOf(sub.root, gh, slug, sha, core.IssuesOf(body), att.RunStartedAt, sub.cfg.Policy.AgentLogins, stdout)
		if who == "" {
			continue
		}
		fmt.Fprintf(stdout, "▶ @%s の承認（%s 以後）で、run %d をやり直す\n", who, att.RunStartedAt, runID)
		// First: the run that starts writes the line too, and what it writes must stay.
		sub.record(stderr, func(line core.Line, now int64) core.Line { return line.Answered(sub.number, sub.sha, now) })
		code := rerunOnce(gh, slug, runID, 0, stdout, stderr)
		if code != core.ExitOK {
			sub.record(stderr, func(line core.Line, now int64) core.Line { return line.Ask(sub.number, sub.sha, now) })
		}
		return code
	}
	fmt.Fprintf(stdout, "::notice::run %d の試行 %d が始まった後の承認は無い。承認が来たらやり直す\n", runID, attempt)
	return core.ExitOK
}

// requeueIfFreezeLetsPass runs the checks of the policy again too: the trunk can have turned red during the freeze.
func requeueIfFreezeLetsPass(sub submission, gh *ghClient, slug string, runID, verifyJobID int64, stdout, stderr io.Writer) int {
	state, err := readLine(sub.root, sub.cfg.QueuePrefix)
	if err != nil {
		fmt.Fprintf(stderr, "tbd approve-requeue: %v\n", err)
		return core.ExitViolation
	}
	if why := state.line.WhyFrozen(sub.sha); why != "" {
		fmt.Fprintf(stdout, "::notice::%s。%s は指定か解除を待つ\n", why, sub.branch)
		return core.ExitOK
	}
	fmt.Fprintf(stdout, "▶ 凍結が %s を通すので、run %d をやり直す\n", sub.branch, runID)
	return rerunOnce(gh, slug, runID, verifyJobID, stdout, stderr)
}

// externalCheckAt reads the setting from the commit in the queue: that commit can be the one that adds it.
func externalCheckAt(root, sha string) core.ExternalCheckConfig {
	cfg, _ := loadConfigAtRev(root, sha)
	if cfg == nil {
		return core.ExternalCheckConfig{}
	}
	return cfg.ExternalCheck
}

func requeueIfExternalCheckEnded(sub submission, gh *ghClient, slug string, runID int64, stdout, stderr io.Writer) int {
	check := externalCheckAt(sub.root, sub.sha)
	if check.AppID == 0 {
		fmt.Fprintf(stderr, "✗ TBD: %s の .tbd/config.yaml から external_check を読めない。人が確かめて gh run rerun %d --failed でやり直す\n", sub.sha, runID)
		return core.ExitViolation
	}
	runs, err := gh.listCheckRuns(slug, sub.sha, check.Name, check.AppID)
	if err != nil {
		fmt.Fprintf(stderr, "✗ TBD: %s の検査 %q を読めない。人が確かめて gh run rerun %d --failed でやり直す: %v\n", sub.sha, check.Name, runID, err)
		return core.ExitViolation
	}
	res := core.EvalExternalCheck(check.AppID, check.Name, runs)
	if !res.Done {
		fmt.Fprintf(stdout, "::notice::%s はまだ終わっていない（%s）。終わったらやり直す\n", check.Name, res.State)
		return core.ExitOK
	}
	fmt.Fprintf(stdout, "▶ %s が終わった（%s）ので、run %d をやり直す\n", check.Name, res.State, runID)
	return rerunOnce(gh, slug, runID, 0, stdout, stderr)
}

// rerunOnce runs one job again, or without one the failed jobs. It accepts that another event started the run first.
func rerunOnce(gh *ghClient, slug string, runID, jobID int64, stdout, stderr io.Writer) int {
	var err error
	if jobID == 0 {
		err = gh.rerunFailedJobs(slug, runID)
	} else {
		err = gh.rerunJob(slug, jobID)
	}
	if err == nil {
		return core.ExitOK
	}
	if cur, curErr := gh.getWorkflowRun(slug, runID); curErr == nil && cur.Status != "completed" {
		fmt.Fprintf(stdout, "::notice::run %d はもうやり直している\n", runID)
		return core.ExitOK
	}
	fmt.Fprintf(stderr, "✗ TBD: run %d をやり直せない: %v\n", runID, err)
	return core.ExitViolation
}
