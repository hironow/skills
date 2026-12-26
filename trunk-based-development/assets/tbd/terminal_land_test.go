package main

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/hironow/skills/trunk-based-development/assets/tbd/core"
)

// worktrees are terminals in worktrees of one clone, as agents work in parallel. Each has one commit to land.
func (tt trainTerminal) worktrees(t *testing.T, messages ...string) []terminal {
	t.Helper()
	dir := t.TempDir()
	clone := filepath.Join(dir, "clone")
	runGitOut(t, "", "clone", "--quiet", "--config", "user.name=x", "--config", "user.email=x@example.com", "--config", "commit.gpgSign=false", "--config", "remote.origin.receivepack="+cloudRemote, tt.bare, clone)
	terminals := make([]terminal, len(messages))
	for i, message := range messages {
		name := fmt.Sprintf("t%d", i)
		c := tt.terminal
		c.root, c.stdout, c.stderr, c.poll = filepath.Join(dir, name), &lockedBuffer{}, &lockedBuffer{}, time.Second
		runGitOut(t, clone, "worktree", "add", "--quiet", "--detach", c.root)
		writeFile(t, filepath.Join(c.root, name+".txt"), name+"\n", 0o644)
		runGitOut(t, c.root, "add", ".")
		runGitOut(t, c.root, "commit", "--quiet", "-m", message)
		terminals[i] = c
	}
	return terminals
}

// check plays CI until stop is closed: it checks all submissions at the same time, and rejects what has a "bad" commit. It
// returns how many it checked at once. The first check begins when a second submission is there: the terminals can be slow.
// The goroutine of the test has to call it. A failure ends only the goroutine that sees it, and the terminals would wait on.
func (tt trainTerminal) check(t *testing.T, stop <-chan struct{}) (most int) {
	t.Helper()
	var jobs sync.WaitGroup
	defer jobs.Wait()
	seen, patience := map[string]bool{}, time.Now().Add(time.Minute)
	var unchecked []core.LineChange
	var written time.Time
	for {
		select {
		case <-stop:
			return most
		case <-time.After(100 * time.Millisecond):
		}
		if t.Failed() {
			t.FailNow()
		}
		if file, err := os.Stat(filepath.Join(tt.bare, testLineRef)); err == nil && !file.ModTime().Equal(written) {
			written = file.ModTime()
			_, line := tt.queueLandRepo.readLine(t)
			unchecked = slices.DeleteFunc(line.Changes, func(c core.LineChange) bool { return c.SHA == "" || c.Result != "" })
		}
		most = max(most, len(unchecked))
		if most < 2 && time.Now().Before(patience) {
			continue
		}
		for _, c := range unchecked {
			if seen[c.SHA] {
				continue
			}
			seen[c.SHA] = true
			jobs.Go(func() {
				time.Sleep(time.Duration(3-c.Number%3) * 200 * time.Millisecond)
				if err := gitFetchCommit(tt.dir, c.SHA); err != nil {
					_, line := tt.queueLandRepo.readLine(t)
					if slices.ContainsFunc(line.Changes, func(now core.LineChange) bool { return now.SHA == c.SHA }) {
						t.Error(err)
					}
					return
				}
				result := core.ResultPassed
				if strings.Contains(runGitOut(t, tt.dir, "log", "--format=%s", c.Base+".."+c.SHA), "bad") {
					result = core.ResultFailed
				}
				tt.reports(t, c, result)
				if err := tt.settle(); err != nil {
					t.Error(err)
				}
			})
		}
	}
}

