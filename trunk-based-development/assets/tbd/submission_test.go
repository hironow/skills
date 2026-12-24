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

// submittedRepo has a commit on main as change 1 in the queue. Change 2 has no submission.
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
type submissionFiles struct{ calls, approvals, comments, role, run, jobs, checkRuns, refs, trunkRuns string }

func newSubmittedRepo(t *testing.T, gh submissionGH, branchFormat string) submittedRepo {
	t.Helper()
	r := gh.repo(t, branchFormat)
	runGitOut(t, r.bare, "branch", "--move", "queue/x", r.branch)
	return r
}

// repo gives a test its own repository and its own fake gh.
func (gh submissionGH) repo(t *testing.T, branchFormat string) submittedRepo {
	t.Helper()
	dir := t.TempDir()
	file := func(name string) string { return filepath.Join(dir, name) }
	r := submittedRepo{queueLandRepo: gh.made.copy(t), submissionFiles: submissionFiles{
		calls: file("calls"), approvals: file("approvals"), comments: file("comments"), role: file("role"),
		run: file("run"), jobs: file("jobs"), checkRuns: file("check-runs"), refs: file("refs"), trunkRuns: file("trunk-runs"),
	}}
	// Linux refuses to start a program while another process still has it open for writing, so this is a link and not a copy.
	if err := os.Link(gh.bin, file(filepath.Base(gh.bin))); err != nil {
		t.Fatal(err)
	}
	r.branch = "queue/" + fmt.Sprintf(branchFormat, r.verified[:12])
	writeFile(t, r.calls, "", 0o600)
	writeFile(t, file("bodies"), "", 0o600)
	writeFile(t, r.approvals, "[]", 0o600)
	writeFile(t, r.comments, "[]", 0o600)
	writeFile(t, r.role, `"maintain"`, 0o600)
	writeFile(t, r.trunkRuns, "tbd-trunk.yaml deploy.yaml "+r.base, 0o600)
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
	if err := updateLine(made.dir, "queue/", func(l core.Line) core.Line {
		l, _, _ = l.Join("one", "", now)
		l, _, _ = l.Join("two", "", now)
		return l.Stack(1, core.Submission{SHA: made.verified, Base: made.base})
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
	"io"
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
	if strings.Contains(strings.Join(os.Args, " "), " --input - ") {
		f, _ := os.OpenFile(file("bodies"), os.O_APPEND|os.O_WRONLY, 0o600)
		_, _ = io.Copy(f, os.Stdin)
		_ = f.Close()
	}
	switch {
	case strings.Contains(endpoint, "/issues/2/comments?"):
		data, _ := os.ReadFile(file("approvals"))
		fmt.Print(string(data))
	case strings.HasSuffix(endpoint, "/issues/404/comments"):
		os.Exit(1)
	case strings.Contains(endpoint, "/issues/comments?"):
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
	case strings.Contains(endpoint, "/runs?head_sha="):
		path, query, _ := strings.Cut(endpoint, "/runs?head_sha=")
		sha, _, _ := strings.Cut(query, "&")
		started, err := os.ReadFile(file("trunk-runs"))
		if err != nil {
			os.Exit(1)
		}
		if strings.Contains(string(started), path[strings.LastIndex(path, "/")+1:]) && strings.Contains(string(started), sha) {
			fmt.Print("{\"workflow_runs\":[{\"id\":8}]}")
			return
		}
		fmt.Print("{\"workflow_runs\":[]}")
	case strings.HasSuffix(endpoint, "/dispatches"):
		if _, err := os.Stat(file("no-dispatch")); err == nil {
			os.Exit(1)
		}
	case strings.HasSuffix(endpoint, "/rerun-failed-jobs"):
		if remote, err := os.ReadFile(file("no-rerun")); err == nil {
			_ = exec.Command("git", "--git-dir", string(remote), "update-ref", "refs/tbd/line", "refs/tbd/meanwhile").Run()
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
	return l.Obey([]core.FreezeCommand{{ID: 1, Issue: 9, Verb: core.VerbFreeze}})
}

func (r submittedRepo) moveMain(t *testing.T) {
	t.Helper()
	runGitOut(t, r.bare, "update-ref", "refs/heads/main", r.other)
}

// bodies returns what the fake gh was given to post.
func (r submittedRepo) bodies(t *testing.T) string {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join(filepath.Dir(r.calls), "bodies"))
	if err != nil {
		t.Fatal(err)
	}
	return string(raw)
}

func (r submittedRepo) called(t *testing.T, endpoint string) bool {
	t.Helper()
	raw, err := os.ReadFile(r.calls)
	if err != nil {
		t.Fatal(err)
	}
	return strings.Contains(string(raw), endpoint)
}

// writeLineDuringThePush lets another writer win: the change lands on the remote while queue-land pushes.
func (r submittedRepo) writeLineDuringThePush(t *testing.T, change func(core.Line) core.Line) {
	t.Helper()
	before := r.remoteRef(t, core.LineRef)
	r.updateLine(t, change)
	after := r.remoteRef(t, core.LineRef)
	runGitOut(t, r.bare, "update-ref", core.LineRef, before)
	r.duringThePush(t, "[ -e won ] || git update-ref "+core.LineRef+" "+after+"\n: > won")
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

func TestAnApprovalThatCannotBeComparedIsNotIgnored(t *testing.T) {
	t.Parallel()
	gh := newSubmissionGH(t)
	unknown := strings.Repeat("1", 40)
	for _, tc := range []struct {
		name, approved, alsoQueued string
		wantRerun                  bool
	}{
		{name: "the approved commit cannot be read", approved: unknown},
		{name: "another queued commit cannot be read", alsoQueued: unknown, wantRerun: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			r := newSubmittedRepo(t, gh, "1-%s")
			approved := core.FirstNonEmpty(tc.approved, r.verified)
			if tc.alsoQueued != "" {
				writeFile(t, r.refs, fmt.Sprintf(`[{"ref":"refs/heads/queue/0-other","object":{"sha":%q}},{"ref":"refs/heads/%s","object":{"sha":%q}}]`, tc.alsoQueued, r.branch, r.verified), 0o600)
			}
			r.approveCommit(t, approved)
			r.setEvent(t, "issue_comment", fmt.Sprintf(`{"issue":{"number":2},"comment":{"id":1,"body":%q}}`, "/tbd "+"approve "+approved))
			code, out, errOut := r.tbd(t, "approve-requeue")
			if code != core.ExitViolation || !strings.Contains(errOut, "fetch "+unknown) || strings.Contains(out, "queue に無い") {
				t.Errorf("exit = %d, want %d, the reason, and no other one\nout=%s\nerr=%s", code, core.ExitViolation, out, errOut)
			}
			if got := r.called(t, "/rerun-failed-jobs"); got != tc.wantRerun {
				t.Errorf("the run started again = %v, want %v", got, tc.wantRerun)
			}
		})
	}
}
