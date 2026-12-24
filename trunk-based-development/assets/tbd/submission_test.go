package main

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/hironow/skills/trunk-based-development/assets/tbd/core"
)

// submittedRepo has a checked commit as change 1 in the queue, change 2 waiting behind it.
type submittedRepo struct {
	queueLandRepo
	submissionFiles
	branch string
	env    map[string]string
}

// submissionGH is a repository and a fake gh. Each case gets a copy of the repository and a link to the fake.
type submissionGH struct {
	made queueLandRepo
	bin  string
}

// submissionFiles stand next to the fake gh: it writes the endpoints it is called with to calls, and answers with the comments in approvals and the run in run.
type submissionFiles struct{ calls, approvals, comments, role, run, jobs, checkRuns, refs string }

func newSubmittedRepo(t *testing.T, gh submissionGH, branchFormat string) submittedRepo {
	t.Helper()
	dir := t.TempDir()
	file := func(name string) string { return filepath.Join(dir, name) }
	r := submittedRepo{queueLandRepo: gh.made.copy(t), submissionFiles: submissionFiles{
		calls: file("calls"), approvals: file("approvals"), comments: file("comments"), role: file("role"),
		run: file("run"), jobs: file("jobs"), checkRuns: file("check-runs"), refs: file("refs"),
	}}
	// Linux refuses to start a program while another process still has it open for writing, so this is a link and not a copy.
	if err := os.Link(gh.bin, file(filepath.Base(gh.bin))); err != nil {
		t.Fatal(err)
	}
	r.branch = "queue/" + fmt.Sprintf(branchFormat, r.verified[:12])
	runGitOut(t, r.bare, "branch", "--move", "queue/x", r.branch)
	writeFile(t, r.calls, "", 0o600)
	writeFile(t, r.approvals, "[]", 0o600)
	writeFile(t, r.comments, "[]", 0o600)
	writeFile(t, r.role, `"maintain"`, 0o600)
	writeFile(t, r.jobs, landJobs(rejectAsked), 0o600)
	r.setRun(t, "completed", "failure")
	r.env = map[string]string{
		"GITHUB_REPOSITORY": "owner/repo", "GITHUB_REF_NAME": r.branch, "GITHUB_SHA": r.verified,
		"PATH": pathWith(dir),
	}
	return r
}

func (r submittedRepo) tbd(t *testing.T, args ...string) (code int, out, errOut string) {
	t.Helper()
	return process{dir: r.dir, env: r.env}.tbd(t, args...)
}

func (r submittedRepo) setRun(t *testing.T, status, conclusion string) {
	t.Helper()
	writeFile(t, r.run, fmt.Sprintf(`{"id":7,"status":%q,"conclusion":%q,"run_attempt":1,"head_sha":%q,"head_branch":%q}`, status, conclusion, r.verified, r.branch), 0o600)
	writeFile(t, r.refs, fmt.Sprintf(`[{"ref":"refs/heads/%s","object":{"sha":%q}}]`, r.branch, r.verified), 0o600)
}

var sharedSubmissionGH struct {
	sync.Once
	submissionGH
}

func newSubmissionGH(t *testing.T) submissionGH {
	t.Helper()
	sharedSubmissionGH.Do(func() {
		gh, name := makeSubmissionGH(t), func(s string) string { return filepath.Join(sharedDir, "submission", s) }
		gh.made = gh.made.copyTo(t, name("work"), name("remote.git"))
		bin := name(filepath.Base(gh.bin))
		if err := os.Rename(gh.bin, bin); err != nil {
			t.Fatal(err)
		}
		gh.bin = bin
		sharedSubmissionGH.submissionGH = gh
	})
	if sharedSubmissionGH.bin == "" {
		t.Fatal("another test could not make the repository or the fake gh")
	}
	return sharedSubmissionGH.submissionGH
}

