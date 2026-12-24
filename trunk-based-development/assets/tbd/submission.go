package main

import (
	"errors"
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

func newSubmission(root string, cfg *core.Config, branch, sha string) submission {
	return submission{root: root, branch: branch, sha: sha, cfg: cfg, number: core.ChangeNumber(strings.TrimPrefix(branch, cfg.QueuePrefix))}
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

// landing is how an attempt to move the trunk ended.
type landing struct {
	landed bool
	// withdrawn says that the queue branch is gone: whoever deleted it does not want the commit on the trunk.
	withdrawn bool
	// stale says why the commit can never land, and refusal is what git printed when a rule of the trunk refused it.
	stale, refusal string
	// frozen says why the freeze stopped the commit, and incident is the issue of the freeze.
	frozen   string
	incident int
}

// commandMemory is how long a command counts that nobody could write into the line. After that the line alone knows.
const commandMemory = 7 * 24 * time.Hour

// land reads the freeze right before it moves the trunk, from the line and from the comments: tbd-approve writes a new
// command into the line, but it can still wait for a runner.
func (s submission) land(gh *ghClient, slug string) (landing, error) {
	for range lineWriteTries {
		// The queue is read before the trunk: when another run landed the commit and deleted its entry, the trunk has it.
		state, err := readLine(s.root, s.cfg.QueuePrefix)
		if err != nil {
			return landing{}, err
		}
		stale, err := s.whyStale()
		if err != nil {
			return landing{}, err
		}
		if gitIsAncestor(s.root, s.sha, "origin/"+s.cfg.Trunk) {
			s.drop()
			return landing{landed: true}, nil
		}
		if !s.queuedIn(state) {
			return landing{withdrawn: true}, nil
		}
		if stale != "" {
			return landing{stale: stale}, nil
		}
		now := time.Now()
		commands, err := gh.freezeCommands(slug, now.Add(-commandMemory), s.cfg.Policy.AgentLogins)
		if err != nil {
			return landing{}, err
		}
		line := state.line.Obey(commands, now.Unix(), state.queued)
		if why := line.WhyFrozen(s.sha); why != "" {
			err := pushLine(s.root, s.cfg.QueuePrefix, state, line.Refuse(s.number, s.sha, now.Unix()))
			if errors.Is(err, errLineMoved) {
				continue
			}
			return landing{frozen: why, incident: line.Freeze.Issue}, err
		}
		if why := line.WhyNotLand(s.number, s.sha, now.Unix(), state.queued); why != "" {
			return landing{stale: why}, nil
		}
		out, err := s.pushToTrunk(state.commit, line)
		if err == nil {
			return landing{landed: true}, nil
		}
		latest, err := readLine(s.root, s.cfg.QueuePrefix)
		if err != nil {
			return landing{}, err
		}
		if latest.commit == state.commit && s.queuedIn(latest) {
			why, err := s.whyStale()
			return landing{stale: why, refusal: out}, err
		}
	}
	return landing{}, errLineMoved
}

func (s submission) queuedIn(state lineState) bool {
	return slices.Contains(state.queued, strings.TrimPrefix(s.branch, s.cfg.QueuePrefix))
}

func (s submission) whyStale() (string, error) {
	if res, err := gitRun(gitFetchTimeout, s.root, "fetch", "--quiet", "origin", s.cfg.Trunk); err != nil {
		return "", gitFailure("fetch "+s.cfg.Trunk, res, err)
	}
	trunk := "origin/" + s.cfg.Trunk
	if !gitIsAncestor(s.root, trunk, s.sha) && !gitIsAncestor(s.root, s.sha, trunk) {
		return "検証中に trunk が先に進んだ", nil
	}
	return "", nil
}

// pushToTrunk moves the trunk, and in the same transaction writes the line that follows from and deletes the queue branch.
// If somebody wrote the line or deleted the branch meanwhile, nothing moves: an earlier change may have come back, a freeze
// may have begun, or the change was withdrawn. The branch has no refs/ in front of it, because git refuses to delete a
// missing branch only then; with refs/ it would go on and move the trunk.
func (s submission) pushToTrunk(from string, line core.Line) (output string, err error) {
	commit, err := commitLine(s.root, from, line.Leave(s.number, s.sha))
	if err != nil {
		return err.Error() + "\n", err
	}
	res, err := gitRun(gitFetchTimeout, s.root, "push", "--quiet", "--atomic", "origin",
		s.sha+":refs/heads/"+s.cfg.Trunk, commit+":"+core.LineRef, ":heads/"+s.branch)
	return string(res.stdout) + string(res.stderr), err
}

func (s submission) drop() {
	_, _ = gitRun(gitFetchTimeout, s.root, "push", "--quiet", "origin", "--delete", "refs/heads/"+s.branch)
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

// answered must be written before the run starts again: a hold without a deadline would last for good if that run died.
func (s submission) answered() error {
	return s.updateLine(func(line core.Line, now int64) core.Line { return line.Answered(s.number, s.sha, now) })
}

// overtaken gives the submission up because it cannot land any more.
func (s submission) overtaken(why string, gh *ghClient, slug string, stderr io.Writer) {
	approved := s.approved(gh, slug)
	s.record(stderr, func(line core.Line, now int64) core.Line { return line.Overtaken(s.number, s.sha, approved, now) })
	s.drop()
	if approved {
		_ = gh.createCommitComment(slug, s.sha, fmt.Sprintf("⚠ 承認されたが、このコミットは trunk に入れられない（%s）。`tbd land` をもう一度実行する（出し直したコミットには、新しい承認が要る）", why))
	}
}

// approved reports whether a person approved a commit of the submission.
func (s submission) approved(gh *ghClient, slug string) bool {
	shas, err := gitRevListReverse(s.root, []string{"origin/" + s.cfg.Trunk + ".." + s.sha})
	if err != nil {
		return false
	}
	for _, sha := range shas {
		_, _, _, body, err := gitCommitMeta(s.root, sha)
		if err != nil {
			continue
		}
		if who, err := gh.isApproved(slug, sha, core.IssuesOf(body), "", s.cfg.Policy.AgentLogins); err == nil && who != "" {
			return true
		}
	}
	return false
}
