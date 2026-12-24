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
	dropQueue := func() {
		_, _ = gitRun(gitFetchTimeout, root, "push", "--quiet", "origin", "--delete", "refs/heads/"+refName)
	}
	stale := func() int {
		fmt.Fprintln(stdout, "TBD-STALE: 検証中に trunk が先に進んだ。tbd land が rebase して出し直す")
		dropQueue()
		return core.ExitViolation
	}

	if _, err := gitRun(gitFetchTimeout, root, "fetch", "--quiet", "origin", cfg.Trunk); err != nil {
		fmt.Fprintln(stderr, "✗ TBD: origin/"+cfg.Trunk+" の fetch に失敗")
		return core.ExitConfigError
	}
	if !gitIsAncestor(root, "origin/"+cfg.Trunk, landSHA) {
		return stale()
	}

	// gitRun returns a cmdResult value struct, never a nil pointer; stdout/stderr are safe to read on error
	// nosemgrep: trailofbits.go.invalid-usage-of-modified-variable.invalid-usage-of-modified-variable
	if res, err := gitRun(gitFetchTimeout, root, "push", "--quiet", "origin", landSHA+":refs/heads/"+cfg.Trunk); err != nil {
		out := string(res.stdout) + string(res.stderr)
		fmt.Fprint(stderr, out)
		_, _ = gitRun(gitFetchTimeout, root, "fetch", "--quiet", "origin", cfg.Trunk)
		switch core.ClassifyLandPushFailure(out, gitIsAncestor(root, "origin/"+cfg.Trunk, landSHA)) {
		case core.LandPushOvertaken:
			return stale()
		case core.LandPushCheckNotPassed:
			fmt.Fprintln(stderr, "✗ trunk への反映が拒否された: このコミットの tbd-verify が別の実行で失敗のまま。失敗した実行を re-run する")
			fmt.Fprintf(stderr, "  re-run できないときはコミットを作り直して出し直し、古い queue（%s）を削除する\n", refName)
		case core.LandPushRefused:
			fmt.Fprintf(stderr, "✗ trunk への反映が拒否された。push ruleset 等なら管理者が確認して TBD_ADMIN_LAND=1 git push origin %s:%s\n", landSHA, cfg.Trunk)
		}
		return core.ExitViolation
	}

	dropQueue()
	logRes, _ := gitRun(defaultCmdTimeout, root, "log", "-1", "--format=%h %s", landSHA)
	fmt.Fprintf(stdout, "✓ %s を trunk に反映した\n", strings.TrimSpace(string(logRes.stdout)))

	slug, err := resolveRepoSlug(root)
	if err != nil {
		fmt.Fprintf(stderr, "tbd queue-land: %v\n", err)
		return core.ExitConfigError
	}
	gh := newGHClient()
	if err := gh.dispatchWorkflow(slug, "tbd-trunk.yaml", cfg.Trunk); err != nil {
		fmt.Fprintf(stderr, "✗ TBD: tbd-trunk.yaml を起動できなかった: %v\n", err)
		return core.ExitViolation
	}
	for _, wf := range cfg.PostlandWorkflows {
		if err := gh.dispatchWorkflow(slug, wf, cfg.Trunk); err != nil {
			fmt.Fprintf(stderr, "! TBD: %s を起動できなかった（workflow_dispatch があるか確認する）\n", wf)
		}
	}
	return core.ExitOK
}
