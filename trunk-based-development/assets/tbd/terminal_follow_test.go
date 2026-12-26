package main

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/hironow/skills/trunk-based-development/assets/tbd/core"
)

// leaves takes the change out of the line and deletes its queue branch, as a job of CI does.
func (tt trainTerminal) leaves(t *testing.T, sub core.LineChange) {
	t.Helper()
	tt.updateLine(t, func(l core.Line) core.Line {
		l.Changes = slices.DeleteFunc(l.Changes, func(c core.LineChange) bool { return c.Number == sub.Number })
		return l
	})
	runGitOut(t, tt.bare, "update-ref", "-d", "refs/heads/"+tt.branchOf(sub))
}

func (tt trainTerminal) lands(t *testing.T, sub core.LineChange) {
	t.Helper()
	runGitOut(t, tt.bare, "update-ref", "refs/heads/main", sub.SHA)
	tt.leaves(t, sub)
}

// landsBelowAnother lands sub and then a commit that this clone does not have.
func (tt trainTerminal) landsBelowAnother(t *testing.T, sub core.LineChange) {
	t.Helper()
	tt.lands(t, sub)
	tt.goOn(t)
}

// goOn gives main an empty commit.
func (tt trainTerminal) goOn(t *testing.T) {
	t.Helper()
	next := runGitOut(t, tt.bare, "-c", "user.name=x", "-c", "user.email=x@example.com", "commit-tree", "-p", "main", "-m", "feat: next #2", "main^{tree}")
	runGitOut(t, tt.bare, "update-ref", "refs/heads/main", next)
}

func (tt trainTerminal) returns(t *testing.T, sub core.LineChange) {
	t.Helper()
	tt.updateLine(t, func(l core.Line) core.Line { return l.Return(sub, core.ReasonConflictBelow, "変更 1", nil, 0).Line })
	runGitOut(t, tt.bare, "update-ref", "-d", "refs/heads/"+tt.branchOf(sub))
}

// restacks puts sub on top of so many of the commits in the queue, as a job does.
func (tt trainTerminal) restacks(t *testing.T, sub core.LineChange, onto int) core.LineChange {
	t.Helper()
	state := tt.state(t)
	sub, _ = state.line.Fate(sub)
	base := append([]string{tt.base}, tt.shas...)[onto]
	sha, err := committer{name: core.BotUserName, email: core.BotUserEmail}.gitStack(tt.dir, sub.Base, sub.SHA, base)
	if err != nil {
		t.Fatal(err)
	}
	job := tt.trainRepo.settler
	job.job = 1
	move, err := job.pushRefs(state, state.line.Restack(core.Move{Change: sub, Onto: base}, sha, core.ReasonBelowChanged, true, state.Queued), sha+":refs/heads/queue/"+core.SubmissionName(sub.Number, sha))
	if err != nil {
		t.Fatal(err)
	}
	now, _ := move.Line.Fate(sub)
	return now
}

func (tt trainTerminal) reports(t *testing.T, sub core.LineChange, result core.Result) {
	t.Helper()
	tt.updateLine(t, func(l core.Line) core.Line { return l.Report(sub.Number, sub.SHA, result) })
}

// ends gives the run of every submission this conclusion and these jobs.
func (tt trainTerminal) ends(t *testing.T, conclusion, jobs string) {
	t.Helper()
	tt.setRun(t, "completed", conclusion)
	writeFile(t, tt.jobs, jobs, 0o600)
}

