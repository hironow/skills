package main

import (
	"fmt"
	"io"
	"os"
	"strings"

	"github.com/hironow/skills/trunk-based-development/assets/tbd/core"
)

func runRelease(args []string, stdout, stderr io.Writer) int {
	if core.IsAgent(os.Getenv("TBD_AGENT"), os.Getenv("CLAUDECODE")) {
		fmt.Fprintln(stderr, "TBD-HUMAN-CHECK guard-release ✗ TBD: リリース操作はリリース担当の人が自分の端末で行う")
		return core.ExitViolation
	}
	if len(args) < 1 {
		fmt.Fprintln(stderr, "usage: tbd release <tag|cut|pick|retire> ...")
		return core.ExitConfigError
	}
	command, args := args[0], args[1:]
	root, err := currentRepoRoot()
	if err != nil {
		fmt.Fprintf(stderr, "tbd release: %v\n", err)
		return core.ExitConfigError
	}
	cfg, err := loadConfig(root)
	if err != nil {
		fmt.Fprintf(stderr, "tbd release: %v\n", err)
		return core.ExitConfigError
	}
	if _, err := gitRun(gitFetchTimeout, root, "fetch", "--quiet", "--tags", "--force", "origin", "+refs/heads/*:refs/remotes/origin/*", "+refs/tbd/*:refs/tbd/*"); err != nil {
		fmt.Fprintln(stderr, "✗ TBD: fetch に失敗")
		return core.ExitConfigError
	}
	slug, _ := resolveRepoSlug(root)
	gh := newGHClient()
	trunk := "origin/" + cfg.Trunk

	switch command {
	case "tag":
		return releaseTag(root, cfg, gh, slug, trunk, args, stdout, stderr)
	case "cut":
		return releaseCut(root, cfg, gh, slug, trunk, args, stdout, stderr)
	case "pick":
		return releasePick(root, cfg, trunk, args, stdout, stderr)
	case "retire":
		return releaseRetire(root, args, stdout, stderr)
	default:
		fmt.Fprintln(stderr, "usage: tbd release <tag|cut|pick|retire> ...")
		return core.ExitConfigError
	}
}

func releaseTag(root string, cfg *core.Config, gh *ghClient, slug, trunk string, args []string, stdout, stderr io.Writer) int {
	if len(args) < 1 || len(args) > 2 {
		fmt.Fprintln(stderr, "usage: tbd release tag <vX.Y.Z> [commit]")
		return core.ExitConfigError
	}
	ver := args[0]
	if !core.IsValidReleaseTag(ver) {
		fmt.Fprintln(stderr, "✗ TBD: タグは vX.Y.Z 形式")
		return core.ExitViolation
	}
	target := core.LastGreenRef
	if len(args) == 2 {
		target = args[1]
	}
	sha, err := gitRevParse(root, target+"^{commit}")
	if err != nil {
		fmt.Fprintf(stderr, "✗ TBD: コミットが見つからない: %s\n", target)
		return core.ExitViolation
	}
	onRelease := false
	if res, err := gitRun(defaultCmdTimeout, root, "branch", "-r", "--contains", sha, "--list", "origin/"+cfg.ReleasePrefix+"*"); err == nil && strings.TrimSpace(string(res.stdout)) != "" {
		onRelease = true
	}
	if !gitIsAncestor(root, sha, trunk) && !onRelease {
		fmt.Fprintf(stderr, "✗ TBD: %s は trunk にも release ブランチにもない\n", sha[:7])
		return core.ExitViolation
	}
	if slug == "" || gh.greenRunsCount(slug, sha) == 0 {
		fmt.Fprintf(stderr, "✗ TBD: %s の CI（tbd-queue / tbd-trunk）が緑ではない\n", sha[:7])
		return core.ExitViolation
	}
	if _, err := gitRun(defaultCmdTimeout, root, "tag", "-a", ver, sha, "-m", "Release "+ver); err != nil {
		fmt.Fprintf(stderr, "✗ TBD: タグ作成に失敗: %s\n", ver)
		return core.ExitViolation
	}
	if _, err := gitRun(gitFetchTimeout, root, "push", "origin", "refs/tags/"+ver); err != nil {
		fmt.Fprintf(stderr, "✗ TBD: タグの push に失敗: %s\n", ver)
		return core.ExitViolation
	}
	fmt.Fprintf(stdout, "✓ %s -> %s\n", ver, sha[:7])
	return core.ExitOK
}

func releaseCut(root string, cfg *core.Config, gh *ghClient, slug, trunk string, args []string, stdout, stderr io.Writer) int {
	if len(args) < 1 || len(args) > 2 {
		fmt.Fprintln(stderr, "usage: tbd release cut <name> [commit|tag]")
		return core.ExitConfigError
	}
	target := core.LastGreenRef
	if len(args) == 2 {
		target = args[1]
	}
	sha, err := gitRevParse(root, target+"^{commit}")
	if err != nil {
		fmt.Fprintf(stderr, "✗ TBD: コミットが見つからない: %s\n", target)
		return core.ExitViolation
	}
	if !gitIsAncestor(root, sha, trunk) {
		fmt.Fprintln(stderr, "✗ TBD: release ブランチは trunk 上のコミットから切る")
		return core.ExitViolation
	}
	if slug == "" || gh.greenRunsCount(slug, sha) == 0 {
		fmt.Fprintf(stderr, "✗ TBD: %s の CI が緑ではない\n", sha[:7])
		return core.ExitViolation
	}
	branch := cfg.ReleasePrefix + args[0]
	if _, err := gitRevParse(root, "refs/remotes/origin/"+branch); err == nil {
		fmt.Fprintf(stderr, "✗ TBD: %s は既にある\n", branch)
		return core.ExitViolation
	}
	if err := gitPushReleaseManager(root, sha+":refs/heads/"+branch); err != nil {
		fmt.Fprintf(stderr, "✗ TBD: %s の push に失敗\n", branch)
		return core.ExitViolation
	}
	fmt.Fprintf(stdout, "✓ %s を %s から作成\n", branch, sha[:7])
	return core.ExitOK
}

