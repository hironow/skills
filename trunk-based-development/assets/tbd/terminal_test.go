package main

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/hironow/skills/trunk-based-development/assets/tbd/core"
)

// trainTerminal is a terminal whose working tree has one commit on main, while the queue has the commits of the trainRepo.
type trainTerminal struct {
	*trainRepo
	terminal
	builds string
	// localBuild is the command of the local build.
	localBuild *string
}

// cloudRemote accepts what the git proxy of a cloud session accepts: no push that deletes a branch, or to a ref that is no branch.
const cloudRemote = "git -c receive.denyDeletes=true -c receive.hideRefs=refs/tbd -c receive.hideRefs=refs/tags receive-pack"

// newTrainTerminal works like a cloud session. The jobs, which may do more, have a worktree of their own.
func newTrainTerminal(t *testing.T, gh submissionGH, file string, results ...core.Result) trainTerminal {
	t.Helper()
	r := newTrainRepo(t, gh, results...)
	runGitOut(t, r.dir, "checkout", "--quiet", "--detach", r.base)
	builds := filepath.Join(t.TempDir(), "builds")
	r.root = filepath.Join(t.TempDir(), "job")
	runGitOut(t, r.dir, "worktree", "add", "--quiet", "--detach", r.root)
	addGitConfig(t, r.dir, "[extensions]\n\tworktreeConfig = true\n")
	writeFile(t, filepath.Join(r.dir, ".git", "config.worktree"), "[remote \"origin\"]\n\treceivepack = "+cloudRemote+"\n", 0o600)
	cfg := *r.cfg
	cfg.Build.LocalCmd = "echo built >> '" + filepath.ToSlash(builds) + "'"
	cfg.SensitivePathRes = []*regexp.Regexp{regexp.MustCompile("^guarded/")}
	tt := trainTerminal{trainRepo: r, builds: builds, localBuild: &cfg.Build.LocalCmd, terminal: terminal{
		root: r.dir, slug: r.slug, cfg: &cfg, gh: r.gh, patience: time.Hour, failures: 3, stdout: r.out, stderr: r.errOut,
	}}
	content := "mine\n"
	if file == configRelPath {
		content = externalCheckConfig
	}
	tt.commit(t, file, content, "feat: mine #2")
	return tt
}

func (tt trainTerminal) commit(t *testing.T, file, content, message string) string {
	t.Helper()
	writeFile(t, filepath.Join(tt.dir, file), content, 0o644)
	runGitOut(t, tt.dir, "add", ".")
	runGitOut(t, tt.dir, "commit", "--quiet", "-m", message)
	return headOf(t, tt.dir)
}

// conflictOnQueue puts a commit on top of the queue's last one that conflicts with the one of the working tree.
func (tt trainTerminal) conflictOnQueue(t *testing.T) string {
	t.Helper()
	head, state := headOf(t, tt.dir), tt.state(t)
	below := state.line.Tail(tt.base)
	runGitOut(t, tt.dir, "checkout", "--quiet", "--detach", below)
	sha := tt.commit(t, "mine.txt", "theirs\n", "feat: another one #2")
	runGitOut(t, tt.dir, "checkout", "--quiet", "--detach", head)
	line, c, _ := state.line.Join("another", "w", state.Queued, 0)
	line = line.Stack(c.Number, core.Submission{SHA: sha, Base: below, Wording: "w"})
	if out, err := pushWithLine(tt.dir, "queue/", state.Commit, line, sha+":refs/heads/queue/"+core.SubmissionName(c.Number, sha)); err != nil {
		t.Fatalf("%v: %s", err, out)
	}
	return sha
}

func (tt trainTerminal) countBuilds(t *testing.T) int {
	t.Helper()
	raw, err := os.ReadFile(tt.builds)
	if err != nil && !os.IsNotExist(err) {
		t.Fatal(err)
	}
	return strings.Count(string(raw), "built")
}

func (tt trainTerminal) enterOnce(t *testing.T) (core.LineChange, error) {
	t.Helper()
	c, err := tt.readChange()
	if err != nil {
		return core.LineChange{}, err
	}
	return tt.submit(&c)
}

