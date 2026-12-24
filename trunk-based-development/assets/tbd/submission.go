package main

import (
	"fmt"
	"io"
	"slices"
	"strings"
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

func (s submission) queuedIn(state lineState) bool {
	return slices.Contains(state.Queued, strings.TrimPrefix(s.branch, s.cfg.QueuePrefix))
}

// withdrawnIn tells a branch that somebody deleted from one that a run deleted when it gave the commit up. Only the line
// knows that, so a commit without a number is withdrawn when its branch is gone.
func (s submission) withdrawnIn(state lineState) bool {
	return !s.queuedIn(state) && (s.number == 0 || state.line.Submitted(s.number, s.sha))
}

// pushAndDrop pushes refs, and in the same transaction writes the line that follows from and deletes the queue branch.
// If somebody wrote the line or deleted the branch meanwhile, nothing moves: an earlier change may have come back, a freeze
// may have begun, or the change was withdrawn. The branch has no refs/ in front of it, because git refuses to delete a
// missing branch only then; with refs/ it would go on and move the other refs.
func (s submission) pushAndDrop(from string, line core.Line, refs ...string) (output string, err error) {
	return pushWithLine(s.root, from, line, append([]string{":heads/" + s.branch}, refs...)...)
}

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

// renew keeps the change's place in the line while its run goes on.
func (s submission) renew(stderr io.Writer) {
	err := updateLine(s.root, s.cfg.QueuePrefix, func(line core.Line, queued []string) core.Line {
		return line.Renew(s.number, s.sha, time.Now().Unix(), queued)
	})
	if err != nil {
		fmt.Fprintf(stderr, "! TBD: 変更 %d の時間を列で延ばせなかった: %v\n", s.number, err)
	}
}

// overtaken gives the submission up because it cannot land any more. The terminal submits the change again only when the line
// says so, and only the push that deletes the queue branch writes that. A change whose branch was gone before is withdrawn.
func (s submission) overtaken(why string, gh *ghClient, slug string, stderr io.Writer) (withdrawn bool, err error) {
	var output string
	for range lineWriteTries {
		state, err := readLine(s.root, s.cfg.QueuePrefix)
		if err != nil {
			return false, err
		}
		if s.withdrawnIn(state) {
			s.reportWithdrawn(stderr)
			return true, nil
		}
		if !s.queuedIn(state) {
			return false, nil
		}
		if output, err = s.pushAndDrop(state.Commit, state.line.Overtaken(s.number, s.sha, time.Now().Unix())); err != nil {
			continue
		}
		if state.line.AskedFor(s.number, s.sha) {
			_ = gh.createCommitComment(slug, s.sha, fmt.Sprintf("⚠ このコミットは trunk に入れられない（%s）。`tbd land` をもう一度実行する（中身が同じなら、承認は書いた時から 24 時間、そのまま効く）", why))
		}
		return false, nil
	}
	return false, fmt.Errorf("変更 %d の結果を列に書けなかった: %s", s.number, strings.TrimSpace(output))
}

// reportWithdrawn lets go of the line for a change whose queue branch somebody deleted.
func (s submission) reportWithdrawn(stderr io.Writer) {
	s.release(stderr)
	fmt.Fprintf(stderr, "✗ TBD: %s は queue に無い（取り下げ済み）。反映しない\n", s.branch)
}
