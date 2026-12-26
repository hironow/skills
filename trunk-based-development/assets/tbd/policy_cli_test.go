package main

import (
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/hironow/skills/trunk-based-development/assets/tbd/core"
)

// emptyRepos makes the two repositories that initTestRepo copies.
var emptyRepos = sync.OnceValues(func() (fs.FS, error) {
	dir := filepath.Join(sharedDir, "empty")
	for _, args := range [][]string{{"--bare", filepath.Join(dir, "remote.git")}, {filepath.Join(dir, "work")}} {
		if res, err := gitRun(defaultCmdTimeout, "", append([]string{"init", "--initial-branch=main"}, args...)...); err != nil {
			return nil, gitFailure("init", res, err)
		}
	}
	return os.DirFS(dir), nil
})

func initTestRepo(t *testing.T) string {
	t.Helper()
	empty, err := emptyRepos()
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	if err := os.CopyFS(dir, empty); err != nil {
		t.Fatal(err)
	}
	repo := filepath.Join(dir, "work")
	addGitConfig(t, repo, fmt.Sprintf("[user]\n\tname = Test User\n\temail = test@example.com\n[commit]\n\tgpgSign = false\n[remote \"origin\"]\n\turl = \"%s\"\n\tfetch = +refs/heads/*:refs/remotes/origin/*\n", filepath.ToSlash(filepath.Join(dir, "remote.git"))))
	return repo
}

func addGitConfig(t *testing.T, repo, text string) {
	t.Helper()
	config, err := os.OpenFile(filepath.Join(repo, ".git", "config"), os.O_APPEND|os.O_WRONLY, 0)
	if err != nil {
		t.Fatal(err)
	}
	_, err = config.WriteString(text)
	if err := errors.Join(err, config.Close()); err != nil {
		t.Fatal(err)
	}
}

// runGitOut returns what git answers, without its warnings: with the settings of Git for Windows, git warns about the line endings
// of a file even when it is asked only for a hash.
func runGitOut(t *testing.T, dir string, args ...string) string {
	t.Helper()
	cmd := exec.Command("git", args...)
	if dir != "" {
		cmd.Dir = dir
	}
	cmd.Env = withoutGitEnv(os.Environ())
	var stderr strings.Builder
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if err != nil {
		t.Fatalf("git %v failed: %v\n%s%s", args, err, out, stderr.String())
	}
	return strings.TrimSpace(string(out))
}

// headOf returns the commit that is checked out. It reads the files of git: the tests ask hundreds of times, and a git process
// takes about a tenth of a second on Windows.
func headOf(t *testing.T, repo string) string {
	t.Helper()
	read := func(name string) string {
		raw, err := os.ReadFile(filepath.Join(repo, ".git", filepath.FromSlash(name)))
		if err != nil {
			t.Fatal(err)
		}
		return strings.TrimSpace(string(raw))
	}
	head := read("HEAD")
	if branch, isBranch := strings.CutPrefix(head, "ref: "); isBranch {
		return read(branch)
	}
	return head
}

func writeFile(t *testing.T, path, content string, mode os.FileMode) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), mode); err != nil {
		t.Fatal(err)
	}
}

func withCWD(t *testing.T, dir string) {
	t.Helper()
	orig, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Chdir(dir); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chdir(orig) })
}

func TestParseConfigYAMLStrict(t *testing.T) {
	valid := []byte("schema_version: 1\ntrunk: main\nmode: queue\n")
	if _, err := parseConfigYAML(valid); err != nil {
		t.Fatalf("valid yaml failed: %v", err)
	}
	unknown := []byte("schema_version: 1\nbogus_key: true\n")
	if _, err := parseConfigYAML(unknown); err == nil {
		t.Fatal("expected unknown key to fail strict yaml decode")
	}
	dup := []byte("schema_version: 1\ntrunk: main\ntrunk: develop\n")
	if _, err := parseConfigYAML(dup); err == nil {
		t.Fatal("expected duplicate key to fail strict yaml decode")
	}
}

var loggingGH = newFakeGH("logging", func(c ghCall) {
	secret := os.Getenv("TOP_SECRET")
	if secret == "" {
		secret = "unset"
	}
	stdin, _ := io.ReadAll(os.Stdin)
	entry := fmt.Sprintf("ARGS:%s\nSECRET_LEAK:%s\nSTDIN:%s\n", strings.Join(c.args, " "), secret, stdin)
	_ = os.WriteFile(c.file("log"), []byte(entry), 0o600)
	fmt.Fprintln(os.Stderr, "raw secret stderr token=xyz")
	if c.has("broken") {
		os.Exit(1)
	}
	fmt.Print(`[{"number":10},{"number":11,"pull_request":{}}][{"number":12}]`)
})