func TestTerminalsLandTogether(t *testing.T) {
	t.Parallel()
	tt := newTrainTerminal(t, newSubmissionGH(t), "mine.txt")
	tt.ends(t, "failure", landJobs(failedBuild, rejectDropped))
	terminals := tt.worktrees(t, "feat: change 0 #2", "feat: a bad change #2", "feat: change 2 #2")

	stop, codes := make(chan struct{}), make([]int, len(terminals))
	var landing sync.WaitGroup
	for i, l := range terminals {
		landing.Go(func() { codes[i] = l.land() })
	}
	go func() {
		landing.Wait()
		close(stop)
	}()
	if most := tt.check(t, stop); most < 2 {
		t.Errorf("at most %d change was checked at a time", most)
	}

	if want := []int{core.ExitOK, core.ExitViolation, core.ExitOK}; !slices.Equal(codes, want) {
		for _, l := range terminals {
			t.Logf("%s:\n%s%s", l.root, l.stdout, l.stderr)
		}
		t.Fatalf("exit codes %v, want %v", codes, want)
	}
	landed := strings.Split(runGitOut(t, tt.bare, "log", "--format=%s", tt.base+"..main"), "\n")
	slices.Sort(landed)
	if want := []string{"feat: change 0 #2", "feat: change 2 #2"}; !slices.Equal(landed, want) {
		t.Errorf("landed %q, want %q", landed, want)
	}
	if left := tt.state(t); len(left.line.Changes) != 0 || len(left.Queued) != 0 {
		t.Errorf("left behind: %+v", left)
	}
	for _, i := range []int{0, 2} {
		if head := runGitOut(t, terminals[i].root, "rev-parse", "HEAD"); !gitIsAncestor(tt.bare, head, "main") {
			t.Errorf("terminal %d is on %s, which is not on the trunk", i, head)
		}
	}
}

func TestTwoTerminalsWaitInOneWorkingTree(t *testing.T) {
	t.Parallel()
	tt := newTrainTerminal(t, newSubmissionGH(t), "mine.txt", "")
	codes, outs := make([]int, 2), make([]*lockedBuffer, 2)
	var landing sync.WaitGroup
	for i := range codes {
		l, waits, over := tt.terminal, make(chan struct{}), make(chan struct{})
		outs[i], l.poll = &lockedBuffer{}, 100*time.Millisecond
		l.stderr = outs[i]
		l.stdout = writerFunc(func(text string) {
			_, _ = outs[i].Write([]byte(text))
			if strings.Contains(text, "CI の判定を待つ") {
				close(waits)
			}
		})
		landing.Go(func() {
			defer close(over)
			codes[i] = l.land()
		})
		select {
		case <-waits:
		case <-over:
			t.Fatalf("terminal %d does not wait: exit %d\n%s", i, codes[i], outs[i])
		}
	}
	tt.lands(t, tt.state(t).line.Changes[1])
	landing.Wait()
	for i, code := range codes {
		if code != core.ExitOK || !strings.Contains(outs[i].String(), "✓ trunk に入った") {
			t.Errorf("terminal %d: exit %d\n%s", i, code, outs[i])
		}
	}
}

func TestAnApprovedChangeJoinsTheOthersWhenItComesAgain(t *testing.T) {
	t.Parallel()
	tt := newTrainTerminal(t, newSubmissionGH(t), "guarded/x", "")
	var alone []bool
	tt.stdout = writerFunc(func(text string) {
		if !strings.Contains(text, "CI の判定を待つ") {
			return
		}
		state := tt.state(t)
		sub := state.line.Changes[len(state.line.Changes)-1]
		alone = append(alone, sub.Alone)
		if len(alone) > 1 {
			tt.lands(t, sub)
			return
		}
		tt.approveCommit(t, sub.SHA)
		if _, err := pushWithLine(tt.trainRepo.root, "queue/", state.Commit, state.line.Return(sub, core.ReasonConflictBelow, "", state.Queued, 0).Line, ":heads/"+tt.branchOf(sub)); err != nil {
			t.Error(err)
		}
	})
	if code := tt.land(); code != core.ExitOK || !slices.Equal(alone, []bool{true, false}) {
		t.Errorf("exit %d, submitted alone: %v\n%s", code, alone, tt.errOut)
	}
	if got := tt.countBuilds(t); got != 1 {
		t.Errorf("%d local builds of the same change, want 1", got)
	}
}

