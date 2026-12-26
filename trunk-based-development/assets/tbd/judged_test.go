package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/hironow/skills/trunk-based-development/assets/tbd/core"
)

const judgedLine = "judged=true\n"

var issuesGH = newFakeGH("issues", func(c ghCall) {
	fmt.Print("[]")
	if c.has("broken") {
		os.Exit(1)
	}
})

func TestQueueVerifyWritesWhetherItJudged(t *testing.T) {
	t.Parallel()
	const config = "schema_version: 1\ntrunk: main\nmode: queue\n"
	repo := initTestRepo(t)
	configPath := filepath.Join(repo, ".tbd/config.yaml")
	writeFile(t, configPath, config, 0o644)
	runGitOut(t, repo, "add", ".")
	runGitOut(t, repo, "commit", "-m", "chore: init (Refs #1)")
	runGitOut(t, repo, "push", "-u", "origin", "main")
	p := process{dir: repo, env: map[string]string{"TBD_AGENT": "", "GITHUB_REPOSITORY": "owner/repo", "GITHUB_REF_NAME": "queue/x"}}
	ghDir := issuesGH.install(t)
	p.env["PATH"] = pathWith(ghDir)

	commit := func(path, message string) {
		runGitOut(t, repo, "checkout", "--quiet", "--detach", "origin/main")
		writeFile(t, filepath.Join(repo, path), "x\n", 0o644)
		runGitOut(t, repo, "add", ".")
		runGitOut(t, repo, "commit", "-m", message)
	}
	for _, tc := range []struct {
		name       string
		arrange    func()
		wantCode   int
		wantJudged bool
	}{
		{"pass leaves the verdict to the build", func() { commit("app.go", "feat: a (Refs #1)") }, core.ExitOK, false},
		{"violation", func() { commit("app.go", "feat: a") }, core.ExitViolation, true},
		{"waiting for approval", func() { commit(".github/workflows/ci.yaml", "ci: a (Refs #1)") }, core.ExitAwaiting, true},
		{"trunk moved ahead", func() {
			commit("app.go", "feat: a (Refs #1)")
			runGitOut(t, repo, "push", "origin", "HEAD:refs/heads/main")
			runGitOut(t, repo, "checkout", "--quiet", "--detach", "HEAD~1")
		}, core.ExitViolation, true},
		{"the trunk-red issues cannot be read", func() {
			writeFile(t, filepath.Join(ghDir, "broken"), "", 0o600)
			commit("more.go", "feat: a (Refs #1)")
		}, core.ExitNoResult, false},
		{"the name of the repository is unknown", func() { p.env["GITHUB_REPOSITORY"] = ""; commit("more.go", "feat: a (Refs #1)") }, core.ExitNoResult, false},
		{"no new commit", func() { runGitOut(t, repo, "checkout", "--quiet", "--detach", "origin/main") }, core.ExitViolation, true},
		{"config cannot be read", func() { writeFile(t, configPath, "schema_version: [\n", 0o644) }, core.ExitConfigError, false},
		{"git cannot check a revert", func() {
			runGitOut(t, repo, "checkout", "--quiet", "--force", "--detach", "origin/main")
			runGitOut(t, repo, "revert", "--no-edit", "HEAD")
			writeFile(t, filepath.Join(repo, ".git/worktrees"), "", 0o644)
		}, core.ExitConfigError, false},
		{"git cannot read the trunk", func() {
			writeFile(t, filepath.Join(repo, ".git/refs/remotes/origin/main"), strings.Repeat("1", 40)+"\n", 0o644)
		}, core.ExitConfigError, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			tc.arrange()
			code, output := p.tbdOutput(t, "queue-verify")
			if code != tc.wantCode || strings.Contains(output, judgedLine) != tc.wantJudged {
				t.Errorf("exit %d, output %q, want exit %d, judged %t", code, output, tc.wantCode, tc.wantJudged)
			}
		})
	}
}

func TestQueueVerifyDoesNotCheckACommitBehindTheTrunk(t *testing.T) {
	t.Parallel()
	repo := initTestRepo(t)
	writeFile(t, filepath.Join(repo, ".tbd/config.yaml"), "schema_version: 1\ntrunk: main\nmode: queue\n", 0o644)
	runGitOut(t, repo, "add", ".")
	runGitOut(t, repo, "commit", "-m", "chore: init (Refs #1)")
	runGitOut(t, repo, "commit", "--allow-empty", "-m", "feat: other (Refs #1)")
	runGitOut(t, repo, "push", "-u", "origin", "main")
	runGitOut(t, repo, "checkout", "--quiet", "--detach", "HEAD~1")
	output := filepath.Join(t.TempDir(), "output")
	code, out, _ := process{dir: repo, env: map[string]string{"TBD_AGENT": "", "GITHUB_OUTPUT": output}}.tbd(t, "queue-verify")
	if code != core.ExitViolation || !strings.Contains(out, "origin/main を含まない") {
		t.Errorf("exit = %d\n%s", code, out)
	}
	if judged, err := os.ReadFile(output); err != nil || !strings.Contains(string(judged), "judged=true") {
		t.Errorf("the run must count as judged: %q, %v", judged, err)
	}
}

func TestBuildWritesWhetherItJudged(t *testing.T) {
	t.Parallel()
	repo := initTestRepo(t)
	configPath := filepath.Join(repo, ".tbd/config.yaml")
	writeFile(t, configPath, "schema_version: 1\ntrunk: main\nmode: queue\n", 0o644)
	runGitOut(t, repo, "add", ".")
	runGitOut(t, repo, "commit", "-m", "chore: init (Refs #1)")
	runGitOut(t, repo, "push", "-u", "origin", "main")
	writeFile(t, filepath.Join(repo, "app.go"), "x\n", 0o644)
	runGitOut(t, repo, "add", ".")
	runGitOut(t, repo, "commit", "-m", "feat: a (Refs #1)")
	p := process{dir: repo, env: map[string]string{}}

	for _, tc := range []struct {
		name, build string
		wantCode    int
		wantJudged  bool
	}{
		{"build passes", "  cmd: 'true'\n", core.ExitOK, true},
		{"build fails", "  cmd: 'false'\n", core.ExitViolation, true},
		{"no build command", "  cmd: ''\n", core.ExitOK, true},
		{"build not needed", "  cmd: 'false'\n  skip_paths: ['\\.go$']\n", core.ExitOK, true},
		{"config cannot be read", "  cmd: [\n", core.ExitConfigError, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			writeFile(t, configPath, "schema_version: 1\ntrunk: main\nmode: queue\nbuild:\n"+tc.build, 0o644)
			code, output := p.tbdOutput(t, "build", "verify")
			if code != tc.wantCode || strings.Contains(output, judgedLine) != tc.wantJudged {
				t.Errorf("exit %d, output %q, want exit %d, judged %t", code, output, tc.wantCode, tc.wantJudged)
			}
		})
	}

	t.Run("the build cannot write the outputs of its step", func(t *testing.T) {
		writeFile(t, configPath, "schema_version: 1\ntrunk: main\nmode: queue\nbuild:\n  cmd: 'echo inner=true >> \"${GITHUB_OUTPUT:-/dev/null}\"'\n", 0o644)
		if code, output := p.tbdOutput(t, "build", "verify"); code != core.ExitOK || strings.Contains(output, "inner=true") {
			t.Errorf("exit %d, output %q, want exit 0 without inner=true", code, output)
		}
	})
}
