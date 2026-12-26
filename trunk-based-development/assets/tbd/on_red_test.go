package main

import (
	"cmp"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/hironow/skills/trunk-based-development/assets/tbd/core"
)

var refusingGH = newFakeGH("refusing", func(c ghCall) {
	body, _ := io.ReadAll(os.Stdin)
	c.add("calls", c.endpoint()+" "+string(body)+"\n")
	if c.has("refuse") {
		os.Exit(1)
	}
	fmt.Print("{}")
})

func TestOnRedNoResultOnlyTellsPeople(t *testing.T) {
	t.Parallel()
	repo := initTestRepo(t)
	writeFile(t, filepath.Join(repo, ".tbd/config.yaml"), "schema_version: [\n", 0o644)
	runGitOut(t, repo, "add", ".")
	runGitOut(t, repo, "commit", "-m", "feat: a (Refs #1)")
	runGitOut(t, repo, "push", "-u", "origin", "main")
	sha := headOf(t, repo)
	refsBefore := runGitOut(t, repo, "ls-remote", "origin")

	ghDir := refusingGH.install(t)
	calls := filepath.Join(ghDir, "calls")
	p := process{dir: repo, env: map[string]string{
		"PATH": pathWith(ghDir), "GITHUB_REPOSITORY": "owner/repo", "GITHUB_REF_NAME": "main", "GITHUB_SHA": sha, "GITHUB_RUN_ID": "77",
	}}

	if code, _, errOut := p.tbd(t, "on-red", "no-result"); code != core.ExitOK {
		t.Fatalf("exit %d: %s", code, errOut)
	}
	raw, err := os.ReadFile(calls)
	if err != nil {
		t.Fatalf("GitHub was not told: %v", err)
	}
	got := strings.TrimSpace(string(raw))
	if strings.Contains(got, "\n") || !strings.HasPrefix(got, "repos/owner/repo/commits/"+sha+"/comments ") || !strings.Contains(got, "`gh run rerun 77`") {
		t.Errorf("GitHub calls = %q, want one comment on %s that names the rerun command", got, sha)
	}
	if refs := runGitOut(t, repo, "ls-remote", "origin"); refs != refsBefore {
		t.Errorf("remote refs changed from %q to %q", refsBefore, refs)
	}

	writeFile(t, filepath.Join(ghDir, "refuse"), "", 0o644)
	if code, _, _ := p.tbd(t, "on-red", "no-result"); code != core.ExitViolation {
		t.Errorf("exit %d when the comment fails, want %d", code, core.ExitViolation)
	}
	if code, _, _ := p.tbd(t, "on-red", "other"); code != core.ExitConfigError {
		t.Errorf("exit %d for an unknown argument, want %d", code, core.ExitConfigError)
	}
}

func TestOnRedTellsWhenTheCheckOfTheRevertDidNotStart(t *testing.T) {
	t.Parallel()
	gh := newSubmissionGH(t)
	for _, tc := range []struct {
		name, mode string
		refused    bool
		code       int
		says, not  string
	}{
		{name: "in the queue", mode: "queue", says: "検証が通れば trunk に入る", not: "gh workflow run"},
		{name: "in the queue, and no check started", mode: "queue", refused: true, code: core.ExitViolation, says: "`gh workflow run tbd-queue.yaml --ref queue/revert-", not: "検証が通れば trunk に入る"},
		{name: "on the trunk", mode: "direct", says: "再検証を起動した", not: "gh workflow run"},
		{name: "on the trunk, and no check started", mode: "direct", refused: true, code: core.ExitViolation, says: "`gh workflow run tbd-trunk.yaml --ref main`", not: "再検証を起動した"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			r := newTrainRepo(t, gh)
			writeFile(t, filepath.Join(filepath.Dir(r.calls), "red"), `[{"number":2}]`, 0o600)
			if tc.refused {
				writeFile(t, filepath.Join(filepath.Dir(r.calls), "no-dispatch"), "", 0o600)
			}
			writeFile(t, filepath.Join(r.dir, ".tbd/config.yaml"), "schema_version: 1\ntrunk: main\nmode: "+tc.mode+"\n", 0o644)
			writeFile(t, filepath.Join(r.dir, "red.txt"), "x\n", 0o644)
			runGitOut(t, r.dir, "add", ".")
			runGitOut(t, r.dir, "commit", "-m", "feat: turns the trunk red #2")
			red := headOf(t, r.dir)
			runGitOut(t, r.dir, "push", "--quiet", "origin", "HEAD:refs/heads/main")
			r.env["GITHUB_REF_NAME"], r.env["GITHUB_SHA"], r.env["BEFORE"] = "main", red, r.base

			code, out, errOut := r.tbd(t, "on-red")
			if code != tc.code {
				t.Errorf("exit %d, want %d\nout=%s\nerr=%s", code, tc.code, out, errOut)
			}
			if posted := r.bodies(t); !strings.Contains(posted, tc.says) || strings.Contains(posted, tc.not) {
				t.Errorf("posted %s, want %q and not %q", posted, tc.says, tc.not)
			}
			branch := map[string]string{"queue": "refs/heads/queue/revert-*", "direct": "refs/heads/main"}[tc.mode]
			if got := runGitOut(t, r.bare, "log", "-1", "--format=%s", strings.Fields(runGitOut(t, r.dir, "ls-remote", "origin", branch))[0]); !strings.HasPrefix(got, "Revert "+red[:7]) {
				t.Errorf("%s has %q, want the revert", branch, got)
			}
		})
	}
}

