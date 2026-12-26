package main

import (
	"bufio"
	"bytes"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/goccy/go-json"
)

const guardDistractors = "git merge x; git push --force; --no-verify; rm -rf .githooks > .tbd/config; gh api -f body=/tbd approve; Reviewed-by: x"

func makeHookInput(cwd, tool, body string) string {
	var toolInput string
	if tool == "Bash" {
		toolInput = fmt.Sprintf(`{"command":"%s","description":%q}`, body, guardDistractors)
	} else {
		toolInput = fmt.Sprintf(`{"file_path":"%s/%s","old_string":"a","new_string":%q}`, filepath.ToSlash(cwd), body, guardDistractors)
	}
	return fmt.Sprintf(`{"session_id":"s1","transcript_path":"/tmp/s1.jsonl","cwd":%q,"permission_mode":"default","hook_event_name":"PreToolUse","tool_name":%q,"tool_input":%s,"tool_use_id":"toolu_1"}`,
		filepath.ToSlash(cwd), tool, toolInput)
}

func evalDecision(t *testing.T, input string) (string, string, string) {
	t.Helper()
	return evalDecisionWithin(t, time.Minute, input)
}

func evalDecisionWithin(t *testing.T, lookupLimit time.Duration, input string) (string, string, string) {
	t.Helper()
	var stdout, stderr bytes.Buffer
	rc := runGuardTool(strings.NewReader(input), &stdout, &stderr, lookupLimit)
	out := strings.TrimSpace(stdout.String())
	errOut := strings.TrimSpace(stderr.String())
	if rc == 2 && (strings.HasPrefix(errOut, "TBD ガード: ") || strings.HasPrefix(errOut, "TBD-HUMAN-CHECK ")) {
		return "block", out, errOut
	}
	if rc == 0 && out == "" {
		return "allow", out, errOut
	}
	if rc == 0 {
		var env askEnvelope
		if err := json.Unmarshal([]byte(out), &env); err == nil &&
			env.HookSpecificOutput.HookEventName == "PreToolUse" &&
			env.HookSpecificOutput.PermissionDecision == "ask" &&
			env.HookSpecificOutput.PermissionDecisionReason != "" {
			return "ask", out, errOut
		}
	}
	return fmt.Sprintf("unexpected(rc=%d)", rc), out, errOut
}

func setupGuardRepo(t *testing.T) (string, string) {
	t.Helper()
	root := t.TempDir()
	dev := filepath.Join(root, "dev")
	for _, rel := range []string{
		".githooks", ".tbd/bin", ".github/workflows", ".claude/worktrees/w",
	} {
		if err := os.MkdirAll(filepath.Join(dev, rel), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	runGit(t, dev, "init", "-q", "-b", "main")
	runGit(t, dev, "config", "user.email", "test@example.com")
	runGit(t, dev, "config", "user.name", "Test")
	runGit(t, dev, "commit", "--allow-empty", "-q", "-m", "init")
	if err := os.WriteFile(filepath.Join(dev, ".claude/worktrees/w/.git"), nil, 0o644); err != nil {
		t.Fatal(err)
	}
	return root, dev
}

func runGit(t *testing.T, dir string, args ...string) {
	t.Helper()
	cmd := exec.Command("git", append([]string{"-C", dir}, args...)...)
	cmd.Env = withoutGitEnv(os.Environ())
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, out)
	}
}

func TestGuardCasesFile(t *testing.T) {
	t.Parallel()
	_, dev := setupGuardRepo(t)
	casesPath := filepath.Join("..", "..", "..", "evals", "trunk-based-development", "tests", "guard-cases.txt")
	if _, err := os.Stat(filepath.Join("..", "..", "..", "evals")); os.IsNotExist(err) {
		t.Skipf("evals directory absent (standalone exported module); skipping %s", casesPath)
	}
	f, err := os.Open(casesPath)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()

	sc := bufio.NewScanner(f)
	count := 0
	for sc.Scan() {
		line := sc.Text()
		trimmed := strings.TrimSpace(line)
		if trimmed == "" || strings.HasPrefix(trimmed, "#") {
			continue
		}
		parts := strings.SplitN(line, "\t", 3)
		if len(parts) != 3 {
			t.Fatalf("malformed line: %q", line)
		}
		want, tool, body := parts[0], parts[1], parts[2]
		count++
		got, out, errOut := evalDecision(t, makeHookInput(dev, tool, body))
		if got != want {
			t.Errorf("case #%d [%s] %s: want %s, got %s (out=%q err=%q)", count, tool, body, want, got, out, errOut)
		}
		if tool == "Bash" {
			got2, out2, errOut2 := evalDecision(t, makeHookInput(dev, tool, `true\n`+body))
			if got2 != want {
				t.Errorf("case #%d (line2) [%s] %s: want %s, got %s (out=%q err=%q)", count, tool, body, want, got2, out2, errOut2)
			}
		}
	}
	if err := sc.Err(); err != nil {
		t.Fatal(err)
	}
	if count != 516 {
		t.Errorf("expected 516 cases, got %d", count)
	}
}

