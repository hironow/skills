package main

import (
	"fmt"
	"io"
	"os"
	"strings"

	"github.com/hironow/skills/trunk-based-development/assets/tbd/core"
)

func runGuard(args []string, stdout, stderr io.Writer) int {
	if len(args) != 0 {
		fmt.Fprintln(stderr, "usage: tbd guard")
		return core.ExitConfigError
	}
	root, err := currentRepoRoot()
	if err != nil {
		fmt.Fprintf(stderr, "tbd guard: %v\n", err)
		return core.ExitConfigError
	}
	cfg, err := loadConfig(root)
	if err != nil {
		fmt.Fprintf(stderr, "tbd guard: %v\n", err)
		return core.ExitConfigError
	}
	slug, err := resolveRepoSlug(root)
	if err != nil {
		fmt.Fprintf(stderr, "tbd guard: %v\n", err)
		return core.ExitConfigError
	}
	ev, _ := loadGitHubEvent()
	refType := core.FirstNonEmpty(os.Getenv("REF_TYPE"), os.Getenv("GITHUB_REF_TYPE"))
	refName := core.FirstNonEmpty(os.Getenv("REF_NAME"), os.Getenv("GITHUB_REF_NAME"))
	after := core.FirstNonEmpty(os.Getenv("AFTER"), ev.After, os.Getenv("GITHUB_SHA"))
	before := core.FirstNonEmpty(os.Getenv("BEFORE"), ev.Before)
	pusher := core.FirstNonEmpty(os.Getenv("PUSHER"), os.Getenv("GITHUB_ACTOR"))
	strayAction := core.FirstNonEmpty(os.Getenv("STRAY_ACTION"), "delete")
	if refType == "" || refName == "" || after == "" {
		fmt.Fprintln(stderr, "tbd guard: REF_TYPE, REF_NAME, and AFTER are required")
		return core.ExitConfigError
	}

	if _, err := gitRun(gitFetchTimeout, root, "fetch", "--quiet", "--tags", "--force", "origin", "+refs/heads/*:refs/remotes/origin/*"); err != nil {
		fmt.Fprintln(stderr, "tbd guard: fetch failed")
		return core.ExitConfigError
	}
	trunk := "origin/" + cfg.Trunk
	gh := newGHClient()

	violation := func(title, body string) int {
		_ = gh.ensureLabel(slug, core.LabelSpec{Name: "tbd-violation", Color: "D93F0B", Description: "TBD ポリシー違反"})
		var assignees []string
		if pusher != "" {
			assignees = []string{pusher}
		}
		if _, err := gh.createIssue(slug, title, body, []string{"tbd-violation"}, assignees); err != nil {
			_, _ = gh.createIssue(slug, title, body, []string{"tbd-violation"}, nil)
		}
		fmt.Fprintln(stdout, "✗ "+title)
		return core.ExitViolation
	}

	switch core.ClassifyGuardRef(refType, refName, cfg.QueuePrefix, cfg.ReleasePrefix) {
	case core.GuardRefQueue:
		fmt.Fprintln(stdout, "queue は tbd-queue が扱う")
		return core.ExitOK
	case core.GuardRefReleaseBranch:
		return guardReleaseBranch(root, refName, after, before, trunk, stdout, violation)
	case core.GuardRefStrayBranch:
		return guardStrayBranch(root, refName, after, strayAction, cfg, violation)
	case core.GuardRefReleaseTag:
		return guardReleaseTag(root, slug, refName, trunk, cfg, gh, stdout, violation)
	default:
		fmt.Fprintf(stdout, "対象外: %s %s\n", refType, refName)
		return core.ExitOK
	}
}

