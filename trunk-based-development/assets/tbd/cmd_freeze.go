package main

import (
	"fmt"
	"io"
	"slices"
	"strings"
	"time"

	"github.com/hironow/skills/trunk-based-development/assets/tbd/core"
)

// obeyFreezeCommand writes what the comments say into the line, answers on the issue, and starts the queue entries again
// that may pass now.
func obeyFreezeCommand(root string, cfg *core.Config, gh *ghClient, slug string, issue int, commentID int64, stdout, stderr io.Writer) int {
	answer := func(body string) int {
		fmt.Fprintln(stdout, body)
		if _, err := gh.createIssueComment(slug, issue, body); err != nil {
			fmt.Fprintf(stderr, "! TBD: issue #%d に答えられなかった: %v\n", issue, err)
			return core.ExitViolation
		}
		return core.ExitOK
	}
	failed := func(err error) int {
		fmt.Fprintf(stderr, "tbd approve-requeue: %v\n", err)
		_ = answer("✗ 凍結の状態を書けなかった。もう一度コメントする（" + currentRunURL(slug) + "）")
		return core.ExitViolation
	}
	now := time.Now()
	commands, err := gh.freezeCommands(slug, now.Add(-commandMemory), cfg.Policy.AgentLogins)
	if err != nil {
		return failed(err)
	}
	if !slices.ContainsFunc(commands, func(c core.FreezeCommand) bool { return c.ID == commentID }) {
		fmt.Fprintln(stdout, "::notice::admin / maintain の人のコメントではないか、書き直されたコメントなので、効かない")
		return core.ExitOK
	}
	if cfg.Mode != "queue" {
		return answer("✗ mode: " + cfg.Mode + " の trunk は凍結できない。直接の push は列を見ないので、止まらない")
	}
	var line core.Line
	if err := updateLine(root, cfg.QueuePrefix, func(l core.Line, queued []string) core.Line {
		line = l.Obey(commands, now.Unix(), queued)
		return line
	}); err != nil {
		return failed(err)
	}
	code := answer(line.FreezeStatus())
	refs, err := gh.matchingHeadRefs(slug, cfg.QueuePrefix)
	if err != nil {
		fmt.Fprintf(stderr, "tbd approve-requeue: %v\n", err)
		return core.ExitViolation
	}
	for _, r := range refs {
		if line.WhyFrozen(r.Object.SHA) == "" {
			code = max(code, requeueEntry(newSubmission(root, cfg, strings.TrimPrefix(r.Ref, "refs/heads/"), r.Object.SHA), gh, slug, stdout, stderr))
		}
	}
	return code
}