func TestGHClientSecurityContracts(t *testing.T) {
	binDir := loggingGH.install(t)
	logFile := filepath.Join(binDir, "log")
	t.Setenv("PATH", pathWith(binDir))
	t.Setenv("TOP_SECRET", "must-not-pass")

	gh := newGHClient()
	nums, err := gh.openIssuesByLabel("owner/repo", "trunk-red")
	if err != nil {
		t.Fatalf("openIssuesByLabel failed: %v", err)
	}
	if len(nums) != 2 || nums[0] != 10 || nums[1] != 12 {
		t.Fatalf("nums = %v, want [10 12]", nums)
	}
	logged, err := os.ReadFile(logFile)
	if err != nil {
		t.Fatal(err)
	}
	s := string(logged)
	if !strings.Contains(s, "SECRET_LEAK:unset") {
		t.Fatalf("expected allowlist to strip TOP_SECRET, got:\n%s", s)
	}
	if !strings.Contains(s, " -- repos/owner/repo/issues?") {
		t.Fatalf("expected -- before endpoint, got:\n%s", s)
	}

	if _, err := gh.api("POST", "repos/o/r/issues/1/comments", map[string]string{"body": "@etc/passwd"}, false); err != nil {
		t.Fatalf("POST api failed: %v", err)
	}
	logged, _ = os.ReadFile(logFile)
	if !strings.Contains(string(logged), "--input -") || !strings.Contains(string(logged), `"body":"@etc/passwd"`) {
		t.Fatalf("expected JSON body via --input -, got:\n%s", logged)
	}

	writeFile(t, filepath.Join(binDir, "broken"), "1", 0o644)
	_, err = gh.api("GET", "repos/o/r/issues", nil, false)
	if err == nil || strings.Contains(err.Error(), "token=xyz") || strings.Contains(err.Error(), "raw secret stderr") {
		t.Fatalf("expected sanitized error without stderr leak, got: %v", err)
	}
}

func TestPhase2CLIEndToEnd(t *testing.T) {
	t.Parallel()
	repo := initTestRepo(t)
	cfgYAML := `schema_version: 1
trunk: main
mode: queue
build:
  cmd: 'printf "flags=%s q=%s\n" "$TBD_FLAGS" "$TBD_QUARANTINE_IDS" >> build.log'
  local_cmd: 'printf "local\n" >> build.log'
  retries: 1
  flag_modes: [default, all-on]
  skip_paths: ['\.md$']
`
	writeFile(t, filepath.Join(repo, ".tbd/config.yaml"), cfgYAML, 0o644)
	writeFile(t, filepath.Join(repo, ".tbd/quarantine"), "# comment\ntest_flaky_1 5 alice 2026-12-20\n", 0o644)
	writeFile(t, filepath.Join(repo, "app.go"), "package app\n", 0o644)
	runGitOut(t, repo, "add", ".")
	runGitOut(t, repo, "commit", "-m", "chore: init #1")
	runGitOut(t, repo, "push", "-u", "origin", "main")

	p := process{dir: repo, env: map[string]string{"TBD_AGENT": "1"}}

	// commit-msg
	msgFile := filepath.Join(t.TempDir(), "COMMIT_EDITMSG")
	writeFile(t, msgFile, "feat: add x #2\n", 0o644)
	if code, _, _ := p.tbd(t, "commit-msg", msgFile); code != core.ExitViolation {
		t.Fatalf("expected commit-msg fail without Assisted-by, got %d", code)
	}
	writeFile(t, msgFile, "feat: add x #2\nAssisted-by: AI\n", 0o644)
	if code, _, errOut := p.tbd(t, "commit-msg", msgFile); code != core.ExitOK {
		t.Fatalf("expected commit-msg ok, got %d (%s)", code, errOut)
	}
	p.env["TBD_AGENT"] = ""

	// doc-only commit -> build-needed false
	writeFile(t, filepath.Join(repo, "README.md"), "hello\n", 0o644)
	runGitOut(t, repo, "add", "README.md")
	runGitOut(t, repo, "commit", "-m", "docs: readme #2")
	p.env["GITHUB_OUTPUT"] = filepath.Join(t.TempDir(), "gh_out")
	if code, out, errOut := p.tbd(t, "build-needed"); code != core.ExitOK || strings.TrimSpace(out) != "build=false" {
		t.Fatalf("build-needed = (%d, %q, %q)", code, out, errOut)
	}

	// check-commits ok
	if code, out, errOut := p.tbd(t, "check-commits", "origin/main", "HEAD"); code != core.ExitOK {
		t.Fatalf("check-commits failed: %d %s %s", code, out, errOut)
	}

	// sensitive path commit -> exit 3 awaiting
	writeFile(t, filepath.Join(repo, ".github/workflows/ci.yaml"), "name: ci\n", 0o644)
	runGitOut(t, repo, "add", ".github/workflows/ci.yaml")
	runGitOut(t, repo, "commit", "-m", "ci: add #3")
	if code, out, _ := p.tbd(t, "check-commits", "origin/main..HEAD"); code != core.ExitAwaiting || !strings.Contains(out, "TBD-AWAITING-APPROVAL:") {
		t.Fatalf("expected exit 3 awaiting, got %d %s", code, out)
	}

	// pre-push to queue/ -> defers approval and runs local build
	head := headOf(t, repo)
	p.stdin = "refs/heads/main " + head + " refs/heads/queue/test " + core.ZeroSHA + "\n"
	if code, out, errOut := p.tbd(t, "pre-push", "origin", "unused"); code != core.ExitOK {
		t.Fatalf("pre-push queue failed: %d\nout=%s\nerr=%s", code, out, errOut)
	}
	logData, err := os.ReadFile(filepath.Join(repo, "build.log"))
	if err != nil || strings.Count(string(logData), "local") != 2 {
		t.Fatalf("expected 2 local build runs (2 flag modes), got %q (%v)", logData, err)
	}

	// verify build passes TBD_QUARANTINE_IDS
	if err := os.Remove(filepath.Join(repo, "build.log")); err != nil {
		t.Fatal(err)
	}
	if code, _, errOut := p.tbd(t, "build", "verify"); code != core.ExitOK {
		t.Fatalf("build verify failed: %d %s", code, errOut)
	}
	logData, _ = os.ReadFile(filepath.Join(repo, "build.log"))
	if !strings.Contains(string(logData), "flags=default q=test_flaky_1") || !strings.Contains(string(logData), "flags=all-on q=test_flaky_1") {
		t.Fatalf("unexpected verify build log: %q", logData)
	}

	// genuine revert bypasses sensitive path & issue ref
	runGitOut(t, repo, "push", "origin", "main")
	badSHA := headOf(t, repo)
	runGitOut(t, repo, "revert", "--no-edit", badSHA)
	if code, out, _ := p.tbd(t, "check-commits", "origin/main..HEAD"); code != core.ExitOK {
		t.Fatalf("expected genuine revert to pass, got %d %s", code, out)
	}
}

