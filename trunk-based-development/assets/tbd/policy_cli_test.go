package main

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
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
	runGitOut(t, repo, "config", "user.name", "Test User")
	runGitOut(t, repo, "config", "user.email", "test@example.com")
	runGitOut(t, repo, "remote", "add", "origin", bare)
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

func TestGHClientSecurityContracts(t *testing.T) {
	binDir := t.TempDir()
	logFile := filepath.Join(t.TempDir(), "gh.log")
	failMarker := filepath.Join(t.TempDir(), "fail")
	script := `#!/bin/sh
set -eu
{
  printf 'ARGS:%s\n' "$*"
  printf 'SECRET_LEAK:%s\n' "${TOP_SECRET:-unset}"
  printf 'STDIN:'
  cat || true
  printf '\n'
} > ` + logFile + `
printf 'raw secret stderr token=xyz\n' >&2
if [ -f ` + failMarker + ` ]; then
  exit 1
fi
printf '[{"number":10},{"number":11,"pull_request":{}}][{"number":12}]'
`
	writeFile(t, filepath.Join(binDir, "gh"), script, 0o755)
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

	withCWD(t, repo)

	// commit-msg
	msgFile := filepath.Join(t.TempDir(), "COMMIT_EDITMSG")
	writeFile(t, msgFile, "feat: add x #2\n", 0o644)
	t.Setenv("TBD_AGENT", "1")
	var out, errBuf bytes.Buffer
	if code := run([]string{"commit-msg", msgFile}, nil, &out, &errBuf); code != core.ExitViolation {
		t.Fatalf("expected commit-msg fail without Assisted-by, got %d", code)
	}
	writeFile(t, msgFile, "feat: add x #2\nAssisted-by: AI\n", 0o644)
	if code := run([]string{"commit-msg", msgFile}, nil, &out, &errBuf); code != core.ExitOK {
		t.Fatalf("expected commit-msg ok, got %d (%s)", code, errBuf.String())
	}
	t.Setenv("TBD_AGENT", "")

	// doc-only commit -> build-needed false
	writeFile(t, filepath.Join(repo, "README.md"), "hello\n", 0o644)
	runGitOut(t, repo, "add", "README.md")
	runGitOut(t, repo, "commit", "-m", "docs: readme #2")
	ghOut := filepath.Join(t.TempDir(), "gh_out")
	t.Setenv("GITHUB_OUTPUT", ghOut)
	out.Reset()
	errBuf.Reset()
	if code := run([]string{"build-needed"}, nil, &out, &errBuf); code != core.ExitOK || strings.TrimSpace(out.String()) != "build=false" {
		t.Fatalf("build-needed = (%d, %q, %q)", code, out.String(), errBuf.String())
	}

	// check-commits ok
	out.Reset()
	if code := run([]string{"check-commits", "origin/main", "HEAD"}, nil, &out, &errBuf); code != core.ExitOK {
		t.Fatalf("check-commits failed: %d %s %s", code, out.String(), errBuf.String())
	}

	// sensitive path commit -> exit 3 awaiting
	writeFile(t, filepath.Join(repo, ".github/workflows/ci.yaml"), "name: ci\n", 0o644)
	runGitOut(t, repo, "add", ".github/workflows/ci.yaml")
	runGitOut(t, repo, "commit", "-m", "ci: add #3")
	out.Reset()
	if code := run([]string{"check-commits", "origin/main..HEAD"}, nil, &out, &errBuf); code != core.ExitAwaiting || !strings.Contains(out.String(), "TBD-AWAITING-APPROVAL:") {
		t.Fatalf("expected exit 3 awaiting, got %d %s", code, out.String())
	}

	// pre-push to queue/ -> defers approval and runs local build
	head := runGitOut(t, repo, "rev-parse", "HEAD")
	stdin := strings.NewReader("refs/heads/main " + head + " refs/heads/queue/test " + core.ZeroSHA + "\n")
	out.Reset()
	errBuf.Reset()
	if code := run([]string{"pre-push", "origin", "unused"}, stdin, &out, &errBuf); code != core.ExitOK {
		t.Fatalf("pre-push queue failed: %d\nout=%s\nerr=%s", code, out.String(), errBuf.String())
	}
	logData, err := os.ReadFile(filepath.Join(repo, "build.log"))
	if err != nil || strings.Count(string(logData), "local") != 2 {
		t.Fatalf("expected 2 local build runs (2 flag modes), got %q (%v)", logData, err)
	}

	// verify build passes TBD_QUARANTINE_IDS
	if err := os.Remove(filepath.Join(repo, "build.log")); err != nil {
		t.Fatal(err)
	}
	if code := run([]string{"build", "verify"}, nil, &out, &errBuf); code != core.ExitOK {
		t.Fatalf("build verify failed: %d %s", code, errBuf.String())
	}
	logData, _ = os.ReadFile(filepath.Join(repo, "build.log"))
	if !strings.Contains(string(logData), "flags=default q=test_flaky_1") || !strings.Contains(string(logData), "flags=all-on q=test_flaky_1") {
		t.Fatalf("unexpected verify build log: %q", logData)
	}

	// genuine revert bypasses sensitive path & issue ref
	runGitOut(t, repo, "push", "origin", "main")
	badSHA := runGitOut(t, repo, "rev-parse", "HEAD")
	runGitOut(t, repo, "revert", "--no-edit", badSHA)
	out.Reset()
	if code := run([]string{"check-commits", "origin/main..HEAD"}, nil, &out, &errBuf); code != core.ExitOK {
		t.Fatalf("expected genuine revert to pass, got %d %s", code, out.String())
	}
}