func releasePick(root string, cfg *core.Config, trunk string, args []string, stdout, stderr io.Writer) int {
	if len(args) < 2 {
		fmt.Fprintln(stderr, "usage: tbd release pick <release/name> <sha>...")
		return core.ExitConfigError
	}
	branch := args[0]
	if !strings.HasPrefix(branch, cfg.ReleasePrefix) {
		fmt.Fprintf(stderr, "✗ TBD: %s は release ブランチではない\n", branch)
		return core.ExitViolation
	}
	if _, err := gitRevParse(root, "refs/remotes/origin/"+branch+"^{commit}"); err != nil {
		fmt.Fprintf(stderr, "✗ TBD: %s が見つからない\n", branch)
		return core.ExitViolation
	}
	shas := make([]string, 0, len(args)-1)
	for _, raw := range args[1:] {
		c, err := gitRevParse(root, raw+"^{commit}")
		if err != nil {
			fmt.Fprintf(stderr, "✗ TBD: コミットが見つからない: %s\n", raw)
			return core.ExitViolation
		}
		if !gitIsAncestor(root, c, trunk) {
			fmt.Fprintf(stderr, "✗ TBD: %s は trunk にない。修正は必ず trunk に先に入れる\n", c[:7])
			return core.ExitViolation
		}
		if !gitIsAncestor(root, c, core.LastGreenRef) {
			fmt.Fprintf(stderr, "✗ TBD: %s を含む緑ビルドがまだない\n", c[:7])
			return core.ExitViolation
		}
		shas = append(shas, c)
	}
	if clean, err := gitIsClean(root); err != nil || !clean {
		fmt.Fprintln(stderr, "✗ TBD: 作業ツリーを clean にしてから実行する")
		return core.ExitViolation
	}
	prevRes, err := gitRun(defaultCmdTimeout, root, "symbolic-ref", "--short", "HEAD")
	if err != nil {
		fmt.Fprintln(stderr, "✗ TBD: 現在のブランチを取得できない")
		return core.ExitViolation
	}
	prev := strings.TrimSpace(string(prevRes.stdout))
	if _, err := gitRun(defaultCmdTimeout, root, "switch", "--quiet", "--detach", "origin/"+branch); err != nil {
		fmt.Fprintln(stderr, "✗ TBD: detached switch に失敗")
		return core.ExitViolation
	}
	cpArgs := append([]string{"cherry-pick", "-x"}, shas...)
	if _, err := gitRun(defaultCmdTimeout, root, cpArgs...); err != nil {
		_, _ = gitRun(defaultCmdTimeout, root, "cherry-pick", "--abort")
		_, _ = gitRun(defaultCmdTimeout, root, "switch", "--quiet", prev)
		fmt.Fprintln(stderr, "✗ TBD: cherry-pick が衝突。trunk 側の修正を小さく分けて入れ直す")
		return core.ExitViolation
	}
	pushErr := gitPushReleaseManager(root, "HEAD:refs/heads/"+branch)
	_, _ = gitRun(defaultCmdTimeout, root, "switch", "--quiet", prev)
	if pushErr != nil {
		fmt.Fprintf(stderr, "✗ TBD: %s への push に失敗\n", branch)
		return core.ExitViolation
	}
	fmt.Fprintf(stdout, "✓ %d commits を %s に cherry-pick\n", len(shas), branch)
	return core.ExitOK
}

func releaseRetire(root string, args []string, stdout, stderr io.Writer) int {
	if len(args) != 1 {
		fmt.Fprintln(stderr, "usage: tbd release retire <release/name>")
		return core.ExitConfigError
	}
	branch := args[0]
	head, err := gitRevParse(root, "refs/remotes/origin/"+branch+"^{commit}")
	if err != nil {
		fmt.Fprintf(stderr, "✗ TBD: %s が見つからない\n", branch)
		return core.ExitViolation
	}
	if res, err := gitRun(defaultCmdTimeout, root, "tag", "--points-at", head, "v*"); err != nil || strings.TrimSpace(string(res.stdout)) == "" {
		fmt.Fprintf(stderr, "✗ TBD: %s の先頭 %s にリリースタグがない。先に tag を打つ\n", branch, head[:7])
		return core.ExitViolation
	}
	if err := gitPushReleaseManager(root, "--delete", "refs/heads/"+branch); err != nil {
		fmt.Fprintf(stderr, "✗ TBD: %s の削除に失敗\n", branch)
		return core.ExitViolation
	}
	fmt.Fprintf(stdout, "✓ %s を削除\n", branch)
	return core.ExitOK
}

func gitPushReleaseManager(root string, args ...string) error {
	orig, had := os.LookupEnv("TBD_RELEASE_MANAGER")
	_ = os.Setenv("TBD_RELEASE_MANAGER", "1")
	defer func() {
		if had {
			_ = os.Setenv("TBD_RELEASE_MANAGER", orig)
		} else {
			_ = os.Unsetenv("TBD_RELEASE_MANAGER")
		}
	}()
	full := append([]string{"push", "origin"}, args...)
	_, err := gitRun(gitFetchTimeout, root, full...)
	return err
}
