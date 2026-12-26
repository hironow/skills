package main

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"time"

	"github.com/hironow/skills/trunk-based-development/assets/tbd/core"
)

func runApplyGitHub(args []string, stdout, stderr io.Writer) int {
	if len(args) > 1 {
		fmt.Fprintln(stderr, "usage: tbd apply-github [owner/repo]")
		return core.ExitConfigError
	}
	root, err := currentRepoRoot()
	if err != nil {
		fmt.Fprintf(stderr, "tbd apply-github: %v\n", err)
		return core.ExitConfigError
	}
	cfg, err := loadConfig(root)
	if err != nil {
		fmt.Fprintf(stderr, "tbd apply-github: %v\n", err)
		return core.ExitConfigError
	}
	slug, err := repoSlugFrom(args, root)
	if err != nil {
		fmt.Fprintf(stderr, "tbd apply-github: %v\n", err)
		return core.ExitConfigError
	}

	gh := newGHClient()
	info, err := gh.getRepo(slug)
	if err != nil {
		fmt.Fprintf(stderr, "tbd apply-github: %v\n", err)
		return core.ExitConfigError
	}
	if info.DefaultBranch != cfg.Trunk {
		fmt.Fprintf(stderr, "✗ default branch '%s' と trunk '%s' が違う\n", info.DefaultBranch, cfg.Trunk)
		return core.ExitViolation
	}
	fmt.Fprintf(stdout, "対象: %s（%s, private=%t, mode=%s）\n", slug, info.Owner.Type, info.Private, cfg.Mode)

	var manual []string
	if !info.HasIssues {
		if err := gh.patchRepo(slug, map[string]any{"has_issues": true}); err == nil {
			fmt.Fprintln(stdout, "✓ issues enabled")
		} else {
			manual = append(manual, "Settings > General > Features で「Issues」を有効にする")
		}
	}

	if left := disablePullRequests(gh, slug, time.Second); left != "" {
		manual = append(manual, left)
	} else {
		fmt.Fprintln(stdout, "✓ pull requests disabled")
	}

	if err := gh.disableAutomatedSecurityFixes(slug); err == nil {
		fmt.Fprintln(stdout, "✓ Dependabot security updates disabled（アラートは有効のまま）")
	} else {
		manual = append(manual, "Settings > Code security で Dependabot security updates を無効にする（アラートは残す）")
	}
	for _, f := range []string{".github/dependabot.yml", ".github/dependabot.yaml"} {
		if _, err := os.Stat(filepath.Join(root, filepath.FromSlash(f))); err == nil {
			manual = append(manual, f+" を削除する（version updates は PR を作る）")
		}
	}

	adminBypass := []map[string]any{{"actor_id": 5, "actor_type": "RepositoryRole", "bypass_mode": "always"}}
	trunkRules := []map[string]any{
		{"type": "deletion"},
		{"type": "non_fast_forward"},
		{"type": "required_linear_history"},
	}
	if cfg.Mode == "queue" {
		trunkRules = append(trunkRules, map[string]any{
			"type": "required_status_checks",
			"parameters": map[string]any{
				"strict_required_status_checks_policy": false,
				"do_not_enforce_on_create":             false,
				"required_status_checks":               []map[string]any{{"context": core.VerifyCheckContext, "integration_id": core.GitHubActionsAppID}},
			},
		})
	}
	rulesets := []struct {
		name    string
		payload map[string]any
	}{
		{
			name: "tbd-trunk",
			payload: map[string]any{
				"name": "tbd-trunk", "target": "branch", "enforcement": "active",
				"conditions":    map[string]any{"ref_name": map[string]any{"include": []string{"~DEFAULT_BRANCH"}, "exclude": []string{}}},
				"rules":         trunkRules,
				"bypass_actors": []any{},
			},
		},
		{
			name: "tbd-no-other-branches",
			payload: map[string]any{
				"name": "tbd-no-other-branches", "target": "branch", "enforcement": "active",
				"conditions": map[string]any{"ref_name": map[string]any{
					"include": []string{"~ALL"},
					"exclude": []string{"refs/heads/" + cfg.Trunk, "refs/heads/" + cfg.QueuePrefix + "*", "refs/heads/" + cfg.ReleasePrefix + "*"},
				}},
				"rules":         []map[string]any{{"type": "creation"}},
				"bypass_actors": []any{},
			},
		},
		{
			name: "tbd-queue-line",
			payload: map[string]any{
				"name": "tbd-queue-line", "target": "branch", "enforcement": "active",
				"conditions":    map[string]any{"ref_name": map[string]any{"include": []string{lineRef(cfg.QueuePrefix)}, "exclude": []string{}}},
				"rules":         []map[string]any{{"type": "deletion"}, {"type": "non_fast_forward"}},
				"bypass_actors": []any{},
			},
		},
		{
			name: "tbd-release-branches",
			payload: map[string]any{
				"name": "tbd-release-branches", "target": "branch", "enforcement": "active",
				"conditions":    map[string]any{"ref_name": map[string]any{"include": []string{"refs/heads/" + cfg.ReleasePrefix + "*"}, "exclude": []string{}}},
				"rules":         []map[string]any{{"type": "creation"}, {"type": "update"}, {"type": "deletion"}, {"type": "non_fast_forward"}},
				"bypass_actors": adminBypass,
			},
		},
		{
			name: "tbd-release-tags",
			payload: map[string]any{
				"name": "tbd-release-tags", "target": "tag", "enforcement": "active",
				"conditions":    map[string]any{"ref_name": map[string]any{"include": []string{"refs/tags/v*"}, "exclude": []string{}}},
				"rules":         []map[string]any{{"type": "creation"}, {"type": "update"}, {"type": "deletion"}, {"type": "non_fast_forward"}},
				"bypass_actors": adminBypass,
			},
		},
	}

	if err := gh.upsertRuleset(slug, rulesets[0].name, rulesets[0].payload); err != nil {
		fmt.Fprintf(stderr, "! TBD: ruleset %s を適用できなかった: %v\n", rulesets[0].name, err)
		manual = append(manual, "ruleset を作れなかった（private リポジトリは個人 Pro / Org Team 以上が必要）。.tbd/config.yaml を mode: direct にする")
		if cfg.Mode != "direct" {
			manual = append(manual, "今の mode: queue はサーバーで強制できない")
		}
	} else {
		fmt.Fprintln(stdout, "✓ ruleset "+rulesets[0].name)
		for _, rs := range rulesets[1:] {
			if err := gh.upsertRuleset(slug, rs.name, rs.payload); err != nil {
				fmt.Fprintf(stderr, "! TBD: ruleset %s を適用できなかった: %v\n", rs.name, err)
				manual = append(manual, "ruleset "+rs.name+" を手動で作成する")
			} else {
				fmt.Fprintln(stdout, "✓ ruleset "+rs.name)
			}
		}
	}

	for _, spec := range core.DefaultLabels() {
		if err := gh.ensureLabel(slug, spec); err != nil {
			fmt.Fprintf(stderr, "! TBD: label %s を作成できなかった: %v\n", spec.Name, err)
			return core.ExitViolation
		}
	}
	fmt.Fprintln(stdout, "✓ labels")

	if len(manual) > 0 {
		fmt.Fprintln(stdout, "--- 手動で必要な作業 ---")
		for _, m := range manual {
			fmt.Fprintln(stdout, "- "+m)
		}
	}
	return core.ExitOK
}

// disablePullRequests returns what is left for a person to do, or nothing. pause is the time between two looks at the setting.
func disablePullRequests(gh *ghClient, slug string, pause time.Duration) string {
	refused := gh.patchRepo(slug, map[string]any{"has_pull_requests": false, "pull_request_creation_policy": "collaborators_only"})
	if refused != nil {
		refused = gh.patchRepo(slug, map[string]any{"has_pull_requests": false})
	}
	for i := range 5 {
		if cur, err := gh.getRepo(slug); err == nil && !cur.HasPullRequests {
			return ""
		}
		if i < 4 {
			time.Sleep(pause)
		}
	}
	if refused != nil {
		return "Settings > General > Features で「Pull requests」を無効にする"
	}
	return "「Pull requests」を無効にするよう GitHub に頼み、受け付けられた。反映されたかを、後で Settings > General > Features で確かめる"
}
