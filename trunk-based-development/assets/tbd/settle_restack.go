package main

import (
	"errors"
	"fmt"

	"github.com/hironow/skills/trunk-based-development/assets/tbd/core"
)

// restack puts the commits of a change on their new base, or returns the change to its author when that is impossible.
func (s settler) restack(state lineState, line core.Line, move core.Move, now int64) (core.Move, error) {
	c, trunk := move.Change, state.Heads[s.cfg.Trunk]
	for _, commit := range []string{move.Onto, trunk} {
		if err := gitFetchCommit(s.root, commit); err != nil {
			return core.Move{}, err
		}
	}
	knownBase, err := gitCheckAncestor(s.root, c.Base, trunk)
	if err != nil {
		return core.Move{}, err
	}
	sha, err := committer{name: core.BotUserName, email: core.BotUserEmail}.gitStack(s.root, c.Base, c.SHA, move.Onto)
	if errors.Is(err, errNotStackable) {
		why, detail := move.WhyConflicting(trunk)
		return s.pushRefs(state, line.Return(c, why, detail, state.Queued, now))
	}
	if err != nil {
		return core.Move{}, err
	}
	// The run of the new commits checks them with the same two settings. Only their author can sign them.
	own, _ := loadConfigAtRev(s.root, sha)
	base, _ := loadConfigAtRev(s.root, trunk)
	if core.RequiresSignature(own, base) {
		return s.pushRefs(state, line.Return(c, core.ReasonNeedsSignature, "", state.Queued, now))
	}
	branch := s.cfg.QueuePrefix + core.SubmissionName(c.Number, sha)
	restacked, err := s.pushRefs(state, line.Restack(move, sha, move.WhyRestacked(trunk, knownBase), s.isJob(), state.Queued), sha+":refs/heads/"+branch)
	refused, _ := errors.AsType[refusedPush](err)
	if why := core.RefusedBranch(refused.output, branch); why != "" {
		return s.pushRefs(state, line.Return(c, core.ReasonPushRefused, why, state.Queued, now))
	}
	return restacked, err
}

// tidy does what no move does. A job can die after its push and before the next step, so any job does it for all of them.
func (s settler) tidy() error {
	if !s.isJob() {
		return nil
	}
	state, err := s.readState()
	if err != nil {
		return err
	}
	return errors.Join(s.startRuns(state.line), s.deleteLeftBranches(state))
}

// startRuns starts the checks of the commits that jobs pushed: GitHub starts no run for the push of a job.
func (s settler) startRuns(line core.Line) (err error) {
	for _, c := range line.Restacked() {
		err = errors.Join(err, s.startRun(c))
	}
	return err
}

func (s settler) startRun(c core.LineChange) error {
	branch := s.cfg.QueuePrefix + core.SubmissionName(c.Number, c.SHA)
	run, err := s.gh.newestQueueRun(s.slug, branch, c.SHA)
	if err == nil && run.ID == 0 {
		fmt.Fprintf(s.stdout, "▶ 変更 %d の検証を起動する: %s\n", c.Number, branch)
		err = s.gh.dispatchWorkflow(s.slug, "tbd-queue.yaml", branch)
	}
	if err != nil {
		return fmt.Errorf("変更 %d の検証を起動できない: %w", c.Number, err)
	}
	return nil
}

// deleteLeftBranches deletes the branches that terminals left in the queue. It writes the line too, so that a terminal that uses
// one of them at the same moment wins.
func (s settler) deleteLeftBranches(state lineState) error {
	left := state.line.LeftBranches(state.Queued, state.old)
	if len(left.Branches) == 0 {
		return nil
	}
	_, err := s.pushRefs(state, left)
	if errors.Is(err, errLineMoved) {
		return nil
	}
	return err
}
