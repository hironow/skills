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
	job int64
	// patience is how long a job waits for the end of a run that said it ends.
	patience       time.Duration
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
		case err != nil:
			return err
		case move.Kind == "":
			return s.tidy()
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
	move := line.Settle(state.Heads[s.cfg.Trunk], state.Queued)
	switch move.Kind {
	case "":
		_, err := pushLine(s.root, s.cfg.QueuePrefix, state, line)
		return move, err
	case core.MoveLand:
		if !s.isJob() {
			return core.Move{}, nil
		}
	case core.MoveRestack:
	default:
		return s.pushRefs(state, move)
	}
	c := move.Change
	red, err := s.isTooRedFor(c.Base, c.SHA)
	switch {
	case err != nil:
		return core.Move{}, err
	case red:
		return s.pushRefs(state, line.Return(c, core.ReasonTrunkRed, "", state.Queued, now))
	case move.Kind == core.MoveRestack:
		return s.restack(state, line, move, now)
	}
	landed, err := s.pushRefs(state, move, c.SHA+":refs/heads/"+s.cfg.Trunk)
	if refused, ok := errors.AsType[refusedPush](err); ok {
		// This job can belong to another change.
		run := s.newestRun(c)
		s.tellRefused(c, refused.output, s.urlOf(run.ID))
		return s.push(state, line.Stop(c, core.RunAttempt{Run: run.ID, Attempt: run.RunAttempt}), now)
	}
	return landed, err
}

func (s settler) isJob() bool { return s.job != 0 }

// refusedPush is the error of a push that the remote refused although nobody else wrote the line.
type refusedPush struct{ output string }

func (e refusedPush) Error() string {
	return errPushRefused.Error() + ": " + strings.TrimSpace(e.output)
}

// pushRefs makes a move together with refs. Only a job deletes branches: a terminal may not have the right to do it.
func (s settler) pushRefs(state lineState, move core.Move, refs ...string) (core.Move, error) {
	if s.isJob() {
		for _, name := range move.Branches {
			// Without refs/ in front of it, git refuses to delete a branch that is gone, and then nothing moves.
			refs = append(refs, ":heads/"+s.cfg.QueuePrefix+name)
		}
	}
	output, err := s.pushMove(state, move.Line, move.Change.SHA, refs...)
	switch {
	case errors.Is(err, errPushRefused):
		return core.Move{}, refusedPush{output}
	case err != nil:
		return core.Move{}, err
	default:
		return move, nil
	}
}

// pushMove makes a move that can land sha. GitHub does not count a check as the required one when a job started it. So when the
// trunk misses the check that sha passed, a commit status of the same name says so, and the push is made once more.
func (s settler) pushMove(state lineState, line core.Line, sha string, refs ...string) (output string, err error) {
	output, err = pushMove(s.root, s.cfg.QueuePrefix, state, line, refs...)
	if !errors.Is(err, errPushRefused) || !core.MissesRequiredCheck(output) {
		return output, err
	}
	if statusErr := s.confirmVerified(sha); statusErr != nil {
		fmt.Fprintf(s.stderr, "! TBD: %s の %s の合格を commit status に書けない: %v\n", sha, core.VerifyCheckContext, statusErr)
		return output, err
	}
	return pushMove(s.root, s.cfg.QueuePrefix, state, line, refs...)
}

// confirmVerified repeats the tbd-verify that a commit passed as a commit status.
func (s settler) confirmVerified(sha string) error {
	verified, err := s.isVerified(sha)
	switch {
	case err != nil:
		return err
	case !verified:
		return errors.New("合格していない")
	}
	return s.gh.createCommitStatus(s.slug, sha, core.VerifyCheckContext, "ジョブが起動した run で合格した")
}

// isTooRedFor reports whether the trunk is red and the commits after base do not repair it. The trunk can have turned red after
// the checks.
func (s settler) isTooRedFor(base, sha string) (bool, error) {
	for _, commit := range []string{base, sha} {
		if err := gitFetchCommit(s.root, commit); err != nil {
			return false, err
		}
	}
	switch code := redGate(s.root, s.slug, s.gh, []string{base + ".." + sha}, core.ExitNoResult, s.stderr); code {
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
		fmt.Fprintf(s.stdout, "✓ 変更 %d を queue から外した（取り下げ済み）: %s\n", c.Number, c.SHA)
		s.cancel(c)
	case core.MoveSetAside:
		fmt.Fprintf(s.stdout, "⏸ 変更 %d は人を待つ。queue には残し、ほかの変更は先に進める: %s\n", c.Number, c.SHA)
	case core.MoveRestack:
		now, _ := m.Line.Fate(c)
		fmt.Fprintf(s.stdout, "… 変更 %d を積み直した（%s）: %s → %s\n", c.Number, now.Reason.Words(), c.SHA, now.SHA)
		s.cancel(c)
	case core.MoveReturn:
		now, _ := m.Line.Fate(c)
		fmt.Fprintf(s.stdout, "✗ 変更 %d を出した人に差し戻した（%s）: %s\n", c.Number, now.WhyReturned(), c.SHA)
		s.cancel(c)
		s.comment(c, fmt.Sprintf("⚠ この変更を差し戻した（%s）。もう一度 `tbd land` を実行する（中身が同じなら、承認は書いた時から 24 時間、そのまま効く）。その後も `tbd status` で変更 %d が「差し戻した」のままなら、`tbd withdraw %d` で消す", now.WhyReturned(), c.Number, c.Number))
	}
}

func (s settler) tellRefused(c core.LineChange, output, run string) {
	fmt.Fprint(s.stderr, output)
	why := "trunk への反映を GitHub の規則が拒否した。管理者が規則を確かめてから"
	if core.MissesRequiredCheck(output) {
		why = "trunk への反映が拒否された。このコミットの tbd-verify が、別の実行で失敗のまま（その実行もやり直す）か、合格を GitHub に伝えられなかった（job に statuses: write が無い、など。理由は job のログにある）。原因を直してから"
	}
	s.comment(c, "⚠ "+why+"、run をやり直す（queue には残してある）: "+run)
}

// tellAuthor comments on a commit that did not land. A commit without a number is an automatic revert. Its author is a bot, so the
// people of the red trunk hear of it too.
func (s settler) tellAuthor(c core.LineChange, body string) {
	s.comment(c, body)
	if c.Number != 0 {
		return
	}
	red, err := s.gh.openIssuesByLabel(s.slug, "trunk-red")
	if err == nil && len(red) > 0 {
		err = s.gh.createIssueComment(s.slug, red[0], fmt.Sprintf("`%s`: %s", c.SHA[:7], body))
	}
	if err != nil {
		fmt.Fprintf(s.stderr, "! TBD: trunk-red の issue に知らせられなかった: %v\n", err)
	}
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
	return s.urlOf(s.newestRun(c).ID)
}

func (s settler) urlOf(run int64) string { return runURL(s.slug, strconv.FormatInt(run, 10)) }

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