func TestFollow(t *testing.T) {
	t.Parallel()
	gh := newSubmissionGH(t)
	const passed, none = core.ResultPassed, core.ResultNone
	type arrange = func(*testing.T, *trainTerminal, core.LineChange)
	noPatience := func(then arrange) arrange {
		return func(t *testing.T, tt *trainTerminal, sub core.LineChange) {
			tt.patience = 0
			then(t, tt, sub)
		}
	}
	for _, tc := range []struct {
		name    string
		file    string
		results []core.Result
		arrange arrange
		code    int
		again   bool
		says    string
		not     string
		// left are the changes that keep their submission, and runs those that the terminal started.
		left, runs int
	}{
		{name: "it landed", arrange: func(t *testing.T, tt *trainTerminal, sub core.LineChange) { tt.lands(t, sub) }, says: "✓ trunk に入った"},
		{name: "it landed, and the working tree cannot follow", results: []core.Result{""}, arrange: func(t *testing.T, tt *trainTerminal, sub core.LineChange) {
			tt.lands(t, sub)
			runGitOut(t, tt.dir, "config", "rebase.autoStash", "false")
			writeFile(t, filepath.Join(tt.dir, "mine.txt"), "more\n", 0o644)
		}, says: "git pull --rebase", left: 1},
		{name: "it landed while another worktree wrote origin/main", arrange: func(t *testing.T, tt *trainTerminal, sub core.LineChange) {
			tt.lands(t, sub)
			writeFile(t, filepath.Join(tt.dir, ".git/refs/remotes/origin/main.lock"), "", 0o600)
		}, says: "✓ trunk に入った"},
		{name: "it landed, and another worktree moved origin/main back", arrange: func(t *testing.T, tt *trainTerminal, sub core.LineChange) {
			tt.ends(t, "success", landJobs())
			tt.lands(t, sub)
			tt.anotherWorktreeMovesTheTrunk(t, "refs/remotes/origin/main", tt.base)
		}, says: "✓ trunk に入った"},
		{name: "it landed, and the trunk cannot be read at first", arrange: func(t *testing.T, tt *trainTerminal, sub core.LineChange) {
			tt.landsBelowAnother(t, sub)
			breakFetch(t, tt.dir)
			errOut := tt.errOut
			tt.stderr = writerFunc(func(text string) {
				_, _ = errOut.Write([]byte(text))
				if strings.Contains(text, "もう一度試す") {
					repairFetch(t, tt.dir)
				}
			})
		}, says: "✓ trunk に入った"},
		{name: "it landed, and the trunk cannot be read", arrange: func(t *testing.T, tt *trainTerminal, sub core.LineChange) {
			tt.landsBelowAnother(t, sub)
			breakFetch(t, tt.dir)
		}, code: core.ExitConfigError, says: "結果が分からない", not: "trunk に入った"},
		{name: "it was returned", arrange: func(t *testing.T, tt *trainTerminal, sub core.LineChange) { tt.returns(t, sub) }, again: true, says: "衝突する: 変更 1"},
		{name: "it got a new base, and then it landed", results: []core.Result{"", ""}, arrange: func(t *testing.T, tt *trainTerminal, sub core.LineChange) {
			out := tt.out
			tt.stdout = writerFunc(func(text string) {
				_, _ = out.Write([]byte(text))
				if strings.Contains(text, "積み直された") {
					tt.lands(t, tt.restacks(t, sub, 1))
				}
			})
			tt.restacks(t, sub, 0)
		}, says: "✓ trunk に入った", left: 2},
		{name: "it got a new base and landed while nobody looked", results: []core.Result{""}, arrange: func(t *testing.T, tt *trainTerminal, sub core.LineChange) {
			tt.lands(t, tt.restacks(t, sub, 0))
		}, says: "✓ trunk に入った", left: 1},
		{name: "it got a new base, and the job died before it started the run", arrange: noPatience(func(t *testing.T, tt *trainTerminal, sub core.LineChange) {
			tt.noRuns(t)
			sub, out := tt.restacks(t, sub, 0), tt.out
			tt.stdout = writerFunc(func(text string) {
				_, _ = out.Write([]byte(text))
				if strings.Contains(text, "変更 1 の検証を起動する") {
					tt.lands(t, sub)
				}
			})
		}), says: "✓ trunk に入った", runs: 1},
		{name: "and the terminal cannot start it either", arrange: noPatience(func(t *testing.T, tt *trainTerminal, sub core.LineChange) {
			tt.noRuns(t)
			writeFile(t, filepath.Join(filepath.Dir(tt.calls), "no-dispatch"), "", 0o600)
			tt.restacks(t, sub, 0)
		}), code: core.ExitNoResult, says: "実行が見つからない", left: 1, runs: 1},
		{name: "it was rejected", arrange: func(t *testing.T, tt *trainTerminal, sub core.LineChange) {
			tt.leaves(t, sub)
			tt.ends(t, "failure", landJobs(failedBuild, rejectDropped))
		}, code: core.ExitViolation, says: "queue で不合格"},
		{name: "somebody withdrew it", arrange: func(t *testing.T, tt *trainTerminal, sub core.LineChange) {
			tt.leaves(t, sub)
			tt.ends(t, "cancelled", "not json")
		}, code: core.ExitViolation, says: "取り下げられた"},
		{name: "somebody marked it as withdrawn while its run goes on", arrange: func(t *testing.T, tt *trainTerminal, sub core.LineChange) {
			tt.setRun(t, "in_progress", "")
			tt.updateLine(t, func(l core.Line) core.Line { return withdraw(l, sub.Number) })
		}, code: core.ExitViolation, says: "取り下げられた", left: 1},
		{name: "it failed because of the change before it, and somebody withdrew it", results: []core.Result{""}, arrange: func(t *testing.T, tt *trainTerminal, sub core.LineChange) {
			tt.reports(t, sub, core.ResultFailed)
			tt.leaves(t, sub)
			tt.ends(t, "failure", landJobs(failedBuild, rejectDropped))
		}, code: core.ExitViolation, says: "取り下げられた", not: "不合格", left: 1},
		{name: "the jobs cannot be read", arrange: func(t *testing.T, tt *trainTerminal, sub core.LineChange) {
			tt.leaves(t, sub)
			tt.ends(t, "failure", "not json")
		}, code: core.ExitConfigError, says: "結果が分からない"},
		{name: "a person has to approve it", file: "guarded/x", arrange: func(t *testing.T, tt *trainTerminal, sub core.LineChange) {
			tt.reports(t, sub, core.ResultAsked)
			tt.ends(t, "failure", landJobs(failedBuild, rejectAsked))
		}, code: core.ExitAwaiting, says: "人の承認待ち", not: "結果を出さずに止まった", left: 1},
		{name: "a person has to approve it, and the build stopped", file: "guarded/x", arrange: func(t *testing.T, tt *trainTerminal, sub core.LineChange) {
			tt.reports(t, sub, core.ResultAsked)
			tt.ends(t, "failure", landJobs(failedBuild, rejectAskedNoResult))
		}, code: core.ExitAwaiting, says: "結果を出さずに止まった", left: 1},
		{name: "the runner was lost", file: "guarded/x", arrange: func(t *testing.T, tt *trainTerminal, sub core.LineChange) {
			tt.reports(t, sub, none)
			tt.ends(t, "failure", landJobs(failedBuild))
		}, code: core.ExitNoResult, says: "gh run rerun 7 --failed", left: 1},
		{name: "the run died before it wrote a result", arrange: noPatience(func(t *testing.T, tt *trainTerminal, _ core.LineChange) {
			tt.ends(t, "failure", landJobs(failedBuild))
		}), code: core.ExitNoResult, says: "TBD-NO-RESULT 7", left: 1},
		{name: "no run came", arrange: noPatience(func(t *testing.T, tt *trainTerminal, _ core.LineChange) {
			writeFile(t, tt.run, "", 0o600)
		}), code: core.ExitNoResult, says: "実行が見つからない", left: 1},
		{name: "the run of the change before it died", results: []core.Result{""}, arrange: noPatience(func(t *testing.T, tt *trainTerminal, _ core.LineChange) {
			tt.ends(t, "failure", landJobs(failedBuild))
		}), code: core.ExitNoResult, says: "変更 2 は積み直された（下に積んだ変更が変わった）", left: 2},
		{name: "a branch before it was deleted, and no job noticed", results: []core.Result{""}, arrange: noPatience(func(t *testing.T, tt *trainTerminal, _ core.LineChange) {
			runGitOut(t, tt.bare, "update-ref", "-d", "refs/heads/queue/"+core.SubmissionName(1, tt.shas[0]))
			tt.ends(t, "failure", landJobs(failedBuild))
		}), code: core.ExitNoResult, says: "変更 2 は積み直された（下に積んだ変更が変わった）", left: 1},
		{name: "it passed, and the job that lands died", arrange: noPatience(func(t *testing.T, tt *trainTerminal, sub core.LineChange) {
			tt.reports(t, sub, passed)
			tt.ends(t, "success", landJobs())
		}), code: core.ExitNoResult, says: "gh run rerun 7 で", left: 1},
		{name: "the one before it passed too, and the job that lands died", results: []core.Result{passed}, arrange: noPatience(func(t *testing.T, tt *trainTerminal, sub core.LineChange) {
			tt.reports(t, sub, passed)
			tt.ends(t, "success", landJobs())
		}), code: core.ExitNoResult, says: "検査に通った変更 1 ", left: 2},
		{name: "it passed, the job that lands died, and GitHub does not name the run", arrange: noPatience(func(t *testing.T, tt *trainTerminal, sub core.LineChange) {
			tt.reports(t, sub, passed)
			writeFile(t, tt.run, "", 0o600)
		}), code: core.ExitConfigError, says: "run が分からない", not: "gh run rerun", left: 1},
		{name: "somebody renamed the trunk", arrange: noPatience(func(t *testing.T, tt *trainTerminal, _ core.LineChange) {
			runGitOut(t, tt.bare, "branch", "--move", "main", "trunk")
		}), code: core.ExitConfigError, says: "trunk の main が無い", left: 1},
		{name: "the external check takes too long", file: configRelPath, arrange: func(t *testing.T, tt *trainTerminal, _ core.LineChange) {
			tt.ends(t, "failure", landJobs(failedBuild, rejectWaits))
		}, code: core.ExitNoResult, says: "ci の結果が 60 分たっても出ない", left: 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			tt := newTrainTerminal(t, gh, core.FirstNonEmpty(tc.file, "mine.txt"), tc.results...)
			c, err := tt.readChange()
			if err != nil {
				t.Fatal(err)
			}
			sub, err := tt.submit(&c)
			if err != nil {
				t.Fatalf("%v\n%s", err, tt.errOut)
			}
			tc.arrange(t, &tt, sub)
			code, again := tt.follow(c, sub)
			if says := tt.out.String() + tt.errOut.String(); code != tc.code || again != tc.again || !strings.Contains(says, tc.says) || tc.not != "" && strings.Contains(says, tc.not) {
				t.Fatalf("exit %d, again %v, want %d, %v, and %q without %q in\n%s", code, again, tc.code, tc.again, tc.says, tc.not, says)
			}
			if _, line := tt.queueLandRepo.readLine(t); len(slices.DeleteFunc(line.Changes, func(c core.LineChange) bool { return c.SHA == "" })) != tc.left {
				t.Errorf("left in the queue: %+v, want %d", line.Changes, tc.left)
			}
			if got := tt.callsTo(t, "/tbd-queue.yaml/dispatches\n"); got != tc.runs {
				t.Errorf("the terminal started %d runs, want %d", got, tc.runs)
			}
		})
	}
}

