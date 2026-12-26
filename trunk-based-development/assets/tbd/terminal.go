package main

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"strconv"
	"time"

	"github.com/hironow/skills/trunk-based-development/assets/tbd/core"
)

var (
	errOtherWording = errors.New("同じ変更の別のコミットを検証中。その結果を待ってから実行する")
	errWithdrawn    = errors.New("この変更は queue から取り下げられた。入れるなら、もう一度 tbd land を実行する")
)

// errExit ends tbd land with an exit code after the reason was printed.
type errExit int

func (e errExit) Error() string { return "exit " + strconv.Itoa(int(e)) }

// terminal takes the commits of one working tree to the trunk. It submits them, again when they lost their place, and
// follows them until they landed or cannot land.
type terminal struct {
	root, slug string
	cfg        *core.Config
	gh         *ghClient
	poll       time.Duration
	// patience is how long the terminal waits for a job of CI before it does that job's part.
	patience time.Duration
	// failures is how many failed reads in a row end a wait.
	failures       int
	noWait, urgent bool
	stdout, stderr io.Writer
}

// change is what the working tree adds to base.
type change struct {
	base, head, patch, wording string
	// number is the one that the change got from this terminal before.
	number      int
	needsPerson bool
	// checked means that the rules were applied, and built that the local build passed.
	checked, built bool
}

func (t terminal) readChange() (change, error) {
	base, err := t.fetchTrunk()
	if err != nil {
		return change{}, err
	}
	head, err := t.committerOf("HEAD", base).gitRebaseOn(t.root, base)
	if err != nil {
		return change{}, err
	}
	patch, err := gitPatchID(t.root, base, head)
	if err != nil {
		return change{}, err
	}
	messages, err := gitRun(defaultCmdTimeout, t.root, "log", "--no-show-signature", "--format=%B%x00", base+".."+head, "--")
	if err != nil {
		return change{}, gitFailure("log", messages, err)
	}
	wording := sha256.Sum256(messages.stdout)
	return change{base: base, head: head, patch: patch, wording: hex.EncodeToString(wording[:8])}, nil
}

// submit waits until the change may go to the queue and pushes it there, or finds it there.
func (t terminal) submit(c *change) (core.LineChange, error) {
	told, f := "", t.follower()
	for {
		tries := 1
		if told != "" {
			tries = t.failures
		}
		state, err := t.readLine(tries)
		if err != nil {
			return core.LineChange{}, err
		}
		sub, wait, err := t.enter(state, c)
		switch {
		case errors.Is(err, errLineMoved):
			continue
		case err != nil || wait == "":
			return sub, err
		case t.noWait:
			fmt.Fprintf(t.stderr, "✗ TBD: queue に出さなかった: %s。--no-wait を付けずに実行すると、出せるまで待つ\n", wait)
			return sub, errExit(core.ExitViolation)
		case wait != told:
			fmt.Fprintf(t.stdout, "▶ 出せるまで待つ: %s\n", wait)
			told = wait
		}
		if stuck := f.standIn(state, sub); stuck.SHA != "" {
			code := t.explainStuck(stuck)
			fmt.Fprintln(t.stderr, "! TBD: この変更はまだ queue に出していない。上の変更が片付いたら、もう一度 tbd land を実行する")
			return sub, errExit(code)
		}
		t.pause()
	}
}

// enter submits the change if it may go to the queue now. The error is errLineMoved when the line has to be read again.
func (t terminal) enter(state lineState, c *change) (sub core.LineChange, wait string, err error) {
	line, entry, outcome := state.line.Join(c.patch, c.wording, state.Queued, time.Now().Unix())
	trunk := state.Heads[t.cfg.Trunk]
	place := line.Place(c.head, trunk, c.needsPerson, t.urgent)
	switch {
	case entry.Renumbered(c.number):
		return entry, "", errWithdrawn
	case outcome == core.JoinWaiting && place.Wait != "":
		return entry, place.Wait, nil
	case outcome == core.JoinWaiting && c.checked:
	case outcome == core.JoinWaiting:
		if err := t.check(c); err != nil {
			return entry, "", err
		}
		return entry, "", errLineMoved
	case outcome == core.JoinFoundRun:
		return entry, "", nil
	default:
		return entry, "", errOtherWording
	}

	if state.line.IsLeased(entry.Number, time.Now().Unix()) {
		time.Sleep(time.Second)
		return entry, "", errLineMoved
	}
	if err := gitFetchCommit(t.root, place.Onto); err != nil {
		return entry, "", err
	}
	sha, err := t.committerOf(c.head, place.Onto).gitStack(t.root, c.base, c.head, place.Onto)
	switch {
	case err == nil:
		return t.push(state, line, entry.Number, core.Submission{SHA: sha, Base: place.Onto, Wording: c.wording, Alone: place.Alone, Unwatched: t.noWait, Urgent: t.urgent})
	case !errors.Is(err, errNotStackable):
		return entry, "", err
	case place.Onto != trunk:
		return entry, err.Error(), nil
	}
	// Only a rebase of the working tree lets its owner solve the conflict.
	number := c.number
	if *c, err = t.readChange(); err != nil {
		return entry, "", err
	}
	c.number = number
	return entry, "", errLineMoved
}

