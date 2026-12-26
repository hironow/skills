package main

import (
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/hironow/skills/trunk-based-development/assets/tbd/core"
)

func runInit(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("init", flag.ContinueOnError)
	fs.SetOutput(stderr)
	modeFlag := fs.String("mode", os.Getenv("TBD_MODE"), "queue or direct (auto-detected if empty)")
	runsOnFlag := fs.String("runs-on", os.Getenv("TBD_RUNS_ON"), "GitHub Actions runs-on value (default ubuntu-latest)")
	lightRunsOn := fs.String("light-runs-on", os.Getenv("TBD_LIGHT_RUNS_ON"), "runs-on value of the jobs that only judge and push (default: --runs-on)")
	lockPath := fs.String("lock", "", "optional path to tbd.lock to install")
	if err := fs.Parse(args); err != nil || fs.NArg() != 0 {
		fmt.Fprintln(stderr, "usage: tbd init [--mode queue|direct] [--runs-on <label>] [--light-runs-on <label>] [--lock <path>]")
		return core.ExitConfigError
	}
	root, err := currentRepoRoot()
	if err != nil {
		fmt.Fprintf(stderr, "tbd init: %v\n", err)
		return core.ExitConfigError
	}
	if _, err := os.Stat(filepath.Join(root, filepath.FromSlash(configRelPath))); err == nil {
		fmt.Fprintln(stderr, "✗ 既に導入済み（.tbd/config.yaml がある）。更新は差分を確認してから手で行う")
		return core.ExitViolation
	}
	mode := *modeFlag
	if mode != "" && mode != "queue" && mode != "direct" {
		fmt.Fprintf(stderr, "✗ mode は queue か direct（今は %s）\n", mode)
		return core.ExitConfigError
	}
	runsOn := strings.TrimSpace(*runsOnFlag)
	if runsOn == "" {
		runsOn = core.DefaultRunsOn
	}
	slug, _ := resolveRepoSlug(root)
	mode = resolveInitMode(mode, slug)

	lock, hasLock, err := loadOptionalLock(*lockPath)
	if err != nil {
		fmt.Fprintf(stderr, "tbd init: %v\n", err)
		return core.ExitConfigError
	}
	v1Files, err := committedV1Files(root)
	if err != nil {
		fmt.Fprintf(stderr, "tbd init: %v\n", err)
		return core.ExitViolation
	}

	claudeMsg, badges, err := installParts(root, slug, mode, runsOn, *lightRunsOn)
	if err != nil {
		fmt.Fprintf(stderr, "tbd init: %v\n", err)
		return core.ExitConfigError
	}
	if hasLock {
		if err := writeLock(root, lock); err != nil {
			fmt.Fprintf(stderr, "tbd init: %v\n", err)
			return core.ExitConfigError
		}
	}
	cfg, err := loadConfig(root)
	if err != nil {
		fmt.Fprintf(stderr, "tbd init: %v\n", err)
		return core.ExitConfigError
	}
	if err := removeFiles(root, v1Files); err != nil {
		fmt.Fprintf(stderr, "tbd init: %v\n", err)
		return core.ExitConfigError
	}
	setupErr := runSetupWithConfig(root, cfg, stdout, stderr)
	printInitSummary(stdout, root, slug, mode, runsOn, claudeMsg, badges, hasLock)
	if len(v1Files) > 0 {
		fmt.Fprintf(stdout, "v1 のファイルを %d 件消した。前の設定は git show HEAD:.tbd/config で見て、.tbd/config.yaml に移す\n", len(v1Files))
	}
	if setupErr != nil {
		fmt.Fprintf(stderr, "tbd init: %v\n", setupErr)
		return core.ExitConfigError
	}
	return core.ExitOK
}

// committedV1Files lists the files of v1 that git tracks. It refuses when a file that init then removes or overwrites
// holds work that git does not have yet.
func committedV1Files(root string) ([]string, error) {
	res, err := gitRun(defaultCmdTimeout, root, "ls-files", "-z", "--", ".tbd")
	if err != nil {
		return nil, fmt.Errorf("git ls-files: %w", err)
	}
	v1 := core.V1FilesIn(core.ParseNULStrings(res.stdout))
	if len(v1) == 0 {
		return nil, nil
	}
	res, err = gitRun(defaultCmdTimeout, root, "status", "--porcelain", "--untracked-files=all", "--",
		".tbd", ".githooks", ".github/workflows/tbd-*.yaml", settingsRelPath)
	if err != nil {
		return nil, fmt.Errorf("git status: %w", err)
	}
	if work := core.UncommittedWork(string(res.stdout)); len(work) > 0 {
		return nil, fmt.Errorf("v1 から置き換えるファイルに、commit していない変更がある:\n%s", strings.Join(work, "\n"))
	}
	return v1, nil
}

