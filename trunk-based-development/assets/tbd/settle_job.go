package main

import (
	"errors"
	"fmt"
	"io"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/hironow/skills/trunk-based-development/assets/tbd/core"
)

var errNotQueued = errors.New("queue に無い（取り下げ済み）。反映しない")

// jobSettler is the settler of a job of CI, which may land.
func jobSettler(stdout, stderr io.Writer) (settler, error) {
	root, err := currentRepoRoot()
	if err != nil {
		return settler{}, err
	}
	cfg, err := loadConfig(root)
	if err != nil {
		return settler{}, err
	}
	slug, err := resolveRepoSlug(root)
	if err != nil {
		return settler{}, err
	}
	job, err := strconv.ParseInt(os.Getenv("GITHUB_RUN_ID"), 10, 64)
	if err != nil {
		job = -1
	}
	return settler{root: root, slug: slug, cfg: cfg, gh: newGHClient(), job: job, patience: 2 * time.Minute, stdout: stdout, stderr: stderr}, nil
}

// report records how the run of a submission ended, and clears the line.
func (s settler) report(c core.LineChange, result core.Result, failedChecks ...string) error {
	return s.record(c, func(l core.Line) core.Line { return l.Report(c.Number, c.SHA, result, failedChecks...) })
}

func (s settler) record(c core.LineChange, result func(core.Line) core.Line) error {
	if err := updateLine(s.root, s.cfg.QueuePrefix, result); err != nil {
		return fmt.Errorf("変更 %d の結果を列に書けない: %w", c.Number, err)
	}
	return s.settle()
}

// restart records result for a run that starts again, or that could not, unless a newer attempt has judged the submission.
func (s settler) restart(c core.LineChange, result core.Result) (judged bool, err error) {
	err = updateLine(s.root, s.cfg.QueuePrefix, func(l core.Line) core.Line {
		l, judged = l.Restart(c, result)
		return l
	})
	return judged, err
}

// changeOf reads the number of a queue branch. It is 0 for a commit without a place in the line: an automatic revert, or a commit
// from a tbd without the line.
func (s settler) changeOf(branch, sha string) core.LineChange {
	return core.LineChange{Number: core.ChangeNumber(strings.TrimPrefix(branch, s.cfg.QueuePrefix)), SHA: sha}
}

// land lands a commit whose checks have passed, or leaves it in the line until it can land.
func (s settler) land(branch, sha string) error {
	onTrunk, err := s.isOnTrunk(sha)
	switch c := s.changeOf(branch, sha); {
	case err != nil:
		return err
	case onTrunk:
		// This job runs again because the workflows after the landing did not start.
		return s.startPostLand(c, postLandWorkflows(s.cfg))
	case c.Number == 0:
		return s.landUnnumbered(branch, sha)
	default:
		return s.landNumbered(c)
	}
}

// reject takes a commit that failed its checks out of the queue, as soon as nothing is below it that can fail too.
func (s settler) reject(branch, sha string) error {
	c := s.changeOf(branch, sha)
	if c.Number != 0 {
		return s.report(c, core.ResultFailed, s.failedChecks()...)
	}
	s.tellAuthor(c, "✗ queue で不合格のため trunk に入れなかった: "+currentRunURL(s.slug))
	if res, err := gitRun(gitFetchTimeout, s.root, "push", "--quiet", "origin", "--delete", "refs/heads/"+branch); err != nil {
		return gitFailure("push --delete "+branch, res, err)
	}
	return nil
}

// currentAttempt is the attempt of the run that this job belongs to.
func currentAttempt() int {
	attempt, _ := strconv.Atoi(os.Getenv("GITHUB_RUN_ATTEMPT"))
	return max(attempt, 1)
}

// failedChecks returns the names of the jobs of this run that failed.
func (s settler) failedChecks() []string {
	jobs, err := s.gh.listAttemptJobs(s.slug, s.job, currentAttempt())
	if err != nil {
		fmt.Fprintf(s.stderr, "! TBD: 落ちた検査の名前を読めない: %v\n", err)
	}
	return core.FailedChecks(jobs)
}

// stopWithoutResult tells the author that the run stopped before it could tell, and lets the other changes go on.
func (s settler) stopWithoutResult(branch, sha string, in core.RunAttempt) error {
	c := s.changeOf(branch, sha)
	s.tellAuthor(c, fmt.Sprintf("⚠ queue（`%s`）の検証か、その後の反映が途中で止まった（ランナーが落ちた、GitHub が反映を拒否した、など。理由は run にある）。不合格ではない。queue は残してある。人が原因を確かめてから `gh run rerun %d --failed` で検証をやり直す: %s", branch, in.Run, s.urlOf(in.Run)))
	return s.record(c, func(l core.Line) core.Line { return l.Stop(c, in) })
}

// finish does what a run without a result left undone: its runner can have died between any two steps.
func (s settler) finish(branch, sha string, in core.RunAttempt, jobs []core.WorkflowJob) error {
	state, err := readLine(s.root, s.cfg.QueuePrefix)
	if err != nil {
		return err
	}
	err = s.startMissedPostLand(state.Heads[s.cfg.Trunk])
	c := s.changeOf(branch, sha)
	known, _ := state.line.Fate(c)
	if state.Heads[branch] != sha || !state.line.Queues(c) || core.RunIsComplete(known, in, jobs) {
		return errors.Join(err, s.settle())
	}
	return errors.Join(err, s.stopWithoutResult(branch, sha, in))
}

