package main

import (
	"fmt"
	"io"
	"time"

	"github.com/hironow/skills/trunk-based-development/assets/tbd/core"
)

// submission is the commit in the queue that a CI job works on.
type submission struct {
	root, branch, sha string
	cfg               *core.Config
	// number is 0 for a commit that has no place in the line: an automatic revert, or one from an older tbd.
	number int
}

func (s submission) updateLine(change func(line core.Line, now int64) core.Line) error {
	if s.number == 0 {
		return nil
	}
	return updateLine(s.root, s.cfg.QueuePrefix, func(line core.Line, _ []string) core.Line { return change(line, time.Now().Unix()) })
}

// record writes what happened to the change into the line. Without it the change only holds the line until its time runs out.
func (s submission) record(stderr io.Writer, change func(line core.Line, now int64) core.Line) {
	if err := s.updateLine(change); err != nil {
		fmt.Fprintf(stderr, "! TBD: 変更 %d の結果を列に書けなかった: %v\n", s.number, err)
	}
}

// commandMemory is how long a command counts that nobody could write into the line. After that the line alone knows.
const commandMemory = 7 * 24 * time.Hour

// release lets go of the line when nobody waits for the change any more. It keeps the number.
func (s submission) release(stderr io.Writer) {
	s.record(stderr, func(line core.Line, now int64) core.Line {
		return line.Release(s.number, s.sha, now).Release(s.number, "", now)
	})
}

// abandon is release after a push that failed. Another terminal can have pushed the same commit.
func (s submission) abandon(stderr io.Writer) {
	err := updateLine(s.root, s.cfg.QueuePrefix, func(line core.Line, queued []string) core.Line {
		return line.Abandon(s.number, s.sha, time.Now().Unix(), queued)
	})
	if err != nil {
		fmt.Fprintf(stderr, "! TBD: 変更 %d を列から放せなかった。1 時間たつと外れる: %v\n", s.number, err)
	}
}