// anotherWorktreeMovesTheTrunk points origin/main, which all worktrees share, at sha right after git wrote ref here.
func (tt trainTerminal) anotherWorktreeMovesTheTrunk(t *testing.T, ref, sha string) {
	t.Helper()
	moved := filepath.ToSlash(filepath.Join(t.TempDir(), "moved"))
	writeFile(t, filepath.Join(tt.dir, ".git/hooks/reference-transaction"), `#!/bin/sh
[ "$1" = committed ] && [ ! -e '`+moved+`' ] && grep ' `+ref+`$' >/dev/null || exit 0
: > '`+moved+`'
git update-ref refs/remotes/origin/main `+sha+"\n", 0o755)
	t.Cleanup(func() {
		if _, err := os.Stat(moved); err != nil {
			t.Error("the other worktree never moved origin/main")
		}
	})
}

func TestTheBaseOfAChangeIsWhatItsCommitsAreOn(t *testing.T) {
	t.Parallel()
	tt := newTrainTerminal(t, newSubmissionGH(t), "mine.txt")
	mine := headOf(t, tt.dir)
	runGitOut(t, tt.dir, "checkout", "--quiet", "--detach", tt.base)
	trunk := tt.commit(t, "theirs.txt", "theirs\n", "feat: theirs #2")
	later := tt.commit(t, "theirs.txt", "later\n", "feat: later #2")
	runGitOut(t, tt.dir, "push", "--no-verify", "--quiet", "origin", trunk+":refs/heads/main")
	runGitOut(t, tt.dir, "checkout", "--quiet", "--detach", mine)

	tt.anotherWorktreeMovesTheTrunk(t, "HEAD", later)
	c, err := tt.readChange()
	if err != nil {
		t.Fatal(err)
	}
	if c.base != trunk || !gitIsAncestor(tt.dir, c.base, c.head) {
		t.Errorf("the change is %s..%s, want it on %s", c.base, c.head, trunk)
	}
}

func TestTheTerminalThatLosesPushesNoBranch(t *testing.T) {
	t.Parallel()
	tt := newTrainTerminal(t, newSubmissionGH(t), "mine.txt", "")
	before := tt.remoteRef(t, testLineRef)
	tt.updateLine(t, func(l core.Line) core.Line { return l.Report(1, tt.shas[0], core.ResultPassed) })
	after := tt.remoteRef(t, testLineRef)
	runGitOut(t, tt.bare, "update-ref", testLineRef, before)
	tt.duringThePush(t, "cat >> pushed\n[ -e won ] || git update-ref "+testLineRef+" "+after+"\n: > won")
	if _, err := tt.enterOnce(t); err != nil {
		t.Fatalf("%v\n%s", err, tt.errOut)
	}
	pushed, err := os.ReadFile(filepath.Join(tt.bare, "pushed"))
	if err != nil {
		t.Fatal(err)
	}
	if got := strings.Count(string(pushed), "refs/heads/queue/2-"); got != 1 {
		t.Errorf("pushed %d queue branches, want only the one that got a place:\n%s", got, pushed)
	}
}

func TestSubmitWaitsForTheLeaseOfAnother(t *testing.T) {
	t.Parallel()
	tt := newTrainTerminal(t, newSubmissionGH(t), "mine.txt")
	var line core.Line
	tt.updateLine(t, func(l core.Line) core.Line {
		line = l.Lend(99, time.Now().Add(-18*time.Second).Unix())
		return line
	})
	if _, err := tt.enterOnce(t); err != nil {
		t.Fatalf("%v\n%s", err, tt.errOut)
	}
	if line.IsLeased(1, time.Now().Unix()) {
		t.Error("submitted while another change had the lease")
	}
}