func guardStrayBranch(root, refName, after, strayAction string, cfg *core.Config, violation func(string, string) int) int {
	act := "残している（TBD_STRAY_BRANCH_ACTION=report）"
	if strayAction == "delete" {
		_, _ = gitRun(gitFetchTimeout, root, "push", "--quiet", "origin", "--delete", "refs/heads/"+refName)
		act = "削除した"
	}
	body := fmt.Sprintf("このリポジトリは Trunk-Based Development。ブランチ `%s` はサーバーから%s。\nコミット `%s` は手元に残っているので trunk に載せ直す:\n```\ngit switch %s && git pull --rebase && git cherry-pick HEAD..%s && git push && git branch -D %s\n```\n未完成なら feature flag の裏で（既定 OFF で）push する。",
		refName, act, after[:min(7, len(after))], cfg.Trunk, refName, refName)
	return violation("trunk 以外のブランチへの push: "+refName, body)
}

func guardReleaseBranch(root, refName, after, before, trunk string, stdout io.Writer, violation func(string, string) int) int {
	if before == "" || core.IsZeroSHA(before) {
		if !gitIsAncestor(root, after, trunk) {
			return violation("release ブランチ "+refName+" が trunk 外から作られた",
				"release ブランチは trunk 上の緑コミット（またはリリースタグ）から `tbd release cut` で切る。")
		}
		fmt.Fprintf(stdout, "✓ %s は trunk から切られている\n", refName)
		return core.ExitOK
	}
	shas, _ := gitRevListReverse(root, []string{before + ".." + after})
	var bad []string
	for _, c := range shas {
		_, _, _, body, err := gitCommitMeta(root, c)
		if err != nil {
			bad = append(bad, c)
			continue
		}
		src := core.ExtractCherryPickSource(body)
		if src == "" || !gitIsAncestor(root, src, trunk) {
			bad = append(bad, c)
		}
	}
	if len(bad) > 0 {
		return violation("release ブランチ "+refName+" に trunk を経由しないコミット",
			"修正は必ず trunk に先に入れ、緑を確認してから `tbd release pick`（cherry-pick -x）で持ってくる。\n違反コミット: "+strings.Join(bad, " "))
	}
	fmt.Fprintf(stdout, "✓ %s の追加コミットはすべて trunk からの cherry-pick\n", refName)
	return core.ExitOK
}

func guardReleaseTag(root, slug, refName, trunk string, cfg *core.Config, gh *ghClient, stdout io.Writer, violation func(string, string) int) int {
	sha, err := gitRevParse(root, "refs/tags/"+refName+"^{commit}")
	if err != nil {
		return violation("タグ "+refName+" のコミットを解決できない", "タグの参照先を確認する。")
	}
	on := findTagBranch(root, sha, trunk, cfg.ReleasePrefix)
	green := gh.greenRunsCount(slug, sha)
	if on == "" || green == 0 {
		act := "削除できなかった（ruleset）。管理者が確認して消す"
		if _, err := gitRun(gitFetchTimeout, root, "push", "--quiet", "origin", "--delete", "refs/tags/"+refName); err == nil {
			act = "削除した"
		}
		if on == "" {
			on = "なし"
		}
		body := fmt.Sprintf("リリースタグは trunk（または release ブランチ）上で緑のコミットにだけ打つ（`tbd release tag`）。\n対象: `%s` / 所属: %s / 緑ビルド: %d",
			sha[:min(7, len(sha))], on, green)
		return violation(fmt.Sprintf("不正なリリースタグ %s（%s）", refName, act), body)
	}
	fmt.Fprintf(stdout, "✓ %s → %s（%s, green）\n", refName, sha[:min(7, len(sha))], on)
	return core.ExitOK
}

func findTagBranch(root, sha, trunk, releasePrefix string) string {
	branches := []string{trunk}
	if res, err := gitRun(defaultCmdTimeout, root, "for-each-ref", "--format=%(refname:short)", "refs/remotes/origin/"+releasePrefix); err == nil {
		branches = append(branches, core.ParseNonEmptyLines(string(res.stdout))...)
	}
	for _, b := range branches {
		if gitIsAncestor(root, sha, b) {
			return b
		}
	}
	return ""
}
