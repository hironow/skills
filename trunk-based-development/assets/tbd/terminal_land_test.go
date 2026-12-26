package main

import (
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

// clone is a terminal in a clone of its own, with one commit to land.
func (tt trainTerminal) clone(t *testing.T, name, message string) terminal {
	t.Helper()
	c := tt.terminal
	c.root, c.stdout, c.stderr, c.poll = filepath.Join(t.TempDir(), name), &lockedBuffer{}, &lockedBuffer{}, time.Second
	runGitOut(t, "", "clone", "--quiet", "--config", "user.name="+name, "--config", "user.email="+name+"@example.com", "--config", "commit.gpgSign=false", "--config", "remote.origin.receivepack="+cloudRemote, tt.bare, c.root)
	writeFile(t, filepath.Join(c.root, name+".txt"), name+"\n", 0o644)
	runGitOut(t, c.root, "add", ".")
	runGitOut(t, c.root, "commit", "--quiet", "-m", message)
	return c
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
	terminals := make([]terminal, 3)
	for i := range terminals {
		terminals[i] = tt.clone(t, fmt.Sprintf("t%d", i), fmt.Sprintf("feat: change %d #2", i))
	}
	runGitOut(t, terminals[1].root, "commit", "--quiet", "--amend", "-m", "feat: a bad change #2")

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
		if ahead := runGitOut(t, terminals[i].root, "log", "--format=%s", "origin/main..HEAD"); ahead != "" {
			t.Errorf("terminal %d still has %q on top of the trunk", i, ahead)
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
