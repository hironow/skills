package core

import (
	"fmt"
	"regexp"
)

const (
	StageLocal    = "local"
	StageVerify   = "verify"
	StagePostland = "postland"
)

const patAlwaysBuildTBD = `^\.tbd/(config\.yaml|tbd\.lock|bin/[^/]+)$`

type BuildNeededResult struct {
	Needed  bool
	Changed int
	Message string
}

func EvalBuildNeeded(cfg *Config, stage string, changedFiles []string) BuildNeededResult {
	if len(cfg.SkipPathRes) == 0 && len(cfg.IncludePathRes) == 0 {
		return BuildNeededResult{Needed: true, Changed: len(changedFiles)}
	}
	reAlwaysBuildTBD := regexp.MustCompile(patAlwaysBuildTBD)
	for _, f := range changedFiles {
		if reAlwaysBuildTBD.MatchString(f) {
			return BuildNeededResult{Needed: true, Changed: len(changedFiles)}
		}
	}
	if len(changedFiles) == 0 {
		return BuildNeededResult{Needed: true}
	}
	relevant := 0
	for _, f := range changedFiles {
		if MatchesAny(cfg.SkipPathRes, f) {
			continue
		}
		if len(cfg.IncludePathRes) > 0 && !MatchesAny(cfg.IncludePathRes, f) {
			continue
		}
		relevant++
	}
	if relevant > 0 {
		return BuildNeededResult{Needed: true, Changed: len(changedFiles)}
	}
	return BuildNeededResult{
		Needed:  false,
		Changed: len(changedFiles),
		Message: fmt.Sprintf("（%s: 変更した %d ファイルはビルドに関係しないのでビルドを省く）", stage, len(changedFiles)),
	}
}

type BuildPlan struct {
	Stage      string
	Cmd        string
	LocalCheck string
	Retries    int
	FlagModes  []string
}

func PlanBuild(cfg *Config, stage string) (BuildPlan, error) {
	plan := BuildPlan{
		Stage:     stage,
		FlagModes: cloneStrings(cfg.Build.FlagModes),
	}
	switch stage {
	case StageLocal:
		plan.Cmd = cfg.Build.LocalCmd
		plan.LocalCheck = cfg.Build.LocalCheck
		plan.Retries = 0
	case StageVerify:
		plan.Cmd = cfg.Build.Cmd
		plan.Retries = cfg.Build.Retries
	case StagePostland:
		if cfg.Mode == "direct" {
			switch {
			case cfg.Build.Cmd != "" && cfg.Build.PostlandCmd != "":
				plan.Cmd = cfg.Build.Cmd + " && " + cfg.Build.PostlandCmd
			case cfg.Build.Cmd != "":
				plan.Cmd = cfg.Build.Cmd
			default:
				plan.Cmd = cfg.Build.PostlandCmd
			}
		} else {
			plan.Cmd = cfg.Build.PostlandCmd
		}
		plan.Retries = cfg.Build.Retries
	default:
		return BuildPlan{}, fmt.Errorf("unknown build stage %q (want local, verify, or postland)", stage)
	}
	return plan, nil
}