func TestAuditTitleUpdateDedupeAndRunsFailure(t *testing.T) {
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
	binDir := filepath.Join(tmp, "bin")
	logFile := filepath.Join(tmp, "gh.log")
	issueFile := filepath.Join(tmp, "issue.json")
	failRuns := filepath.Join(tmp, "fail-runs")
	script := `#!/bin/sh
set -eu
method=""
endpoint=""
has_input=0
while [ "$#" -gt 0 ]; do
  case "$1" in
    --method) method="$2"; shift 2 ;;
    --input) has_input=1; shift 2 ;;
    --) endpoint="$2"; break ;;
    *) shift ;;
  esac
done
body=""
if [ "$has_input" -eq 1 ]; then
  body="$(cat)"
fi
printf '%s %s %s\n' "$method" "$endpoint" "$body" >> '` + logFile + `'
case "$method:$endpoint" in
  GET:repos/owner/repo/actions/workflows/tbd-queue.yaml/runs*)
    if [ -f '` + failRuns + `' ]; then exit 1; fi
    printf '{"workflow_runs":[]}'
    ;;
  GET:repos/owner/repo/issues*labels=tbd-audit*state=open*)
    cat '` + issueFile + `'
    ;;
  GET:*)
    printf '[]'
    ;;
  *)
    printf '{"number":209,"id":1}'
    ;;
esac
`
	writeFile(t, filepath.Join(binDir, "gh"), script, 0o755)
	writeFile(t, failRuns, "1", 0o644)
	writeFile(t, issueFile, `[{"number":208,"title":"TBD 監査: 逸脱 2 件","body":"## TBD 監査 2026-12-17\n\n`+finding+`\n\n### 直近 7 日の推移\n- old\n"}]`, 0o644)
	t.Setenv("PATH", binDir+string(os.PathListSeparator)+os.Getenv("PATH"))
	t.Setenv("GITHUB_REPOSITORY", "owner/repo")
	t.Setenv("GITHUB_STEP_SUMMARY", "")
	withCWD(t, repo)

	var out, errBuf bytes.Buffer
	if code := run([]string{"audit"}, nil, &out, &errBuf); code != core.ExitOK {
		t.Fatalf("audit (runs fail) exit=%d stderr=%s", code, errBuf.String())
	}
	if !strings.Contains(out.String(), "queue の所要時間の中央値: 取得できず") {
		t.Fatalf("expected 取得できず on runs API error, got:\n%s", out.String())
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
	out.Reset()
	errBuf.Reset()
	if code := run([]string{"audit"}, nil, &out, &errBuf); code != core.ExitOK {
		t.Fatalf("audit (runs empty) exit=%d stderr=%s", code, errBuf.String())
	}
	if !strings.Contains(out.String(), "queue の所要時間の中央値: データなし") {
		t.Fatalf("expected データなし when 0 runs, got:\n%s", out.String())
	}
	logged, err = os.ReadFile(logFile)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(logged), `POST repos/owner/repo/issues/208/comments`) || !strings.Contains(string(logged), `"body":"更新: 1 件"`) {
		t.Fatalf("expected comment when findings changed, got:\n%s", logged)
	}
}
