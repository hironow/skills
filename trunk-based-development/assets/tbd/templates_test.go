package main

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/goccy/go-json"
	"github.com/goccy/go-yaml"

	"github.com/hironow/skills/trunk-based-development/assets/tbd/core"
)

func TestEmbeddedTemplatesValidAndClean(t *testing.T) {
	extra := []string{
		"templates/tbd/config.yaml",
		"templates/tbd/adopt-checks.txt",
		"templates/claude/settings.json",
	}
	for _, mt := range managedTemplates {
		extra = append(extra, mt.src)
	}
	for _, src := range extra {
		data, err := readTemplate(src)
		if err != nil {
			t.Fatalf("readTemplate(%s): %v", src, err)
		}
		if len(bytes.TrimSpace(data)) == 0 {
			t.Errorf("%s is empty", src)
		}
	}

	err := fs.WalkDir(embeddedTemplates, "templates", func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		data, rerr := embeddedTemplates.ReadFile(p)
		if rerr != nil {
			return rerr
		}
		if !utf8.Valid(data) {
			t.Errorf("template %s is not valid UTF-8", p)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}

	rawCfg, err := readTemplate("templates/tbd/config.yaml")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := parseConfigYAML(rawCfg); err != nil {
		t.Fatalf("parse template config.yaml: %v", err)
	}

	rawSettings, err := readTemplate("templates/claude/settings.json")
	if err != nil {
		t.Fatal(err)
	}
	var settings map[string]any
	if err := json.Unmarshal(rawSettings, &settings); err != nil {
		t.Fatalf("parse template settings.json: %v", err)
	}
	if !strings.Contains(string(rawSettings), `"TBD_AGENT": "claude-code"`) {
		t.Error("settings.json missing TBD_AGENT=claude-code")
	}
	if !strings.Contains(string(rawSettings), `.tbd/bin/tbd\" guard-tool`) {
		t.Error("settings.json missing guard-tool PreToolUse hook")
	}
}

func TestWorkflowTemplatesMatchConstants(t *testing.T) {
	queueBytes, err := readTemplate("templates/workflows/tbd-queue.yaml")
	if err != nil {
		t.Fatal(err)
	}
	queue := string(queueBytes)
	for _, want := range []string{
		"  " + core.RejectJobName + ":",
		"  " + core.LandJobName + ":",
		"name: " + core.VerifyCheckContext,
		"name: " + core.AskStepName,
		"name: " + core.NoResultStepName,
		"name: " + core.WaitStepName,
	} {
		if !strings.Contains(queue, want) {
			t.Errorf("tbd-queue.yaml missing %q", want)
		}
	}

	workflows := []string{
		"templates/workflows/tbd-queue.yaml",
		"templates/workflows/tbd-approve.yaml",
		"templates/workflows/tbd-trunk.yaml",
		"templates/workflows/tbd-guard.yaml",
		"templates/workflows/tbd-audit.yaml",
	}
	for _, wf := range workflows {
		b, err := readTemplate(wf)
		if err != nil {
			t.Fatal(err)
		}
		text := string(b)
		if !strings.Contains(text, "runs-on: ubuntu-latest") {
			t.Errorf("%s missing default runs-on: ubuntu-latest", wf)
		}
		inRunOrEnv := false
		for line := range strings.SplitSeq(text, "\n") {
			trimmed := strings.TrimSpace(line)
			if strings.HasPrefix(trimmed, "run:") || strings.HasPrefix(trimmed, "env:") {
				inRunOrEnv = true
			} else if strings.HasPrefix(trimmed, "if:") || strings.HasPrefix(trimmed, "- name:") || strings.HasPrefix(trimmed, "- uses:") {
				inRunOrEnv = false
			}
			if inRunOrEnv && strings.Contains(trimmed, "github.event.comment.body") {
				t.Errorf("%s interpolates github.event.comment.body inside run/env: %s", wf, trimmed)
			}
		}
	}
}

func makeLockText(digest string) string {
	return lockText(core.Release{
		Version: "0.1.0", ReleaseRepo: "example/skills", TagPrefix: "tbd/v",
		SHA256LinuxAMD64: digest, SHA256LinuxARM64: digest, SHA256DarwinARM64: digest, SHA256WindowsAMD64: digest,
	})
}

func sha256Hex(data []byte) string {
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

func writeExec(t *testing.T, p, body string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(body), 0o755); err != nil {
		t.Fatal(err)
	}
}

type shimRunFunc func(binDir string, extraEnv []string, args ...string) (int, string, string)

func newShimRunner(t *testing.T, repo, home, shimPath string) shimRunFunc {
	t.Helper()
	return func(binDir string, extraEnv []string, args ...string) (int, string, string) {
		t.Helper()
		cmd := exec.Command("/bin/bash", append([]string{shimPath}, args...)...)
		cmd.Dir = repo
		basePath := os.Getenv("PATH")
		if binDir != "" {
			basePath = binDir + string(os.PathListSeparator) + basePath
		}
		env := []string{"PATH=" + basePath, "HOME=" + home}
		env = append(env, extraEnv...)
		cmd.Env = env
		var out, errOut bytes.Buffer
		cmd.Stdout = &out
		cmd.Stderr = &errOut
		err := cmd.Run()
		code := 0
		if err != nil {
			var ee *exec.ExitError
			if errors.As(err, &ee) {
				code = ee.ExitCode()
			} else {
				t.Fatalf("exec shim: %v", err)
			}
		}
		return code, out.String(), errOut.String()
	}
}

func setupShimFixture(t *testing.T) (tmp, repo, fakeBin, payloadPath, payloadSHA string, runShim shimRunFunc) {
	t.Helper()
	shimBytes, err := readTemplate("templates/shim/tbd")
	if err != nil {
		t.Fatal(err)
	}
	tmp = t.TempDir()
	repo = filepath.Join(tmp, "repo")
	if err := os.MkdirAll(filepath.Join(repo, ".tbd", "bin"), 0o755); err != nil {
		t.Fatal(err)
	}
	runGitOut(t, repo, "init", "-q", "-b", "main")
	shimPath := filepath.Join(repo, ".tbd", "bin", "tbd")
	writeFile(t, shimPath, string(shimBytes), 0o755)

	fakeBin = filepath.Join(tmp, "fake-tbd")
	writeExec(t, fakeBin, "#!/usr/bin/env bash\necho \"FROM_FAKE $*\"\n")

	payload := []byte("#!/usr/bin/env bash\necho \"FROM_PAYLOAD $*\"\n")
	payloadPath = filepath.Join(tmp, "payload")
	writeFile(t, payloadPath, string(payload), 0o644)
	payloadSHA = sha256Hex(payload)
	runShim = newShimRunner(t, repo, filepath.Join(tmp, "home"), shimPath)
	return tmp, repo, fakeBin, payloadPath, payloadSHA, runShim
}

func TestShimTBDContract(t *testing.T) {
	t.Parallel()
	if runtime.GOOS == "windows" {
		t.Skip("POSIX shell shim test")
	}
	if runtime.GOARCH != "amd64" && runtime.GOARCH != "arm64" {
		t.Skipf("unsupported test arch %s", runtime.GOARCH)
	}
	tmp, repo, fakeBin, payloadPath, payloadSHA, runShim := setupShimFixture(t)

	t.Run("uses TBD_BIN for human", func(t *testing.T) {
		code, out, errOut := runShim("", []string{"TBD_BIN=" + fakeBin}, "version")
		if code != 0 || strings.TrimSpace(out) != "FROM_FAKE version" {
			t.Fatalf("code=%d out=%q err=%q", code, out, errOut)
		}
	})

	t.Run("rejects non-executable TBD_BIN", func(t *testing.T) {
		bad := filepath.Join(tmp, "not-exec")
		writeFile(t, bad, "x", 0o644)
		code, _, errOut := runShim("", []string{"TBD_BIN=" + bad}, "version")
		if code != 2 || !strings.Contains(errOut, "not executable") {
			t.Fatalf("code=%d err=%q", code, errOut)
		}
	})

	testShimAgentIgnoresOverride(t, repo, fakeBin, runShim)
	testShimDownloadsAndVerify(t, repo, payloadPath, payloadSHA, runShim)
	testShimRepeatsAFailedDownload(t, repo, payloadPath, payloadSHA, runShim)
	testShimInvalidLocks(t, repo, payloadSHA, runShim)
	testShimWithTheAwkOfDebian12(t, repo, payloadSHA, runShim)
	testShimReadsTheLockNextToIt(t, repo, payloadSHA)
}

// The hook of an agent starts the script of its clone in the folder where the agent works, which can be a worktree on another
// release or no repository at all.
func testShimReadsTheLockNextToIt(t *testing.T, repo, payloadSHA string) {
	t.Helper()
	lock := makeLockText(payloadSHA)
	writeFile(t, filepath.Join(repo, ".tbd", "tbd.lock"), lock, 0o644)
	cache := t.TempDir()
	writeExec(t, filepath.Join(cache, "tbd", "0.1.0", payloadSHA, "tbd"), "#!/usr/bin/env bash\necho \"FROM_CLONE $*\"\n")
	worktree := func(lock string) string {
		dir := t.TempDir()
		runGitOut(t, dir, "init", "-q")
		if err := os.Mkdir(filepath.Join(dir, ".tbd"), 0o755); err != nil {
			t.Fatal(err)
		}
		writeFile(t, filepath.Join(dir, ".tbd", "tbd.lock"), lock, 0o644)
		return dir
	}
	script := filepath.Join(repo, ".tbd", "bin", "tbd")
	shim, err := os.ReadFile(script)
	if err != nil {
		t.Fatal(err)
	}
	writeFile(t, filepath.Join(repo, `.tbd\bin\tbd`), string(shim), 0o644)
	writeExec(t, filepath.Join(cache, "tbd", "0.1.0", payloadSHA, "tbd.exe"), "#!/usr/bin/env bash\necho \"FROM_CLONE $*\"\n")
	windows := t.TempDir()
	writeExec(t, filepath.Join(windows, "uname"), "#!/usr/bin/env bash\nif [ \"$1\" = -s ]; then echo MINGW64_NT-10.0; else echo x86_64; fi\n")
	for _, tc := range []struct{ name, dir, script, bin string }{
		{"in a worktree whose lock has a key more", worktree(lock + "later=1\n"), script, ""},
		{"in a worktree whose lock has a key less", worktree(strings.Replace(lock, "gh_version=", "# gh_version=", 1)), script, ""},
		{"outside every repository", t.TempDir(), script, ""},
		{"by a path from the top", repo, ".tbd/bin/tbd", ""},
		{"by its name alone", filepath.Dir(script), "tbd", ""},
		{"by a path with backslashes on Windows", repo, `.tbd\bin\tbd`, windows},
	} {
		t.Run("runs the tbd of its own lock "+tc.name, func(t *testing.T) {
			run := newShimRunner(t, tc.dir, t.TempDir(), tc.script)
			if code, out, errOut := run(tc.bin, []string{"XDG_CACHE_HOME=" + cache}, "guard-tool"); code != 0 || out != "FROM_CLONE guard-tool\n" {
				t.Errorf("code=%d out=%q err=%q", code, out, errOut)
			}
		})
	}
}

func testShimAgentIgnoresOverride(t *testing.T, repo, fakeBin string, runShim shimRunFunc) {
	t.Helper()
	otherSHA := strings.Repeat("a", 64)
	for _, agentEnv := range []string{"TBD_AGENT=claude-code", "CLAUDECODE=1"} {
		t.Run("ignores TBD_BIN when "+agentEnv, func(t *testing.T) {
			cache := t.TempDir()
			marker := filepath.Join(t.TempDir(), "curl-called")
			binDir := t.TempDir()
			writeExec(t, filepath.Join(binDir, "curl"), fmt.Sprintf("#!/usr/bin/env bash\necho called > %q\nexit 1\n", marker))
			notedPauses(t, binDir)
			writeFile(t, filepath.Join(repo, ".tbd", "tbd.lock"), makeLockText(otherSHA), 0o644)
			code, out, errOut := runShim(binDir, []string{"TBD_BIN=" + fakeBin, agentEnv, "XDG_CACHE_HOME=" + cache}, "version")
			if code != 2 || strings.Contains(out, "FROM_FAKE") || !strings.Contains(errOut, "download failed") {
				t.Fatalf("code=%d out=%q err=%q", code, out, errOut)
			}
			if _, err := os.Stat(marker); err != nil {
				t.Fatalf("expected shim to ignore TBD_BIN and invoke curl: %v", err)
			}
		})
	}
}

func testShimDownloadsAndVerify(t *testing.T, repo, payloadPath, payloadSHA string, runShim shimRunFunc) {
	t.Helper()
	t.Run("downloads and verifies matching sha256 then hits cache", func(t *testing.T) {
		cache := t.TempDir()
		marker := filepath.Join(t.TempDir(), "curl-count")
		binDir := t.TempDir()
		writeExec(t, filepath.Join(binDir, "curl"), fmt.Sprintf(
			"#!/usr/bin/env bash\necho 1 >> %q\nout=\"\"\nwhile [ $# -gt 0 ]; do if [ \"$1\" = -o ]; then out=\"$2\"; shift 2; else shift; fi; done\ncp %q \"$out\"\n",
			marker, payloadPath,
		))
		writeFile(t, filepath.Join(repo, ".tbd", "tbd.lock"), makeLockText(payloadSHA), 0o644)
		code, out, errOut := runShim(binDir, []string{"XDG_CACHE_HOME=" + cache}, "hi")
		if code != 0 || strings.TrimSpace(out) != "FROM_PAYLOAD hi" {
			t.Fatalf("first run: code=%d out=%q err=%q", code, out, errOut)
		}
		code, out, errOut = runShim(binDir, []string{"XDG_CACHE_HOME=" + cache}, "again")
		if code != 0 || strings.TrimSpace(out) != "FROM_PAYLOAD again" {
			t.Fatalf("cached run: code=%d out=%q err=%q", code, out, errOut)
		}
		raw, err := os.ReadFile(marker)
		if err != nil {
			t.Fatal(err)
		}
		if lines := strings.Split(strings.TrimSpace(string(raw)), "\n"); len(lines) != 1 {
			t.Fatalf("expected 1 download, got %d", len(lines))
		}
	})

	t.Run("rejects sha256 mismatch and leaves no cached binary", func(t *testing.T) {
		cache := t.TempDir()
		binDir := t.TempDir()
		writeExec(t, filepath.Join(binDir, "curl"), "#!/usr/bin/env bash\nout=\"\"\nwhile [ $# -gt 0 ]; do if [ \"$1\" = -o ]; then out=\"$2\"; shift 2; else shift; fi; done\necho tampered > \"$out\"\n")
		writeFile(t, filepath.Join(repo, ".tbd", "tbd.lock"), makeLockText(payloadSHA), 0o644)
		code, _, errOut := runShim(binDir, []string{"XDG_CACHE_HOME=" + cache}, "version")
		if code != 2 || !strings.Contains(errOut, "sha256 mismatch") {
			t.Fatalf("code=%d err=%q", code, errOut)
		}
		cached := filepath.Join(cache, "tbd", "0.1.0", payloadSHA, "tbd")
		if _, err := os.Stat(cached); err == nil {
			t.Fatalf("tampered binary was installed at %s", cached)
		}
	})
}

func testShimRepeatsAFailedDownload(t *testing.T, repo, payloadPath, payloadSHA string, runShim shimRunFunc) {
	t.Helper()
	for _, tc := range []struct {
		name           string
		failures, code int
	}{{"until it succeeds", 3, 0}, {"but not for ever", 4, 2}} {
		t.Run("repeats a failed download "+tc.name, func(t *testing.T) {
			binDir := t.TempDir()
			writeFailingCurl(t, binDir, tc.failures, payloadPath)
			pauses := notedPauses(t, binDir)
			writeFile(t, filepath.Join(repo, ".tbd", "tbd.lock"), makeLockText(payloadSHA), 0o644)
			code, out, errOut := runShim(binDir, []string{"XDG_CACHE_HOME=" + t.TempDir()}, "hi")
			if code != tc.code || (out == "FROM_PAYLOAD hi\n") != (code == 0) || strings.Contains(errOut, "download failed") != (code == 2) {
				t.Errorf("code=%d out=%q err=%q", code, out, errOut)
			}
			if noted, err := os.ReadFile(pauses); err != nil || string(noted) != "1\n2\n4\n" {
				t.Errorf("it paused for %q seconds, %v", noted, err)
			}
		})
	}
}

// writeFailingCurl puts a curl into dir that fails so many times before it gives the file.
func writeFailingCurl(t *testing.T, dir string, failures int, file string) {
	t.Helper()
	writeExec(t, filepath.Join(dir, "curl"), fmt.Sprintf(`#!/usr/bin/env bash
echo call >> %[1]q
[ "$(grep -c call %[1]q)" -gt %[2]d ] || { echo half > "${@: -2:1}"; echo "curl: (6) Could not resolve host" >&2; exit 6; }
while [ "$1" != -o ]; do shift; done
cp %[3]q "$2"
`, filepath.Join(dir, "calls"), failures, file))
}

// notedPauses puts a sleep into dir that takes no time, and returns the file with the times it was asked for.
func notedPauses(t *testing.T, dir string) string {
	t.Helper()
	pauses := filepath.Join(dir, "pauses")
	writeExec(t, filepath.Join(dir, "sleep"), fmt.Sprintf("#!/usr/bin/env bash\necho \"$1\" >> %q\n", pauses))
	return pauses
}

func testShimInvalidLocks(t *testing.T, repo, payloadSHA string, runShim shimRunFunc) {
	t.Helper()
	t.Run("rejects invalid tbd.lock", func(t *testing.T) {
		badLocks := []string{
			makeLockText("short"),
			makeLockText(payloadSHA[1:]),
			makeLockText(payloadSHA + "a"),
			makeLockText(payloadSHA[1:] + "g"),
			makeLockText(payloadSHA[1:] + "A"),
			makeLockText(payloadSHA) + "unknown=1\n",
			makeLockText(payloadSHA) + "version=0.1.0\n",
			strings.Replace(makeLockText(payloadSHA), "gh_version=", "# gh_version=", 1),
		}
		for i, content := range badLocks {
			writeFile(t, filepath.Join(repo, ".tbd", "tbd.lock"), content, 0o644)
			code, _, errOut := runShim("", []string{"XDG_CACHE_HOME=" + t.TempDir()}, "version")
			if code != 2 || !strings.Contains(errOut, "invalid") || !strings.Contains(errOut, "git pull --rebase") {
				t.Fatalf("case %d: code=%d err=%q", i, code, errOut)
			}
		}
	})
}

// The mawk of Debian 12 takes the {64} of a pattern as text. The stand-in makes any awk do so.
func testShimWithTheAwkOfDebian12(t *testing.T, repo, payloadSHA string, runShim shimRunFunc) {
	t.Helper()
	t.Run("reads tbd.lock with an awk that knows no repeat counts", func(t *testing.T) {
		awk, err := exec.LookPath("awk")
		if err != nil {
			t.Fatal(err)
		}
		binDir := t.TempDir()
		writeExec(t, filepath.Join(binDir, "awk"), fmt.Sprintf(`#!/usr/bin/env bash
from=']{'; to=']\{'; args=()
for arg in "$@"; do args+=("${arg//"$from"/$to}"); done
exec %q "${args[@]}"
`, awk))
		writeExec(t, filepath.Join(binDir, "curl"), "#!/usr/bin/env bash\nexit 1\n")
		notedPauses(t, binDir)
		writeFile(t, filepath.Join(repo, ".tbd", "tbd.lock"), makeLockText(payloadSHA), 0o644)
		code, _, errOut := runShim(binDir, []string{"XDG_CACHE_HOME=" + t.TempDir()}, "version")
		if code != 2 || !strings.Contains(errOut, "download failed") {
			t.Fatalf("a good lock must get as far as the download: code=%d err=%q", code, errOut)
		}
	})
}

func TestInitSetupDriftDetectRoundTrip(t *testing.T) {
	tmp := t.TempDir()
	repo := filepath.Join(tmp, "repo")
	if err := os.MkdirAll(repo, 0o755); err != nil {
		t.Fatal(err)
	}
	runGitOut(t, repo, "init", "-q", "-b", "main")
	runGitOut(t, repo, "config", "user.name", "dev")
	runGitOut(t, repo, "config", "user.email", "dev@example.invalid")
	if err := os.WriteFile(filepath.Join(repo, "README.md"), []byte("hi\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	runGitOut(t, repo, "add", "README.md")
	runGitOut(t, repo, "commit", "-qm", "init")

	lockFile := filepath.Join(tmp, "tbd.lock")
	if err := os.WriteFile(lockFile, []byte(makeLockText(strings.Repeat("b", 64))), 0o644); err != nil {
		t.Fatal(err)
	}

	t.Chdir(repo)
	var out, errOut bytes.Buffer
	if rc := runInit([]string{"--mode", "queue", "--lock", lockFile}, &out, &errOut); rc != 0 {
		t.Fatalf("init rc=%d out=%s err=%s", rc, out.String(), errOut.String())
	}
	if badge, commit := strings.Index(out.String(), "](.tbd/badge.svg)"), strings.Index(out.String(), "導入コミットを確認"); badge < 0 || commit < badge {
		t.Errorf("init must name the README badge before the adoption commit:\n%s", out.String())
	}

	out.Reset()
	errOut.Reset()
	if rc := runDrift(nil, &out, &errOut); rc != 0 {
		t.Fatalf("drift rc=%d out=%s err=%s", rc, out.String(), errOut.String())
	}

	out.Reset()
	errOut.Reset()
	if rc := runDetect(nil, &out, &errOut); rc != 0 {
		t.Fatalf("detect rc=%d out=%s err=%s", rc, out.String(), errOut.String())
	}
	if !strings.Contains(out.String(), "TBD-START current") {
		t.Fatalf("expected TBD-START current, got:\n%s", out.String())
	}

	cp := filepath.Join(repo, ".tbd", "checkpoints.txt")
	if err := os.WriteFile(cp, []byte("modified\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	out.Reset()
	errOut.Reset()
	if rc := runDrift(nil, &out, &errOut); rc != 1 || !strings.Contains(out.String(), "TBD-DRIFT-CHANGED") {
		t.Fatalf("expected drift rc=1 CHANGED, got rc=%d out=%s err=%s", rc, out.String(), errOut.String())
	}

	foreign := filepath.Join(tmp, "foreign")
	if err := os.MkdirAll(filepath.Join(foreign, ".tbd"), 0o755); err != nil {
		t.Fatal(err)
	}
	runGitOut(t, foreign, "init", "-q", "-b", "main")
	if err := os.WriteFile(filepath.Join(foreign, ".tbd", "config"), []byte("TBD_MODE=queue\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	t.Chdir(foreign)
	out.Reset()
	errOut.Reset()
	if rc := runDetect(nil, &out, &errOut); rc != 0 || !strings.Contains(out.String(), "TBD-START foreign") {
		t.Fatalf("expected foreign, got rc=%d out=%s err=%s", rc, out.String(), errOut.String())
	}
}

func TestReleaseAndPrePushRejectAgentOverride(t *testing.T) {
	t.Setenv("TBD_AGENT", "claude-code")
	t.Setenv("TBD_ADMIN_LAND", "1")
	t.Setenv("TBD_RELEASE_MANAGER", "1")

	var out, errOut bytes.Buffer
	if rc := runRelease([]string{"tag", "v0.1.0"}, &out, &errOut); rc != core.ExitViolation || !strings.Contains(errOut.String(), "TBD-HUMAN-CHECK guard-release") {
		t.Fatalf("release as agent: rc=%d err=%q", rc, errOut.String())
	}

	tmp := t.TempDir()
	runGitOut(t, tmp, "init", "-q", "-b", "main")
	cfgBytes, err := readTemplate("templates/tbd/config.yaml")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(tmp, ".tbd"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(tmp, ".tbd", "config.yaml"), cfgBytes, 0o644); err != nil {
		t.Fatal(err)
	}
	t.Chdir(tmp)
	out.Reset()
	errOut.Reset()
	stdin := strings.NewReader("refs/heads/main " + strings.Repeat("1", 40) + " refs/heads/main " + strings.Repeat("0", 40) + "\n")
	if rc := runPrePush([]string{"origin"}, stdin, &out, &errOut); rc != core.ExitViolation || !strings.Contains(errOut.String(), "TBD-HUMAN-CHECK guard-release") {
		t.Fatalf("pre-push admin override as agent: rc=%d err=%q", rc, errOut.String())
	}
}

func TestInitUsesTheCheckoutOfTheLock(t *testing.T) {
	t.Parallel()
	files, err := ownTemplates(t.TempDir(), upgradeSettings)
	if err != nil {
		t.Fatal(err)
	}
	pins := core.ReleaseExternal()
	uses := 0
	for name, f := range files {
		for line := range strings.Lines(string(f.Data)) {
			if !strings.Contains(line, "uses: actions/checkout@") {
				continue
			}
			uses++
			if !strings.HasSuffix(line, "@"+pins.CheckoutSHA+" # "+pins.CheckoutVersion+"\n") {
				t.Errorf("%s: %s", name, line)
			}
		}
	}
	if uses == 0 {
		t.Error("no workflow checks the repository out")
	}
}

func TestDriftComparesTheCheckoutWithTheLock(t *testing.T) {
	repo, lock := t.TempDir(), filepath.Join(t.TempDir(), "tbd.lock")
	writeFile(t, lock, makeLockText(strings.Repeat("b", 64)), 0o644)
	runGitOut(t, repo, "init", "-q", "-b", "main")
	t.Chdir(repo)
	var out, errOut bytes.Buffer
	if rc := runInit([]string{"--mode", "queue", "--lock", lock}, &out, &errOut); rc != 0 {
		t.Fatalf("init rc=%d err=%s", rc, errOut.String())
	}
	const other = "      - uses: actions/checkout@v4\n"
	queue := filepath.Join(repo, filepath.FromSlash(queueWorkflow))
	text, err := os.ReadFile(queue)
	if err != nil {
		t.Fatal(err)
	}
	drift := func() (int, string) {
		out.Reset()
		rc := runDrift(nil, &out, &errOut)
		return rc, out.String()
	}
	writeFile(t, filepath.Join(repo, ".github", "workflows", "own.yaml"), "steps:\n"+other, 0o644)
	if rc, got := drift(); rc != 0 {
		t.Errorf("the repository's own workflow may use any checkout: exit %d\n%s", rc, got)
	}
	writeFile(t, queue, string(text)+"  own:\n    steps:\n"+other, 0o644)
	if rc, got := drift(); rc != 1 || strings.Count(got, "CHANGED") != 1 || !strings.Contains(got, "TBD-DRIFT-CHANGED "+queueWorkflow+":actions/checkout\n") {
		t.Errorf("a step with another checkout: exit %d\n%s", rc, got)
	}
	writeFile(t, queue, string(text), 0o644)
	newer := strings.Replace(makeLockText(strings.Repeat("b", 64)), core.ReleaseExternal().CheckoutSHA, strings.Repeat("c", 40), 1)
	writeFile(t, filepath.Join(repo, filepath.FromSlash(core.LockPath)), newer, 0o644)
	if rc, got := drift(); rc != 1 || strings.Count(got, ":actions/checkout\n") != 5 {
		t.Errorf("another checkout in the lock: exit %d\n%s", rc, got)
	}
}

// Git for Windows checks text out with CRLF. On another system bash does not run a script with CRLF, so it is a difference.
func TestDriftInACheckoutWithCRLF(t *testing.T) {
	repo, lock := t.TempDir(), filepath.Join(t.TempDir(), "tbd.lock")
	writeFile(t, lock, makeLockText(strings.Repeat("b", 64)), 0o644)
	runGitOut(t, repo, "init", "-q", "-b", "main")
	t.Chdir(repo)
	var out, errOut bytes.Buffer
	if rc := runInit([]string{"--mode", "queue", "--lock", lock}, &out, &errOut); rc != 0 {
		t.Fatalf("init rc=%d err=%s", rc, errOut.String())
	}
	scripts := 0
	for _, part := range managedTemplates {
		file := filepath.Join(repo, filepath.FromSlash(part.dst))
		text, err := os.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}
		writeFile(t, file, strings.ReplaceAll(string(text), "\n", "\r\n"), 0o755)
		if !part.allowFit {
			scripts++
		}
	}
	want, wantLine := core.ExitViolation, fmt.Sprintf("違う部品が %d 件ある", scripts)
	if runtime.GOOS == "windows" {
		want, wantLine = core.ExitOK, "合わせ込み 0 件"
	}
	out.Reset()
	if rc := runDrift(nil, &out, &errOut); rc != want || !strings.Contains(out.String(), wantLine) {
		t.Errorf("exit %d, want %d and %q\n%s", rc, want, wantLine, out.String())
	}
}

func TestInitPutsLightJobsOnTheirOwnRunner(t *testing.T) {
	jobRunners := func(t *testing.T, args ...string) map[string]string {
		t.Helper()
		repo, lock := t.TempDir(), filepath.Join(t.TempDir(), "tbd.lock")
		writeFile(t, lock, makeLockText(strings.Repeat("b", 64)), 0o644)
		runGitOut(t, repo, "init", "-q", "-b", "main")
		t.Chdir(repo)
		var out, errOut bytes.Buffer
		if rc := runInit(append([]string{"--mode", "queue", "--lock", lock}, args...), &out, &errOut); rc != 0 {
			t.Fatalf("init rc=%d err=%s", rc, errOut.String())
		}
		if rc := runDrift(args, &out, &errOut); rc != 0 {
			t.Errorf("drift %v rc=%d out=%s err=%s", args, rc, out.String(), errOut.String())
		}
		runners := map[string]string{}
		for _, name := range []string{"tbd-queue", "tbd-approve"} {
			raw, err := os.ReadFile(filepath.Join(repo, ".github", "workflows", name+".yaml"))
			if err != nil {
				t.Fatal(err)
			}
			var wf struct {
				Jobs map[string]struct {
					RunsOn string `yaml:"runs-on"`
				} `yaml:"jobs"`
			}
			if err := yaml.Unmarshal(raw, &wf); err != nil {
				t.Fatal(err)
			}
			for id, job := range wf.Jobs {
				runners[id] = job.RunsOn
			}
		}
		return runners
	}
	for _, tc := range []struct {
		name         string
		args         []string
		build, light string
	}{
		{"one runner for every job", []string{"--runs-on", "pool"}, "pool", "pool"},
		{"light jobs apart", []string{"--runs-on", "pool", "--light-runs-on", "ubuntu-slim"}, "pool", "ubuntu-slim"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			want := map[string]string{"build": tc.build, "tbd-verify": tc.light, "land": tc.light, "reject": tc.light, "tell-end": tc.light, "requeue": tc.light}
			if got := jobRunners(t, tc.args...); !maps.Equal(got, want) {
				t.Errorf("runners = %v, want %v", got, want)
			}
		})
	}
}