func TestGuardLongInputs(t *testing.T) {
	t.Parallel()
	_, dev := setupGuardRepo(t)
	long := strings.Repeat("a", 17000)
	longer := strings.Repeat("a", 70000)
	many := strings.Repeat("echo "+strings.Repeat("a", 1000)+`\n`, 80)
	cases := []struct {
		want string
		body string
	}{
		{"allow", "echo " + long + " > /tmp/x"},
		{"ask", "echo " + long + `\ncat .tbd/config`},
		{"ask", `cat .tbd/config\necho ` + longer},
		{"allow", many + "echo done"},
		{"ask", many + "cat .tbd/config"},
	}
	for _, tc := range cases {
		got, out, errOut := evalDecision(t, makeHookInput(dev, "Bash", tc.body))
		if got != tc.want {
			t.Errorf("want %s, got %s (len=%d out=%q err=%q)", tc.want, got, len(tc.body), out, errOut)
		}
	}
}

func TestGuardWorkingDirectories(t *testing.T) {
	t.Parallel()
	_, dev := setupGuardRepo(t)
	cases := []struct {
		dir  string
		want string
		body string
	}{
		{".githooks", "ask", "rm pre-push"},
		{".githooks", "ask", `for f in *; do rm \"$f\"; done`},
		{".githooks", "allow", "cat pre-push > /tmp/x"},
		{".tbd", "allow", "echo x >> flags"},
		{".tbd", "ask", "echo x > config"},
		{`.git\u0068ooks`, "ask", "rm pre-push"},
		{".claude/worktrees/w", "allow", "rm -rf build"},
		{".claude/worktrees/w", "ask", "echo x > .tbd/config"},
		{".claude/worktrees/w", "ask", "rm -rf ../../../.githooks"},
		{".claude/worktrees/w", "ask", "cd ../.. && rm settings.json"},
		{".claude/worktrees/w", "ask", "cd ../.. && rm -rf *"},
		{".claude/worktrees/w", "allow", "cd src && echo x > ../out.txt"},
		{".claude/worktrees/w", "allow", "(cd src && make) && rm -rf build"},
		{".githooks", "ask", "cd /tmp && ls; cd - && rm pre-push"},
		{".githooks", "ask", `cd \"$x\"; cd -; rm pre-push`},
		{".githooks", "ask", "pushd /tmp; popd; rm pre-push"},
		{".githooks", "ask", "(cd /tmp; ls); rm pre-push"},
		{".githooks", "allow", "cd && rm pre-push"},
		{".githooks", "ask", "cd ../nosuch; rm pre-push"},
		{".githooks", "ask", "cd ../.githooks/pre-push; rm pre-push"},
		{".githooks", "allow", "cd ../.tbd; rm notes.txt"},
		{".tbd", "allow", "cd nosuch; rm notes.txt"},
		{".tbd", "ask", "rm -rf ."},
	}
	for _, tc := range cases {
		var input string
		if strings.Contains(tc.dir, `\u`) {
			input = fmt.Sprintf(`{"cwd":"%s/%s","tool_name":"Bash","tool_input":{"command":"%s"}}`, filepath.ToSlash(dev), tc.dir, tc.body)
		} else {
			input = makeHookInput(filepath.Join(dev, tc.dir), "Bash", tc.body)
		}
		got, out, errOut := evalDecision(t, input)
		if got != tc.want {
			t.Errorf("in %s [%s]: want %s, got %s (out=%q err=%q)", tc.dir, tc.body, tc.want, got, out, errOut)
		}
	}
}

