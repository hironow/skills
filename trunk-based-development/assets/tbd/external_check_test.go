package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/hironow/skills/trunk-based-development/assets/tbd/core"
)

const externalCheckConfig = "schema_version: 1\ntrunk: main\nmode: queue\nexternal_check:\n  app_id: 99\n  name: ci\n"

func checkRun(status, conclusion string) string {
	return fmt.Sprintf(`{"check_runs":[{"id":5,"status":%q,"conclusion":%q,"app":{"id":99}}]}`, status, conclusion)
}

func TestQueueVerifyReadsTheExternalCheckOnce(t *testing.T) {
	repo := initTestRepo(t)
	writeFile(t, filepath.Join(repo, ".tbd/config.yaml"), externalCheckConfig, 0o644)
	runGitOut(t, repo, "add", ".")
	runGitOut(t, repo, "commit", "-m", "chore: init (Refs #1)")
	runGitOut(t, repo, "push", "-u", "origin", "main")
	withCWD(t, repo)
	t.Setenv("TBD_AGENT", "")
	t.Setenv("GITHUB_REPOSITORY", "owner/repo")
	answer := filepath.Join(t.TempDir(), "check-runs")
	t.Setenv("PATH", buildFakeGH(t, fmt.Sprintf(`package main

import (
	"fmt"
	"os"
	"strings"
)

func main() {
	if !strings.Contains(strings.Join(os.Args, " "), "/check-runs?") {
		fmt.Print("[]")
		return
	}
	data, err := os.ReadFile(%q)
	if err != nil {
		os.Exit(1)
	}
	fmt.Print(string(data))
}
`, answer))+string(os.PathListSeparator)+os.Getenv("PATH"))

	const notThere = `{"check_runs":[]}`
	const code, protected, broken = "feat: a (Refs #1)", ".github/workflows/ci.yaml", "feat: no issue"
	for _, tc := range []struct {
		name, answer, path, message string
		wantCode                    int
		wantOutput                  string
	}{
		{"not there", notThere, "app.go", code, core.ExitNoResult, "waiting=true\n"},
		{"running", checkRun("in_progress", ""), "app.go", code, core.ExitNoResult, "waiting=true\n"},
		{"passed", checkRun("completed", "success"), "app.go", code, core.ExitOK, ""},
		{"passed, and a person has to approve", checkRun("completed", "success"), protected, code, core.ExitAwaiting, "awaiting=true\njudged=true\n"},
		{"not there, and a person has to approve", notThere, protected, code, core.ExitNoResult, "waiting=true\n"},
		{"failed, and a person has to approve", checkRun("completed", "failure"), protected, code, core.ExitViolation, "judged=true\n"},
		{"timed out", checkRun("completed", "timed_out"), "app.go", code, core.ExitViolation, "judged=true\n"},
		{"cancelled", checkRun("completed", "cancelled"), protected, code, core.ExitNoResult, ""},
		{"cannot be read", "", "app.go", code, core.ExitNoResult, ""},
		{"not there, and the commit breaks a rule", notThere, "app.go", broken, core.ExitViolation, "judged=true\n"},
		{"not there, and the change needs no build", notThere, "README.md", code, core.ExitOK, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if err := os.RemoveAll(answer); err != nil {
				t.Fatal(err)
			}
			if tc.answer != "" {
				writeFile(t, answer, tc.answer, 0o600)
			}
			runGitOut(t, repo, "checkout", "--quiet", "--detach", "origin/main")
			writeFile(t, filepath.Join(repo, tc.path), "x\n", 0o644)
			runGitOut(t, repo, "add", ".")
			runGitOut(t, repo, "commit", "-m", tc.message)
			code, output := runWithGitHubOutput(t, "queue-verify")
			var got strings.Builder
			for line := range strings.Lines(output) {
				if strings.HasPrefix(line, "waiting=") || strings.HasPrefix(line, "awaiting=") || strings.HasPrefix(line, "judged=") {
					got.WriteString(line)
				}
			}
			if code != tc.wantCode || got.String() != tc.wantOutput {
				t.Errorf("exit %d, output %q, want exit %d, output %q", code, got.String(), tc.wantCode, tc.wantOutput)
			}
		})
	}
}