func makeSubmissionGH(t *testing.T) submissionGH {
	t.Helper()
	made, now := newQueueLandRepo(t), time.Now().Unix()
	if err := updateLine(made.dir, "queue/", func(l core.Line, _ []string) core.Line {
		l, _, _ = l.Join("one", "", now, nil)
		l, _, _ = l.Join("two", "", now, nil)
		return l.Submit(1, made.verified, now)
	}); err != nil {
		t.Fatal(err)
	}
	name := "gh"
	if runtime.GOOS == "windows" {
		name = "gh.exe"
	}
	return submissionGH{made: made, bin: filepath.Join(buildFakeGH(t, `package main

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

func main() {
	exe, _ := os.Executable()
	file := func(name string) string { return filepath.Join(filepath.Dir(exe), name) }
	endpoint := os.Args[len(os.Args)-1]
	for _, a := range os.Args {
		if strings.HasPrefix(a, "repos/") {
			endpoint = a
		}
	}
	f, _ := os.OpenFile(file("calls"), os.O_APPEND|os.O_WRONLY, 0o600)
	_, _ = fmt.Fprintln(f, endpoint)
	_ = f.Close()
	switch {
	case strings.Contains(endpoint, "/issues/2/comments?"):
		data, _ := os.ReadFile(file("approvals"))
		fmt.Print(string(data))
	case strings.HasSuffix(endpoint, "/issues/404/comments"):
		os.Exit(1)
	case strings.Contains(endpoint, "/issues/comments?"):
		if args, err := os.ReadFile(file("git-args")); err == nil {
			_ = exec.Command("git", strings.Split(string(args), "\n")...).Run()
		}
		data, _ := os.ReadFile(file("comments"))
		fmt.Print(string(data))
	case strings.Contains(endpoint, "/issues?"):
		if data, err := os.ReadFile(file("red")); err == nil {
			fmt.Print(string(data))
			return
		}
		fmt.Print("[]")
	case strings.Contains(endpoint, "/permission"):
		data, _ := os.ReadFile(file("role"))
		fmt.Printf("{\"role_name\":%s}", data)
	case strings.Contains(endpoint, "/runs/7/attempts/1/jobs"):
		data, _ := os.ReadFile(file("jobs"))
		fmt.Print(string(data))
	case strings.Contains(endpoint, "/check-runs?"):
		data, err := os.ReadFile(file("check-runs"))
		if err != nil {
			os.Exit(1)
		}
		fmt.Print(string(data))
	case strings.Contains(endpoint, "/matching-refs/"):
		data, _ := os.ReadFile(file("refs"))
		fmt.Print(string(data))
	case strings.Contains(endpoint, "/tbd-queue.yaml/runs?"):
		data, _ := os.ReadFile(file("run"))
		fmt.Printf("{\"workflow_runs\":[%s]}", data)
	case strings.HasSuffix(endpoint, "/rerun-failed-jobs"):
		if _, err := os.Stat(file("no-rerun")); err == nil {
			os.Exit(1)
		}
		fmt.Print("{}")
	case strings.Contains(endpoint, "/runs/7"):
		data, _ := os.ReadFile(file("run"))
		fmt.Print(string(data))
	default:
		fmt.Print("{}")
	}
}
`), name)}
}

func (r submittedRepo) approve(t *testing.T) {
	t.Helper()
	r.approveCommit(t, r.verified)
}

func (r submittedRepo) approveCommit(t *testing.T, sha string) {
	t.Helper()
	writeFile(t, r.approvals, fmt.Sprintf(`[{"user":{"login":"owner","type":"User"},"created_at":%[1]q,"updated_at":%[1]q,"body":%[2]q}]`, time.Now().UTC().Format(time.RFC3339), "/tbd "+"approve "+sha), 0o600)
}

// submittedBefore makes a commit with the content of the queued one, as it was before the change was submitted again.
func (r submittedRepo) submittedBefore(t *testing.T, message string) string {
	t.Helper()
	runGitOut(t, r.dir, "checkout", "--quiet", "--detach", r.verified)
	runGitOut(t, r.dir, "-c", "user.name=Somebody Else", "commit", "--amend", "--allow-empty", "-m", message)
	return runGitOut(t, r.dir, "rev-parse", "HEAD")
}

// write posts the commands on issue 9, in this order.
func (r submittedRepo) write(t *testing.T, commands ...string) {
	t.Helper()
	comments := make([]string, len(commands))
	for i, c := range commands {
		comments[i] = fmt.Sprintf(`{"id":%d,"issue_url":"https://api.github.com/repos/owner/repo/issues/9","user":{"login":"owner","type":"User"},"created_at":"x","updated_at":"x","body":%q}`, i+1, "/tbd "+c)
	}
	writeFile(t, r.comments, "["+strings.Join(comments, ",")+"]", 0o600)
}

