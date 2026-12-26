package main

import (
	"errors"
	"fmt"
	"io"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/hironow/skills/trunk-based-development/assets/tbd/core"
)

// commandMemory is how long a command counts that nobody could write into the line. After that the line alone knows.
const commandMemory = 7 * 24 * time.Hour

// settler clears the line one move after the other: it lands what passed and takes out what cannot land.
type settler struct {
	root, slug string
	cfg        *core.Config
	gh         *ghClient
	// job is the run that this process belongs to. It is 0 in a terminal, which leaves the trunk to the jobs.
	job            int64
	stdout, stderr io.Writer
}

func (s settler) settle() (err error) {
	var landed core.LineChange
	defer func() {
		if landed.SHA != "" {
			err = errors.Join(err, s.startPostLand(landed, postLandWorkflows(s.cfg)))
		}
	}()
	for lost := 0; ; {
		move, err := s.step()
		switch {
		case errors.Is(err, errLineMoved) && lost < lineWriteTries:
			lost++
		case err != nil || move.Kind == "":
			return err
		default:
			lost = 0
			if move.Kind == core.MoveLand {
				landed = move.Change
			}
			s.tell(move)
		}
	}
}

// startPostLand starts the workflows that follow a landing, and says so at the commit when it cannot: its author may wait for
// another run than this one.
func (s settler) startPostLand(landed core.LineChange, workflows []string) error {
	err := startPostLand(s.gh, s.slug, s.cfg.Trunk, workflows, s.stderr)
	if err != nil {
		s.comment(landed, fmt.Sprintf("⚠ trunk には入ったが、%v", err))
	}
	return err
}

// step makes the next move, if there is one. The error is errLineMoved when the line or a branch changed meanwhile.
func (s settler) step() (core.Move, error) {
	state, line, now, err := s.read()
	if err != nil {
		return core.Move{}, err
	}
	return s.push(state, line, now)
}

// read returns the line as it is on the remote, and the line after the newest commands about a freeze: the job that writes them
// can still wait for a runner.
func (s settler) read() (state lineState, line core.Line, now int64, err error) {
	state, err = s.readState()
	if err != nil {
		return state, line, 0, err
	}
	at := time.Now()
	commands, err := s.gh.freezeCommands(s.slug, at.Add(-commandMemory), s.cfg.Policy.AgentLogins)
	return state, state.line.Obey(commands), at.Unix(), err
}

// queueHeads returns the branches in the queue as GitHub knows them, without the one that keeps the line.
func (s settler) queueHeads() ([]ghMatchingRef, error) {
	refs, err := s.gh.matchingHeadRefs(s.slug, s.cfg.QueuePrefix)
	return slices.DeleteFunc(refs, func(r ghMatchingRef) bool { return r.Ref == lineRef(s.cfg.QueuePrefix) }), err
}

func (s settler) readState() (lineState, error) {
	state, err := readLine(s.root, s.cfg.QueuePrefix)
	if err != nil {
		return state, err
	}
	return state, state.CheckTrunk(s.cfg.Trunk)
}

// push makes the next move of line, which follows state.
func (s settler) push(state lineState, line core.Line, now int64) (core.Move, error) {
	trunk := state.Heads[s.cfg.Trunk]
	move := line.Settle(trunk, state.Queued, now)
	if move.Kind == core.MoveLand {
		if s.job == 0 {
			return core.Move{}, nil
		}
		red, err := s.isTooRedFor(trunk, move.Change.SHA)
		if err != nil {
			return core.Move{}, err
		}
		if red {
			move = line.Drop(move.Change, state.Queued, now)
		}
	}
	if move.Kind == "" {
		_, err := pushLine(s.root, s.cfg.QueuePrefix, state, line)
		return move, err
	}
	refs := s.withoutBranches(move)
	if move.Kind == core.MoveLand {
		refs = append(refs, move.Change.SHA+":refs/heads/"+s.cfg.Trunk)
	}
	output, err := pushMove(s.root, s.cfg.QueuePrefix, state, move.Line, refs...)
	switch {
	case err == nil:
		return move, nil
	case !errors.Is(err, errPushRefused):
		return core.Move{}, err
	case move.Kind != core.MoveLand:
		return core.Move{}, fmt.Errorf("%w: %s", err, strings.TrimSpace(output))
	}
	s.tellRefused(move.Change, output)
	return s.push(state, line.Report(move.Change.Number, move.Change.SHA, core.ResultNone), now)
}

