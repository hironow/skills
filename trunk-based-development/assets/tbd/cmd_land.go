package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"net/url"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/hironow/skills/trunk-based-development/assets/tbd/core"
)

// lsRemoteNoMatch is git ls-remote --exit-code's status for "no such ref"; any other failure leaves the ref in doubt.
const lsRemoteNoMatch = 2

func runLand(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("land", flag.ContinueOnError)
	fs.SetOutput(stderr)
	noWait := fs.Bool("no-wait", false, "push to queue and return without waiting for CI")
	if err := fs.Parse(args); err != nil || fs.NArg() != 0 {
		fmt.Fprintln(stderr, "usage: tbd land [--no-wait]")
		return core.ExitConfigError
	}
	root, err := currentRepoRoot()
	if err != nil {
		fmt.Fprintf(stderr, "tbd land: %v\n", err)
		return core.ExitConfigError
	}
	cfg, err := loadConfig(root)
	if err != nil {
		fmt.Fprintf(stderr, "tbd land: %v\n", err)
		return core.ExitConfigError
	}
	if cfg.Mode != "queue" {
		fmt.Fprintf(stderr, "✗ TBD: direct モードなので git push origin %s を使う\n", cfg.Trunk)
		return core.ExitViolation
	}
	clean, err := gitIsClean(root)
	if err != nil || !clean {
		fmt.Fprintln(stderr, "✗ TBD: 未コミットの変更がある。commit か stash してから実行する")
		return core.ExitViolation
	}
	slug, err := resolveRepoSlug(root)
	if err != nil && !*noWait {
		fmt.Fprintf(stderr, "tbd land: %v\n", err)
		return core.ExitConfigError
	}
	pollSec := core.ParsePollSeconds(os.Getenv("TBD_POLL_SECONDS"))
	gh := newGHClient()

	for attempt := 1; attempt <= 3; attempt++ {
		if _, err := gitRun(gitFetchTimeout, root, "fetch", "--quiet", "origin", cfg.Trunk); err != nil {
			fmt.Fprintln(stderr, "✗ TBD: origin/"+cfg.Trunk+" の fetch に失敗")
			return core.ExitConfigError
		}
		if _, err := gitRun(defaultCmdTimeout, root, "rebase", "--quiet", "origin/"+cfg.Trunk); err != nil {
			fmt.Fprintln(stderr, "✗ TBD: rebase が衝突した。解いて git rebase --continue してから再実行する")
			return core.ExitViolation
		}
		shas, err := gitRevListReverse(root, []string{"origin/" + cfg.Trunk + "..HEAD"})
		if err != nil {
			fmt.Fprintf(stderr, "tbd land: %v\n", err)
			return core.ExitConfigError
		}
		if len(shas) == 0 {
			fmt.Fprintln(stdout, "✓ trunk に入れるコミットはない")
			return core.ExitOK
		}
		sha, err := gitRevParse(root, "HEAD")
		if err != nil {
			fmt.Fprintf(stderr, "tbd land: %v\n", err)
			return core.ExitConfigError
		}
		ref := cfg.QueuePrefix + sha[:min(12, len(sha))]
		pushCtx, cancel := context.WithTimeout(context.Background(), queuePushTimeout)
		output, err := gitPushQueueRef(pushCtx, root, ref)
		cancel()
		if err != nil {
			reportFailedPush(output, err, stderr)
			return core.ExitViolation
		}
		if *noWait {
			fmt.Fprintf(stdout, "queue に出した: %s（結果: gh run list --workflow tbd-queue.yaml --commit %s）\n", ref, sha)
			return core.ExitOK
		}
		fmt.Fprintf(stdout, "▶ CI の判定を待つ: %s\n", ref)
		runID := waitForQueueRun(gh, slug, sha, pollSec)
		if runID == 0 {
			fmt.Fprintf(stderr, "✗ TBD: tbd-queue の実行が見つからない。%s は queue に残してあるので出し直さない\n", ref)
			return core.ExitNoResult
		}
		runInfo := waitForRunCompletion(gh, slug, runID, pollSec)
		if runInfo.Conclusion == "success" {
			_, _ = gitRun(gitFetchTimeout, root, "fetch", "--quiet", "origin", cfg.Trunk)
			if gitIsAncestor(root, sha, "origin/"+cfg.Trunk) {
				_, _ = gitRun(defaultCmdTimeout, root, "rebase", "--quiet", "origin/"+cfg.Trunk)
				res, _ := gitRun(defaultCmdTimeout, root, "log", "-1", "--format=%h %s", sha)
				fmt.Fprintf(stdout, "✓ trunk に入った: %s\n", strings.TrimSpace(string(res.stdout)))
				return core.ExitOK
			}
		}

		failed := gh.failedRun(slug, runID)
		for _, reason := range failed.Unread {
			fmt.Fprintf(stderr, "! TBD: ログを取れなかった: %s\n", reason)
		}
		lsRemote, _ := gitRun(defaultCmdTimeout, root, "ls-remote", "--exit-code", "origin", "refs/heads/"+ref)
		queueExists := lsRemote.exitCode != lsRemoteNoMatch
		_, _ = gitRun(gitFetchTimeout, root, "fetch", "--quiet", "origin", cfg.Trunk)
		onTrunk := gitIsAncestor(root, sha, "origin/"+cfg.Trunk)

		switch core.ClassifyLandFailure(failed, runInfo.Conclusion, queueExists, onTrunk) {
		case core.LandAwaiting:
			printAwaitingSummary(failed.LogText(), ref, stdout, stderr)
			if !core.IsAwaitingOnly(failed.Jobs) {
				fmt.Fprintln(stdout, core.FormatApprovalNextHint("false", strconv.FormatInt(runID, 10)))
			}
			return core.ExitAwaiting
		case core.LandStale:
			fmt.Fprintf(stdout, "… trunk が先に進んだので rebase して出し直す（%d/3）\n", attempt)
			continue
		case core.LandNoResult:
			printFailedSteps(failed.Logs, stderr)
			fmt.Fprintf(stderr, "! TBD: 検証か、その後の処理が途中で止まった。不合格とは限らない（上のログ）。%s は queue に残してある\n", ref)
			fmt.Fprintf(stderr, "! TBD: 人が原因を確かめてから gh run rerun %d --failed で検証をやり直す（出し直さない）\n", runID)
			fmt.Fprintf(stdout, "TBD-NO-RESULT %d\n", runID)
			return core.ExitNoResult
		case core.LandPostWarn:
			printFailedSteps(failed.Logs, stderr)
			fmt.Fprintf(stderr, "! TBD: trunk には入った（%s）。ただし queue の後処理が失敗した\n", sha[:min(7, len(sha))])
			return core.ExitOK
		case core.LandUnread:
			printFailedSteps(failed.Logs, stderr)
			fmt.Fprintf(stderr, "✗ TBD: ログを取れず、結果が分からない。gh run view %d で確かめる（確かめるまで出し直さない）\n", runID)
			return core.ExitConfigError
		default:
			printFailedSteps(failed.Logs, stderr)
			fmt.Fprintln(stderr, "✗ TBD: queue で不合格（上記）。ローカルで直し、ビルドが通ってから再実行する")
			return core.ExitViolation
		}
	}
	fmt.Fprintln(stderr, "✗ TBD: 3 回続けて trunk に追い越された。少し待ってから再実行する")
	return core.ExitViolation
}

