package main

import (
	"fmt"
	"io"
	"os"
	"strings"

	"github.com/hironow/skills/trunk-based-development/assets/tbd/core"
)

func runQueueLand(args []string, stdout, stderr io.Writer) int {
	if len(args) != 0 {
		fmt.Fprintln(stderr, "usage: tbd queue-land")
		return core.ExitConfigError
	}
	root, err := currentRepoRoot()
	if err != nil {
		fmt.Fprintf(stderr, "tbd queue-land: %v\n", err)
		return core.ExitConfigError
	}
	cfg, err := loadConfig(root)
	if err != nil {
		fmt.Fprintf(stderr, "tbd queue-land: %v\n", err)
		return core.ExitConfigError
	}
	landSHA := os.Getenv("LAND_SHA")
	if landSHA == "" {
		landSHA = os.Getenv("GITHUB_SHA")
	}
	refName := os.Getenv("GITHUB_REF_NAME")
	if landSHA == "" || refName == "" {
		fmt.Fprintln(stderr, "tbd queue-land: LAND_SHA/GITHUB_SHA and GITHUB_REF_NAME are required")
		return core.ExitConfigError
	}
	slug, err := resolveRepoSlug(root)
	if err != nil {
		fmt.Fprintf(stderr, "tbd queue-land: %v\n", err)
		return core.ExitConfigError
	}
	gh := newGHClient()
	sub := newSubmission(root, cfg, refName, landSHA)

	result, err := sub.land(gh, slug)
	if err != nil {
		fmt.Fprintf(stderr, "✗ TBD: 反映できるか分からない: %v\n", err)
		return core.ExitConfigError
	}
	if result.withdrawn {
		sub.reportWithdrawn(stderr)
		return core.ExitViolation
	}
	if result.frozen != "" {
		_, _, subject, _, _ := gitCommitMeta(root, landSHA)
		if err := gh.createIssueComment(slug, result.incident, core.RefusalNotice(landSHA, subject, refName)); err != nil {
			fmt.Fprintf(stderr, "! TBD: issue #%d に知らせられなかった: %v\n", result.incident, err)
		}
		fmt.Fprintf(stdout, "⏸ %sなので反映していない。%s は queue に残してある。指定か解除の後に続きから進む\n", result.frozen, refName)
		if err := writeGitHubOutput(map[string]string{"frozen": "true"}); err != nil {
			fmt.Fprintf(stderr, "tbd queue-land: %v\n", err)
			return core.ExitConfigError
		}
		return core.ExitAwaiting
	}
	if !result.landed {
		fmt.Fprint(stderr, result.refusal)
		switch core.ClassifyLandPushFailure(result.refusal, result.stale == "") {
		case core.LandPushOvertaken:
			withdrawn, err := sub.overtaken(result.stale, gh, slug, stderr)
			if err != nil {
				fmt.Fprintf(stderr, "! TBD: %v。待っている tbd land が代わりに書く\n", err)
			}
			if withdrawn {
				return core.ExitViolation
			}
			fmt.Fprintf(stdout, "TBD-STALE: %s。tbd land が rebase して出し直す\n", result.stale)
		case core.LandPushCheckNotPassed:
			fmt.Fprintln(stderr, "✗ trunk への反映が拒否された: このコミットの tbd-verify が別の実行で失敗のまま。失敗した実行を re-run する")
			fmt.Fprintf(stderr, "  re-run できないときはコミットを作り直して出し直し、古い queue（%s）を削除する\n", refName)
		case core.LandPushRefused:
			fmt.Fprintf(stderr, "✗ trunk への反映が拒否された。push ruleset 等なら管理者が確認して TBD_ADMIN_LAND=1 git push origin %s:%s\n", landSHA, cfg.Trunk)
		}
		return core.ExitViolation
	}

	logRes, _ := gitRun(defaultCmdTimeout, root, "log", "-1", "--format=%h %s", landSHA)
	fmt.Fprintf(stdout, "✓ %s を trunk に反映した\n", strings.TrimSpace(string(logRes.stdout)))

	if err := startPostLand(gh, slug, cfg, stderr); err != nil {
		fmt.Fprintf(stderr, "✗ TBD: %v\n", err)
		return core.ExitViolation
	}
	return core.ExitOK
}

// startPostLand starts the workflows that follow a landing, because the push of a job starts none.
func startPostLand(gh *ghClient, slug string, cfg *core.Config, stderr io.Writer) error {
	if err := gh.dispatchWorkflow(slug, "tbd-trunk.yaml", cfg.Trunk); err != nil {
		return fmt.Errorf("tbd-trunk.yaml を起動できなかった: %w", err)
	}
	for _, wf := range cfg.PostlandWorkflows {
		if err := gh.dispatchWorkflow(slug, wf, cfg.Trunk); err != nil {
			fmt.Fprintf(stderr, "! TBD: %s を起動できなかった（workflow_dispatch があるか確認する）\n", wf)
		}
	}
	return nil
}