// passedBehindADeadJob is a change that passed, on top of another one that passed and that nobody lands.
func passedBehindADeadJob(t *testing.T) (trainTerminal, change, core.LineChange) {
	t.Helper()
	tt := newTrainTerminal(t, newSubmissionGH(t), "mine.txt", core.ResultPassed)
	c, err := tt.readChange()
	if err != nil {
		t.Fatal(err)
	}
	sub, err := tt.submit(&c)
	if err != nil {
		t.Fatal(err)
	}
	tt.reports(t, sub, core.ResultPassed)
	tt.ends(t, "success", landJobs())
	tt.patience = 0
	return tt, c, sub
}

func TestNobodyWatchesAfterTheTerminalGaveUp(t *testing.T) {
	t.Parallel()
	tt, c, sub := passedBehindADeadJob(t)
	if code, again := tt.follow(c, sub); code != core.ExitNoResult || again {
		t.Fatalf("exit %d, again %v\n%s", code, again, tt.errOut)
	}
	if got, fate := tt.state(t).line.Fate(sub); fate != core.FateWaits || !got.Unwatched {
		t.Errorf("the line says %+v, want that no terminal waits for it", got)
	}
}

func TestTheTerminalGoesOnWhenItsChangeIsReturnedMeanwhile(t *testing.T) {
	t.Parallel()
	tt, c, sub := passedBehindADeadJob(t)
	before := tt.remoteRef(t, testLineRef)
	tt.updateLine(t, func(l core.Line) core.Line { return l.Return(sub, core.ReasonConflictTrunk, "", nil, 0).Line })
	after := tt.remoteRef(t, testLineRef)
	runGitOut(t, tt.bare, "update-ref", testLineRef, before)
	tt.duringThePush(t, "[ -e won ] || { git update-ref "+testLineRef+" "+after+" && git update-ref -d refs/heads/"+tt.branchOf(sub)+"; }\n: > won")
	if code, again := tt.follow(c, sub); code != core.ExitOK || !again {
		t.Errorf("exit %d, again %v, want that the change is submitted again\n%s", code, again, tt.errOut)
	}
}

