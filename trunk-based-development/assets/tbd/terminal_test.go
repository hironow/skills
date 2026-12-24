package main

import (
	"errors"
	"os"
	"path/filepath"
	"regexp"
	"strings"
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

func newTrainTerminal(t *testing.T, gh submissionGH, file string, results ...core.Result) trainTerminal {
	t.Helper()
	r := newTrainRepo(t, gh, results...)
	runGitOut(t, r.dir, "checkout", "--quiet", "--detach", r.base)
	builds := filepath.Join(t.TempDir(), "builds")
	cfg := *r.cfg
	cfg.Build.LocalCmd = "echo built >> '" + filepath.ToSlash(builds) + "'"
	cfg.SensitivePathRes = []*regexp.Regexp{regexp.MustCompile("^guarded/")}
	tt := trainTerminal{trainRepo: r, builds: builds, localBuild: &cfg.Build.LocalCmd, terminal: terminal{
		root: r.dir, slug: r.slug, cfg: &cfg, gh: r.gh, patience: time.Hour, stdout: r.out, stderr: r.errOut,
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
	return runGitOut(t, tt.dir, "rev-parse", "HEAD")
}

// conflictOnQueue puts a commit on top of the queue's last one that conflicts with the one of the working tree.
func (tt trainTerminal) conflictOnQueue(t *testing.T) string {
	t.Helper()
	head, state := runGitOut(t, tt.dir, "rev-parse", "HEAD"), tt.state(t)
	below := state.line.Tail(tt.base)
	runGitOut(t, tt.dir, "checkout", "--quiet", "--detach", below)
	sha := tt.commit(t, "mine.txt", "theirs\n", "feat: another one #2")
	runGitOut(t, tt.dir, "checkout", "--quiet", "--detach", head)
	line, c, _ := state.line.JoinTrain("another", "w", 0)
	line = line.Stack(c.Number, core.Submission{SHA: sha, Base: below, Wording: "w"})
	if out, err := pushWithLine(tt.dir, state.Commit, line, sha+":refs/heads/queue/"+core.SubmissionName(c.Number, sha)); err != nil {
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
		}, wantErr: errRebaseConflict},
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
			head, before := runGitOut(t, tt.dir, "rev-parse", "HEAD"), tt.state(t)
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
			if last := after.line.Changes[len(after.line.Changes)-1]; last != sub {
				t.Errorf("the line ends with %+v, want %+v", last, sub)
			}
			if got := runGitOut(t, tt.dir, "rev-parse", "HEAD"); got != head {
				t.Errorf("the working tree moved from %s to %s", head, got)
			}
		})
	}
}
