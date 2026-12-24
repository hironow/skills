package main

import (
	"fmt"
	"io"
	"os"
	"time"

	"github.com/hironow/skills/trunk-based-development/assets/tbd/core"
)

func runPrePush(args []string, stdin io.Reader, stdout, stderr io.Writer) int {
	if len(args) < 1 || args[0] == "" {
		fmt.Fprintln(stderr, "usage: tbd pre-push <remote> [url]")
		return core.ExitConfigError
	}
	remote := args[0]
	root, err := currentRepoRoot()
	if err != nil {
		fmt.Fprintf(stderr, "tbd pre-push: %v\n", err)
		return core.ExitConfigError
	}
	cfg, err := loadConfig(root)
	if err != nil {
		fmt.Fprintf(stderr, "tbd pre-push: %v\n", err)
		return core.ExitConfigError
	}
	adminEnv := os.Getenv("TBD_ADMIN_LAND")
	releaseEnv := os.Getenv("TBD_RELEASE_MANAGER")
	if core.IsAgentPrivileged(os.Getenv("TBD_AGENT"), os.Getenv("CLAUDECODE"), adminEnv, releaseEnv) {
		fmt.Fprintln(stderr, "TBD-HUMAN-CHECK guard-release ✗ TBD: 管理者反映・リリース操作は人のみが行う")
		return core.ExitViolation
	}
	raw, err := io.ReadAll(io.LimitReader(stdin, 1<<20))
	if err != nil {
		fmt.Fprintf(stderr, "tbd pre-push: read stdin: %v\n", err)
		return core.ExitConfigError
	}
	refs, err := core.ParsePrePushStdin(string(raw))
	if err != nil {
		fmt.Fprintf(stderr, "tbd pre-push: %v\n", err)
		return core.ExitConfigError
	}
	decisions := core.ClassifyPrePushRefs(cfg, refs, adminEnv == "1", releaseEnv == "1")
	var upstream string
	checkedAny := false

	for i, ref := range refs {
		dec := decisions[i]
		switch dec.Action {
		case core.PrePushSkip:
			continue
		case core.PrePushReject:
			fmt.Fprintln(stderr, "✗ "+dec.Reason)
			return core.ExitViolation
		case core.PrePushCheck:
		}

		headSHA, err := gitRevParse(root, "HEAD")
		if err != nil || ref.LocalSHA != headSHA {
			fmt.Fprintln(stderr, "✗ HEAD 以外のコミットは push できない（チェックアウトしてから push する）")
			return core.ExitViolation
		}
		clean, err := gitIsClean(root)
		if err != nil || !clean {
			fmt.Fprintln(stderr, "✗ 未コミットの変更がある。コミットまたは stash してから push する")
			return core.ExitViolation
		}
		if upstream == "" {
			upstream, err = gitFetchBranch(root, remote, cfg.Trunk)
			if err != nil {
				fmt.Fprintf(stderr, "tbd pre-push: %v\n", err)
				return core.ExitConfigError
			}
		}
		if !gitIsAncestor(root, upstream, ref.LocalSHA) {
			fmt.Fprintf(stderr, "✗ %s/%s を取り込んでいない。rebase してから push する\n", remote, cfg.Trunk)
			return core.ExitViolation
		}
		if upstream == ref.LocalSHA {
			continue
		}
		revRange := upstream + ".." + ref.LocalSHA
		if code := runCheckCommitsWithConfig(root, cfg, []string{revRange}, dec.DeferApproval, stdout, stderr); code != core.ExitOK {
			return code
		}
		if code := runRedGateWithConfig(root, []string{revRange}, core.ExitOK, stderr); code != core.ExitOK {
			return code
		}
		warnUnintegratedAge(root, cfg, revRange, stderr)
		checkedAny = true
	}

	if checkedAny {
		return runBuildStage(root, cfg, core.StageLocal, upstream, stdout, stderr)
	}
	return core.ExitOK
}

func warnUnintegratedAge(root string, cfg *core.Config, revRange string, stderr io.Writer) {
	shas, err := gitRevListReverse(root, []string{revRange})
	if err != nil || len(shas) == 0 {
		return
	}
	ts, err := gitCommitTimestamp(root, shas[0])
	if err != nil {
		return
	}
	if msg, ok := core.UnintegratedAgeWarning(time.Now().Unix(), ts, cfg.Limits.MaxUnintegratedHours); ok {
		fmt.Fprintln(stderr, msg)
	}
}