func TestSubmit(t *testing.T) {
	t.Parallel()
	gh := newSubmissionGH(t)
	const passed = core.ResultPassed
	freeze := func(t *testing.T, tt *trainTerminal) { tt.updateLine(t, freezeLine) }
	for _, tc := range []struct {
		name    string
		file    string
		results []core.Result
		arrange func(*testing.T, *trainTerminal)
		// onto is how many commits of the queue are below the submission.
		onto    int
		alone   bool
		number  int
		builds  int
		wantErr error
		says    string
	}{
		{name: "nobody is in the queue", number: 1, builds: 1},
		{name: "on top of the others", results: []core.Result{passed, ""}, onto: 2, number: 3, builds: 1},
		{name: "main moved during the build", results: []core.Result{passed, ""}, arrange: func(t *testing.T, tt *trainTerminal) {
			*tt.localBuild += "; git --git-dir='" + filepath.ToSlash(tt.bare) + "' update-ref refs/heads/main " + tt.shas[0]
		}, onto: 2, number: 3, builds: 1},
		{name: "somebody writes the line during the push", results: []core.Result{""}, arrange: func(t *testing.T, tt *trainTerminal) {
			tt.writeLineDuringThePush(t, func(l core.Line) core.Line { return l.Report(1, tt.shas[0], passed) })
		}, onto: 1, number: 2, builds: 1},
		{name: "a person has to approve it", file: "guarded/x", results: []core.Result{""}, alone: true, number: 2, builds: 1, says: "単独で検査に出す"},
		{name: "during a freeze", arrange: freeze, wantErr: errExit(core.ExitViolation), says: "凍結中"},
		{name: "a repair during a freeze", results: []core.Result{""}, arrange: func(t *testing.T, tt *trainTerminal) {
			freeze(t, tt)
			tt.urgent = true
		}, alone: true, number: 2, builds: 1},
		{name: "a conflict with a change that is being checked", arrange: func(t *testing.T, tt *trainTerminal) { tt.conflictOnQueue(t) }, builds: 1, wantErr: errExit(core.ExitViolation), says: "衝突する"},
		{name: "a conflict with main", arrange: func(t *testing.T, tt *trainTerminal) {
			runGitOut(t, tt.bare, "update-ref", "refs/heads/main", tt.conflictOnQueue(t))
		}, wantErr: errRebaseStopped},
		{name: "a conflict with main that comes during the build", arrange: func(t *testing.T, tt *trainTerminal) {
			theirs := tt.conflictOnQueue(t)
			tt.updateLine(t, func(core.Line) core.Line { return core.NewLine() })
			*tt.localBuild += "; git --git-dir='" + filepath.ToSlash(tt.bare) + "' update-ref refs/heads/main " + theirs
		}, builds: 1, wantErr: errRebaseStopped},
		{name: "main has the change", arrange: func(t *testing.T, tt *trainTerminal) {
			runGitOut(t, tt.dir, "push", "--quiet", "origin", "HEAD:refs/heads/main")
		}, wantErr: errNothingToLand},
		{name: "a commit without an issue", arrange: func(t *testing.T, tt *trainTerminal) { tt.commit(t, "more.txt", "x\n", "feat: no issue") }, wantErr: errExit(core.ExitViolation), says: "issue 参照"},
		{name: "the trunk is red", arrange: func(t *testing.T, tt *trainTerminal) {
			writeFile(t, filepath.Join(filepath.Dir(tt.calls), "red"), `[{"number":9}]`, 0o600)
		}, wantErr: errExit(core.ExitViolation), says: "trunk"},
		{name: "the local build fails", arrange: func(_ *testing.T, tt *trainTerminal) { *tt.localBuild += "; echo the reason; false" }, builds: 1, wantErr: errExit(core.ExitViolation), says: "the reason"},
		{name: "the remote refuses the push", arrange: func(t *testing.T, tt *trainTerminal) {
			writeFile(t, filepath.Join(tt.bare, "hooks/update"), "#!/bin/sh\necho 'no right to write' >&2\nexit 1\n", 0o755)
		}, builds: 1, wantErr: errExit(core.ExitViolation), says: "no right to write"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			tt := newTrainTerminal(t, gh, core.FirstNonEmpty(tc.file, "mine.txt"), tc.results...)
			tt.noWait = true
			if tc.arrange != nil {
				tc.arrange(t, &tt)
			}
			head, before := headOf(t, tt.dir), tt.state(t)
			sub, err := tt.enterOnce(t)
			if says := tt.out.String() + tt.errOut.String(); !errors.Is(err, tc.wantErr) || !strings.Contains(says, tc.says) {
				t.Fatalf("err = %v, want %v, and %q in\n%s", err, tc.wantErr, tc.says, says)
			}
			if got := tt.countBuilds(t); got != tc.builds {
				t.Errorf("%d local builds, want %d", got, tc.builds)
			}
			after := tt.state(t)
			if tc.wantErr != nil {
				if len(after.Queued) != len(before.Queued) || after.Commit != before.Commit {
					t.Errorf("the queue changed: %v, line %+v", after.Queued, after.line)
				}
				return
			}
			below := append([]string{tt.base}, tt.shas...)[tc.onto]
			if got := runGitOut(t, tt.dir, "rev-parse", sub.SHA+"^"); got != below || sub.Base != below || sub.Alone != tc.alone || sub.Number != tc.number || !sub.Unwatched {
				t.Errorf("submitted on %s: %+v, want number %d on %s, alone %v", got, sub, tc.number, below, tc.alone)
			}
			if got := tt.remoteRef(t, "refs/heads/queue/"+core.SubmissionName(sub.Number, sub.SHA)); got != sub.SHA {
				t.Errorf("the queue branch is %q, want %s", got, sub.SHA)
			}
			if last := after.line.Changes[len(after.line.Changes)-1]; !reflect.DeepEqual(last, sub) {
				t.Errorf("the line ends with %+v, want %+v", last, sub)
			}
			if got := headOf(t, tt.dir); got != head {
				t.Errorf("the working tree moved from %s to %s", head, got)
			}
		})
	}
}