func TestAnApprovalComesWhileTheTerminalLooks(t *testing.T) {
	t.Parallel()
	tt := newTrainTerminal(t, newSubmissionGH(t), "guarded/x")
	c, err := tt.readChange()
	if err != nil {
		t.Fatal(err)
	}
	sub, err := tt.submit(&c)
	if err != nil {
		t.Fatal(err)
	}
	tt.reports(t, sub, core.ResultAsked)
	tt.setRun(t, "in_progress", "")
	looked, ended := tt.callsTo(t, "/tbd-queue.yaml/runs?"), make(chan int, 1)
	go func() {
		code, _ := tt.follow(c, sub)
		ended <- code
	}()
	for tt.callsTo(t, "/tbd-queue.yaml/runs?") == looked {
		time.Sleep(10 * time.Millisecond)
	}
	tt.lands(t, sub)
	tt.ends(t, "success", landJobs())
	code := <-ended
	if says := tt.out.String() + tt.errOut.String(); code != core.ExitOK || !strings.Contains(says, "✓ trunk に入った") {
		t.Errorf("exit %d in\n%s", code, says)
	}
}

func TestChangedSince(t *testing.T) {
	t.Parallel()
	tt := newTrainTerminal(t, newSubmissionGH(t), "guarded/x")
	c, err := tt.readChange()
	if err != nil {
		t.Fatal(err)
	}
	sub, err := tt.submit(&c)
	if err != nil {
		t.Fatal(err)
	}
	sub.Result = core.ResultAsked
	for _, tc := range []struct {
		now  core.Result
		want bool
	}{{core.ResultAsked, false}, {core.ResultNone, true}, {core.ResultPassed, true}} {
		tt.reports(t, sub, tc.now)
		if got := tt.changedSince(sub); got != tc.want {
			t.Errorf("now the result is %q: changed %t, want %t", tc.now, got, tc.want)
		}
	}
}

