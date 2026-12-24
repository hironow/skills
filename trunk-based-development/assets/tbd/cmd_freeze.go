package main

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/hironow/skills/trunk-based-development/assets/tbd/core"
)

// obeyFreezeCommand writes what the comments say into the line, answers on the issue, and starts the queue entries again
// that may pass now.
func (s settler) obeyFreezeCommand(issue int, commentID int64) int {
	answer := func(body string) int {
		fmt.Fprintln(s.stdout, body)
		if err := s.gh.createIssueComment(s.slug, issue, body); err != nil {
			fmt.Fprintf(s.stderr, "! TBD: issue #%d に答えられなかった: %v\n", issue, err)
			return core.ExitViolation
		}
		return core.ExitOK
	}
	failed := func(err error) int {
		fmt.Fprintf(s.stderr, "tbd approve-requeue: %v\n", err)
		_ = answer("✗ 凍結の状態を書けなかった。もう一度コメントする（" + currentRunURL(s.slug) + "）")
		return core.ExitViolation
	}
	now := time.Now()
	commands, err := s.gh.freezeCommands(s.slug, now.Add(-commandMemory), s.cfg.Policy.AgentLogins)
	if err != nil {
		return failed(err)
	}
	if !slices.ContainsFunc(commands, func(c core.FreezeCommand) bool { return c.ID == commentID }) {
		fmt.Fprintln(s.stdout, "::notice::admin / maintain の人のコメントではないか、書き直されたコメントなので、効かない")
		return core.ExitOK
	}
	if s.cfg.Mode != "queue" {
		return answer("✗ mode: " + s.cfg.Mode + " の trunk は凍結できない。直接の push は列を見ないので、止まらない")
	}
	var line core.Line
	if err := updateLine(s.root, s.cfg.QueuePrefix, func(l core.Line, queued []string) core.Line {
		line = l.Obey(commands, now.Unix(), queued)
		return line
	}); err != nil {
		return failed(err)
	}
	code := answer(line.FreezeStatus())
	if err := errors.Join(s.landUnnumberedAfterFreeze(line), s.settle()); err != nil {
		fmt.Fprintf(s.stderr, "✗ TBD: %v\n", err)
		return core.ExitViolation
	}
	return code
}

// landUnnumberedAfterFreeze lands the commits without a place in the line whose run ended before the command. A run that goes on
// lands its commit itself.
func (s settler) landUnnumberedAfterFreeze(line core.Line) error {
	refs, err := s.gh.matchingHeadRefs(s.slug, s.cfg.QueuePrefix)
	for _, r := range refs {
		branch, sha := strings.TrimPrefix(r.Ref, "refs/heads/"), r.Object.SHA
		if !line.FreesUnnumbered(s.changeOf(branch, sha)) {
			continue
		}
		run, runErr := s.gh.newestQueueRun(s.slug, branch, sha)
		if runErr == nil && core.ClassifyApproveRun(run.Status, run.Conclusion) == core.ApproveRunSucceeded {
			runErr = s.landUnnumbered(branch, sha)
		}
		err = errors.Join(err, runErr)
	}
	return err
}
