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
	commands, err := s.gh.freezeCommands(s.slug, time.Now().Add(-commandMemory), s.cfg.Policy.AgentLogins)
	if err != nil {
		return failed(err)
	}
	i := slices.IndexFunc(commands, func(c core.FreezeCommand) bool { return c.ID == commentID })
	if i < 0 {
		fmt.Fprintln(s.stdout, "::notice::admin / maintain の人のコメントではないか、書き直されたコメントなので、効かない")
		return core.ExitOK
	}
	if s.cfg.Mode != "queue" {
		return answer("✗ mode: " + s.cfg.Mode + " の trunk は凍結できない。直接の push は列を見ないので、止まらない")
	}
	var line core.Line
	if err := updateLine(s.root, s.cfg.QueuePrefix, func(l core.Line) core.Line {
		line = l.Obey(commands)
		return line
	}); err != nil {
		return failed(err)
	}
	code := answer(line.AnswerTo(commands[i]))
	if err := errors.Join(s.landUnnumberedAfterFreeze(line), s.settle()); err != nil {
		fmt.Fprintf(s.stderr, "✗ TBD: %v\n", err)
		return core.ExitViolation
	}
	return code
}

// landUnnumberedAfterFreeze lands the commits without a place in the line whose checks have passed. Their runs can have read the
// line while the freeze stood, also a run that is about to end.
func (s settler) landUnnumberedAfterFreeze(line core.Line) error {
	refs, err := s.gh.matchingHeadRefs(s.slug, s.cfg.QueuePrefix)
	for _, r := range refs {
		branch, sha := strings.TrimPrefix(r.Ref, "refs/heads/"), r.Object.SHA
		if !line.FreesUnnumbered(s.changeOf(branch, sha)) {
			continue
		}
		runs, landErr := s.gh.listCheckRuns(s.slug, sha, core.VerifyCheckContext, core.GitHubActionsAppID)
		if verified := core.EvalExternalCheck(core.GitHubActionsAppID, core.VerifyCheckContext, runs); verified.Done && verified.ExitCode == core.ExitOK {
			landErr = s.landUnnumbered(branch, sha)
		}
		err = errors.Join(err, landErr)
	}
	return err
}
