package main

import (
	"fmt"
	"io"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/goccy/go-json"

	"github.com/hironow/skills/trunk-based-development/assets/tbd/core"
)

// submittedRepo has a commit on main as change 1 in the queue. Change 2 has no submission.
type submittedRepo struct {
	queueLandRepo
	submissionFiles
	branch string
	env    map[string]string
}

// submissionGH is a repository with a fake gh. Each case gets a copy of the repository.
type submissionGH struct{ made queueLandRepo }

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
	queueGH.installIn(t, dir)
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
		sharedSubmissionGH.submissionGH = gh
	})
	if sharedSubmissionGH.made.dir == "" {
		t.Fatal("another test could not make the repository")
	}
	return sharedSubmissionGH.submissionGH
}

var queueGH = newFakeGH("queue", func(c ghCall) {
	endpoint := c.endpoint()
	c.add("calls", endpoint+"\n")
	var body []byte
	if strings.Contains(strings.Join(c.args, " "), " --input - ") {
		body, _ = io.ReadAll(os.Stdin)
		c.add("bodies", string(body))
	}
	switch {
	case strings.Contains(endpoint, "/issues/2/comments?"):
		fmt.Print(c.read("approvals"))
	case strings.HasSuffix(endpoint, "/issues/404/comments"):
		os.Exit(1)
	case strings.Contains(endpoint, "/issues/comments?"):
		fmt.Print(c.read("comments"))
	case strings.Contains(endpoint, "/issues?"):
		if data, err := os.ReadFile(c.file("red")); err == nil {
			fmt.Print(string(data))
			return
		}
		fmt.Print("[]")
	case strings.Contains(endpoint, "/permission"):
		fmt.Printf(`{"role_name":%s}`, c.read("role"))
	case strings.Contains(endpoint, "/runs/7/attempts/") && strings.Contains(endpoint, "/jobs"):
		fmt.Print(c.read("jobs"))
	case strings.Contains(endpoint, "/check-runs?"):
		data, err := os.ReadFile(c.file("check-runs"))
		if err != nil {
			os.Exit(1)
		}
		if _, sha, _ := strings.Cut(path.Dir(endpoint), "/commits/"); c.has("checked") && !strings.Contains(c.read("checked"), sha) {
			data = []byte(`{"check_runs":[]}`)
		}
		fmt.Print(string(data))
	case strings.Contains(endpoint, "/matching-refs/"):
		fmt.Print(c.read("refs"))
	case strings.Contains(endpoint, "/tbd-queue.yaml/runs?"):
		fmt.Printf(`{"workflow_runs":[%s]}`, c.read("run"))
	case strings.Contains(endpoint, "/tbd-trunk.yaml/runs?per_page="):
		if c.has("no-results") {
			os.Exit(1)
		}
		var runs []string
		for _, result := range strings.Fields(c.read("results")) {
			sha, conclusion, _ := strings.Cut(result, "=")
			if !strings.Contains(endpoint, "status=") || strings.HasSuffix(endpoint, "status="+conclusion) {
				runs = append(runs, fmt.Sprintf(`{"head_sha":%q,"conclusion":%q}`, sha, conclusion))
			}
		}
		fmt.Printf(`{"workflow_runs":[%s]}`, strings.Join(runs, ","))
	case strings.Contains(endpoint, "/runs?head_sha="):
		path, query, _ := strings.Cut(endpoint, "/runs?head_sha=")
		sha, _, _ := strings.Cut(query, "&")
		started, err := os.ReadFile(c.file("trunk-runs"))
		if err != nil {
			os.Exit(1)
		}
		if strings.Contains(string(started), path[strings.LastIndex(path, "/")+1:]) && strings.Contains(string(started), sha) {
			fmt.Print(`{"workflow_runs":[{"id":8}]}`)
			return
		}
		fmt.Print(`{"workflow_runs":[]}`)
	case strings.Contains(endpoint, "/statuses/"):
		if c.has("no-status") {
			os.Exit(1)
		}
		var status struct{ State, Context string }
		if json.Unmarshal(body, &status) == nil && status.State == "success" && status.Context == core.VerifyCheckContext {
			c.add("statuses", path.Base(endpoint)+"\n")
		}
		if remote := c.read("line-moves"); remote != "" {
			_ = exec.Command("git", "--git-dir", remote, "update-ref", testLineRef, "refs/tbd/meanwhile").Run()
		}
		fmt.Print("{}")
	case strings.HasSuffix(endpoint, "/dispatches"):
		if c.has("no-dispatch") {
			os.Exit(1)
		}
	case strings.HasSuffix(endpoint, "/rerun-failed-jobs"):
		if remote, err := os.ReadFile(c.file("no-rerun")); err == nil {
			_ = exec.Command("git", "--git-dir", string(remote), "update-ref", "refs/heads/queue/line", "refs/tbd/meanwhile").Run()
			os.Exit(1)
		}
		fmt.Print("{}")
	case strings.Contains(endpoint, "/runs/7"):
		fmt.Print(c.read("run"))
		_ = os.Rename(c.file("next-run"), c.file("run"))
	default:
		fmt.Print("{}")
	}
})