// startMissedPostLand starts the workflows after a landing that the job did not start which moved the trunk to this commit. Any job
// can have landed it, so only GitHub knows.
func (s settler) startMissedPostLand(trunk string) error {
	var missed []string
	for _, workflow := range postLandWorkflows(s.cfg) {
		started, err := s.gh.hasRunOf(s.slug, workflow, trunk)
		if err != nil {
			return err
		}
		if !started {
			missed = append(missed, workflow)
		}
	}
	return s.startPostLand(core.LineChange{SHA: trunk}, missed)
}

func (s settler) isOnTrunk(sha string) (bool, error) {
	trunk, err := gitFetchBranch(s.root, "origin", s.cfg.Trunk)
	if err != nil {
		return false, err
	}
	return gitCheckAncestor(s.root, sha, trunk)
}

// isVerified reports whether the newest tbd-verify of a commit passed.
func (s settler) isVerified(sha string) (bool, error) {
	runs, err := s.gh.listCheckRuns(s.slug, sha, core.VerifyCheckContext, core.GitHubActionsAppID)
	verified := core.EvalExternalCheck(core.GitHubActionsAppID, core.VerifyCheckContext, runs)
	return verified.Done && verified.ExitCode == core.ExitOK, err
}

// landNumbered reports that c passed, and tells what becomes of it: it can also land later, in the job of another change.
func (s settler) landNumbered(c core.LineChange) error {
	if err := s.record(c, func(l core.Line) core.Line { return l.Pass(c, s.job) }); err != nil {
		return err
	}
	state, err := readLine(s.root, s.cfg.QueuePrefix)
	if err != nil {
		return err
	}
	c, fate := state.line.Fate(c)
	switch fate {
	case core.FateGone:
		landed, err := s.isOnTrunk(c.SHA)
		if err == nil && !landed {
			return fmt.Errorf("変更 %d は %w", c.Number, errNotQueued)
		}
		return err
	case core.FateWithdrawn:
		return fmt.Errorf("変更 %d は %w", c.Number, errNotQueued)
	case core.FateNeedsPerson:
		return fmt.Errorf("変更 %d は人を待つ。queue に残してある", c.Number)
	case core.FateWaits:
		fmt.Fprintf(s.stdout, "⏸ 変更 %d は検査に通った。次を待つ: %s\n", c.Number, state.line.WaitsFor(c.Number))
		if state.line.AsksForDesignation(s.job, c, state.Heads[s.cfg.Trunk]) {
			s.askForDesignation(state.line, s.cfg.QueuePrefix+core.SubmissionName(c.Number, c.SHA), c.SHA)
		}
	case core.FateRestacked, core.FateReturned:
	}
	return nil
}

// askForDesignation tells the people of the incident which commit only waits for them.
func (s settler) askForDesignation(line core.Line, branch, sha string) {
	_, _, subject, _, _ := gitCommitMeta(s.root, sha)
	if err := s.gh.createIssueComment(s.slug, line.Freeze.Issue, core.RefusalNotice(sha, subject, branch)); err != nil {
		fmt.Fprintf(s.stderr, "! TBD: issue #%d に知らせられなかった: %v\n", line.Freeze.Issue, err)
	}
}

// landUnnumbered lands a commit that has no place in the line, before all that have one.
func (s settler) landUnnumbered(branch, sha string) error {
	for range lineWriteTries {
		landed, err := s.pushUnnumbered(branch, sha)
		switch {
		case errors.Is(err, errLineMoved):
			continue
		case err != nil, !landed:
			return err
		}
		fmt.Fprintf(s.stdout, "✓ trunk に反映した: %s\n", sha)
		return errors.Join(s.startPostLand(core.LineChange{SHA: sha}, postLandWorkflows(s.cfg)), s.settle())
	}
	return errLineMoved
}

func (s settler) pushUnnumbered(branch, sha string) (landed bool, err error) {
	state, line, _, err := s.read()
	if err != nil {
		return false, err
	}
	trunk := state.Heads[s.cfg.Trunk]
	red, err := s.isTooRedFor(trunk, sha)
	if err != nil {
		return false, err
	}
	onTop, err := gitCheckAncestor(s.root, trunk, sha)
	if err != nil {
		return false, err
	}
	refs := []string{":heads/" + branch}
	kind := line.MoveUnnumbered(sha, state.Heads[branch] == sha, onTop, red)
	switch kind {
	case core.MoveWithdraw:
		// Another job can have landed it. That one starts the workflows after the landing.
		if onTrunk, err := gitCheckAncestor(s.root, sha, trunk); err != nil || onTrunk {
			return false, err
		}
		return false, fmt.Errorf("%s は %w", branch, errNotQueued)
	case core.MoveSetAside:
		return false, fmt.Errorf("trunk が赤いので反映しない。%s は queue に残してある", branch)
	case core.MoveLand:
		refs = append(refs, sha+":refs/heads/"+s.cfg.Trunk)
	case core.MoveReturn, core.MoveReject, core.MoveRestack:
	default:
		fmt.Fprintf(s.stdout, "⏸ %sなので反映していない。%s は queue に残してある\n", line.WhyFrozen(sha), branch)
		s.askForDesignation(line, branch, sha)
		return false, nil
	}
	output, err := s.pushMove(state, line, sha, refs...)
	switch {
	case errors.Is(err, errPushRefused):
		s.tellRefused(core.LineChange{SHA: sha}, output, currentRunURL(s.slug))
		return false, fmt.Errorf("%w。%s は queue に残してある: %s", err, branch, strings.TrimSpace(output))
	case err == nil && kind == core.MoveReturn:
		return false, fmt.Errorf("検査中に trunk が先に進んだので、%s を queue から外した", sha)
	default:
		return err == nil, err
	}
}