func TestTheCommitsAndTheirBaseTellWhetherToSign(t *testing.T) {
	t.Parallel()
	r := revertRepo{process: process{dir: initTestRepo(t)}}
	silent := r.commit(t, "app.go", "a\n", "chore: init #1")
	required := r.commit(t, configRelPath, signedCommits, "chore: sign commits #1")
	for _, tc := range []struct {
		head, base string
		want       bool
	}{{silent, silent, false}, {required, silent, true}, {silent, required, true}} {
		for _, checkedOut := range []string{silent, required} {
			r.put(t, checkedOut)
			if got := (terminal{root: r.dir}).committerOf(tc.head, tc.base).signs; got != tc.want {
				t.Errorf("%s on %s, with %s checked out: signs is %v", tc.head, tc.base, checkedOut, got)
			}
		}
	}
}

func TestASignedChangeStaysSigned(t *testing.T) {
	t.Parallel()
	tt := newTrainTerminal(t, newSubmissionGH(t), "mine.txt")
	tt.requireSignatures(t)
	signsWith(t, tt.dir, signing)
	isSigned := func(what, sha string) {
		if signed, err := gitIsSigned(tt.dir, sha); !signed || err != nil {
			t.Errorf("%s is signed: %v, %v", what, signed, err)
		}
	}
	var numbers []int
	tt.stdout = writerFunc(func(text string) {
		if !strings.Contains(text, "CI の判定を待つ") {
			return
		}
		sub := tt.state(t).line.Changes[0]
		numbers = append(numbers, sub.Number)
		isSigned(fmt.Sprintf("submission %d", len(numbers)), sub.SHA)
		if len(numbers) == 1 {
			tt.goOn(t)
			if err := tt.settle(); err != nil {
				t.Error(err)
			}
			if made := tt.state(t).line.Changes[0]; made.SHA != "" {
				t.Errorf("a job made a commit of the change: %+v", made)
				tt.lands(t, made)
			}
			return
		}
		writeFile(t, filepath.Join(tt.dir, "later.txt"), "later\n", 0o644)
		runGitOut(t, tt.dir, "add", ".")
		runGitOut(t, tt.dir, "commit", "--quiet", "--gpg-sign", "-m", "feat: later #2")
		tt.landsBelowAnother(t, sub)
	})
	if code := tt.land(); code != core.ExitOK || !slices.Equal(numbers, []int{1, 1}) {
		t.Fatalf("exit %d, submitted as %v, want twice as change 1\n%s", code, numbers, tt.errOut)
	}
	if on := runGitOut(t, tt.dir, "log", "--format=%s", "-3"); !strings.HasPrefix(on, "feat: later #2\nfeat: next #2\nfeat: mine #2") {
		t.Errorf("the working tree has %q, want its later commit on the new trunk", on)
	}
	isSigned("the later commit of the working tree", "HEAD")
}

func TestAWithdrawnChangeDoesNotComeAgain(t *testing.T) {
	t.Parallel()
	tt := newTrainTerminal(t, newSubmissionGH(t), "mine.txt")
	out, submitted := tt.out, 0
	tt.stdout = writerFunc(func(text string) {
		_, _ = out.Write([]byte(text))
		switch {
		case strings.Contains(text, "CI の判定を待つ"):
			submitted++
			state := tt.state(t)
			sub := state.line.Changes[0]
			if _, err := pushWithLine(tt.trainRepo.root, "queue/", state.Commit, state.line.Return(sub, core.ReasonConflictBelow, "", state.Queued, 0).Line, ":heads/"+tt.branchOf(sub)); err != nil {
				t.Error(err)
			}
		case strings.Contains(text, "出し直す"):
			tt.updateLine(t, func(l core.Line) core.Line { return withdraw(l, 1) })
		}
	})
	if code := tt.land(); code != core.ExitViolation || submitted != 1 || !strings.Contains(tt.errOut.String(), "取り下げられた") {
		t.Errorf("exit %d after %d submissions, want that the change stays withdrawn\n%s%s", code, submitted, out, tt.errOut)
	}
	if says := out.String(); !strings.Contains(says, "tbd withdraw 1") {
		t.Errorf("does not say how to withdraw the change:\n%s", says)
	}
}