func TestTheRemoteRefusesOnlyTheBranchOfTheChange(t *testing.T) {
	t.Parallel()
	gh := newSubmissionGH(t)
	const refuseBranch = "#!/bin/sh\ncase \"$1\" in refs/heads/queue/1-*) echo x >> tried; echo 'no right to write' >&2; exit 1 ;; esac\n"
	for _, tc := range []struct {
		name, hook string
		// left is how many changes stay in the line.
		left int
		says string
	}{
		{"the line forgets the change", refuseBranch, 0, ""},
		{"the line cannot be written any more", refuseBranch + "[ ! -e tried ]\n", 1, "変更 1 を queue に出せなかったことを、列に書けなかった"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			tt := newTrainTerminal(t, gh, "mine.txt")
			writeFile(t, filepath.Join(tt.bare, "hooks/update"), tc.hook, 0o755)
			if _, err := tt.enterOnce(t); !errors.Is(err, errExit(core.ExitViolation)) {
				t.Errorf("err = %v, want the refusal of the remote", err)
			}
			for _, says := range []string{"no right to write", tc.says} {
				if !strings.Contains(tt.errOut.String(), says) {
					t.Errorf("no %q in\n%s", says, tt.errOut)
				}
			}
			if tried, err := os.ReadFile(filepath.Join(tt.bare, "tried")); err != nil || string(tried) != "x\n" {
				t.Errorf("tried to push the branch %d times, want once (%v)", len(tried)/2, err)
			}
			if line := tt.state(t).line; len(line.Changes) != tc.left || (line.Lease != nil) != (tc.left != 0) {
				t.Errorf("the line is %+v, want %d changes", line, tc.left)
			}
		})
	}
}