func freezeLine(l core.Line) core.Line {
	return l.Obey([]core.FreezeCommand{{ID: 1, Issue: 9, Verb: core.VerbFreeze}}, time.Now().Unix(), nil)
}

func (r submittedRepo) askAndAnswer(t *testing.T) {
	t.Helper()
	now := time.Now().Unix()
	r.updateLine(t, func(l core.Line) core.Line { return l.Ask(1, r.verified, now).Answered(1, r.verified, now) })
}

func (r submittedRepo) moveMain(t *testing.T) {
	t.Helper()
	runGitOut(t, r.bare, "update-ref", "refs/heads/main", r.other)
}

func (r submittedRepo) called(t *testing.T, endpoint string) bool {
	t.Helper()
	raw, err := os.ReadFile(r.calls)
	if err != nil {
		t.Fatal(err)
	}
	return strings.Contains(string(raw), endpoint)
}

func TestARunRecordsItsEndInTheLine(t *testing.T) {
	t.Parallel()
	gh := newSubmissionGH(t)
	for _, tc := range []struct {
		name        string
		branch      string
		args        []string
		arrange     func(*testing.T, submittedRepo)
		wantChanges int
		wantFirst   core.LineChange // Until is not compared
		wantAhead   bool
		wantQueued  bool
		wantComment bool
		wantErr     string
		wantExit    int
	}{
		{name: "rejected", args: []string{"queue-reject", "drop"}, wantChanges: 1, wantComment: true},
		{
			name: "the trunk moved", args: []string{"queue-reject", "drop"}, arrange: func(t *testing.T, r submittedRepo) { r.moveMain(t) },
			wantChanges: 2, wantFirst: core.LineChange{Number: 1, Patch: "one"}, wantAhead: true,
		},
		{
			name: "the trunk moved after the approval", args: []string{"queue-reject", "drop"}, arrange: func(t *testing.T, r submittedRepo) { r.moveMain(t); r.askAndAnswer(t) },
			wantChanges: 2, wantFirst: core.LineChange{Number: 1, Patch: "one"}, wantComment: true,
		},
		{
			name: "the trunk moved, and the change is withdrawn meanwhile", args: []string{"queue-reject", "drop"}, arrange: func(t *testing.T, r submittedRepo) {
				r.moveMain(t)
				r.askAndAnswer(t)
				r.withdrawDuringThePush(t)
			},
			wantChanges: 2, wantFirst: core.LineChange{Number: 1, Patch: "one", SHA: "verified", Asked: true}, wantErr: "取り下げ済み",
		},
		{
			name: "the trunk moved, and nobody can say so in the line", args: []string{"queue-reject", "drop"}, arrange: func(t *testing.T, r submittedRepo) {
				r.moveMain(t)
				writeFile(t, filepath.Join(r.bare, "hooks/update"), "#!/bin/sh\n[ \"$1\" != "+core.LineRef+" ]\n", 0o755)
			},
			wantChanges: 2, wantFirst: core.LineChange{Number: 1, Patch: "one", SHA: "verified"}, wantAhead: true, wantQueued: true, wantErr: "列に書けなかった", wantExit: core.ExitConfigError,
		},
		{
			name: "nobody can tell whether the trunk moved", args: []string{"queue-reject", "drop"}, arrange: func(t *testing.T, r submittedRepo) {
				runGitOut(t, r.bare, "update-ref", "-d", "refs/heads/main")
			},
			wantChanges: 2, wantFirst: core.LineChange{Number: 1, Patch: "one", SHA: "verified"}, wantQueued: true, wantErr: "main", wantExit: core.ExitConfigError,
		},
		{name: "no result", args: []string{"queue-reject", "no-result"}, wantChanges: 2, wantFirst: core.LineChange{Number: 1, Patch: "one", SHA: "verified"}, wantQueued: true, wantComment: true},
		{name: "waits for an approval", args: []string{"ask-approval"}, wantChanges: 2, wantFirst: core.LineChange{Number: 1, Patch: "one", SHA: "verified", Asked: true}, wantQueued: true},
		{
			name: "a request for an approval cannot be posted", args: []string{"ask-approval"}, arrange: func(_ *testing.T, r submittedRepo) {
				r.env["APPROVE"] = r.verified + " 404"
			},
			wantChanges: 2, wantFirst: core.LineChange{Number: 1, Patch: "one", SHA: "verified", Asked: true}, wantQueued: true, wantExit: core.ExitViolation,
		},
		{name: "rejected, from a tbd without the line", branch: "%s", args: []string{"queue-reject", "drop"}, wantChanges: 2, wantFirst: core.LineChange{Number: 1, Patch: "one", SHA: "verified"}, wantAhead: true, wantComment: true},
		{
			name: "the trunk moved, from a tbd without the line", branch: "%s", args: []string{"queue-reject", "drop"}, arrange: func(t *testing.T, r submittedRepo) { r.moveMain(t) },
			wantChanges: 2, wantFirst: core.LineChange{Number: 1, Patch: "one", SHA: "verified"}, wantAhead: true, wantComment: true,
		},
		{
			name: "rejected, and the line cannot be written", args: []string{"queue-reject", "drop"}, arrange: func(t *testing.T, r submittedRepo) {
				writeFile(t, filepath.Join(r.bare, "hooks/update"), "#!/bin/sh\n[ \"$1\" != "+core.LineRef+" ]\n", 0o755)
			},
			wantChanges: 2, wantFirst: core.LineChange{Number: 1, Patch: "one", SHA: "verified"}, wantAhead: true, wantComment: true, wantErr: "列に書けなかった",
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			r := newSubmittedRepo(t, gh, core.FirstNonEmpty(tc.branch, "1-%s"))
			if tc.arrange != nil {
				tc.arrange(t, r)
			}
			code, out, errOut := r.tbd(t, tc.args...)
			if code != tc.wantExit {
				t.Fatalf("exit = %d\nout=%s\nerr=%s", code, out, errOut)
			}
			state, err := readLine(r.dir, "queue/")
			if err != nil {
				t.Fatal(err)
			}
			if len(state.line.Changes) != tc.wantChanges {
				t.Fatalf("got %+v, want %d changes", state.line.Changes, tc.wantChanges)
			}
			if got := state.line.Ahead(2, time.Now().Unix(), state.Queued) != nil; got != tc.wantAhead {
				t.Errorf("change 1 holds the line = %v, want %v", got, tc.wantAhead)
			}
			first := state.line.Changes[0]
			first.Until, first.SHA = 0, strings.Replace(first.SHA, r.verified, "verified", 1)
			if tc.wantChanges == 2 && first != tc.wantFirst {
				t.Errorf("got %+v, want %+v", first, tc.wantFirst)
			}
			if queued := r.remoteRef(t, "refs/heads/"+r.branch) != ""; queued != tc.wantQueued {
				t.Errorf("queue entry kept = %v, want %v", queued, tc.wantQueued)
			}
			if got := r.called(t, "/commits/"+r.verified+"/comments"); got != tc.wantComment {
				t.Errorf("commented on the commit = %v, want %v", got, tc.wantComment)
			}
			if !strings.Contains(errOut, tc.wantErr) {
				t.Errorf("stderr lacks %q: %s", tc.wantErr, errOut)
			}
		})
	}
}

