package main

import (
	"fmt"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/hironow/skills/trunk-based-development/assets/tbd/core"
)

// refuseOtherRefs makes the remote accept branches only, as the git proxy of a cloud session does.
func (r queueLandRepo) refuseOtherRefs(t *testing.T) {
	t.Helper()
	writeFile(t, filepath.Join(r.bare, "hooks/pre-receive"), `#!/bin/sh
while read -r _ _ ref; do
  case $ref in refs/heads/*) ;; *) echo "push contains a ref outside refs/heads/*: $ref" >&2; exit 1 ;; esac
done
`, 0o755)
}

func TestATerminalPushesOnlyBranches(t *testing.T) {
	t.Parallel()
	tt := newTrainTerminal(t, newSubmissionGH(t), "mine.txt")
	tt.refuseOtherRefs(t)
	sub, err := tt.enterOnce(t)
	if err != nil {
		t.Fatalf("%v\n%s", err, tt.errOut)
	}
	if got := tt.remoteRef(t, "refs/heads/"+tt.branchOf(sub)); got != sub.SHA {
		t.Errorf("the queue has %q, want %s", got, sub.SHA)
	}
}

// GitHub reads the workflows of a push from its commit, so a commit of the line with a file could start a run.
func TestTheLineHasNoFiles(t *testing.T) {
	t.Parallel()
	repo, bare := newLineRepo(t)
	if err := updateLine(repo, "queue/", joinAt("a")); err != nil {
		t.Fatal(err)
	}
	if files := runGitOut(t, bare, "ls-tree", "-r", testLineRef); files != "" {
		t.Errorf("got %s", files)
	}
}

// writeOldLine leaves a line with one change where tbd 0.1.0-rc.4 keeps it.
func writeOldLine(t *testing.T, repo string) (commit string) {
	t.Helper()
	commit, err := commitLine(repo, "", joinAt("old")(core.NewLine()))
	if err != nil {
		t.Fatal(err)
	}
	runGitOut(t, repo, "push", "--quiet", "origin", commit+":"+core.OldLineRef)
	return commit
}

func TestTheFirstWriteMovesTheLineToItsBranch(t *testing.T) {
	t.Parallel()
	repo, bare := newLineRepo(t)
	old := writeOldLine(t, repo)
	other := filepath.Join(t.TempDir(), "other")
	runGitOut(t, "", "clone", "--quiet", bare, other)
	for _, patch := range []string{"a", "b"} {
		if err := updateLine(other, "queue/", joinAt(patch)); err != nil {
			t.Fatal(err)
		}
	}
	got, err := readLine(repo, "queue/")
	if err != nil {
		t.Fatal(err)
	}
	if want := []string{"a", "b"}; !slices.Equal(patchesOf(got.line), want) || got.line.Changes[0].Number != 2 {
		t.Errorf("got %+v, want %q with numbers that go on after the old line's", got.line, want)
	}
	if now := runGitOut(t, bare, "rev-parse", core.OldLineRef); now != old {
		t.Error("a terminal wrote to the old line")
	}
}

func TestAFreezeThatAnOlderVersionWritesLater(t *testing.T) {
	t.Parallel()
	repo, _ := newLineRepo(t)
	old := writeOldLine(t, repo)
	if err := updateLine(repo, "queue/", joinAt("a")); err != nil {
		t.Fatal(err)
	}
	line, err := showLine(repo, old, core.OldLineRef)
	if err != nil {
		t.Fatal(err)
	}
	line = line.Obey([]core.FreezeCommand{{ID: 7, Issue: 9, Verb: core.VerbFreeze}})
	line.Next = 5
	frozen, err := commitLine(repo, old, line)
	if err != nil {
		t.Fatal(err)
	}
	runGitOut(t, repo, "push", "--quiet", "origin", frozen+":"+core.OldLineRef)
	got, err := readLine(repo, "queue/")
	if err != nil || got.line.Freeze == nil || got.line.Next != 5 || !slices.Equal(patchesOf(got.line), []string{"a"}) {
		t.Errorf("got %+v, %v, want the freeze and the numbers of the old line, and the changes of the branch", got.line, err)
	}
}