func TestASolvedConflictLeavesNoOldNumber(t *testing.T) {
	t.Parallel()
	tt := newTrainTerminal(t, newSubmissionGH(t), "mine.txt")
	if _, err := tt.enterOnce(t); err != nil {
		t.Fatalf("%v\n%s", err, tt.errOut)
	}
	mine := headOf(t, tt.dir)
	runGitOut(t, tt.dir, "checkout", "--quiet", "--detach", tt.base)
	theirs := tt.commit(t, "mine.txt", "theirs\n", "feat: theirs #2")
	runGitOut(t, tt.dir, "push", "--no-verify", "--quiet", "origin", theirs+":refs/heads/main")
	runGitOut(t, tt.dir, "checkout", "--quiet", "--detach", mine)
	if err := tt.settle(); err != nil {
		t.Fatal(err)
	}
	if _, says, _ := tt.tbd(t, "status"); !strings.Contains(says, "変更 1: 出した人に差し戻した（trunk と衝突する") {
		t.Fatalf("the job did not return the change:\n%s", says)
	}

	if _, err := tt.enterOnce(t); !errors.Is(err, errRebaseStopped) {
		t.Fatalf("err = %v, want the conflict", err)
	}
	writeFile(t, filepath.Join(tt.dir, "mine.txt"), "both\n", 0o644)
	runGitOut(t, tt.dir, "add", ".")
	runGitOut(t, tt.dir, "-c", "core.editor=true", "rebase", "--continue")
	again, err := tt.enterOnce(t)
	if err != nil {
		t.Fatalf("%v\n%s", err, tt.errOut)
	}
	if left := tt.state(t).line.Changes; again.Number != 2 || len(left) != 1 || left[0].SHA != again.SHA {
		t.Errorf("submitted as change %d, and the line has %+v, want only change 2", again.Number, left)
	}
	if _, says, _ := tt.tbd(t, "status", "1"); !strings.Contains(says, "変更 2 として出し直した") {
		t.Errorf("nobody knows what became of change 1:\n%s", says)
	}
}

func TestLandEndsWithoutASubmission(t *testing.T) {
	t.Parallel()
	gh := newSubmissionGH(t)
	for _, tc := range []struct {
		name    string
		arrange func(*testing.T, *trainTerminal)
		code    int
		says    string
	}{
		{"nobody waits for the result", func(_ *testing.T, tt *trainTerminal) { tt.noWait = true }, core.ExitOK, "gh run list --workflow tbd-queue.yaml --commit"},
		{"there is nothing to land", func(t *testing.T, tt *trainTerminal) {
			runGitOut(t, tt.dir, "reset", "--quiet", "--hard", tt.base)
		}, core.ExitOK, "✓ trunk に入れるコミットはない"},
		{"it conflicts with main", func(t *testing.T, tt *trainTerminal) {
			runGitOut(t, tt.bare, "update-ref", "refs/heads/main", tt.conflictOnQueue(t))
		}, core.ExitViolation, "git rebase --continue"},
		{"the local build fails", func(_ *testing.T, tt *trainTerminal) { *tt.localBuild = "false" }, core.ExitViolation, "手元のビルドが失敗"},
		{"git cannot sign it", func(t *testing.T, tt *trainTerminal) {
			tt.noWait = true
			tt.commit(t, configRelPath, signedCommits, "feat: sign commits #2")
			tt.moveMain(t)
			signsWith(t, tt.dir, "echo 'no secret key' >&2; exit 1")
		}, core.ExitViolation, "no secret key"},
		{"the remote is gone", func(_ *testing.T, tt *trainTerminal) { tt.cfg.Trunk = "missing" }, core.ExitConfigError, "queue に出せない"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			tt := newTrainTerminal(t, gh, "mine.txt")
			tc.arrange(t, &tt)
			code := tt.land()
			if says := tt.out.String() + tt.errOut.String(); code != tc.code || !strings.Contains(says, tc.says) {
				t.Errorf("exit %d, want %d and %q in\n%s", code, tc.code, tc.says, says)
			}
		})
	}
}
