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

const judgedLine = "judged=true\n"

func runWithGitHubOutput(t *testing.T, args ...string) (code int, output string) {
	t.Helper()
	ghOut := filepath.Join(t.TempDir(), "gh_out")
	t.Setenv("GITHUB_OUTPUT", ghOut)
	var out, errBuf bytes.Buffer
	code = run(args, nil, &out, &errBuf)
	raw, err := os.ReadFile(ghOut)
	if err != nil && !os.IsNotExist(err) {
		t.Fatal(err)
	}
	t.Logf("%v: exit %d\n%s%s", args, code, out.String(), errBuf.String())
	return code, string(raw)
}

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
	useGH := func(body string) {
		p.env["PATH"] = pathWith(buildFakeGH(t, "package main\n\nimport (\n\t\"fmt\"\n\t\"os\"\n)\n\nfunc main() { fmt.Print(\"[]\"); os.Exit("+body+") }\n"))
	}
	useGH("0")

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
		{"the trunk-red issues cannot be read", func() { useGH("1"); commit("more.go", "feat: a (Refs #1)") }, core.ExitNoResult, false},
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

func TestQueueVerifySaysStaleOnlyOfAChangeInTheQueue(t *testing.T) {
	t.Parallel()
	repo := initTestRepo(t)
	writeFile(t, filepath.Join(repo, ".tbd/config.yaml"), "schema_version: 1\ntrunk: main\nmode: queue\n", 0o644)
	runGitOut(t, repo, "add", ".")
	runGitOut(t, repo, "commit", "-m", "chore: init (Refs #1)")
	runGitOut(t, repo, "commit", "--allow-empty", "-m", "feat: other (Refs #1)")
	runGitOut(t, repo, "push", "-u", "origin", "main")
	runGitOut(t, repo, "checkout", "--quiet", "--detach", "HEAD~1")
	refs := filepath.Join(t.TempDir(), "refs")
	p := process{dir: repo, env: map[string]string{
		"TBD_AGENT": "", "GITHUB_REPOSITORY": "owner/repo", "GITHUB_REF_NAME": "queue/1-abc",
		"PATH": pathWith(buildFakeGH(t, fmt.Sprintf(`package main

import (
	"fmt"
	"os"
	"strings"
)

func main() {
	data, err := os.ReadFile(%q)
	if err != nil || !strings.HasSuffix(strings.Join(os.Args, " "), "/git/matching-refs/heads/queue/1-abc") {
		os.Exit(1)
	}
	fmt.Print(string(data))
}
`, refs))),
	}}
	for _, tc := range []struct {
		name, refs, wantOut, wantErr string
		wantCode                     int
	}{
		{"in the queue", `[{"ref":"refs/heads/queue/1-abc"}]`, "TBD-STALE:", "", core.ExitViolation},
		{"withdrawn", `[]`, "", "queue に無い", core.ExitViolation},
		{"withdrawn, and a longer name is there", `[{"ref":"refs/heads/queue/1-abcd"}]`, "", "queue に無い", core.ExitViolation},
		{"GitHub does not answer", "", "", "分からない", core.ExitNoResult},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if err := os.RemoveAll(refs); err != nil {
				t.Fatal(err)
			}
			if tc.refs != "" {
				writeFile(t, refs, tc.refs, 0o600)
			}
			code, out, errOut := p.tbd(t, "queue-verify")
			if code != tc.wantCode || !strings.Contains(errOut, tc.wantErr) || strings.Contains(out, "TBD-STALE:") != (tc.wantOut != "") {
				t.Errorf("exit = %d\nout=%s\nerr=%s", code, out, errOut)
			}
		})
	}
}

func TestBuildWritesWhetherItJudged(t *testing.T) {
	repo := initTestRepo(t)
	configPath := filepath.Join(repo, ".tbd/config.yaml")
	writeFile(t, configPath, "schema_version: 1\ntrunk: main\nmode: queue\n", 0o644)
	runGitOut(t, repo, "add", ".")
	runGitOut(t, repo, "commit", "-m", "chore: init (Refs #1)")
	runGitOut(t, repo, "push", "-u", "origin", "main")
	writeFile(t, filepath.Join(repo, "app.go"), "x\n", 0o644)
	runGitOut(t, repo, "add", ".")
	runGitOut(t, repo, "commit", "-m", "feat: a (Refs #1)")
	withCWD(t, repo)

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
			code, output := runWithGitHubOutput(t, "build", "verify")
			if code != tc.wantCode || strings.Contains(output, judgedLine) != tc.wantJudged {
				t.Errorf("exit %d, output %q, want exit %d, judged %t", code, output, tc.wantCode, tc.wantJudged)
			}
		})
	}

	t.Run("the build cannot write the outputs of its step", func(t *testing.T) {
		writeFile(t, configPath, "schema_version: 1\ntrunk: main\nmode: queue\nbuild:\n  cmd: 'echo inner=true >> \"${GITHUB_OUTPUT:-/dev/null}\"'\n", 0o644)
		if code, output := runWithGitHubOutput(t, "build", "verify"); code != core.ExitOK || strings.Contains(output, "inner=true") {
			t.Errorf("exit %d, output %q, want exit 0 without inner=true", code, output)
		}
	})
}