// push takes the lease first. GitHub starts a run for a new branch also when it refuses the push because somebody else wrote the
// line, so only one terminal at a time may push one.
func (t terminal) push(state lineState, line core.Line, number int, s core.Submission) (sub core.LineChange, wait string, err error) {
	lease, err := pushLine(t.root, t.cfg.QueuePrefix, state, line.Lend(number, time.Now().Unix()))
	switch {
	case errors.Is(err, errLineMoved):
		return sub, "", err
	case err == nil:
		state.Commit = lease
	}
	line = line.Stack(number, s)
	sub = line.Changes[len(line.Changes)-1]
	output, err := pushMove(t.root, t.cfg.QueuePrefix, state, line, s.SHA+":refs/heads/"+t.branchOf(sub))
	if errors.Is(err, errPushRefused) {
		reportFailedPush(output, err, t.stderr)
		if err := updateLine(t.root, t.cfg.QueuePrefix, func(line core.Line) core.Line { return line.TakeBack(number) }); err != nil {
			fmt.Fprintf(t.stderr, "! TBD: 変更 %d を queue に出せなかったことを、列に書けなかった: %v\n", number, err)
		}
		return sub, "", errExit(core.ExitViolation)
	}
	return sub, "", err
}

// check does what the pre-push hook does. The hook refuses a commit that is not checked out, and a stacked one never is.
func (t terminal) check(c *change) error {
	commits := []string{c.base + ".." + c.head}
	res, err := evalCheckCommits(t.root, t.slug, t.cfg, t.gh, commits, false, t.stdout)
	if err != nil {
		return err
	}
	for _, line := range res.Lines {
		fmt.Fprintln(t.stdout, line)
	}
	if res.ExitCode != core.ExitOK && res.ExitCode != core.ExitAwaiting {
		return errExit(res.ExitCode)
	}
	if c.needsPerson = res.ExitCode == core.ExitAwaiting; c.needsPerson {
		fmt.Fprintln(t.stdout, "⏳ 人の承認が要るので、ほかの変更とは別に、単独で検査に出す")
	}
	if code := redGate(t.root, t.slug, t.gh, commits, core.ExitOK, t.stderr); code != core.ExitOK {
		return errExit(code)
	}
	warnUnintegratedAge(t.root, t.cfg, commits[0], t.stderr)
	c.checked = true
	if c.built {
		return nil
	}
	c.built = true
	return t.build(c.base)
}

func (t terminal) build(base string) error {
	fmt.Fprintln(t.stdout, "▶ 手元のビルド")
	out := &tailBuffer{limit: maxStderrBytes}
	code := runBuildStage(t.root, t.cfg, core.StageLocal, base, out, out)
	if code == core.ExitOK {
		return nil
	}
	for _, line := range core.TailNonEmptyLines(core.StripTerminalControls(out.String()), 40) {
		fmt.Fprintln(t.stderr, line)
	}
	fmt.Fprintln(t.stderr, "✗ TBD: 手元のビルドが失敗したので、queue に出さなかった（上記）")
	return errExit(code)
}

// readLine tries again for a while: a terminal can wait for hours, and the network can fail in between.
func (t terminal) readLine(tries int) (lineState, error) {
	return readAgain(t, tries, "列", t.settler().readState)
}

func readAgain[T any](t terminal, tries int, what string, read func() (T, error)) (T, error) {
	for {
		got, err := read()
		if tries--; err == nil || tries <= 0 {
			return got, err
		}
		fmt.Fprintf(t.stderr, "! TBD: %sを読めない。もう一度試す: %v\n", what, err)
		t.pause()
	}
}

func (t terminal) fetchTrunk() (string, error) {
	return gitFetchBranch(t.root, "origin", t.cfg.Trunk)
}

func (t terminal) settler() settler {
	return settler{root: t.root, slug: t.slug, cfg: t.cfg, gh: t.gh, stdout: t.stdout, stderr: t.stderr}
}

// committerOf is the owner of the working tree, who puts the commits up to head on top of base.
func (t terminal) committerOf(head, base string) committer {
	own, _ := loadConfigAtRev(t.root, head)
	below, _ := loadConfigAtRev(t.root, base)
	return committer{signs: core.RequiresSignature(own, below)}
}

func (t terminal) branchOf(c core.LineChange) string {
	return t.cfg.QueuePrefix + core.SubmissionName(c.Number, c.SHA)
}

func (t terminal) pause() { time.Sleep(t.poll) }