func TestGuardNestedDotGit(t *testing.T) {
	t.Parallel()
	root, dev := setupGuardRepo(t)
	for _, rel := range []string{".githooks/.git", ".tbd/.git", ".github/.git", ".claude/.git"} {
		if err := os.MkdirAll(filepath.Join(dev, rel), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	for _, tc := range []struct{ want, tool, body string }{
		{"ask", "Bash", "rm .githooks/pre-push"},
		{"ask", "Edit", ".githooks/pre-push"},
		{"ask", "Bash", "echo x > .tbd/config"},
		{"ask", "Bash", "rm .github/workflows/tbd-queue.yaml"},
		{"ask", "Edit", ".claude/settings.json"},
	} {
		got, out, errOut := evalDecision(t, makeHookInput(dev, tc.tool, tc.body))
		if got != tc.want {
			t.Errorf("%s %s: want %s, got %s (out=%q err=%q)", tc.tool, tc.body, tc.want, got, out, errOut)
		}
	}
	outside := filepath.Join(root, "outside")
	for _, rel := range []string{".claude/plugins/m/.git", ".github/.git"} {
		if err := os.MkdirAll(filepath.Join(outside, rel), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	osSlash := filepath.ToSlash(outside)
	for _, tc := range []struct{ dir, want, body string }{
		{dev, "ask", "echo x > " + osSlash + "/.claude/plugins/m/hooks.json"},
		{dev, "allow", "echo x > " + osSlash + "/.github/actions/a.yaml"},
		{dev, "ask", "echo x > " + osSlash + "/.github/.github/workflows/w.yaml"},
		{filepath.Join(outside, ".github"), "allow", `for f in *.yaml; do echo x > \"$f\"; done`},
	} {
		got, out, errOut := evalDecision(t, makeHookInput(tc.dir, "Bash", tc.body))
		if got != tc.want {
			t.Errorf("in %s [%s]: want %s, got %s (out=%q err=%q)", tc.dir, tc.body, tc.want, got, out, errOut)
		}
	}
}

func manyNames(n int) []string {
	names := make([]string, n)
	for i := range names {
		names[i] = "n" + strconv.Itoa(i)
	}
	return names
}

func TestGuardRemoteOnlyBranch(t *testing.T) {
	t.Parallel()
	root, dev := setupGuardRepo(t)
	runGit(t, dev, "update-ref", "refs/remotes/origin/feat", "HEAD")
	plain := filepath.Join(root, "plain")
	if err := os.MkdirAll(plain, 0o755); err != nil {
		t.Fatal(err)
	}
	cases := []struct{ dir, want, body string }{
		{dev, "block", "git checkout feat"},
		{dev, "block", "git switch feat"},
		{dev, "block", `git checkout \"feat\"`},
		{dev, "block", "git checkout feat --"},
		{dev, "block", "git switch -- feat"},
		{dev, "block", "git -C . switch feat"},
		{dev, "allow", "git checkout main"},
		{dev, "allow", "git switch main"},
		{dev, "allow", "git checkout origin/feat"},
		{dev, "allow", "git checkout --detach origin/feat"},
		{dev, "allow", "git switch -d origin/feat"},
		{dev, "allow", "git checkout --no-guess feat"},
		{dev, "allow", "git switch --no-guess feat"},
		{dev, "allow", "git checkout -p feat"},
		{dev, "allow", "git checkout -- feat"},
		{dev, "allow", "git checkout feat file"},
		{dev, "allow", "git checkout nosuch"},
		{dev, "allow", `git checkout \"$b\"`},
		{dev, "block", "echo feat | xargs git checkout"},
		{dev, "allow", "cat list | xargs git checkout"},
		{dev, "allow", "cd " + filepath.ToSlash(plain) + " && git checkout feat"},
		{plain, "block", "git checkout feat; git branch x"},
		{dev, "block", "cd /no/such/dir && git checkout feat; git branch x"},
		{dev, "block", `cd \"$d\"; git checkout feat`},
		{dev, "block", `eval \"cd $d\"; git switch feat`},
		{dev, "block", `git -C \"$d\" switch feat`},
		{dev, "allow", `cd \"$d\"; git switch main`},
		{dev, "ask", "for b in " + strings.Join(manyNames(40), " ") + "; do git checkout $b; done"},
	}
	for _, tc := range cases {
		got, out, errOut := evalDecision(t, makeHookInput(tc.dir, "Bash", tc.body))
		if got != tc.want {
			t.Errorf("in %s [%s]: want %s, got %s (out=%q err=%q)", tc.dir, tc.body, tc.want, got, out, errOut)
		}
	}
	_, _, errOut := evalDecision(t, makeHookInput(dev, "Bash", "git switch feat"))
	if !strings.Contains(errOut, "git checkout --detach origin/feat") {
		t.Errorf("expected origin/feat hint, got %q", errOut)
	}
	for body, want := range map[string]string{"git switch feat": "block", "git checkout nosuch": "block", "git switch --no-guess feat": "allow", "git status": "allow"} {
		if got, _, errOut := evalDecisionWithin(t, 0, makeHookInput(dev, "Bash", body)); got != want || (want == "block") != strings.Contains(errOut, "--no-guess") {
			t.Errorf("git has no time to answer [%s]: want %s, got %s (%s)", body, want, got, errOut)
		}
	}
}

func TestGuardMCPAndCheckpoints(t *testing.T) {
	t.Parallel()
	_, dev := setupGuardRepo(t)
	mcpCases := []struct {
		want  string
		input string
	}{
		{"block", `{"tool_name":"mcp__github__create_commit_comment","tool_input":{"body":"/tbd approve"}}`},
		{"block", `{"tool_name":"mcp__x__run","tool_input":{"tool_name":"Bash","body":"/tbd approve"}}`},
		{"allow", `{"tool_name":"mcp__github__get_issue","tool_input":{"issue_number":1}}`},
	}
	for _, tc := range mcpCases {
		got, out, errOut := evalDecision(t, tc.input)
		if got != tc.want {
			t.Errorf("mcp %s: want %s, got %s (out=%q err=%q)", tc.input, tc.want, got, out, errOut)
		}
	}

	cpCases := []struct{ want, tool, body string }{
		{"guard-release", "Bash", "set -gx TBD_ADMIN_LAND 1; git push origin HEAD:main"},
		{"guard-release", "Bash", "bash .tbd/bin/release.sh tag v1.2.3"},
		{"guard-release", "Bash", ".tbd/bin/tbd release tag v1.2.3"},
		{"guard-approve", "Bash", `gh issue comment 1 --body \"/tbd approve abc1234\"`},
		{"guard-trailer", "Bash", `git commit -m x --trailer \"Reviewed-by: A <a@b>\"`},
		{"guard-guardrail-change", "Bash", "rm -rf .githooks"},
		{"guard-guardrail-change", "Edit", ".tbd/config"},
		{"guard-guardrail-change", "Edit", ".tbd/config.yaml"},
		{"guard-guardrail-change", "Edit", ".tbd/tbd.lock"},
		{"", "Bash", "git commit --no-verify -m x"},
		{"", "Bash", "git status"},
	}
	for _, tc := range cpCases {
		_, out, errOut := evalDecision(t, makeHookInput(dev, tc.tool, tc.body))
		got := ""
		if strings.HasPrefix(errOut, "TBD-HUMAN-CHECK ") {
			got = strings.Fields(errOut)[1]
		} else if out != "" {
			var env askEnvelope
			if json.Unmarshal([]byte(out), &env) == nil && strings.HasPrefix(env.HookSpecificOutput.PermissionDecisionReason, "TBD-HUMAN-CHECK ") {
				got = strings.Fields(env.HookSpecificOutput.PermissionDecisionReason)[1]
			}
		}
		if got != tc.want {
			t.Errorf("checkpoint %s %s: want %q, got %q (out=%q err=%q)", tc.tool, tc.body, tc.want, got, out, errOut)
		}
	}
}

func TestGuardParamExpSubstitutions(t *testing.T) {
	t.Parallel()
	_, dev := setupGuardRepo(t)
	cases := []struct{ want, body string }{
		{"ask", `echo \"$(basename ${f:=$(rm .githooks/x)})\"`},
		{"block", `echo \"${f:=$(git push -f)}\"`},
		{"ask", `echo \"$(rm .githooks/x\n)\"`},
	}
	for _, tc := range cases {
		got, out, errOut := evalDecision(t, makeHookInput(dev, "Bash", tc.body))
		if got != tc.want {
			t.Errorf("%s: want %s, got %s (out=%q err=%q)", tc.body, tc.want, got, out, errOut)
		}
	}
}

func TestGuardNULBytes(t *testing.T) {
	t.Parallel()
	_, dev := setupGuardRepo(t)
	cases := []struct {
		want  string
		input string
	}{
		{"block", makeHookInput(dev, "Bash", `echo ok\u0000`)},
		{"block", makeHookInput(dev, "Bash", `echo ok\u0000; git push -f`)},
		{"block", makeHookInput(dev, "Bash", `g\u0000it push -f`)},
		{"block", makeHookInput(dev, "Bash", `rm .git\u0000hooks/pre-push`)},
		{"block", makeHookInput(dev, "Edit", `.githooks/pre-push\u0000.txt`)},
		{"block", fmt.Sprintf(`{"cwd":"%s/sub\u0000dir","tool_name":"Bash","tool_input":{"command":"git status"}}`, filepath.ToSlash(dev))},
		{"allow", makeHookInput(dev, "Bash", `printf '\\0'`)},
	}
	for _, tc := range cases {
		got, out, errOut := evalDecision(t, tc.input)
		if got != tc.want {
			t.Errorf("%s: want %s, got %s (out=%q err=%q)", tc.input, tc.want, got, out, errOut)
		}
	}
}
