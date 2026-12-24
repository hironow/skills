package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"time"

	"github.com/hironow/skills/trunk-based-development/assets/tbd/core"
)

// lsRemoteNoMatch is git ls-remote --exit-code's status for "no such ref"; any other failure leaves the ref in doubt.
const lsRemoteNoMatch = 2

// landPatience is more than a job of CI needs to write a result and to clear the line.
const landPatience = 5 * time.Minute

func runLand(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("land", flag.ContinueOnError)
	fs.SetOutput(stderr)
	noWait := fs.Bool("no-wait", false, "push to queue and return without waiting for CI")
	urgent := fs.Bool("urgent", false, "during a freeze, have a repair checked at once; it lands only when a person designates it")
	if err := fs.Parse(args); err != nil || fs.NArg() != 0 {
		fmt.Fprintln(stderr, "usage: tbd land [--no-wait] [--urgent]")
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
	if err != nil {
		fmt.Fprintf(stderr, "tbd land: %v\n", err)
		return core.ExitConfigError
	}
	return terminal{
		root: root, slug: slug, cfg: cfg, gh: newGHClient(), poll: time.Duration(core.ParsePollSeconds(os.Getenv("TBD_POLL_SECONDS"))) * time.Second,
		patience: landPatience, noWait: *noWait, urgent: *urgent, stdout: stdout, stderr: stderr,
	}.land()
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

func printAwaitingSummary(logText, ref string, stdout, stderr io.Writer) {
	errLines, markers := core.ExtractAwaitingSummary(logText)
	for _, line := range errLines {
		fmt.Fprintln(stderr, line)
	}
	for _, m := range markers {
		fmt.Fprintln(stdout, m)
	}
	fmt.Fprintf(stdout, "⏳ 人の承認待ち。%s は queue に残してある。admin / maintain の人が issue に /tbd approve <40 桁の sha> とコメントすると再検証される\n", ref)
}

func printFailedSteps(logs []core.JobLog, w io.Writer) {
	for _, l := range logs {
		fmt.Fprintf(w, "── %s\n", l.Job)
		for _, line := range core.FailedStepLines(l.Text, 40) {
			fmt.Fprintln(w, line)
		}
	}
}
