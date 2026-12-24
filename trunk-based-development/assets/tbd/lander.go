package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"time"

	"github.com/hironow/skills/trunk-based-development/assets/tbd/core"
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
	sub, code := l.enter(submission{})
	if sub == nil {
		return code
	}
	return core.ExitOK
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

func (l lander) pause() { time.Sleep(l.poll) }
