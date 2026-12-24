package main

import (
	"errors"
	"fmt"
	"io"
	"os"
	"strconv"
	"strings"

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
	return settler{root: root, slug: slug, cfg: cfg, gh: newGHClient(), job: job, stdout: stdout, stderr: stderr}, nil
}

// record writes how the run of a submission ended, or with an empty result that it starts again.
func (s settler) record(c core.LineChange, result core.Result) error {
	err := updateLine(s.root, s.cfg.QueuePrefix, func(l core.Line, _ []string) core.Line { return l.Report(c.Number, c.SHA, result) })
	if err != nil {
		return fmt.Errorf("変更 %d の結果を列に書けない: %w", c.Number, err)
	}
	return nil
}

// report records how the run of a submission ended, and clears the line.
func (s settler) report(c core.LineChange, result core.Result) error {
	if err := s.record(c, result); err != nil {
		return err
	}
	return s.settle()
}

// land lands a commit whose checks have passed, or leaves it in the line until it can land.
func (s settler) land(branch, sha string) error {
	onTrunk, err := s.isOnTrunk(sha)
	switch number := core.ChangeNumber(strings.TrimPrefix(branch, s.cfg.QueuePrefix)); {
	case err != nil:
		return err
	case onTrunk:
		// This job runs again because the workflows after the landing did not start.
		return s.startPostLand(core.LineChange{SHA: sha})
	case number == 0:
		return s.landUnnumbered(branch, sha)
	default:
		return s.landNumbered(core.LineChange{Number: number, SHA: sha})
	}
}

func (s settler) isOnTrunk(sha string) (bool, error) {
	trunk, err := gitFetchBranch(s.root, "origin", s.cfg.Trunk)
	if err != nil {
		return false, err
	}
	return gitCheckAncestor(s.root, sha, trunk)
}

// landNumbered reports that c passed, and tells what becomes of it: it can also land later, in the job of another change.
func (s settler) landNumbered(c core.LineChange) error {
	if err := s.report(c, core.ResultPassed); err != nil {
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
	case core.FateNeedsPerson:
		return fmt.Errorf("変更 %d は人を待つ。queue に残してある", c.Number)
	case core.FateWaits:
		fmt.Fprintf(s.stdout, "⏸ 変更 %d は検査に通った。次を待つ: %s\n", c.Number, state.line.WaitsFor(c.Number))
		if state.line.CanBeDesignated(c, state.Heads[s.cfg.Trunk]) {
			s.askForDesignation(state.line, s.cfg.QueuePrefix+core.SubmissionName(c.Number, c.SHA), c.SHA)
		}
	case core.FateDropped:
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

// landUnnumbered lands a commit that has no place in the line, before all that have one: an automatic revert, or a commit from
// a tbd without the line.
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
		return errors.Join(s.startPostLand(core.LineChange{SHA: sha}), s.settle())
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
		return false, fmt.Errorf("%s は %w", branch, errNotQueued)
	case core.MoveSetAside:
		return false, fmt.Errorf("trunk が赤いので反映しない。%s は queue に残してある", branch)
	case core.MoveLand:
		refs = append(refs, sha+":refs/heads/"+s.cfg.Trunk)
	case core.MoveDrop, core.MoveReject:
	default:
		fmt.Fprintf(s.stdout, "⏸ %sなので反映していない。%s は queue に残してある\n", line.WhyFrozen(sha), branch)
		s.askForDesignation(line, branch, sha)
		return false, nil
	}
	output, err := pushMove(s.root, s.cfg.QueuePrefix, state, line, refs...)
	switch {
	case errors.Is(err, errPushRefused):
		return false, fmt.Errorf("%w。%s は queue に残してある: %s", err, branch, strings.TrimSpace(output))
	case err == nil && kind == core.MoveDrop:
		return false, fmt.Errorf("検査中に trunk が先に進んだので、%s を queue から外した", sha)
	default:
		return err == nil, err
	}
}
