package main

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/hironow/skills/trunk-based-development/assets/tbd/core"
)

type landScenario struct {
	name      string
	gh        string // how the fake gh answers a job log request: "new", "old" or "gone"
	run       string // conclusion of the queue run
	jobs      string
	log       string
	keepRef   bool
	wantCode  int
	wantOut   []string
	wantErr   []string
	forbidden []string
}

const (
	rejectNoResult = `{"id":2,"name":"reject","conclusion":"success","steps":[{"name":"` + core.NoResultStepName + `","conclusion":"success"}]}`
	rejectDropped  = `{"id":2,"name":"reject","conclusion":"success","steps":[{"name":"` + core.NoResultStepName + `","conclusion":"skipped"}]}`
	failedBuild    = `{"id":1,"name":"queue-build","conclusion":"failure","steps":[]}`
)

func landJobs(jobs ...string) string { return `{"jobs":[` + strings.Join(jobs, ",") + `]}` }

func jobLogLines(lines ...string) string {
	var b strings.Builder
	b.WriteString("\xef\xbb\xbf")
	for _, l := range lines {
		b.WriteString("2026-12-22T09:00:00.1234567Z " + l + "\r\n")
	}
	return b.String()
}

func landFakeGH(t *testing.T, state, bare string) string {
	t.Helper()
	return buildFakeGH(t, fmt.Sprintf(`package main

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
)

const state, bare = %q, %q

func read(name string) string {
	data, _ := os.ReadFile(filepath.Join(state, name))
	return string(data)
}

func fail(msg string) {
	fmt.Fprintln(os.Stderr, msg)
	os.Exit(1)
}

func main() {
	endpoint := os.Args[len(os.Args)-1]
	allowEscapes := slices.Contains(os.Args, "--allow-escape-sequences")
	mode := read("gh")
	if allowEscapes && mode == "old" {
		fail("unknown flag: --allow-escape-sequences\n\nUsage:  gh api <endpoint> [flags]")
	}
	switch {
	case strings.Contains(endpoint, "/workflows/tbd-queue.yaml/runs"):
		fmt.Print("{\"workflow_runs\":[{\"id\":7}]}")
	case strings.HasSuffix(endpoint, "/actions/runs/7"):
		fmt.Printf("{\"id\":7,\"status\":\"completed\",\"conclusion\":%%q}", read("run"))
	case strings.Contains(endpoint, "/actions/runs/7/jobs"):
		if read("keep-ref") == "" {
			_ = os.RemoveAll(filepath.Join(bare, "refs", "heads", "queue"))
		}
		fmt.Print(read("jobs"))
	case strings.HasSuffix(endpoint, "/logs"):
		log := read("log")
		if mode == "gone" {
			fmt.Print("<Error><Code>BlobNotFound</Code></Error>")
			fail("gh: HTTP 404 token=xyz")
		}
		if mode == "new" && !allowEscapes && strings.Contains(log, "\x1b") {
			fail("the response contains terminal escape sequences; pass --allow-escape-sequences to output it anyway")
		}
		fmt.Print(log)
	default:
		fail("unexpected endpoint " + endpoint)
	}
}
`, state, bare))
}