// writeLineDuringThePush lets another writer win: the change lands on the remote while queue-land pushes.
func (r submittedRepo) writeLineDuringThePush(t *testing.T, change func(core.Line) core.Line) {
	t.Helper()
	before := r.remoteRef(t, core.LineRef)
	r.updateLine(t, change)
	after := r.remoteRef(t, core.LineRef)
	runGitOut(t, r.bare, "update-ref", core.LineRef, before)
	writeFile(t, filepath.Join(r.dir, ".git/hooks/pre-push"), "#!/bin/sh\n[ -e .git/won ] || git --git-dir=\"$2\" update-ref "+core.LineRef+" "+after+"\n: > .git/won\n", 0o755)
}

func (r submittedRepo) withdraw(t *testing.T) {
	t.Helper()
	runGitOut(t, r.bare, "update-ref", "-d", "refs/heads/"+r.branch)
}

// withdrawBeforeThePush deletes the queue entry when queue-land, which has seen it, reads the comments.
func (r submittedRepo) withdrawBeforeThePush(t *testing.T) {
	t.Helper()
	writeFile(t, filepath.Join(filepath.Dir(r.calls), "git-args"), "--git-dir\n"+r.bare+"\nupdate-ref\n-d\nrefs/heads/"+r.branch, 0o600)
}