func TestTheOwnRunLandsWhatIsBelow(t *testing.T) {
	t.Parallel()
	tt := newTrainTerminal(t, newSubmissionGH(t), "mine.txt", core.ResultPassed)
	c, err := tt.readChange()
	if err != nil {
		t.Fatal(err)
	}
	sub, err := tt.submit(&c)
	if err != nil {
		t.Fatal(err)
	}
	tt.setRun(t, "in_progress", "")
	tt.patience = 0
	f := tt.follower()
	if stuck := f.standIn(tt.state(t), sub); stuck.SHA != "" {
		t.Errorf("change %d is called stuck while a run goes on that lands it", stuck.Number)
	}
	sub.Result = core.ResultPassed
	if stuck := f.standIn(tt.state(t), sub); stuck.Number != 1 {
		t.Errorf("change %d is called stuck, want 1", stuck.Number)
	}
}

func TestAChangeThatCannotBeSubmittedDoesNotWaitForADeadJob(t *testing.T) {
	t.Parallel()
	tt := newTrainTerminal(t, newSubmissionGH(t), "mine.txt")
	sha := tt.conflictOnQueue(t)
	tt.updateLine(t, func(l core.Line) core.Line { return l.Report(1, sha, core.ResultPassed) })
	tt.ends(t, "success", landJobs())
	tt.patience = 0
	code := tt.land()
	if says := tt.out.String() + tt.errOut.String(); code != core.ExitNoResult || !strings.Contains(says, "検査に通った変更 1 ") || !strings.Contains(says, "まだ queue に出していない") {
		t.Errorf("exit %d in\n%s", code, says)
	}
}

