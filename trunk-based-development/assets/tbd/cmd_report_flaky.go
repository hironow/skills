package main

import (
	"fmt"
	"io"
	"os"

	"github.com/hironow/skills/trunk-based-development/assets/tbd/core"
)

func runReportFlaky(args []string, stdout, stderr io.Writer) int {
	if len(args) != 0 {
		fmt.Fprintln(stderr, "usage: tbd report-flaky")
		return core.ExitConfigError
	}
	root, err := currentRepoRoot()
	if err != nil {
		fmt.Fprintf(stderr, "tbd report-flaky: %v\n", err)
		return core.ExitConfigError
	}
	slug, err := resolveRepoSlug(root)
	if err != nil {
		fmt.Fprintf(stderr, "tbd report-flaky: %v\n", err)
		return core.ExitConfigError
	}
	sha := os.Getenv("SHA")
	if sha == "" {
		sha = os.Getenv("GITHUB_SHA")
	}
	stage := os.Getenv("STAGE")
	runURL := currentRunURL(slug)
	if sha == "" || stage == "" {
		fmt.Fprintln(stderr, "tbd report-flaky: SHA/GITHUB_SHA and STAGE are required")
		return core.ExitConfigError
	}
	gh := newGHClient()
	_ = gh.ensureLabel(slug, core.LabelSpec{Name: "flaky-test", Color: "FBCA04", Description: "不安定なテスト（隔離か修正が必要）"})
	line := fmt.Sprintf("- `%s`（%s）: 1 回目が失敗し、再実行で通った。%s", sha[:min(7, len(sha))], stage, runURL)
	openNums, _ := gh.openIssuesByLabel(slug, "flaky-test")
	if len(openNums) > 0 {
		if _, err := gh.createIssueComment(slug, openNums[0], line); err != nil {
			fmt.Fprintf(stderr, "tbd report-flaky: %v\n", err)
			return core.ExitViolation
		}
	} else {
		body := line + "\n\n1 回目の失敗ログからテストを特定し、直すか `.tbd/quarantine` に issue・担当・期限（最長 3 日）付きで隔離する（隔離の追加には Reviewed-by: が要る）。"
		if _, err := gh.createIssue(slug, "不安定なテストがある（flaky）", body, []string{"flaky-test"}, nil); err != nil {
			fmt.Fprintf(stderr, "tbd report-flaky: %v\n", err)
			return core.ExitViolation
		}
	}
	fmt.Fprintln(stdout, "flaky を記録した")
	return core.ExitOK
}