func (r submittedRepo) withdrawDuringThePush(t *testing.T) {
	t.Helper()
	writeFile(t, filepath.Join(r.dir, ".git/hooks/pre-push"), "#!/bin/sh\ngit --git-dir=\"$2\" update-ref -d refs/heads/"+r.branch+"\n", 0o755)
}

func TestAWithdrawnChangeDoesNotLand(t *testing.T) {
	t.Parallel()
	gh := newSubmissionGH(t)
	for _, tc := range []struct {
		name, branch string
		arrange      func(*testing.T, submittedRepo)
	}{
		{"during the checks", "1-%s", func(t *testing.T, r submittedRepo) { r.withdraw(t) }},
		{"during the checks, no number", "%s", func(t *testing.T, r submittedRepo) { r.withdraw(t) }},
		{"before the push", "1-%s", func(t *testing.T, r submittedRepo) { r.withdrawBeforeThePush(t) }},
		{"before the push, no number", "%s", func(t *testing.T, r submittedRepo) { r.withdrawBeforeThePush(t) }},
		{"during the push", "1-%s", func(t *testing.T, r submittedRepo) { r.withdrawDuringThePush(t) }},
		{"during the push, no number", "%s", func(t *testing.T, r submittedRepo) { r.withdrawDuringThePush(t) }},
		{"and the trunk moved", "1-%s", func(t *testing.T, r submittedRepo) { r.withdraw(t); r.moveMain(t) }},
		{"during a freeze", "1-%s", func(t *testing.T, r submittedRepo) { r.withdraw(t); r.updateLine(t, freezeLine) }},
		{"while the run gives up a stale commit", "1-%s", func(t *testing.T, r submittedRepo) { r.moveMain(t); r.withdrawDuringThePush(t) }},
		{"while the run gives up a stale commit, no number", "%s", func(t *testing.T, r submittedRepo) { r.moveMain(t); r.withdrawDuringThePush(t) }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			r := newSubmittedRepo(t, gh, tc.branch)
			tc.arrange(t, r)
			code, out, errOut := r.tbd(t, "queue-land")
			if code != core.ExitViolation || out != "" || !strings.Contains(errOut, "取り下げ済み") {
				t.Errorf("exit = %d\nout=%s\nerr=%s", code, out, errOut)
			}
			if r.remoteRef(t, "refs/heads/main") == r.verified {
				t.Error("it landed")
			}
			if r.called(t, "/dispatches") || r.called(t, "/issues/9/comments") {
				t.Error("it told somebody that it landed or that it was refused")
			}
			state, err := readLine(r.dir, "queue/")
			if err != nil {
				t.Fatal(err)
			}
			if ahead := state.line.Ahead(2, time.Now().Unix(), state.Queued); (ahead != nil) != (tc.branch == "%s") {
				t.Errorf("the next change waits for %v", ahead)
			}
		})
	}
}

func TestARunAgainOfAStaleChangeIsNotAWithdrawal(t *testing.T) {
	t.Parallel()
	r := newSubmittedRepo(t, newSubmissionGH(t), "1-%s")
	r.moveMain(t)
	for _, attempt := range []string{"first", "second"} {
		code, out, errOut := r.tbd(t, "queue-land")
		if code != core.ExitViolation || !strings.Contains(out, "TBD-STALE:") || strings.Contains(errOut, "取り下げ") {
			t.Errorf("%s attempt: exit = %d\nout=%s\nerr=%s", attempt, code, out, errOut)
		}
	}
}

func TestQueueLandSaysStaleWhenItCannotGiveTheCommitUp(t *testing.T) {
	t.Parallel()
	r := newSubmittedRepo(t, newSubmissionGH(t), "1-%s")
	r.moveMain(t)
	writeFile(t, filepath.Join(r.bare, "hooks/update"), "#!/bin/sh\n[ \"$1\" != "+core.LineRef+" ]\n", 0o755)
	code, out, errOut := r.tbd(t, "queue-land")
	if code != core.ExitViolation || !strings.Contains(out, "TBD-STALE:") || !strings.Contains(errOut, "列に書けなかった") {
		t.Errorf("exit = %d\nout=%s\nerr=%s", code, out, errOut)
	}
}

