package main

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/hironow/skills/trunk-based-development/assets/tbd/core"
)

type landScenario struct {
	name      string
	gh        string // how the fake gh answers a job log request: "new", "old" or "gone"
	run       string // conclusion of the queue run
	jobs      string
	log       string
	result    core.Result // what the line says, or empty when the change left it
	wantCode  int
	wantOut   []string
	wantErr   []string
	forbidden []string
}

const (
	rejectDropped       = `{"id":2,"name":"reject","conclusion":"success","steps":[{"name":"` + core.NoResultStepName + `","conclusion":"skipped"},{"name":"` + core.AskStepName + `","conclusion":"skipped"}]}`
	rejectAsked         = `{"id":2,"name":"reject","conclusion":"success","steps":[{"name":"` + core.NoResultStepName + `","conclusion":"skipped"},{"name":"` + core.AskStepName + `","conclusion":"success"}]}`
	rejectWaits         = `{"id":2,"name":"reject","conclusion":"success","steps":[{"name":"` + core.NoResultStepName + `","conclusion":"skipped"},{"name":"` + core.AskStepName + `","conclusion":"skipped"},{"name":"` + core.WaitStepName + `","conclusion":"success"}]}`
	rejectAskedNoResult = `{"id":2,"name":"reject","conclusion":"success","steps":[{"name":"` + core.NoResultStepName + `","conclusion":"success"},{"name":"` + core.AskStepName + `","conclusion":"success"}]}`
	landRefused         = `{"id":3,"name":"land","conclusion":"failure","steps":[{"name":"` + core.FreezeStepName + `","conclusion":"success"}]}`
	failedBuild         = `{"id":1,"name":"queue-build","conclusion":"failure","steps":[]}`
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

func landFakeGH(t *testing.T, state string) string {
	t.Helper()
	return buildFakeGH(t, fmt.Sprintf(`package main

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
)

const state = %q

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
		if read("run") == "" {
			fail("gh: HTTP 502")
		}
		fmt.Print("{\"workflow_runs\":[{\"id\":7}]}")
	case strings.HasSuffix(endpoint, "/actions/runs/7"):
		fmt.Printf("{\"id\":7,\"run_attempt\":1,\"status\":\"completed\",\"conclusion\":%%q}", read("run"))
	case strings.Contains(endpoint, "/actions/runs/7/attempts/1/jobs"):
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
`, state))
}

func TestTheTerminalReadsTheLogsOfTheRun(t *testing.T) {
	t.Parallel()
	r := newTrainRepo(t, newSubmissionGH(t), "")
	state := t.TempDir()
	client := newGHClient()
	client.bin = filepath.Join(landFakeGH(t, state), filepath.Base(r.gh.bin))
	sub := core.LineChange{Number: 1, SHA: r.shas[0]}

	command := "\x1b[36;1mbash .tbd/bin/tbd queue-verify\x1b[0m"
	awaitingLog := jobLogLines(command, "TBD-AWAITING-APPROVAL: x", "TBD-NEEDS-APPROVAL abc123 2", "\x1b[31m✗ abc123: sensitive path\x1b[0m")
	rejectedLog := jobLogLines(command, "--- FAIL: TestExample", "##[error]Process completed with exit code 1.") + jobLogLines(strings.Split(strings.Repeat("cleanup\n", 60), "\n")...)

	for _, tc := range []landScenario{
		{name: "awaiting, new gh", gh: "new", run: "failure", jobs: landJobs(failedBuild, rejectAsked), log: awaitingLog, result: core.ResultAsked, wantCode: core.ExitAwaiting, wantOut: []string{"TBD-NEEDS-APPROVAL abc123 2", "人の承認待ち"}, wantErr: []string{"✗ abc123: sensitive path"}, forbidden: []string{"gh run rerun"}},
		{name: "awaiting, another part gave no result", gh: "new", run: "failure", jobs: landJobs(failedBuild, rejectAskedNoResult), log: awaitingLog, result: core.ResultAsked, wantCode: core.ExitAwaiting, wantOut: []string{"人の承認待ち", "gh run rerun 7 --failed"}},
		{name: "no result", gh: "new", run: "failure", jobs: landJobs(failedBuild), log: rejectedLog, result: core.ResultNone, wantCode: core.ExitNoResult, wantOut: []string{"TBD-NO-RESULT 7"}, wantErr: []string{"--- FAIL: TestExample"}},
		{name: "awaiting, old gh", gh: "old", run: "failure", jobs: landJobs(failedBuild, rejectAsked), log: awaitingLog, result: core.ResultAsked, wantCode: core.ExitAwaiting, wantOut: []string{"TBD-NEEDS-APPROVAL abc123 2"}},
		{name: "rejected, the reject job is on the second page", gh: "new", run: "failure", jobs: landJobs(failedBuild) + landJobs(rejectDropped), log: rejectedLog, wantCode: core.ExitViolation, wantErr: []string{"--- FAIL: TestExample", "queue で不合格"}, forbidden: []string{"cleanup"}},
		{name: "cancelled before a job started", gh: "gone", run: "cancelled", jobs: landJobs(`{"id":1,"name":"queue-build\\u001b[2J","conclusion":"cancelled"}`), result: core.ResultNone, wantCode: core.ExitNoResult, wantOut: []string{"TBD-NO-RESULT 7"}},
		{name: "awaiting, unreadable run", result: core.ResultAsked, wantCode: core.ExitAwaiting, wantOut: []string{"人の承認待ち"}, wantErr: []string{"run を読めない"}, forbidden: []string{"gh run rerun"}},
		{name: "no result, unreadable run", result: core.ResultNone, wantCode: core.ExitConfigError, wantErr: []string{"run を読めない", "queue に残してある"}, forbidden: []string{"実行が見つからない", "TBD-NO-RESULT"}},
		{name: "unreadable log", gh: "gone", run: "failure", jobs: landJobs(failedBuild, rejectDropped), wantCode: core.ExitViolation, wantErr: []string{"queue-build", "HTTP 404", "queue で不合格"}, forbidden: []string{"TBD-NO-RESULT"}},
		{name: "unreadable job list", gh: "new", run: "failure", jobs: "not json", wantCode: core.ExitConfigError, wantErr: []string{"gh run view 7"}, forbidden: []string{"TBD-NO-RESULT"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			for name, content := range map[string]string{"gh": tc.gh, "run": tc.run, "jobs": tc.jobs, "log": tc.log} {
				writeFile(t, filepath.Join(state, name), content, 0o644)
			}
			outBuf, errBuf := &lockedBuffer{}, &lockedBuffer{}
			l := terminal{root: r.dir, slug: r.slug, cfg: r.cfg, gh: client, stdout: outBuf, stderr: errBuf}
			sub.Result = tc.result
			var code int
			if tc.result == "" {
				code = l.explainGone(change{head: sub.SHA}, sub)
			} else {
				code = l.explainWait(sub)
			}
			out, errOut := outBuf.String(), errBuf.String()
			if code != tc.wantCode {
				t.Fatalf("exit = %d, want %d\nout=%s\nerr=%s", code, tc.wantCode, out, errOut)
			}
			for _, w := range tc.wantOut {
				if !strings.Contains(out, w) {
					t.Errorf("stdout lacks %q:\n%s", w, out)
				}
			}
			for _, w := range tc.wantErr {
				if !strings.Contains(errOut, w) {
					t.Errorf("stderr lacks %q:\n%s", w, errOut)
				}
			}
			all := out + errOut
			for _, f := range append(tc.forbidden, "\x1b", "\r", "token=xyz") {
				if strings.Contains(all, f) {
					t.Errorf("output contains %q:\n%s", f, all)
				}
			}
		})
	}
}

func repoToLand(t *testing.T, prePushHook string) string {
	t.Helper()
	repo := initTestRepo(t)
	writeFile(t, filepath.Join(repo, ".tbd/config.yaml"), "schema_version: 1\ntrunk: main\nmode: queue\n", 0o644)
	runGitOut(t, repo, "add", ".")
	runGitOut(t, repo, "commit", "-m", "chore: init #1")
	runGitOut(t, repo, "push", "-u", "origin", "main")
	runGitOut(t, repo, "commit", "--allow-empty", "-m", "feat: x #2")
	writeFile(t, filepath.Join(repo, ".git/hooks/pre-push"), "#!/bin/sh\nread -r _ _ ref _\n[ \"$ref\" != "+core.LineRef+" ] || exit 0\n"+prePushHook, 0o755)
	return repo
}

func TestLandShowsWhyTheLocalBuildFailed(t *testing.T) {
	t.Parallel()
	r := newSubmittedRepo(t, newSubmissionGH(t), "1-%s")
	config := "schema_version: 1\ntrunk: main\nmode: queue\nbuild:\n  local_cmd: \"echo '--- FAIL: TestExample'; echo 'build stopped' >&2; exit 1\"\n"
	writeFile(t, filepath.Join(r.dir, ".tbd/config.yaml"), config, 0o644)
	runGitOut(t, r.dir, "commit", "--quiet", "-am", "test: a build that fails #2")
	code, _, errOut := r.tbd(t, "land", "--no-wait")
	if code != core.ExitViolation {
		t.Fatalf("exit = %d, want %d\n%s", code, core.ExitViolation, errOut)
	}
	for _, w := range []string{"--- FAIL: TestExample", "build stopped", "queue に出さなかった"} {
		if !strings.Contains(errOut, w) {
			t.Errorf("stderr lacks %q:\n%s", w, errOut)
		}
	}
}

// waitForRelease keeps a hook's process alive, holding git's output open, until the test writes the release file.
const waitForRelease = `n=0; while [ ! -e release ] && [ "$n" -lt 1200 ]; do sleep 0.1; n=$((n+1)); done; : > finished`

func releaseHook(t *testing.T, repo string) {
	t.Helper()
	writeFile(t, filepath.Join(repo, "release"), "", 0o644)
	waitForFile(t, filepath.Join(repo, "finished"))
}

func waitForFile(t *testing.T, path string) {
	t.Helper()
	for range 600 {
		if _, err := os.Stat(path); err == nil {
			return
		}
		time.Sleep(100 * time.Millisecond)
	}
	t.Errorf("%s did not appear", filepath.Base(path))
}

func TestPushQueueRefStopsWhileTheHookRuns(t *testing.T) {
	t.Parallel()
	repo := repoToLand(t, "echo 'compiling'\n: > started\n"+waitForRelease+"\n")
	ctx, cancel := context.WithCancel(context.Background())
	go func() {
		waitForFile(t, filepath.Join(repo, "started"))
		cancel()
	}()
	out, err := gitPushQueueRef(ctx, repo, "queue/x")
	if _, statErr := os.Stat(filepath.Join(repo, "finished")); statErr == nil {
		t.Error("the push waited for the hook to end")
	}
	releaseHook(t, repo)
	if !errors.Is(err, context.Canceled) || !strings.Contains(out, "compiling") {
		t.Fatalf("got err=%v out=%q, want the context's error and the hook's output", err, out)
	}
}

func TestReportFailedPush(t *testing.T) {
	var errBuf bytes.Buffer
	reportFailedPush("\x1b[2Jcompiling\n", context.DeadlineExceeded, &errBuf)
	for _, w := range []string{"compiling\n", "時間切れ", queuePushTimeout.String()} {
		if !strings.Contains(errBuf.String(), w) {
			t.Errorf("stderr lacks %q:\n%s", w, errBuf.String())
		}
	}
	if strings.Contains(errBuf.String(), "\x1b") {
		t.Errorf("stderr holds a control sequence: %q", errBuf.String())
	}
}

func TestTailBufferKeepsTheEnd(t *testing.T) {
	b := &tailBuffer{limit: 4}
	for _, w := range []string{"ab", "cdefghijkl", "m", "n"} {
		if n, err := b.Write([]byte(w)); n != len(w) || err != nil {
			t.Fatalf("Write(%q) = (%d, %v)", w, n, err)
		}
	}
	if got := b.String(); got != "klmn" {
		t.Errorf("kept %q, want klmn", got)
	}
}

func TestPushQueueRefIgnoresAProcessTheHookLeftBehind(t *testing.T) {
	t.Parallel()
	repo := repoToLand(t, "("+waitForRelease+") &\nexit 0\n")
	_, err := gitPushQueueRef(context.Background(), repo, "queue/x")
	releaseHook(t, repo)
	if err != nil {
		t.Fatalf("push failed: %v", err)
	}
	if got := runGitOut(t, repo, "ls-remote", "origin", "refs/heads/queue/x"); got == "" {
		t.Fatal("the queue ref was not pushed")
	}
}