func TestSubmittingTheSameChangeAgain(t *testing.T) {
	t.Parallel()
	gh := newSubmissionGH(t)
	for _, tc := range []struct {
		name    string
		file    string
		between func(*testing.T, *trainTerminal, core.LineChange)
		// number is the one of the second submission, or 0 when the first one counts.
		number int
		// left is how many submissions stay in the queue until a job clears it.
		left    int
		builds  int
		wantErr error
	}{
		{name: "it is being checked", between: func(*testing.T, *trainTerminal, core.LineChange) {}, builds: 1, left: 1},
		{name: "main moved", between: func(t *testing.T, tt *trainTerminal, _ core.LineChange) {
			runGitOut(t, tt.bare, "update-ref", "refs/heads/main", tt.other)
		}, builds: 1, left: 1},
		{name: "a freeze began", between: func(t *testing.T, tt *trainTerminal, _ core.LineChange) {
			tt.updateLine(t, freezeLine)
			tt.noWait = true
		}, builds: 1, left: 1},
		{name: "with another message", between: func(t *testing.T, tt *trainTerminal, _ core.LineChange) {
			runGitOut(t, tt.dir, "commit", "--amend", "-m", "feat: other words #2")
		}, builds: 1, left: 1, wantErr: errOtherWording},
		{name: "with another message after CI asked for an approval", file: "guarded/x", between: func(t *testing.T, tt *trainTerminal, sub core.LineChange) {
			tt.updateLine(t, func(l core.Line) core.Line { return l.Report(sub.Number, sub.SHA, core.ResultAsked) })
			runGitOut(t, tt.dir, "commit", "--amend", "-m", "feat: other words #2")
		}, number: 2, builds: 2, left: 2},
		{name: "somebody deleted its branch", between: func(t *testing.T, tt *trainTerminal, sub core.LineChange) {
			runGitOut(t, tt.bare, "update-ref", "-d", "refs/heads/"+tt.branchOf(sub))
		}, number: 2, builds: 2, left: 1},
		{name: "somebody withdrew it", between: func(t *testing.T, tt *trainTerminal, sub core.LineChange) {
			tt.updateLine(t, func(l core.Line) core.Line { return withdraw(l, sub.Number) })
		}, number: 2, builds: 2, left: 2},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			tt := newTrainTerminal(t, gh, core.FirstNonEmpty(tc.file, "mine.txt"))
			first, err := tt.enterOnce(t)
			if err != nil {
				t.Fatal(err)
			}
			tc.between(t, &tt, first)
			second, err := tt.enterOnce(t)
			if !errors.Is(err, tc.wantErr) {
				t.Fatalf("err = %v, want %v\n%s", err, tc.wantErr, tt.errOut)
			}
			if want := tc.number; want == 0 && second.SHA != first.SHA || want != 0 && second.Number != want {
				t.Errorf("first %+v, then %+v, want number %d", first, second, want)
			}
			if got := tt.countBuilds(t); got != tc.builds {
				t.Errorf("%d local builds, want %d", got, tc.builds)
			}
			if left := tt.state(t).Queued; len(left) != tc.left {
				t.Errorf("in the queue: %q, want %d", left, tc.left)
			}
		})
	}
}

func withdraw(l core.Line, number int) core.Line {
	l, _ = l.Withdraw(number)
	return l
}

func TestSubmitWaits(t *testing.T) {
	t.Parallel()
	gh := newSubmissionGH(t)
	for name, unreadable := range map[string]bool{"until the freeze ends": false, "until the line cannot be read": true} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			tt := newTrainTerminal(t, gh, "mine.txt")
			tt.updateLine(t, freezeLine)
			out, said := tt.out, 0
			tt.stdout = writerFunc(func(text string) {
				_, _ = out.Write([]byte(text))
				if !strings.Contains(text, "出せるまで待つ") {
					return
				}
				said++
				if unreadable {
					if err := os.Rename(tt.bare, tt.bare+".gone"); err != nil {
						t.Error(err)
					}
					return
				}
				tt.updateLine(t, func(l core.Line) core.Line { l.Freeze = nil; return l })
			})
			sub, err := tt.enterOnce(t)
			if triedAgain := strings.Contains(tt.errOut.String(), "もう一度試す"); (err != nil) != unreadable || triedAgain != unreadable || sub.Alone || said != 1 {
				t.Errorf("err = %v, submission %+v, told %d times to wait\n%s", err, sub, said, tt.errOut)
			}
		})
	}
}

type lockedBuffer struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (b *lockedBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.Write(p)
}

func (b *lockedBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.String()
}

type writerFunc func(string)

func (f writerFunc) Write(p []byte) (int, error) { f(string(p)); return len(p), nil }