// withoutBranches returns the refs to push so that the move's branches go away. Without refs/ in front of it, git refuses to
// delete a branch that is gone, and then nothing moves.
func (s settler) withoutBranches(move core.Move) []string {
	refs := make([]string, 0, len(move.Branches)+1)
	for _, name := range move.Branches {
		refs = append(refs, ":heads/"+s.cfg.QueuePrefix+name)
	}
	return refs
}

// replace takes a submission that waits for a person out of the queue, because its change comes again with other messages.
func (s settler) replace(state lineState, c core.LineChange) error {
	move := state.line.Drop(c, state.Queued, time.Now().Unix())
	_, err := pushMove(s.root, s.cfg.QueuePrefix, state, move.Line, s.withoutBranches(move)...)
	return err
}

// isTooRedFor reports whether the trunk is red and sha does not repair it. The trunk can have turned red after the checks.
func (s settler) isTooRedFor(trunk, sha string) (bool, error) {
	for _, commit := range []string{trunk, sha} {
		if err := gitFetchCommit(s.root, commit); err != nil {
			return false, err
		}
	}
	switch code := redGate(s.root, s.slug, s.gh, []string{trunk + ".." + sha}, core.ExitNoResult, s.stderr); code {
	case core.ExitOK:
		return false, nil
	case core.ExitViolation:
		return true, nil
	default:
		return false, errors.New("trunk が赤いかどうかを確かめられない")
	}
}

func (s settler) tell(m core.Move) {
	c := m.Change
	switch m.Kind {
	case core.MoveLand:
		fmt.Fprintf(s.stdout, "✓ 変更 %d を trunk に反映した: %s\n", c.Number, c.SHA)
	case core.MoveReject:
		fmt.Fprintf(s.stdout, "✗ 変更 %d は不合格なので、queue から外した: %s\n", c.Number, c.SHA)
		s.comment(c, "✗ queue で不合格のため trunk に入れなかった: "+s.newestRunURL(c))
	case core.MoveWithdraw:
		fmt.Fprintf(s.stdout, "✗ 変更 %d は queue に無い（取り下げ済み）: %s\n", c.Number, c.SHA)
		s.cancel(c)
	case core.MoveSetAside:
		fmt.Fprintf(s.stdout, "⏸ 変更 %d は人を待つ。queue には残し、ほかの変更は先に進める: %s\n", c.Number, c.SHA)
	case core.MoveDrop:
	}
	for _, d := range m.Dropped {
		fmt.Fprintf(s.stdout, "… 変更 %d は出し直しになる（trunk か、下に積んだ変更が変わった）: %s\n", d.Number, d.SHA)
		s.cancel(d)
		if d.Unwatched {
			s.comment(d, "⚠ このコミットは trunk に入れられない（trunk か、下に積んだ変更が変わった）。`tbd land` をもう一度実行する（中身が同じなら、承認は書いた時から 24 時間、そのまま効く）")
		}
	}
}

func (s settler) tellRefused(c core.LineChange, output string) {
	fmt.Fprint(s.stderr, output)
	why := "trunk への反映を GitHub の規則が拒否した。管理者が規則を確かめてから"
	if core.MissesRequiredCheck(output) {
		why = "trunk への反映が拒否された。このコミットの tbd-verify が、別の実行で失敗のまま。その実行も含めて"
	}
	s.comment(c, "⚠ "+why+"、run をやり直す（queue には残してある）: "+s.newestRunURL(c))
}

func (s settler) comment(c core.LineChange, body string) {
	if err := s.gh.createCommitComment(s.slug, c.SHA, body); err != nil {
		fmt.Fprintf(s.stderr, "! TBD: %s に知らせられなかった: %v\n", c.SHA, err)
	}
}

func (s settler) newestRun(c core.LineChange) ghWorkflowRun {
	r, err := s.gh.newestQueueRun(s.slug, s.cfg.QueuePrefix+core.SubmissionName(c.Number, c.SHA), c.SHA)
	if err != nil {
		fmt.Fprintf(s.stderr, "! TBD: %s の run を読めない: %v\n", c.SHA, err)
	}
	return r
}

func (s settler) newestRunURL(c core.LineChange) string {
	return runURL(s.slug, strconv.FormatInt(s.newestRun(c).ID, 10))
}

// cancel stops a run whose result does not matter any more, so that others get its runner.
func (s settler) cancel(c core.LineChange) {
	r := s.newestRun(c)
	if r.ID == 0 || r.ID == s.job || r.Status == "completed" {
		return
	}
	if err := s.gh.cancelRun(s.slug, r.ID); err != nil {
		fmt.Fprintf(s.stderr, "! TBD: run %d を止められなかった: %v\n", r.ID, err)
	}
}