func TestLandReadsTheQueueResult(t *testing.T) {
	repo := initTestRepo(t)
	bare := runGitOut(t, repo, "remote", "get-url", "origin")
	state := t.TempDir()
	writeFile(t, filepath.Join(repo, ".tbd/config.yaml"), "schema_version: 1\ntrunk: main\nmode: queue\n", 0o644)
	runGitOut(t, repo, "add", ".")
	runGitOut(t, repo, "commit", "-m", "chore: init #1")
	runGitOut(t, repo, "push", "-u", "origin", "main")
	runGitOut(t, repo, "commit", "--allow-empty", "-m", "feat: x #2")

	t.Setenv("PATH", landFakeGH(t, state, bare)+string(os.PathListSeparator)+os.Getenv("PATH"))
	t.Setenv("GITHUB_REPOSITORY", "owner/repo")
	t.Setenv("TBD_POLL_SECONDS", "0")
	withCWD(t, repo)

	command := "\x1b[36;1mbash .tbd/bin/tbd queue-verify\x1b[0m"
	awaitingLog := jobLogLines(command, "TBD-AWAITING-APPROVAL: x", "TBD-NEEDS-APPROVAL abc123 2", "\x1b[31m✗ abc123: sensitive path\x1b[0m")
	staleLog := jobLogLines(command, "TBD-STALE: x")
	rejectedLog := jobLogLines(command, "--- FAIL: TestExample", "##[error]Process completed with exit code 1.") + jobLogLines(strings.Split(strings.Repeat("cleanup\n", 60), "\n")...)
	lostLog := jobLogLines(command, "\x1b]0;title\x07half a line")

	for _, tc := range []landScenario{
		{name: "awaiting, new gh", gh: "new", run: "failure", jobs: landJobs(failedBuild, rejectDropped), log: awaitingLog, keepRef: true, wantCode: core.ExitAwaiting, wantOut: []string{"TBD-NEEDS-APPROVAL abc123 2", "人の承認待ち"}, wantErr: []string{"✗ abc123: sensitive path"}},
		{name: "awaiting, old gh", gh: "old", run: "failure", jobs: landJobs(failedBuild, rejectDropped), log: awaitingLog, keepRef: true, wantCode: core.ExitAwaiting, wantOut: []string{"TBD-NEEDS-APPROVAL abc123 2"}},
		{name: "overtaken by the trunk", gh: "new", run: "failure", jobs: landJobs(failedBuild), log: staleLog, keepRef: true, wantCode: core.ExitViolation, wantOut: []string{"（1/3）", "（3/3）"}, wantErr: []string{"3 回続けて"}},
		{name: "rejected", gh: "new", run: "failure", jobs: landJobs(failedBuild, rejectDropped), log: rejectedLog, wantCode: core.ExitViolation, wantErr: []string{"--- FAIL: TestExample", "queue で不合格"}, forbidden: []string{"cleanup"}},
		{name: "no result", gh: "new", run: "failure", jobs: landJobs(failedBuild, rejectNoResult), log: lostLog, keepRef: true, wantCode: core.ExitNoResult, wantOut: []string{"TBD-NO-RESULT 7"}},
		{name: "no result, log of the lost runner is gone", gh: "gone", run: "failure", jobs: landJobs(failedBuild, rejectNoResult), keepRef: true, wantCode: core.ExitNoResult, wantOut: []string{"TBD-NO-RESULT 7"}},
		{name: "cancelled before a job started", gh: "gone", run: "cancelled", jobs: landJobs(`{"id":1,"name":"queue-build","conclusion":"cancelled"}`), keepRef: true, wantCode: core.ExitNoResult, wantOut: []string{"TBD-NO-RESULT 7"}},
		{name: "unreadable log, still queued", gh: "gone", run: "failure", jobs: landJobs(failedBuild), keepRef: true, wantCode: core.ExitConfigError, wantErr: []string{"queue-build", "HTTP 404", "gh run view 7"}, forbidden: []string{"TBD-NO-RESULT", "不合格ではない"}},
		{name: "unreadable log, no longer queued", gh: "gone", run: "failure", jobs: landJobs(failedBuild, rejectDropped), wantCode: core.ExitConfigError, wantErr: []string{"HTTP 404", "gh run view 7"}, forbidden: []string{"queue で不合格"}},
		{name: "unreadable job list", gh: "new", run: "failure", jobs: "not json", keepRef: true, wantCode: core.ExitConfigError, wantErr: []string{"gh run view 7"}, forbidden: []string{"TBD-NO-RESULT"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			keepRef := ""
			if tc.keepRef {
				keepRef = "1"
			}
			for name, content := range map[string]string{"gh": tc.gh, "run": tc.run, "jobs": tc.jobs, "log": tc.log, "keep-ref": keepRef} {
				writeFile(t, filepath.Join(state, name), content, 0o644)
			}
			var out, errBuf bytes.Buffer
			code := run([]string{"land"}, nil, &out, &errBuf)
			if code != tc.wantCode {
				t.Fatalf("exit = %d, want %d\nout=%s\nerr=%s", code, tc.wantCode, out.String(), errBuf.String())
			}
			for _, w := range tc.wantOut {
				if !strings.Contains(out.String(), w) {
					t.Errorf("stdout lacks %q:\n%s", w, out.String())
				}
			}
			for _, w := range tc.wantErr {
				if !strings.Contains(errBuf.String(), w) {
					t.Errorf("stderr lacks %q:\n%s", w, errBuf.String())
				}
			}
			all := out.String() + errBuf.String()
			for _, f := range append(tc.forbidden, "\x1b", "\r", "token=xyz") {
				if strings.Contains(all, f) {
					t.Errorf("output contains %q:\n%s", f, all)
				}
			}
		})
	}
}