// signsWith makes git sign with a program that needs no key.
func signsWith(t *testing.T, repo, program string) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "sign")
	writeFile(t, path, "#!/bin/sh\n"+program+"\n", 0o755)
	runGitOut(t, repo, "config", "gpg.program", filepath.ToSlash(path))
}

// signedCommits is a config of a repository that requires signed commits.
const signedCommits = "schema_version: 1\npolicy:\n  require_signed_commits: true\n"

const signing = `cat >/dev/null; echo '[GNUPG:] SIG_CREATED ' >&2; echo a signature`

func TestCheckCommitsAsksForASignature(t *testing.T) {
	t.Parallel()
	r := newRevertRepo(t)
	runGitOut(t, r.dir, "checkout", "--quiet", "--detach", "origin/main")
	r.commit(t, configRelPath, signedCommits, "chore: sign commits #1")
	runGitOut(t, r.dir, "push", "--quiet", "origin", "HEAD:main")
	signsWith(t, r.dir, signing)
	const refused = core.ExitViolation
	for _, tc := range []struct {
		name string
		make []string
		want int
	}{
		{"a commit", []string{"commit", "--allow-empty", "-m", "feat: x #2"}, refused},
		{"a signed commit", []string{"commit", "--allow-empty", "--gpg-sign", "-m", "feat: x #2"}, core.ExitOK},
		{"a person reverts", []string{"revert", "--no-edit", r.app}, refused},
		{"a person reverts and signs", []string{"revert", "--no-edit", "--gpg-sign", r.app}, core.ExitOK},
		{"tbd reverts", []string{"-c", "user.email=" + core.BotUserEmail, "revert", "--no-edit", r.app}, core.ExitOK},
	} {
		runGitOut(t, r.dir, "checkout", "--quiet", "--detach", "origin/main")
		runGitOut(t, r.dir, tc.make...)
		code, out, errOut := r.tbd(t, "check-commits", "origin/main..HEAD")
		if code != tc.want {
			t.Errorf("%s: exit %d, want %d\n%s%s", tc.name, code, tc.want, out, errOut)
		}
		if code != refused {
			continue
		}
		_, command, _ := strings.Cut(out, "git ")
		command, _, _ = strings.Cut(command, " で")
		runGitOut(t, r.dir, strings.Fields(command)...)
		if code, out, errOut := r.tbd(t, "check-commits", "origin/main..HEAD"); code != core.ExitOK {
			t.Errorf("%s: exit %d after git %s\n%s%s", tc.name, code, command, out, errOut)
		}
	}
}

