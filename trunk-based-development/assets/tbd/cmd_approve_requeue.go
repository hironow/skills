package main

import (
	"fmt"
	"io"
	"net/url"
	"os"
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
		if os.Getenv("GITHUB_EVENT_NAME") == "workflow_run" && ev.WorkflowRun != nil {
			return approveRequeueCompleted(root, cfg, gh, slug, ev.WorkflowRun.ID, ev.WorkflowRun.RunAttempt, stdout, stderr)
		}
		body := ""
		if ev.Comment != nil {
			body = ev.Comment.Body
		}
		return approveRequeueComment(root, cfg, gh, slug, body, stdout, stderr)
	}
	switch args[0] {
	case "comment":
		body := os.Getenv("BODY")
		if body == "" {
			if ev, err := loadGitHubEvent(); err == nil && ev.Comment != nil {
				body = ev.Comment.Body
			}
		}
		return approveRequeueComment(root, cfg, gh, slug, body, stdout, stderr)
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

func approveRequeueComment(root string, cfg *core.Config, gh *ghClient, slug, body string, stdout, stderr io.Writer) int {
	short := core.ApprovalSHA(body)
	if short == "" {
		fmt.Fprintln(stdout, "::notice::「/tbd approve <コミットの sha>」の形で書く")
		return core.ExitOK
	}
	refs, err := gh.matchingHeadRefs(slug, cfg.QueuePrefix)
	if err != nil {
		fmt.Fprintf(stderr, "tbd approve-requeue: %v\n", err)
		return core.ExitViolation
	}
	heads := make([]core.RefHead, len(refs))
	for i, r := range refs {
		heads[i] = core.RefHead{Ref: r.Ref, SHA: r.Object.SHA}
	}
	var matchRef, matchHead string
	if m, ok := core.MatchQueueRefByPrefix(heads, short); ok {
		matchRef, matchHead = m.Ref, m.SHA
	} else {
		for _, r := range refs {
			if gh.compareStatus(slug, short, r.Object.SHA) == "ahead" {
				matchRef, matchHead = r.Ref, r.Object.SHA
				break
			}
		}
	}
	if matchRef == "" {
		fmt.Fprintf(stdout, "::notice::%s を含む queue が無い（取り下げ済みか、trunk が進んで出し直された）\n", short)
		return core.ExitOK
	}
	branch := strings.TrimPrefix(matchRef, "refs/heads/")
	q := url.Values{}
	q.Set("branch", branch)
	q.Set("head_sha", matchHead)
	q.Set("per_page", "1")
	runs, err := gh.listWorkflowRuns(slug, "tbd-queue.yaml", q)
	if err != nil {
		fmt.Fprintf(stderr, "tbd approve-requeue: %v\n", err)
		return core.ExitViolation
	}
	if len(runs) == 0 {
		fmt.Fprintf(stdout, "▶ %s の検証を起動する\n", branch)
		if err := gh.dispatchWorkflow(slug, "tbd-queue.yaml", branch); err != nil {
			fmt.Fprintf(stderr, "tbd approve-requeue: %v\n", err)
			return core.ExitViolation
		}
		return core.ExitOK
	}
	r, err := gh.getWorkflowRun(slug, runs[0].ID)
	if err != nil {
		fmt.Fprintf(stderr, "tbd approve-requeue: %v\n", err)
		return core.ExitViolation
	}
	switch core.ClassifyApproveRun(r.Status, r.Conclusion) {
	case core.ApproveRunRequeue:
		return requeueIfApproved(newSubmission(root, cfg, branch, matchHead), gh, slug, r.ID, r.RunAttempt, stdout, stderr)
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
	return requeueIfApproved(newSubmission(root, cfg, r.HeadBranch, r.HeadSHA), gh, slug, runID, attempt, stdout, stderr)
}

func requeueIfApproved(sub submission, gh *ghClient, slug string, runID int64, attempt int, stdout, stderr io.Writer) int {
	jobs, err := gh.listAttemptJobs(slug, runID, attempt)
	if err != nil {
		fmt.Fprintf(stderr, "tbd approve-requeue: %v\n", err)
		return core.ExitViolation
	}
	if core.ReasonToWait(jobs) != core.WaitsForApproval {
		fmt.Fprintf(stdout, "::notice::run %d は人の承認待ちではない理由で落ちた。自動ではやり直さない\n", runID)
		return core.ExitOK
	}
	if _, err := gitRevParse(sub.root, sub.sha+"^{commit}"); err != nil {
		fmt.Fprintf(stdout, "::notice::queue の head %s が無い（取り下げ済み）\n", sub.sha)
		return core.ExitOK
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
		who, err := gh.isApproved(slug, sha, core.IssuesOf(body), att.RunStartedAt, sub.cfg.Policy.AgentLogins)
		if err != nil || who == "" {
			continue
		}
		fmt.Fprintf(stdout, "▶ @%s の承認（%s 以後）で、run %d をやり直す\n", who, att.RunStartedAt, runID)
		if err := sub.answered(); err != nil {
			fmt.Fprintf(stderr, "✗ TBD: 列に書けないので、やり直さない（tbd-approve.yaml の contents: write と checkout の認証を確かめる）: %v\n", err)
			return core.ExitViolation
		}
		if err := gh.rerunFailedJobs(slug, runID); err == nil {
			return core.ExitOK
		}
		if cur, err := gh.getWorkflowRun(slug, runID); err == nil && cur.Status != "completed" {
			fmt.Fprintf(stdout, "::notice::run %d はもうやり直している\n", runID)
			return core.ExitOK
		}
		return core.ExitViolation
	}
	fmt.Fprintf(stdout, "::notice::run %d の試行 %d が始まった後の承認は無い。承認が来たらやり直す\n", runID, attempt)
	return core.ExitOK
}
