package main

import (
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
	refs, err := s.gh.matchingHeadRefs(s.slug, s.cfg.QueuePrefix)
	if err != nil {
		fmt.Fprintf(s.stderr, "tbd approve-requeue: %v\n", err)
		return core.ExitViolation
	}
	for _, r := range refs {
		if line.WhyFrozen(r.Object.SHA) == "" {
			code = max(code, s.requeueEntry(strings.TrimPrefix(r.Ref, "refs/heads/"), r.Object.SHA))
		}
	}
	return code
}
