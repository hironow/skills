package main

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/hironow/skills/trunk-based-development/assets/tbd/core"
)

// v1 fetched its last-green tag by name; once the tag is gone from the remote, such a line makes every git fetch fail.
const (
	v1LastGreenFetch        = `^\+refs/tags/last-green\*?:refs/tags/last-green\*?$`
	gitConfigNothingToUnset = 5
)

func runSetup(args []string, stdout, stderr io.Writer) int {
	if len(args) != 0 {
		fmt.Fprintln(stderr, "usage: tbd setup")
		return core.ExitConfigError
	}
	root, err := currentRepoRoot()
	if err != nil {
		fmt.Fprintf(stderr, "tbd setup: %v\n", err)
		return core.ExitConfigError
	}
	cfg, err := loadConfig(root)
	if err != nil {
		fmt.Fprintf(stderr, "tbd setup: %v\n", err)
		return core.ExitConfigError
	}
	if err := runSetupWithConfig(root, cfg, stdout, stderr); err != nil {
		fmt.Fprintf(stderr, "tbd setup: %v\n", err)
		return core.ExitConfigError
	}
	return core.ExitOK
}

func runSetupWithConfig(root string, cfg *core.Config, stdout, stderr io.Writer) error {
	for _, dir := range []string{".githooks", ".tbd/bin"} {
		entries, err := os.ReadDir(filepath.Join(root, filepath.FromSlash(dir)))
		if err != nil {
			continue
		}
		for _, e := range entries {
			if e.IsDir() {
				continue
			}
			p := filepath.Join(root, filepath.FromSlash(dir), e.Name())
			_ = os.Chmod(p, 0o755) //nolint:gosec // G302: hook and shim scripts must be executable
		}
	}
	if err := useHooksOfTBD(root, stderr); err != nil {
		return err
	}
	settings := [][2]string{
		{"pull.rebase", "true"},
		{"rebase.autoStash", "true"},
		{"fetch.prune", "true"},
		{"push.default", "simple"},
		{"branch.autoSetupRebase", "always"},
		{"alias.sync", "pull --rebase"},
	}
	if cfg.Mode == "queue" {
		settings = append(settings, [2]string{"alias.land", "!bash .tbd/bin/tbd land"})
	}
	for _, kv := range settings {
		if _, err := gitRun(defaultCmdTimeout, root, "config", kv[0], kv[1]); err != nil {
			return fmt.Errorf("git config %s: %w", kv[0], err)
		}
	}
	if res, err := gitRun(defaultCmdTimeout, root, "config", "--unset-all", "remote.origin.fetch", v1LastGreenFetch); err != nil && res.exitCode != gitConfigNothingToUnset {
		return fmt.Errorf("git config --unset-all remote.origin.fetch: %w", err)
	}

	curRes, err := gitRun(defaultCmdTimeout, root, "symbolic-ref", "--short", "-q", "HEAD")
	current := "(detached)"
	if err == nil {
		if s := strings.TrimSpace(string(curRes.stdout)); s != "" {
			current = s
		}
	}
	if current != cfg.Trunk && current != "(detached)" {
		fmt.Fprintf(stderr, "! TBD: 現在 '%s' にいる。git switch %s（並行作業は git worktree add --detach <dir> origin/%s）\n", current, cfg.Trunk, cfg.Trunk)
	}
	if res, err := gitRun(defaultCmdTimeout, root, "for-each-ref", "--format=%(refname:short)", "refs/heads"); err == nil {
		others := core.FilterAuditBranchNames(string(res.stdout), cfg.Trunk)
		if len(others) > 0 {
			fmt.Fprintf(stderr, "! ローカルに trunk 以外のブランチがある（trunk に載せて削除する。クラウドのセッションが初めから持つ物は、push せずに残す）:\n%s\n", strings.Join(others, "\n"))
		}
	}
	if err := hooksInForce(root); err != nil {
		return err
	}
	fmt.Fprintf(stdout, "✓ TBD local setup done (mode=%s, hooksPath=.githooks)\n", cfg.Mode)
	if cfg.Mode == "queue" {
		fmt.Fprintln(stdout, "  trunk に入れるときは git land（= .tbd/bin/tbd land）")
	}
	return nil
}

// hooksInForce fails where git looks for hooks in another folder than the one that useHooksOfTBD names for the whole clone.
func hooksInForce(root string) error {
	res, err := gitRun(defaultCmdTimeout, root, "config", "--show-scope", "--show-origin", "--get", "core.hooksPath")
	if err != nil {
		return fmt.Errorf("git config core.hooksPath: %w", err)
	}
	return core.CheckHooksFolder(root, string(res.stdout))
}

// useHooksOfTBD warns as soon as the old value is gone: when another setting fails, the next run would not see it any more.
func useHooksOfTBD(root string, stderr io.Writer) error {
	before, _ := gitRun(defaultCmdTimeout, root, "config", "--show-scope", "--get-all", "core.hooksPath")
	if _, err := gitRun(defaultCmdTimeout, root, "config", "core.hooksPath", ".githooks"); err != nil {
		return fmt.Errorf("git config core.hooksPath: %w", err)
	}
	fmt.Fprint(stderr, core.IgnoredHooksWarning(root, string(before.stdout), hooksOfClone(root)))
	return nil
}