func makeSubmissionGH(t *testing.T) submissionGH {
	t.Helper()
	made, now := newQueueLandRepo(t), time.Now().Unix()
	if err := updateLine(made.dir, "queue/", func(l core.Line) core.Line {
		l, _, _ = l.Join("one", "", nil, now)
		l, _, _ = l.Join("two", "", nil, now)
		return l.Stack(1, core.Submission{SHA: made.verified, Base: made.base})
	}); err != nil {
		t.Fatal(err)
	}
	return submissionGH{made: made}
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
	return headOf(t, r.dir)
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

// agentsUseOwner makes the account that writes the approvals and the commands one of the agents'.
func (r submittedRepo) agentsUseOwner(t *testing.T) {
	t.Helper()
	writeFile(t, filepath.Join(r.dir, ".tbd/config.yaml"), "schema_version: 1\npolicy:\n  agent_logins: [owner]\n", 0o644)
}

// throughAnApp makes the comments in a file of the fake gh those of an agent in the cloud: it writes as the person who started it.
func throughAnApp(t *testing.T, file string) {
	t.Helper()
	comments, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	writeFile(t, file, strings.ReplaceAll(string(comments), `"user":`, `"performed_via_github_app":{"id":1},"user":`), 0o600)
}

func freezeLine(l core.Line) core.Line {
	return l.Obey([]core.FreezeCommand{{ID: 1, Issue: 9, Verb: core.VerbFreeze}})
}

// requireSignatures gives main a commit after which signed commits are required.
func (r submittedRepo) requireSignatures(t *testing.T) {
	t.Helper()
	before := headOf(t, r.dir)
	runGitOut(t, r.dir, "checkout", "--quiet", "--detach", r.base)
	writeFile(t, filepath.Join(r.dir, configRelPath), signedCommits, 0o644)
	runGitOut(t, r.dir, "commit", "--quiet", "--all", "-m", "chore: sign commits #2")
	runGitOut(t, r.bare, "fetch", "--quiet", r.dir, "HEAD:refs/heads/main")
	runGitOut(t, r.dir, "checkout", "--quiet", "--detach", before)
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

// writeLineDuringThePush lets another writer win: the change lands on the remote while queue-land pushes. also is what else happens then.
func (r submittedRepo) writeLineDuringThePush(t *testing.T, change func(core.Line) core.Line, also ...string) {
	t.Helper()
	before := r.remoteRef(t, testLineRef)
	r.updateLine(t, change)
	after := r.remoteRef(t, testLineRef)
	runGitOut(t, r.bare, "update-ref", testLineRef, before)
	r.duringThePush(t, "[ -e won ] || { "+strings.Join(append(also, "git update-ref "+testLineRef+" "+after), " && ")+"; }\n: > won")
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
			if told := r.called(t, "/issues/2/comments\n"); told == tc.wantRerun {
				t.Errorf("who approved was told that nothing started = %v, want %v", told, !tc.wantRerun)
			}
		})
	}
}