var auditGH = newFakeGH("audit", func(c ghCall) {
	var method, endpoint string
	hasInput := false
	args := c.args
	for i := 0; i < len(args); {
		switch args[i] {
		case "--method":
			method = args[i+1]
			i += 2
		case "--input":
			hasInput = true
			i += 2
		case "--":
			endpoint = args[i+1]
			i = len(args)
		default:
			i++
		}
	}
	var body string
	if hasInput {
		b, _ := io.ReadAll(os.Stdin)
		body = strings.TrimRight(string(b), "\r\n")
	}
	c.add("log", fmt.Sprintf("%s %s %s\n", method, endpoint, body))
	switch {
	case method == "GET" && strings.HasPrefix(endpoint, "repos/owner/repo/actions/workflows/tbd-queue.yaml/runs"):
		if c.has("broken-runs") {
			os.Exit(1)
		}
		fmt.Print(`{"workflow_runs":[]}`)
	case method == "GET" && strings.HasPrefix(endpoint, "repos/owner/repo/issues") && strings.Contains(endpoint, "labels=tbd-audit") && strings.Contains(endpoint, "state=open"):
		fmt.Print(c.read("issues"))
	case method == "GET":
		fmt.Print("[]")
	default:
		fmt.Print(`{"number":209,"id":1}`)
	}
})

func TestAuditTitleUpdateDedupeAndRunsFailure(t *testing.T) {
	t.Parallel()
	repo := initTestRepo(t)
	writeFile(t, filepath.Join(repo, ".tbd/config.yaml"), "schema_version: 1\ntrunk: main\nmode: queue\n", 0o644)
	runGitOut(t, repo, "add", ".")
	runGitOut(t, repo, "commit", "-m", "chore: init #1")
	writeFile(t, filepath.Join(repo, "a.txt"), "hi\n", 0o644)
	runGitOut(t, repo, "add", "a.txt")
	runGitOut(t, repo, "commit", "-m", "feat: big #2", "-m", "TBD-Large-Change: init")
	runGitOut(t, repo, "push", "-u", "origin", "main")
	short := runGitOut(t, repo, "rev-parse", "--short", "HEAD")
	finding := core.FormatAuditHuman("audit-exception-trailer", "- [ ] 例外トレーラー付き "+short+" feat: big #2（Test User） → 妥当だったか人が確認")

	binDir := auditGH.install(t)
	logFile, issueFile, failRuns := filepath.Join(binDir, "log"), filepath.Join(binDir, "issues"), filepath.Join(binDir, "broken-runs")
	writeFile(t, failRuns, "1", 0o644)
	writeFile(t, issueFile, `[{"number":208,"title":"TBD 監査: 逸脱 2 件","body":"## TBD 監査 2026-12-17\n\n`+finding+`\n\n### 直近 7 日の推移\n- old\n"}]`, 0o644)
	p := process{dir: repo, env: map[string]string{"PATH": pathWith(binDir), "GITHUB_REPOSITORY": "owner/repo", "GITHUB_STEP_SUMMARY": ""}}

	code, out, errOut := p.tbd(t, "audit")
	if code != core.ExitOK {
		t.Fatalf("audit (runs fail) exit=%d stderr=%s", code, errOut)
	}
	if !strings.Contains(out, "queue の所要時間の中央値: 取得できず") {
		t.Fatalf("expected 取得できず on runs API error, got:\n%s", out)
	}
	logged, err := os.ReadFile(logFile)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(logged), `PATCH repos/owner/repo/issues/208`) || !strings.Contains(string(logged), `"title":"TBD 監査: 逸脱 1 件"`) {
		t.Fatalf("expected title updated on PATCH, got:\n%s", logged)
	}
	if strings.Contains(string(logged), `POST repos/owner/repo/issues/208/comments`) {
		t.Fatalf("expected no comment when findings unchanged, got:\n%s", logged)
	}

	if err := os.Remove(failRuns); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(logFile); err != nil {
		t.Fatal(err)
	}
	writeFile(t, issueFile, `[{"number":208,"title":"TBD 監査: 逸脱 1 件","body":"## TBD 監査 2026-12-17\n\n- [ ] old item\n\n### 直近 7 日の推移\n"}]`, 0o644)
	if code, out, errOut = p.tbd(t, "audit"); code != core.ExitOK {
		t.Fatalf("audit (runs empty) exit=%d stderr=%s", code, errOut)
	}
	if !strings.Contains(out, "queue の所要時間の中央値: データなし") {
		t.Fatalf("expected データなし when 0 runs, got:\n%s", out)
	}
	logged, err = os.ReadFile(logFile)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(logged), `POST repos/owner/repo/issues/208/comments`) || !strings.Contains(string(logged), `"body":"更新: 1 件"`) {
		t.Fatalf("expected comment when findings changed, got:\n%s", logged)
	}
}
