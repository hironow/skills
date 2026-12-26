package main

import (
	"fmt"
	"os"
	"strings"
	"testing"

	"github.com/hironow/skills/trunk-based-development/assets/tbd/core"
)

func TestNobodyStartsTheRunOfACommitThatWasRestacked(t *testing.T) {
	t.Parallel()
	gh := newSubmissionGH(t)
	for name, tc := range map[string]struct {
		event string
		args  []string
		want  int
	}{
		"somebody approved it": {event: "issue_comment", args: []string{"approve-requeue"}, want: 1},
		"its run ended":        {event: "workflow_run", args: []string{"approve-requeue", "completed", "7", "1"}},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			r := newSubmittedRepo(t, gh, "1-%s")
			before := r.submittedBefore(t, "feat: verified #2")
			left := "queue/" + core.SubmissionName(1, before)
			runGitOut(t, r.dir, "push", "--quiet", "origin", before+":refs/heads/"+left)
			r.approveCommit(t, before)
			writeFile(t, r.run, fmt.Sprintf(`{"id":7,"status":"completed","conclusion":"failure","run_attempt":1,"head_sha":%q,"head_branch":%q}`, before, left), 0o600)
			writeFile(t, r.refs, fmt.Sprintf(`[{"ref":"refs/heads/%s","object":{"sha":%q}},{"ref":"refs/heads/%s","object":{"sha":%q}}]`, left, before, r.branch, r.verified), 0o600)
			r.setEvent(t, tc.event, fmt.Sprintf(`{"issue":{"number":2},"comment":{"id":1,"body":%q}}`, "/tbd "+"approve "+before))
			if code, out, errOut := r.tbd(t, tc.args...); code != core.ExitOK {
				t.Fatalf("exit = %d\nout=%s\nerr=%s", code, out, errOut)
			}
			raw, err := os.ReadFile(r.calls)
			if err != nil {
				t.Fatal(err)
			}
			if got := strings.Count(string(raw), "/rerun-failed-jobs"); got != tc.want {
				t.Errorf("%d runs started again, want %d\n%s", got, tc.want, raw)
			}
		})
	}
}
