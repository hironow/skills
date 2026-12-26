package main

import (
	"fmt"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/hironow/skills/trunk-based-development/assets/tbd/core"
)

const protectedChange = ".github/workflows/ci.yaml"

// put checks out a commit and puts others on it, as a rebase does. It returns the new head.
func (r revertRepo) put(t *testing.T, on string, commits ...string) string {
	t.Helper()
	runGitOut(t, r.dir, "checkout", "--quiet", "--detach", on)
	if len(commits) > 0 {
		runGitOut(t, r.dir, append([]string{"cherry-pick"}, commits...)...)
	}
	return headOf(t, r.dir)
}

func TestWhyAnApprovalDoesNotStick(t *testing.T) {
	t.Parallel()
	r := revertRepo{process: process{dir: initTestRepo(t)}}
	base := r.commit(t, protectedChange, "a\nb\nc\n", "chore: init #1")
	approved := r.commit(t, protectedChange, "a\nb\nc\nd\n", "ci: a step #2")
	r.revert(t, approved)
	landedAndReverted := r.put(t, "HEAD", approved)

	r.put(t, base)
	other := r.commit(t, "other.go", "x\n", "feat: other #3")
	rebased := r.put(t, other, approved)
	runGitOut(t, r.dir, "commit", "--amend", "-m", "ci: something else #2")
	reworded := r.put(t, "HEAD")

	r.put(t, base)
	sameFile := r.commit(t, protectedChange, "z\na\nb\nc\n", "ci: a first step #3")
	onSameFile := r.put(t, sameFile, approved)

	r.put(t, base)
	below := r.commit(t, "app.go", "x\n", "feat: below #2")
	stacked := r.put(t, below, approved)
	stackRebased := r.put(t, other, below, stacked)

	for _, tc := range []struct {
		name             string
		approved, wanted string
		sticks           bool
	}{
		{"rebased", approved, rebased, true},
		{"rebased with the commit below", stacked, stackRebased, true},
		{"put on one more commit of the same person", approved, stacked, true},
		{"without the commit below", stacked, rebased, false},
		{"another message", approved, reworded, false},
		{"the trunk changed the same file", approved, onSameFile, false},
		{"it landed and was reverted", approved, landedAndReverted, false},
	} {
		if why, err := whyApprovalDoesNotStick(r.dir, tc.approved, tc.wanted); err != nil || (why == "") != tc.sticks {
			t.Errorf("%s: %q, %v, want sticks %v", tc.name, why, err, tc.sticks)
		}
	}
}

var approvalGH = newFakeGH("approval", func(c ghCall) {
	switch endpoint := c.endpoint(); {
	case strings.Contains(endpoint, "/issues/2/comments?"):
		fmt.Print(c.read("comments"))
	case strings.Contains(endpoint, "/guest/permission"):
		fmt.Print(`{"role_name":"write"}`)
	case strings.Contains(endpoint, "/permission"):
		fmt.Print(`{"role_name":"maintain"}`)
	default:
		fmt.Print("[]")
	}
})

func TestQueueVerifyTakesAnApprovalOfTheSameContent(t *testing.T) {
	t.Parallel()
	ghDir := approvalGH.install(t)
	r := revertRepo{process: process{dir: initTestRepo(t)}}
	writeFile(t, filepath.Join(r.dir, ".tbd/config.yaml"), "schema_version: 1\ntrunk: main\nmode: queue\npolicy:\n  agent_logins: [agent]\n", 0o644)
	base := r.commit(t, protectedChange, "a\n", "chore: init #1")
	approved := r.commit(t, protectedChange, "a\nb\n", "ci: a step #2")
	r.put(t, base)
	trunk := r.commit(t, "other.go", "x\n", "feat: other #3")
	rebased := r.put(t, trunk, approved)
	runGitOut(t, r.dir, "push", "origin", trunk+":refs/heads/main", rebased+":refs/heads/queue/x", approved+":refs/heads/queue/asked")

	bare := runGitOut(t, r.dir, "remote", "get-url", "origin")
	job := process{dir: filepath.Join(t.TempDir(), "job"), env: map[string]string{
		"TBD_AGENT": "", "GITHUB_REPOSITORY": "owner/repo", "GITHUB_REF_NAME": "queue/x", "PATH": pathWith(ghDir),
	}}
	runGitOut(t, r.dir, "push", "origin", ":refs/heads/queue/asked")
	runGitOut(t, bare, "config", "uploadpack.allowAnySHA1InWant", "true")
	runGitOut(t, "", "clone", "--quiet", "--branch", "queue/x", "file://"+filepath.ToSlash(bare), job.dir)

	for _, tc := range []struct {
		name, person, app, sha string
		age                    time.Duration
		want                   int
	}{
		{"the approved commit is gone", "owner", "null", strings.Repeat("1", 40), time.Hour, core.ExitAwaiting},
		{"the person may not approve", "guest", "null", approved, time.Hour, core.ExitAwaiting},
		{"an account of the agents", "agent", "null", approved, time.Hour, core.ExitAwaiting},
		{"through a GitHub App", "owner", `{"id":1,"slug":"claude"}`, approved, time.Hour, core.ExitAwaiting},
		{"the approval is too old", "owner", "null", approved, 25 * time.Hour, core.ExitAwaiting},
		{"the same content", "owner", "null", approved, time.Hour, core.ExitOK},
	} {
		writeFile(t, filepath.Join(ghDir, "comments"), fmt.Sprintf(`[
			{"user":{"login":%[3]q,"type":"User"},"performed_via_github_app":%[4]s,"created_at":%[1]q,"updated_at":%[1]q,"body":"/tbd `+`approve %[2]s"}
		]`, time.Now().Add(-tc.age).UTC().Format(time.RFC3339), tc.sha, tc.person, tc.app), 0o600)
		if code, out := job.tbdOutput(t, "queue-verify"); code != tc.want {
			t.Errorf("%s: exit %d, want %d\n%s", tc.name, code, tc.want, out)
		}
	}
}
