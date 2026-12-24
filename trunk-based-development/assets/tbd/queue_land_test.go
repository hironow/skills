package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/hironow/skills/trunk-based-development/assets/tbd/core"
)

type queueLandRepo struct {
	dir, bare             string
	base, verified, other string
}

// newQueueLandRepo has a verified commit in queue/x and another commit on the same base that can overtake it.
func newQueueLandRepo(t *testing.T) queueLandRepo {
	t.Helper()
	r := queueLandRepo{dir: initTestRepo(t)}
	r.bare = runGitOut(t, r.dir, "remote", "get-url", "origin")
	writeFile(t, filepath.Join(r.dir, ".tbd/config.yaml"), "schema_version: 1\ntrunk: main\nmode: queue\npostland_workflows: [deploy.yaml]\n", 0o644)
	runGitOut(t, r.dir, "add", ".")
	runGitOut(t, r.dir, "commit", "-m", "chore: init #1")
	r.base = runGitOut(t, r.dir, "rev-parse", "HEAD")
	runGitOut(t, r.dir, "commit", "--allow-empty", "-m", "feat: other #3")
	r.other = runGitOut(t, r.dir, "rev-parse", "HEAD")
	runGitOut(t, r.dir, "reset", "--hard", r.base)
	runGitOut(t, r.dir, "commit", "--allow-empty", "-m", "feat: verified #2")
	r.verified = runGitOut(t, r.dir, "rev-parse", "HEAD")
	runGitOut(t, r.dir, "push", "origin", r.base+":refs/heads/main", r.other+":refs/heads/queue/other", r.verified+":refs/heads/queue/x")
	return r
}

// copy gives a test its own repository in less time than the git commands that make one.
func (r queueLandRepo) copy(t *testing.T) queueLandRepo {
	t.Helper()
	return r.copyTo(t, filepath.Join(t.TempDir(), "work"), filepath.Join(t.TempDir(), "remote.git"))
}

func (r queueLandRepo) copyTo(t *testing.T, dir, bare string) queueLandRepo {
	t.Helper()
	for from, to := range map[string]string{r.dir: dir, r.bare: bare} {
		if err := os.CopyFS(to, os.DirFS(from)); err != nil {
			t.Fatal(err)
		}
	}
	runGitOut(t, dir, "remote", "set-url", "origin", bare)
	r.dir, r.bare = dir, bare
	return r
}

func (r queueLandRepo) remoteRef(t *testing.T, ref string) string {
	t.Helper()
	return runGitOut(t, r.bare, "for-each-ref", "--format=%(objectname)", ref)
}

// duringThePush runs a script when the remote has the commits of a push and has not moved a ref yet. git forbids a hook to
// write refs at that moment, and knows a hook by GIT_QUARANTINE_PATH.
func (r queueLandRepo) duringThePush(t *testing.T, script string) {
	t.Helper()
	writeFile(t, filepath.Join(r.bare, "hooks/pre-receive"), "#!/bin/sh\nunset GIT_QUARANTINE_PATH\n"+script+"\nexit 0\n", 0o755)
}