func removeFiles(root string, paths []string) error {
	for _, path := range paths {
		if err := os.Remove(filepath.Join(root, filepath.FromSlash(path))); err != nil && !os.IsNotExist(err) {
			return err
		}
	}
	return nil
}

func resolveInitMode(mode, slug string) string {
	if mode != "" {
		return mode
	}
	if slug != "" {
		if _, err := newGHClient().listRulesets(slug); err == nil {
			return "queue"
		}
	}
	return "direct"
}

func loadOptionalLock(lockPath string) (core.Lock, bool, error) {
	if lockPath == "" {
		return core.Lock{}, false, nil
	}
	raw, err := os.ReadFile(lockPath) //nolint:gosec // G304: explicit CLI flag path
	if err != nil {
		return core.Lock{}, false, fmt.Errorf("read lock: %w", err)
	}
	lock, err := core.ParseLock(string(raw))
	if err != nil {
		return core.Lock{}, false, err
	}
	return lock, true, nil
}

// installParts writes every file of this release into the repository at root, except the lock.
func installParts(root, slug, mode, runsOn, lightRunsOn string) (claudeMsg, badges string, err error) {
	if err := installManagedTemplates(root, runsOn, lightRunsOn); err != nil {
		return "", "", err
	}
	if err := writeInitConfig(root, mode); err != nil {
		return "", "", err
	}
	settingsTmpl, err := readTemplate("templates/claude/settings.json")
	if err != nil {
		return "", "", err
	}
	if claudeMsg, err = mergeClaudeSettings(root, settingsTmpl); err != nil {
		return "", "", err
	}
	badges, err = writeBadge(root, mode, slug)
	return claudeMsg, badges, err
}

func installManagedTemplates(root, runsOn, lightRunsOn string) error {
	for _, mt := range managedTemplates {
		data, err := readTemplate(mt.src)
		if err != nil {
			return fmt.Errorf("read embedded %s: %w", mt.src, err)
		}
		if strings.HasPrefix(mt.dst, ".github/workflows/") {
			data = core.RenderWorkflow(data, runsOn, lightRunsOn, core.ReleaseExternal())
		}
		perm := os.FileMode(0o644)
		if mt.mustExec {
			perm = 0o755
		}
		dst := filepath.Join(root, filepath.FromSlash(mt.dst))
		if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
			return err
		}
		if err := os.WriteFile(dst, data, perm); err != nil { //nolint:gosec // G703: dst is joined from fixed embedded managedTemplates entry under repo root
			return err
		}
	}
	return nil
}

func writeInitConfig(root, mode string) error {
	cfgTmpl, err := readTemplate("templates/tbd/config.yaml")
	if err != nil {
		return err
	}
	cfgBody := strings.Replace(string(cfgTmpl), "\nmode: queue\n", "\nmode: "+mode+"\n", 1)
	return os.WriteFile(filepath.Join(root, filepath.FromSlash(configRelPath)), []byte(cfgBody), 0o644) //nolint:gosec // G306: committed config
}

func printInitSummary(stdout io.Writer, root, slug, mode, runsOn, claudeMsg, badges string, hasLock bool) {
	label := slug
	if label == "" {
		label = root
	}
	fmt.Fprintf(stdout, "\n✓ %s に TBD v2 を配置した（mode=%s, runs-on=%s）\n", label, mode, runsOn)
	fmt.Fprintf(stdout, "  .claude/settings.json: %s\n", claudeMsg)
	if !hasLock {
		fmt.Fprintln(stdout, "  ! .tbd/tbd.lock は未配置。リリースから tbd.lock を配置してからコミットする")
	}
	for _, f := range []string{".github/dependabot.yml", ".github/dependabot.yaml"} {
		if _, err := os.Stat(filepath.Join(root, filepath.FromSlash(f))); err == nil {
			fmt.Fprintf(stdout, "  ! %s がある: version updates は PR を作るので導入コミットで削除する\n", f)
		}
	}
	fmt.Fprintf(stdout, "次にやること:\n  1. .tbd/config.yaml の build.cmd / policy.sensitive_paths を合わせる\n  2. tbd-queue.yaml / tbd-trunk.yaml の TODO(tbd-setup) にツールチェーンを足す\n  3. README の題名の下に、次の行（バッジ）を貼る。省くのは、付けないと言われたときだけ:\n     %s\n  4. 人が導入コミットを確認して push する\n  5. 管理者が tbd apply-github を実行する\n", badges)
}
