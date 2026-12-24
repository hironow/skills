package main

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/hironow/skills/trunk-based-development/assets/tbd/core"
)

func initTestRepo(t *testing.T) string {
	t.Helper()
	bare := filepath.Join(t.TempDir(), "remote.git")
	repo := filepath.Join(t.TempDir(), "work")
	runGitOut(t, "", "init", "--bare", "--initial-branch=main", bare)
	runGitOut(t, "", "init", "--initial-branch=main", repo)
	config, err := os.OpenFile(filepath.Join(repo, ".git/config"), os.O_APPEND|os.O_WRONLY, 0)
	if err != nil {
		t.Fatal(err)
	}
	_, err = fmt.Fprintf(config, "[user]\n\tname = Test User\n\temail = test@example.com\n[commit]\n\tgpgSign = false\n[remote \"origin\"]\n\turl = \"%s\"\n\tfetch = +refs/heads/*:refs/remotes/origin/*\n", filepath.ToSlash(bare))
	if err := errors.Join(err, config.Close()); err != nil {
		t.Fatal(err)
	}
	return repo
}

func runGitOut(t *testing.T, dir string, args ...string) string {
	t.Helper()
	cmd := exec.Command("git", args...)
	if dir != "" {
		cmd.Dir = dir
	}
	cmd.Env = withoutGitEnv(os.Environ())
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %v failed: %v\n%s", args, err, out)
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

func buildFakeGH(t *testing.T, src string) string {
	t.Helper()
	srcDir := t.TempDir()
	binDir := t.TempDir()
	srcFile := filepath.Join(srcDir, "main.go")
	writeFile(t, srcFile, src, 0o644)
	name := "gh"
	if runtime.GOOS == "windows" {
		name = "gh.exe"
	}
	cmd := exec.Command("go", "build", "-o", filepath.Join(binDir, name), srcFile)
	cmd.Dir = srcDir
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("build fake gh: %v\n%s", err, out)
	}
	return binDir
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

func TestGHClientSecurityContracts(t *testing.T) {
	logFile := filepath.Join(t.TempDir(), "gh.log")
	failMarker := filepath.Join(t.TempDir(), "fail")
	src := fmt.Sprintf(`package main

import (
	"fmt"
	"io"
	"os"
	"strings"
)

func main() {
	secret := os.Getenv("TOP_SECRET")
	if secret == "" {
		secret = "unset"
	}
	stdin, _ := io.ReadAll(os.Stdin)
	entry := fmt.Sprintf("ARGS:%%s\nSECRET_LEAK:%%s\nSTDIN:%%s\n", strings.Join(os.Args[1:], " "), secret, stdin)
	_ = os.WriteFile(%q, []byte(entry), 0o644)
	fmt.Fprintln(os.Stderr, "raw secret stderr token=xyz")
	if _, err := os.Stat(%q); err == nil {
		os.Exit(1)
	}
	fmt.Print(%q)
}
`, logFile, failMarker, `[{"number":10},{"number":11,"pull_request":{}}][{"number":12}]`)
	binDir := buildFakeGH(t, src)
	t.Setenv("PATH", binDir+string(os.PathListSeparator)+os.Getenv("PATH"))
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

	writeFile(t, failMarker, "1", 0o644)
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

	tmp := t.TempDir()
	logFile := filepath.Join(tmp, "gh.log")
	issueFile := filepath.Join(tmp, "issue.json")
	failRuns := filepath.Join(tmp, "fail-runs")
	src := fmt.Sprintf(`package main

import (
	"fmt"
	"io"
	"os"
	"strings"
)

func main() {
	var method, endpoint string
	hasInput := false
	args := os.Args[1:]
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
	f, err := os.OpenFile(%q, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o644)
	if err == nil {
		fmt.Fprintf(f, "%%s %%s %%s\n", method, endpoint, body)
		_ = f.Close()
	}
	switch {
	case method == "GET" && strings.HasPrefix(endpoint, "repos/owner/repo/actions/workflows/tbd-queue.yaml/runs"):
		if _, err := os.Stat(%q); err == nil {
			os.Exit(1)
		}
		fmt.Print(%q)
	case method == "GET" && strings.HasPrefix(endpoint, "repos/owner/repo/issues") && strings.Contains(endpoint, "labels=tbd-audit") && strings.Contains(endpoint, "state=open"):
		data, _ := os.ReadFile(%q)
		_, _ = os.Stdout.Write(data)
	case method == "GET":
		fmt.Print("[]")
	default:
		fmt.Print(%q)
	}
}
`, logFile, failRuns, `{"workflow_runs":[]}`, issueFile, `{"number":209,"id":1}`)
	binDir := buildFakeGH(t, src)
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