func TestNobodyGoesOnWithoutTheLineOfTheChangesInTheQueue(t *testing.T) {
	t.Parallel()
	for name, tc := range map[string]struct {
		branch  string
		retired bool
		old     bool
		stops   bool
	}{
		"the line is gone":                             {branch: "queue/1-0123456789ab", stops: true},
		"the old line does not know the change":        {branch: "queue/2-0123456789ab", old: true, stops: true},
		"the retired line does not know the change":    {branch: "queue/2-0123456789ab", old: true, retired: true, stops: true},
		"the change is on the old line":                {branch: "queue/1-0123456789ab", old: true},
		"the change was left on the line that retired": {branch: "queue/1-0123456789ab", old: true, retired: true},
		"a change without a number":                    {branch: "queue/fedcba987654"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			repo, _ := newLineRepo(t)
			runGitOut(t, repo, "push", "--quiet", "origin", "HEAD:refs/heads/"+tc.branch)
			if tc.old {
				writeOldLine(t, repo)
			}
			if tc.retired {
				if err := retireOldLine(repo); err != nil {
					t.Fatal(err)
				}
			}
			_, err := readLine(repo, "queue/")
			if stops := err != nil && strings.Contains(err.Error(), "queue/line が無い"); stops != tc.stops || !tc.stops && err != nil {
				t.Errorf("got %v, want that it stops: %v", err, tc.stops)
			}
		})
	}
}

func TestOnGreenRetiresTheOldLine(t *testing.T) {
	t.Parallel()
	gh := newSubmissionGH(t)
	green := func(t *testing.T, r *trainRepo) string {
		t.Helper()
		r.env["GITHUB_SHA"] = r.shas[0]
		code, out, errOut := r.tbd(t, "on-green")
		if code != core.ExitOK {
			t.Fatalf("exit = %d\nout=%s\nerr=%s", code, out, errOut)
		}
		return errOut
	}

	t.Run("an older tbd can write no more, and the numbers stay", func(t *testing.T) {
		t.Parallel()
		r := newTrainRepo(t, gh, "")
		old := writeOldLine(t, r.dir)
		runGitOut(t, r.bare, "update-ref", "-d", testLineRef)
		runGitOut(t, r.bare, "branch", "--delete", "--force", r.queueBranch(1))
		green(t, r)
		retired := r.remoteRef(t, core.OldLineRef)
		if parent := runGitOut(t, r.bare, "rev-parse", retired+"^"); parent != old {
			t.Errorf("the retired line follows %s, want %s", parent, old)
		}
		line, err := showLine(r.dir, retired, core.OldLineRef)
		if err != nil || line.CheckVersion() == nil {
			t.Errorf("an older tbd still reads %+v, %v", line, err)
		}
		if state := r.state(t); state.line.Next != 2 {
			t.Errorf("the next number is %d, want 2", state.line.Next)
		}
		green(t, r)
		if again := r.remoteRef(t, core.OldLineRef); again != retired {
			t.Error("retired twice")
		}
	})

	t.Run("nobody had an old line", func(t *testing.T) {
		t.Parallel()
		r := newTrainRepo(t, gh, "")
		if errOut := green(t, r); errOut != "" || r.remoteRef(t, core.OldLineRef) != "" {
			t.Errorf("wrote an old line, or complained: %s", errOut)
		}
	})

	t.Run("a refused push does not fail the job", func(t *testing.T) {
		t.Parallel()
		r := newTrainRepo(t, gh, "")
		old := writeOldLine(t, r.dir)
		writeFile(t, filepath.Join(r.bare, "hooks/update"), "#!/bin/sh\n[ \"$1\" != "+core.OldLineRef+" ]\n", 0o755)
		if errOut := green(t, r); !strings.Contains(errOut, "前の版の列") || r.remoteRef(t, core.OldLineRef) != old {
			t.Errorf("got %s", errOut)
		}
	})
}

func TestTheLineIsNoQueueEntry(t *testing.T) {
	t.Parallel()
	r := newTrainRepo(t, newSubmissionGH(t), "")
	entry := "refs/heads/queue/" + core.SubmissionName(1, r.shas[0])
	writeFile(t, r.refs, fmt.Sprintf(`[{"ref":%q,"object":{"sha":%q}},{"ref":%q,"object":{"sha":%q}}]`, testLineRef, r.remoteRef(t, testLineRef), entry, r.shas[0]), 0o600)
	heads, err := r.queueHeads()
	if err != nil || len(heads) != 1 || heads[0].Ref != entry {
		t.Errorf("got %+v, %v, want only %s", heads, err, entry)
	}
}