func TestAnotherRunLandedTheChange(t *testing.T) {
	t.Parallel()
	r := newSubmittedRepo(t, newSubmissionGH(t), "1-%s")
	// The other run lands between two of the questions that this one asks: git-upload-pack answers the first of them.
	bare := filepath.ToSlash(r.bare)
	script := "#!/bin/sh\n\"$@\"\ncode=$?\nif [ ! -e " + bare + "/once ]; then\n: > " + bare + "/once\n" +
		"git --git-dir=" + bare + " update-ref refs/heads/main " + r.verified + "\n" +
		"git --git-dir=" + bare + " update-ref -d refs/heads/" + r.branch + "\nfi\nexit $code\n"
	hook := filepath.Join(t.TempDir(), "pack")
	writeFile(t, hook, script, 0o755)
	runGitOut(t, r.dir, "config", "remote.origin.uploadpack", filepath.ToSlash(hook)+" git-upload-pack")
	code, out, errOut := r.tbd(t, "queue-land")
	if code != core.ExitOK || !strings.Contains(out, "trunk に反映した") {
		t.Errorf("exit = %d\nout=%s\nerr=%s", code, out, errOut)
	}
}

func (r submittedRepo) updateLine(t *testing.T, change func(core.Line) core.Line) {
	t.Helper()
	if err := updateLine(r.dir, "queue/", func(l core.Line, _ []string) core.Line { return change(l) }); err != nil {
		t.Fatal(err)
	}
}

func TestQueueLandKeepsTheOrderOfTheLine(t *testing.T) {
	t.Parallel()
	gh, now := newSubmissionGH(t), time.Now().Unix()
	for _, tc := range []struct {
		name        string
		branch      string
		arrange     func(*testing.T, submittedRepo)
		wantLanded  bool
		wantPatches string
		wantOut     string
		wantErr     string
	}{
		{name: "its turn", wantLanded: true, wantPatches: "two", wantOut: "trunk に反映した"},
		{
			name: "an earlier change is in the line", branch: "2-%s", arrange: func(t *testing.T, r submittedRepo) {
				r.updateLine(t, func(l core.Line) core.Line {
					return l.Overtaken(1, r.verified, now).Submit(2, r.verified, now)
				})
			},
			wantPatches: "one,two", wantOut: "先に入った変更 1 が列にいる",
		},
		{
			name: "an earlier change comes back during the push", branch: "2-%s", arrange: func(t *testing.T, r submittedRepo) {
				r.updateLine(t, func(l core.Line) core.Line {
					return l.Release(1, r.verified, now).Submit(2, r.verified, now)
				})
				r.writeLineDuringThePush(t, func(l core.Line) core.Line { return l.Answered(1, r.verified, now) })
			},
			wantPatches: "one,two", wantOut: "先に入った変更 1 が列にいる",
		},
		{
			name: "a later change comes during the push", arrange: func(t *testing.T, r submittedRepo) {
				r.writeLineDuringThePush(t, func(l core.Line) core.Line { l, _, _ = l.Join("three", "", now, nil); return l })
			},
			wantLanded: true, wantPatches: "two,three", wantOut: "trunk に反映した",
		},
		{
			name: "a newer commit of the change was submitted", arrange: func(t *testing.T, r submittedRepo) {
				r.updateLine(t, func(l core.Line) core.Line {
					return l.Overtaken(1, r.verified, now).Submit(1, r.other, now)
				})
			},
			wantPatches: "one,two", wantOut: "別のコミットが出し直されている",
		},
		{
			name: "the line has a format it does not know", arrange: func(t *testing.T, r submittedRepo) {
				r.updateLine(t, func(l core.Line) core.Line { l.Version++; return l.Leave(2, "") })
			},
			wantErr: "tbd を更新",
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			r := newSubmittedRepo(t, gh, core.FirstNonEmpty(tc.branch, "1-%s"))
			if tc.arrange != nil {
				tc.arrange(t, r)
			}
			code, out, errOut := r.tbd(t, "queue-land")
			if (code == core.ExitOK) != tc.wantLanded {
				t.Fatalf("exit = %d\nout=%s\nerr=%s", code, out, errOut)
			}
			if got := r.remoteRef(t, "refs/heads/main") == r.verified; got != tc.wantLanded {
				t.Errorf("landed = %v, want %v", got, tc.wantLanded)
			}
			if !strings.Contains(out, tc.wantOut) || !strings.Contains(errOut, tc.wantErr) {
				t.Errorf("out=%q err=%q, want %q and %q", out, errOut, tc.wantOut, tc.wantErr)
			}
			if tc.wantErr != "" {
				return
			}
			state, err := readLine(r.dir, "queue/")
			if err != nil {
				t.Fatal(err)
			}
			if got := strings.Join(patchesOf(state.line), ","); got != tc.wantPatches {
				t.Errorf("in the line: got %s, want %s", got, tc.wantPatches)
			}
		})
	}
}

