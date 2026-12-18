package main

import (
	"fmt"
	"io"
	"os"
	"strconv"

	"github.com/hironow/skills/trunk-based-development/assets/tbd/core"
)

func runBuildNeeded(args []string, stdout, stderr io.Writer) int {
	if len(args) > 1 {
		fmt.Fprintln(stderr, "usage: tbd build-needed [stage]")
		return core.ExitConfigError
	}
	stage := core.StageVerify
	if len(args) > 0 {
		stage = args[0]
	}
	root, err := currentRepoRoot()
	if err != nil {
		fmt.Fprintf(stderr, "tbd build-needed: %v\n", err)
		return core.ExitConfigError
	}
	cfg, err := loadConfig(root)
	if err != nil {
		fmt.Fprintf(stderr, "tbd build-needed: %v\n", err)
		return core.ExitConfigError
	}
	res := evalBuildNeeded(root, cfg, stage, "")
	if res.Message != "" {
		fmt.Fprintln(stderr, res.Message)
	}
	val := strconv.FormatBool(res.Needed)
	fmt.Fprintln(stdout, "build="+val)
	if err := writeGitHubOutput(map[string]string{"build": val}); err != nil {
		fmt.Fprintf(stderr, "tbd build-needed: write GITHUB_OUTPUT: %v\n", err)
		return core.ExitConfigError
	}
	return core.ExitOK
}

func evalBuildNeeded(root string, cfg *core.Config, stage, baseOverride string) core.BuildNeededResult {
	if len(cfg.SkipPathRes) == 0 && len(cfg.IncludePathRes) == 0 {
		return core.BuildNeededResult{Needed: true}
	}
	base := baseOverride
	if base == "" {
		base = os.Getenv("TBD_BUILD_BASE")
	}
	if base == "" {
		base = "origin/" + cfg.Trunk
	}
	changed, err := gitDiffNamesZ(root, base+"...HEAD")
	if err != nil {
		return core.BuildNeededResult{Needed: true}
	}
	return core.EvalBuildNeeded(cfg, stage, changed)
}