func TestQueueLand(t *testing.T) {
	t.Parallel()
	calls := filepath.Join(t.TempDir(), "calls")
	fakeGH := buildFakeGH(t, fmt.Sprintf(`package main

import (
	"fmt"
	"os"
	"strings"
)

func main() {
	if strings.Contains(os.Args[len(os.Args)-1], "/issues/comments?") {
		fmt.Print("[]")
		return
	}
	f, _ := os.OpenFile(%q, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
	_, _ = fmt.Fprintln(f, os.Args[len(os.Args)-1])
	_ = f.Close()
	fmt.Print("{}")
}
`, calls))

	refuse := func(reason string) func(*testing.T, queueLandRepo) {
		return func(t *testing.T, r queueLandRepo) {
			writeFile(t, filepath.Join(r.bare, "hooks/update"), "#!/bin/sh\n[ \"$1\" != refs/heads/main ] || { echo '"+reason+"' >&2; exit 1; }\n", 0o755)
		}
	}
	made := newQueueLandRepo(t)
	for _, tc := range []struct {
		name       string
		arrange    func(*testing.T, queueLandRepo)
		wantCode   int
		wantMain   func(queueLandRepo) string
		wantQueued bool
		wantOut    string
		wantErr    string
		wantCalls  []string
	}{
		{
			name:      "the trunk did not move",
			wantCode:  core.ExitOK,
			wantMain:  func(r queueLandRepo) string { return r.verified },
			wantOut:   "trunk に反映した",
			wantCalls: []string{"tbd-trunk.yaml/dispatches", "deploy.yaml/dispatches"},
		},
		{
			name: "the trunk moved before the push",
			arrange: func(t *testing.T, r queueLandRepo) {
				runGitOut(t, r.bare, "update-ref", "refs/heads/main", r.other)
			},
			wantCode: core.ExitViolation,
			wantMain: func(r queueLandRepo) string { return r.other },
			wantOut:  "TBD-STALE:",
		},
		{
			name: "the job runs again after it landed",
			arrange: func(t *testing.T, r queueLandRepo) {
				runGitOut(t, r.bare, "update-ref", "refs/heads/main", r.verified)
			},
			wantCode:  core.ExitOK,
			wantMain:  func(r queueLandRepo) string { return r.verified },
			wantOut:   "trunk に反映した",
			wantCalls: []string{"tbd-trunk.yaml/dispatches", "deploy.yaml/dispatches"},
		},
		{
			name: "the trunk moves during the push",
			arrange: func(t *testing.T, r queueLandRepo) {
				r.duringThePush(t, "git update-ref refs/heads/main "+r.other)
			},
			wantCode: core.ExitViolation,
			wantMain: func(r queueLandRepo) string { return r.other },
			wantOut:  "TBD-STALE:",
		},
		{
			name:       "the commit has no result of the required check",
			arrange:    refuse(`Required status check "tbd-verify" is expected.`),
			wantCode:   core.ExitViolation,
			wantMain:   func(r queueLandRepo) string { return r.base },
			wantQueued: true,
			wantErr:    "失敗した実行を re-run する",
		},
		{
			name:       "another rule refuses the commit",
			arrange:    refuse("push rule"),
			wantCode:   core.ExitViolation,
			wantMain:   func(r queueLandRepo) string { return r.base },
			wantQueued: true,
			wantErr:    "管理者が確認して",
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := made.copy(t)
			if tc.arrange != nil {
				tc.arrange(t, r)
			}
			writeFile(t, calls, "", 0o600)
			p := process{dir: r.dir, env: map[string]string{
				"PATH": pathWith(fakeGH), "GITHUB_REPOSITORY": "owner/repo", "GITHUB_REF_NAME": "queue/x", "LAND_SHA": r.verified,
			}}
			code, out, errOut := p.tbd(t, "queue-land")
			if code != tc.wantCode {
				t.Fatalf("exit = %d, want %d\nout=%s\nerr=%s", code, tc.wantCode, out, errOut)
			}
			if got, want := r.remoteRef(t, "refs/heads/main"), tc.wantMain(r); got != want {
				t.Errorf("main = %s, want %s", got, want)
			}
			if queued := r.remoteRef(t, "refs/heads/queue/x") != ""; queued != tc.wantQueued {
				t.Errorf("queue entry kept = %v, want %v", queued, tc.wantQueued)
			}
			if !strings.Contains(out, tc.wantOut) || !strings.Contains(errOut, tc.wantErr) {
				t.Errorf("out=%q err=%q, want %q and %q", out, errOut, tc.wantOut, tc.wantErr)
			}
			raw, err := os.ReadFile(calls)
			if err != nil {
				t.Fatal(err)
			}
			got := strings.Fields(string(raw))
			if len(got) != len(tc.wantCalls) {
				t.Fatalf("GitHub calls = %q, want %q", got, tc.wantCalls)
			}
			for i, w := range tc.wantCalls {
				if !strings.HasSuffix(got[i], w) {
					t.Errorf("GitHub call %d = %q, want %q", i, got[i], w)
				}
			}
		})
	}
}