func TestQueueLandDuringAFreeze(t *testing.T) {
	t.Parallel()
	gh, now := newSubmissionGH(t), time.Now().Unix()
	for _, tc := range []struct {
		name       string
		branch     string
		arrange    func(*testing.T, submittedRepo)
		wantLanded bool
		wantFrozen bool
		wantErr    string
	}{
		{name: "frozen", arrange: func(t *testing.T, r submittedRepo) { r.updateLine(t, freezeLine) }, wantFrozen: true},
		{name: "frozen, no number", branch: "%s", arrange: func(t *testing.T, r submittedRepo) { r.updateLine(t, freezeLine) }, wantFrozen: true},
		{name: "frozen by a comment that the line does not know", arrange: func(t *testing.T, r submittedRepo) { r.write(t, "freeze") }, wantFrozen: true},
		{
			name: "designated, behind another change", branch: "2-%s", arrange: func(t *testing.T, r submittedRepo) {
				r.updateLine(t, func(l core.Line) core.Line {
					return l.Overtaken(1, r.verified, now).Submit(2, r.verified, now)
				})
				r.write(t, "freeze", "designate "+r.verified[:12])
			},
			wantLanded: true,
		},
		{name: "ended", arrange: func(t *testing.T, r submittedRepo) { r.updateLine(t, freezeLine); r.write(t, "freeze", "unfreeze") }, wantLanded: true},
		{name: "declared during the push", arrange: func(t *testing.T, r submittedRepo) { r.writeLineDuringThePush(t, freezeLine) }, wantFrozen: true},
		{name: "declared during the push, no number", branch: "%s", arrange: func(t *testing.T, r submittedRepo) { r.writeLineDuringThePush(t, freezeLine) }, wantFrozen: true},
		{name: "somebody without the right", arrange: func(t *testing.T, r submittedRepo) { r.write(t, "freeze"); writeFile(t, r.role, `"write"`, 0o600) }, wantLanded: true},
		{name: "the comments cannot be read", arrange: func(t *testing.T, r submittedRepo) { writeFile(t, r.comments, "not json", 0o600) }, wantErr: "反映できるか分からない"},
		{name: "the role cannot be read", arrange: func(t *testing.T, r submittedRepo) { r.write(t, "freeze"); writeFile(t, r.role, "", 0o600) }, wantErr: "反映できるか分からない"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			r := newSubmittedRepo(t, gh, core.FirstNonEmpty(tc.branch, "1-%s"))
			tc.arrange(t, r)
			output := filepath.Join(t.TempDir(), "output")
			writeFile(t, output, "", 0o600)
			r.env["GITHUB_OUTPUT"] = output
			code, out, errOut := r.tbd(t, "queue-land")
			if got := r.remoteRef(t, "refs/heads/main") == r.verified; got != tc.wantLanded || (code == core.ExitOK) != tc.wantLanded {
				t.Fatalf("exit = %d, landed = %v, want %v\nout=%s\nerr=%s", code, got, tc.wantLanded, out, errOut)
			}
			if !strings.Contains(errOut, tc.wantErr) {
				t.Errorf("stderr lacks %q: %s", tc.wantErr, errOut)
			}
			if queued := r.remoteRef(t, "refs/heads/"+r.branch) != ""; queued == tc.wantLanded {
				t.Errorf("queue entry kept = %v", queued)
			}
			raw, err := os.ReadFile(output)
			if err != nil {
				t.Fatal(err)
			}
			if got := string(raw) == "frozen=true\n"; got != tc.wantFrozen {
				t.Errorf("output %q, want that it says frozen: %v", raw, tc.wantFrozen)
			}
			if got := r.called(t, "/issues/9/comments"); got != tc.wantFrozen {
				t.Errorf("told the people of the incident = %v, want %v", got, tc.wantFrozen)
			}
			state, err := readLine(r.dir, "queue/")
			if err != nil {
				t.Fatal(err)
			}
			if got := state.line.Freeze != nil && state.line.Changes[0].Refused; got != (tc.wantFrozen && tc.branch == "") {
				t.Errorf("refused in the line = %v: %+v", got, state.line)
			}
		})
	}
}