func TestSayOnce(t *testing.T) {
	out := &lockedBuffer{}
	f := follower{terminal: terminal{stdout: out}, said: map[string]bool{}}
	for _, text := range []string{"a", "b", "a"} {
		f.sayOnce(text)
	}
	if got := out.String(); got != "a\nb\n" {
		t.Errorf("said %q, want each text once", got)
	}
}

func TestTheWorkingTreeFollowsTheTrunk(t *testing.T) {
	t.Parallel()
	tt := newTrainTerminal(t, newSubmissionGH(t), "mine.txt", "")
	c, err := tt.readChange()
	if err != nil {
		t.Fatal(err)
	}
	sub, err := tt.submit(&c)
	if err != nil {
		t.Fatal(err)
	}
	tt.commit(t, "next.txt", "next\n", "feat: next #2")
	tt.lands(t, sub)
	if code, _ := tt.follow(c, sub); code != core.ExitOK {
		t.Fatalf("exit %d\n%s", code, tt.errOut)
	}
	if got := runGitOut(t, tt.dir, "log", "--format=%s", sub.SHA+"..HEAD"); got != "feat: next #2" {
		t.Errorf("on top of what landed: %q, want only the next commit", got)
	}
}

func TestFollowTellsWhatItWaitsFor(t *testing.T) {
	t.Parallel()
	gh := newSubmissionGH(t)
	for _, tc := range []struct {
		name, file, waits string
		arrange           func(*testing.T, trainTerminal, core.LineChange)
		code              int
	}{
		{name: "the change before it", file: "mine.txt", waits: "先に出した変更 1 の結果", arrange: func(t *testing.T, tt trainTerminal, sub core.LineChange) {
			tt.reports(t, sub, core.ResultPassed)
		}},
		{name: "the external check", file: configRelPath, waits: "変更 2 は ci の結果を待つ", arrange: func(t *testing.T, tt trainTerminal, _ core.LineChange) {
			tt.ends(t, "failure", landJobs(failedBuild, rejectWaits))
			run := fmt.Sprintf(`{"id":7,"status":"completed","conclusion":"failure","run_attempt":1,"created_at":%q}`, time.Now().Format(time.RFC3339))
			writeFile(t, tt.run, run, 0o600)
		}},
		{name: "a line that cannot be read any more", file: "mine.txt", waits: "先に出した変更 1 の結果", arrange: func(t *testing.T, tt trainTerminal, sub core.LineChange) {
			tt.reports(t, sub, core.ResultPassed)
		}, code: core.ExitConfigError},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			tt := newTrainTerminal(t, gh, tc.file, "")
			c, err := tt.readChange()
			if err != nil {
				t.Fatal(err)
			}
			sub, err := tt.submit(&c)
			if err != nil {
				t.Fatal(err)
			}
			tc.arrange(t, tt, sub)
			told := 0
			tt.stdout = writerFunc(func(text string) {
				if !strings.Contains(text, tc.waits) {
					return
				}
				told++
				if tc.code == core.ExitOK {
					tt.lands(t, sub)
				} else if err := os.Rename(tt.bare, tt.bare+".gone"); err != nil {
					t.Error(err)
				}
			})
			if code, again := tt.follow(c, sub); code != tc.code || again || told != 1 {
				t.Errorf("exit %d, again %v, told %d times, want exit %d after telling once\n%s", code, again, told, tc.code, tt.errOut)
			}
		})
	}
}
