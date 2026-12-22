package main

import (
	"context"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/hironow/skills/trunk-based-development/assets/tbd/core"
)

const quarantineRelPath = ".tbd/quarantine"

func runBuild(args []string, stdout, stderr io.Writer) int {
	if len(args) != 1 {
		fmt.Fprintln(stderr, "usage: tbd build <local|verify|postland>")
		return core.ExitConfigError
	}
	root, err := currentRepoRoot()
	if err != nil {
		fmt.Fprintf(stderr, "tbd build: %v\n", err)
		return core.ExitConfigError
	}
	cfg, err := loadConfig(root)
	if err != nil {
		fmt.Fprintf(stderr, "tbd build: %v\n", err)
		return core.ExitConfigError
	}
	return runBuildStage(root, cfg, args[0], "", stdout, stderr)
}

func runBuildStage(root string, cfg *core.Config, stage, baseOverride string, stdout, stderr io.Writer) int {
	plan, err := core.PlanBuild(cfg, stage)
	if err != nil {
		fmt.Fprintf(stderr, "tbd build: %v\n", err)
		return core.ExitConfigError
	}
	start := time.Now()
	recordOutput := func(flaky bool) {
		secs := strconv.FormatInt(int64(time.Since(start).Seconds()), 10)
		_ = writeGitHubOutput(map[string]string{
			"judged":  "true",
			"flaky":   strconv.FormatBool(flaky),
			"seconds": secs,
		})
	}
	if strings.TrimSpace(plan.Cmd) == "" {
		recordOutput(false)
		return core.ExitOK
	}
	if stage != core.StagePostland {
		if needed := evalBuildNeeded(root, cfg, stage, baseOverride); !needed.Needed {
			if needed.Message != "" {
				fmt.Fprintln(stderr, needed.Message)
			}
			recordOutput(false)
			return core.ExitOK
		}
	}
	env := core.WithoutEnvVar(withoutGitEnvKeepConfig(os.Environ()), "GITHUB_OUTPUT")
	if stage == core.StageLocal && strings.TrimSpace(plan.LocalCheck) != "" {
		if !runShellCheck(root, env, plan.LocalCheck) {
			fmt.Fprintln(stderr, "（local: 環境確認に失敗したため手元のビルドを省く）")
			recordOutput(false)
			return core.ExitOK
		}
	}
	qIDs := loadQuarantineIDs(root)
	env = setEnvVar(env, "TBD_QUARANTINE_IDS", strings.Join(qIDs, " "))

	flaky := false
	for _, mode := range plan.FlagModes {
		modeEnv := setEnvVar(env, "TBD_FLAGS", mode)
		if err := runShellStream(root, modeEnv, plan.Cmd, stdout, stderr); err != nil {
			if plan.Retries < 1 {
				recordOutput(false)
				return core.ExitViolation
			}
			fmt.Fprintf(stderr, "（%s: ビルド失敗、1 回だけ再実行する [TBD_FLAGS=%s]）\n", stage, mode)
			if err := runShellStream(root, modeEnv, plan.Cmd, stdout, stderr); err != nil {
				recordOutput(false)
				return core.ExitViolation
			}
			flaky = true
		}
	}
	recordOutput(flaky)
	return core.ExitOK
}

func runShellCheck(dir string, env []string, script string) bool {
	ctx, cancel := context.WithTimeout(context.Background(), defaultCmdTimeout)
	defer cancel()
	_, err := runExec(ctx, dir, env, nil, "bash", "-c", script)
	return err == nil
}

func runShellStream(dir string, env []string, script string, stdout, stderr io.Writer) error {
	// build command comes from trusted .tbd/config.yaml
	// nosemgrep: go.lang.security.audit.dangerous-exec-command.dangerous-exec-command
	cmd := exec.Command("bash", "-c", script) //nolint:gosec // G204: build command comes from trusted .tbd/config.yaml
	cmd.Dir = dir
	cmd.Env = env
	cmd.Stdout = stdout
	cmd.Stderr = stderr
	return cmd.Run()
}

func loadQuarantineIDs(root string) []string {
	data, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(quarantineRelPath))) //nolint:gosec // G304: fixed repo-relative path
	if err != nil {
		return nil
	}
	return core.ExtractQuarantineIDs(string(data))
}