func TestAnApprovalPutsTheChangeBackInTheLine(t *testing.T) {
	t.Parallel()
	gh, now := newSubmissionGH(t), time.Now().Unix()
	for _, tc := range []struct {
		name      string
		branch    string
		arrange   func(*testing.T, submittedRepo)
		wantCode  int
		wantRerun bool
		wantAhead bool
	}{
		{name: "approved", arrange: func(t *testing.T, r submittedRepo) { r.approve(t) }, wantRerun: true, wantAhead: true},
		{name: "not approved"},
		{
			name: "approved, and the line cannot be written", arrange: func(t *testing.T, r submittedRepo) {
				r.approve(t)
				writeFile(t, filepath.Join(r.bare, "hooks/update"), "#!/bin/sh\n[ \"$1\" != "+core.LineRef+" ]\n", 0o755)
			},
			wantRerun: true,
		},
		{
			name: "approved, and the run does not start", arrange: func(t *testing.T, r submittedRepo) {
				r.approve(t)
				writeFile(t, filepath.Join(filepath.Dir(r.calls), "no-rerun"), "", 0o600)
			},
			wantCode: core.ExitViolation, wantRerun: true,
		},
		{name: "approved, from a tbd without the line", branch: "%s", arrange: func(t *testing.T, r submittedRepo) { r.approve(t) }, wantRerun: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			r := newSubmittedRepo(t, gh, core.FirstNonEmpty(tc.branch, "1-%s"))
			r.updateLine(t, func(l core.Line) core.Line { return l.Ask(1, r.verified, now) })
			if tc.arrange != nil {
				tc.arrange(t, r)
			}
			code, out, errOut := r.tbd(t, "approve-requeue", "completed", "7", "1")
			if code != tc.wantCode {
				t.Fatalf("exit = %d, want %d\nout=%s\nerr=%s", code, tc.wantCode, out, errOut)
			}
			if got := r.called(t, "/rerun-failed-jobs"); got != tc.wantRerun {
				t.Errorf("the run started again = %v, want %v", got, tc.wantRerun)
			}
			state, err := readLine(r.dir, "queue/")
			if err != nil {
				t.Fatal(err)
			}
			if got := state.line.Ahead(2, time.Now().Unix(), state.Queued) != nil; got != tc.wantAhead {
				t.Errorf("change 1 holds the line = %v, want %v", got, tc.wantAhead)
			}
		})
	}
}

func TestAnApprovalOfTheCommitBeforeTheRebaseStartsTheRunAgain(t *testing.T) {
	t.Parallel()
	gh := newSubmissionGH(t)
	for _, tc := range []struct {
		name, message string
		stillQueued   bool
		wantRerun     bool
	}{
		{name: "the same content", message: "feat: verified #2", wantRerun: true},
		{name: "the earlier commit is still in the queue", message: "feat: verified #2", stillQueued: true, wantRerun: true},
		{name: "another message", message: "feat: something else #2"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			r := newSubmittedRepo(t, gh, "1-%s")
			before := r.submittedBefore(t, tc.message)
			if tc.stillQueued {
				writeFile(t, r.refs, fmt.Sprintf(`[{"ref":"refs/heads/queue/0-old","object":{"sha":%q}},{"ref":"refs/heads/%s","object":{"sha":%q}}]`, before, r.branch, r.verified), 0o600)
			}
			r.approveCommit(t, before)
			r.setEvent(t, "issue_comment", fmt.Sprintf(`{"issue":{"number":2},"comment":{"id":1,"body":%q}}`, "/tbd "+"approve "+before))
			code, out, errOut := r.tbd(t, "approve-requeue")
			if code != core.ExitOK {
				t.Fatalf("exit = %d\nout=%s\nerr=%s", code, out, errOut)
			}
			if got := r.called(t, "/rerun-failed-jobs"); got != tc.wantRerun {
				t.Errorf("the run started again = %v, want %v\n%s", got, tc.wantRerun, out)
			}
		})
	}
}