func TestOnRedRevertsWhatLandedAfterTheNewestGreen(t *testing.T) {
	t.Parallel()
	gh := newSubmissionGH(t)
	for _, tc := range []struct {
		name string
		// results has what the check of each commit after last-green said. red is the number of the one that is red now.
		results  []string
		red      int
		mode     string // the queue, unless it is given
		unread   bool
		reverted []int
	}{
		{name: "the one before it passed", results: []string{"success", "failure"}, red: 2, reverted: []int{2}},
		{name: "two before it passed", results: []string{"success", "success", "failure"}, red: 3, reverted: []int{3}},
		{name: "the one before it failed", results: []string{"failure", "failure"}, red: 2, reverted: []int{2, 1}},
		{name: "a later one passed", results: []string{"success", "failure", "success"}, red: 2},
		{name: "GitHub does not tell", results: []string{"success", "failure"}, red: 2, unread: true, reverted: []int{2, 1}},
		{name: "on the trunk, and the one before it passed", results: []string{"success", "failure"}, red: 2, mode: "direct", reverted: []int{2}},
		{name: "on the trunk, and the one before it failed", results: []string{"failure", "failure"}, red: 2, mode: "direct"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			r := newTrainRepo(t, gh)
			dir, mode := filepath.Dir(r.calls), cmp.Or(tc.mode, "queue")
			runGitOut(t, r.bare, "update-ref", core.LastGreenRef, r.base)
			shas, results := []string{r.base}, ""
			for i, result := range tc.results {
				writeFile(t, filepath.Join(r.dir, fmt.Sprintf("%d.txt", i+1)), "x\n", 0o644)
				runGitOut(t, r.dir, "add", ".")
				runGitOut(t, r.dir, "commit", "-m", fmt.Sprintf("feat: change %d #2", i+1))
				shas = append(shas, headOf(t, r.dir))
				results += shas[i+1] + "=" + result + "\n"
			}
			runGitOut(t, r.dir, "push", "--quiet", "origin", "HEAD:refs/heads/main")
			writeFile(t, filepath.Join(dir, "red"), `[{"number":2}]`, 0o600)
			writeFile(t, filepath.Join(dir, "results"), results, 0o600)
			if tc.unread {
				writeFile(t, filepath.Join(dir, "no-results"), "", 0o600)
			}
			writeFile(t, filepath.Join(r.dir, ".tbd/config.yaml"), "schema_version: 1\ntrunk: main\nmode: "+mode+"\n", 0o644)
			r.env["GITHUB_REF_NAME"], r.env["GITHUB_SHA"] = "main", shas[tc.red]
			if mode == "direct" {
				r.env["BEFORE"] = shas[tc.red-1]
			}

			code, out, errOut := r.tbd(t, "on-red")
			if code != core.ExitOK {
				t.Fatalf("exit %d\nout=%s\nerr=%s", code, out, errOut)
			}
			var want []string
			for _, n := range tc.reverted {
				want = append(want, "This reverts commit "+shas[n]+".")
			}
			got := runGitOut(t, r.bare, "log", "--format=%B", "refs/heads/main", "--glob=refs/heads/queue/revert-*", "--not", shas[len(shas)-1])
			got = strings.Join(slices.DeleteFunc(strings.Split(got, "\n"), func(s string) bool { return !strings.HasPrefix(s, "This reverts") }), "\n")
			if got != strings.Join(want, "\n") {
				t.Errorf("got the reverts %q, want those of %v\nposted=%s\nerr=%s", got, tc.reverted, r.bodies(t), errOut)
			}
		})
	}
}

func TestOnRedNamesTheCommitsOfARevertThatItCannotPush(t *testing.T) {
	t.Parallel()
	gh := newSubmissionGH(t)
	for _, mode := range []string{"queue", "direct"} {
		t.Run(mode, func(t *testing.T) {
			t.Parallel()
			r := newTrainRepo(t, gh)
			writeFile(t, filepath.Join(filepath.Dir(r.calls), "red"), `[{"number":2}]`, 0o600)
			writeFile(t, filepath.Join(r.dir, ".tbd/config.yaml"), "schema_version: 1\ntrunk: main\nmode: "+mode+"\n", 0o644)
			writeFile(t, filepath.Join(r.dir, "unchecked.txt"), "x\n", 0o644)
			runGitOut(t, r.dir, "add", ".")
			runGitOut(t, r.dir, "commit", "-m", "feat: nobody checked it #2")
			unchecked := headOf(t, r.dir)
			writeFile(t, filepath.Join(r.dir, "red.txt"), "x\n", 0o644)
			runGitOut(t, r.dir, "add", ".")
			runGitOut(t, r.dir, "commit", "-m", "feat: turns the trunk red #2")
			red := headOf(t, r.dir)
			runGitOut(t, r.dir, "push", "--quiet", "origin", "HEAD:refs/heads/main")
			writeFile(t, filepath.Join(r.bare, "hooks/update"), "#!/bin/sh\nexit 1\n", 0o755)
			r.env["GITHUB_REF_NAME"], r.env["GITHUB_SHA"], r.env["BEFORE"] = "main", red, r.base

			code, out, errOut := r.tbd(t, "on-red")
			if posted := r.bodies(t); code != core.ExitViolation || !strings.Contains(posted, "hook declined") || !strings.Contains(posted, "`git revert "+red+" "+unchecked+"`") {
				t.Errorf("exit %d, want the reason and the command for a person\nposted=%s\nout=%s\nerr=%s", code, posted, out, errOut)
			}
		})
	}
}