func reportFailedPush(output string, err error, stderr io.Writer) {
	for _, line := range core.TailNonEmptyLines(core.StripTerminalControls(output), 40) {
		fmt.Fprintln(stderr, line)
	}
	if errors.Is(err, context.DeadlineExceeded) {
		fmt.Fprintf(stderr, "✗ TBD: 時間切れ。push（pre-push フックの手元のビルドを含む）が制限時間 %s で終わらず、queue に出せなかった。ビルドはまだ動いていることがある\n", queuePushTimeout)
		return
	}
	fmt.Fprintf(stderr, "✗ TBD: push に失敗し、queue に出せなかった（上記。%v）\n", err)
}

func waitForQueueRun(gh *ghClient, slug, sha string, pollSec int) int64 {
	q := url.Values{}
	q.Set("head_sha", sha)
	q.Set("per_page", "1")
	for range 60 {
		if runs, err := gh.listWorkflowRuns(slug, "tbd-queue.yaml", q); err == nil && len(runs) > 0 {
			return runs[0].ID
		}
		if pollSec > 0 {
			time.Sleep(time.Duration(pollSec) * time.Second)
		}
	}
	return 0
}

func waitForRunCompletion(gh *ghClient, slug string, runID int64, pollSec int) ghWorkflowRun {
	for {
		r, err := gh.getWorkflowRun(slug, runID)
		if err == nil && r.Status == "completed" {
			return r
		}
		if pollSec > 0 {
			time.Sleep(time.Duration(pollSec) * time.Second)
		} else {
			return r
		}
	}
}

func printAwaitingSummary(logText, ref string, stdout, stderr io.Writer) {
	errLines, markers := core.ExtractAwaitingSummary(logText)
	for _, line := range errLines {
		fmt.Fprintln(stderr, line)
	}
	for _, m := range markers {
		fmt.Fprintln(stdout, m)
	}
	fmt.Fprintf(stdout, "⏳ 人の承認待ち。%s は queue に残してある。admin / maintain の人が issue に /tbd approve <sha> とコメントすると再検証される\n", ref)
}

func printFailedSteps(logs []core.JobLog, w io.Writer) {
	for _, l := range logs {
		fmt.Fprintf(w, "── %s\n", l.Job)
		for _, line := range core.FailedStepLines(l.Text, 40) {
			fmt.Fprintln(w, line)
		}
	}
}
