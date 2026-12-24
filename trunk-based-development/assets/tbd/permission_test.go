package main

import (
	"fmt"
	"io"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/hironow/skills/trunk-based-development/assets/tbd/core"
)

func TestAnApprovalWithoutTheWholeSHAIsAnswered(t *testing.T) {
	t.Parallel()
	r := newSubmittedRepo(t, newSubmissionGH(t), "1-%s")
	r.approve(t)
	for _, tc := range []struct {
		sha        string
		wantAnswer bool
	}{{r.verified[:39], true}, {r.verified, false}} {
		writeFile(t, r.calls, "", 0o600)
		r.setEvent(t, "issue_comment", fmt.Sprintf(`{"issue":{"number":9},"comment":{"id":1,"body":%q}}`, strings.Join([]string{"/tbd", "approve", tc.sha}, " ")))
		if code, out, errOut := r.tbd(t, "approve-requeue"); code != 0 {
			t.Fatalf("%s: exit = %d\nout=%s\nerr=%s", tc.sha, code, out, errOut)
		}
		if got := r.called(t, "/issues/9/comments"); got != tc.wantAnswer {
			t.Errorf("%s: answered on the issue = %v, want %v", tc.sha, got, tc.wantAnswer)
		}
		if got := r.called(t, "/actions/workflows/tbd-queue.yaml/runs"); got == tc.wantAnswer {
			t.Errorf("%s: looked for the run = %v", tc.sha, got)
		}
	}
}

func TestTheApprovalIsRequestedOnce(t *testing.T) {
	t.Parallel()
	r := newSubmittedRepo(t, newSubmissionGH(t), "1-%s")
	r.env["APPROVE"] = r.verified + " 2"
	request := core.BuildApprovalPlans(r.env["APPROVE"], "")[0].Request("commit", r.branch, "run")
	for _, tc := range []struct {
		name, comments string
		wantPost       bool
		wantCode       int
	}{
		{"nobody asked", "[]", true, core.ExitOK},
		{"asked before", fmt.Sprintf(`[{"user":{"login":"github-actions[bot]","type":"Bot"},"created_at":%[1]q,"updated_at":%[1]q,"body":%[2]q}]`, time.Now().UTC().Format(time.RFC3339), request), false, core.ExitOK},
		{"nobody can tell", "not json", false, core.ExitViolation},
	} {
		writeFile(t, r.calls, "", 0o600)
		writeFile(t, r.approvals, tc.comments, 0o600)
		code, out, errOut := r.tbd(t, "ask-approval")
		if got := r.called(t, "/issues/2/comments\n"); got != tc.wantPost || code != tc.wantCode {
			t.Errorf("%s: posted %v, exit %d, want %v and %d\nout=%s\nerr=%s", tc.name, got, code, tc.wantPost, tc.wantCode, out, errOut)
		}
	}
}

func TestTheApprovalIsRequestedWhereItCanBe(t *testing.T) {
	t.Parallel()
	gh := newSubmissionGH(t)
	for _, tc := range []struct {
		name, approve string
		wantPost      bool
		wantCode      int
	}{
		{"one number takes no comment", "%[1]s 404 2", true, core.ExitOK},
		{"no number takes a comment", "%[1]s 404", false, core.ExitViolation},
		{"no number of another commit takes a comment", strings.Repeat("0", 40) + " 404\n%[1]s 2", true, core.ExitViolation},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			r := newSubmittedRepo(t, gh, "1-%s")
			r.env["APPROVE"] = fmt.Sprintf(tc.approve, r.verified)
			code, out, errOut := r.tbd(t, "ask-approval")
			if got := r.called(t, "/issues/2/comments\n"); got != tc.wantPost || code != tc.wantCode {
				t.Errorf("posted %v, exit %d, want %v and %d\nout=%s\nerr=%s", got, code, tc.wantPost, tc.wantCode, out, errOut)
			}
			if !strings.Contains(errOut, "#404") {
				t.Errorf("does not say which number takes no comment: %s", errOut)
			}
		})
	}
}

func TestAdminsAndMaintainersMayApprove(t *testing.T) {
	t.Parallel()
	const sha = "0123456789abcdef0123456789abcdef01234567"
	permission := filepath.Join(t.TempDir(), "permission")
	comment := fmt.Sprintf(`[{"user":{"login":"someone","type":"User"},"created_at":%[1]q,"updated_at":%[1]q,"body":%[2]q}]`, time.Now().UTC().Format(time.RFC3339), strings.Join([]string{"/tbd", "approve", sha}, " "))
	gh := newGHClient()
	gh.bin = filepath.Join(buildFakeGH(t, fmt.Sprintf(`package main

import (
	"fmt"
	"os"
	"strings"
)

func main() {
	if strings.Contains(os.Args[len(os.Args)-1], "/issues/7/") {
		os.Exit(1)
	}
	if strings.HasSuffix(os.Args[len(os.Args)-1], "/permission") {
		data, _ := os.ReadFile(%q)
		fmt.Print(string(data))
		return
	}
	fmt.Print(%q)
}
`, permission, comment)), "gh")
	for _, tc := range []struct {
		permission, role string
		want             bool
	}{
		{"admin", "admin", true},
		{"write", "maintain", true},
		{"write", "write", false},
		{"read", "triage", false},
	} {
		writeFile(t, permission, fmt.Sprintf(`{"permission":%q,"role_name":%q}`, tc.permission, tc.role), 0o600)
		who := approverOf(t.TempDir(), gh, "owner/repo", sha, []int{7, 1}, "", nil, io.Discard)
		if (who != "") != tc.want {
			t.Errorf("%s: approved by %q, want %v", tc.role, who, tc.want)
		}
	}
}
