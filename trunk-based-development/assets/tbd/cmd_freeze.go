package main

import (
	"fmt"
	"io"
	"strings"
	"time"

	"github.com/hironow/skills/trunk-based-development/assets/tbd/core"
)

// obeyFreezeCommand writes what the comments say into the line, answers on the issue, and starts the queue entries again
// that may pass now.
func obeyFreezeCommand(root string, cfg *core.Config, gh *ghClient, slug string, issue int, commentID int64, stdout, stderr io.Writer) int {
	answer := func(body string) error {
		fmt.Fprintln(stdout, body)
		_, err := gh.createIssueComment(slug, issue, body)
		return err
	}
	line, err := recordFreezeCommands(root, cfg, gh, slug)
	if err != nil {
		fmt.Fprintf(stderr, "tbd approve-requeue: %v\n", err)
		_ = answer("✗ 凍結の状態を書けなかった。もう一度コメントする（" + currentRunURL(slug) + "）")
		return core.ExitViolation
	}
	if line.LastCommand < commentID {
		fmt.Fprintln(stdout, "::notice::admin / maintain の人のコメントではないか、書き直されたコメントなので、効かない")
		return core.ExitOK
	}
	code := core.ExitOK
	if err := answer(line.FreezeStatus()); err != nil {
		fmt.Fprintf(stderr, "! TBD: issue #%d に答えられなかった: %v\n", issue, err)
		code = core.ExitViolation
	}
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

func recordFreezeCommands(root string, cfg *core.Config, gh *ghClient, slug string) (core.Line, error) {
	now := time.Now()
	commands, err := gh.freezeCommands(slug, now.Add(-commandMemory), cfg.Policy.AgentLogins)
	if err != nil {
		return core.Line{}, err
	}
	var line core.Line
	err = updateLine(root, cfg.QueuePrefix, func(l core.Line, queued []string) core.Line {
		line = l.Obey(commands, now.Unix(), queued)
		return line
	})
	return line, err
}
