package main

import (
	"flag"
	"fmt"
	"io"
	"os"
	"strconv"
	"time"

	"github.com/hironow/skills/trunk-based-development/assets/tbd/core"
)

func runExternalCheck(args []string, stdout, stderr io.Writer) (exitCode int) {
	judged := "false"
	defer func() {
		_ = writeGitHubOutput(map[string]string{"judged": judged})
	}()

	fs := flag.NewFlagSet("external-check", flag.ContinueOnError)
	fs.SetOutput(stderr)
	appID := fs.Int64("app-id", 0, "GitHub App ID")
	name := fs.String("name", "", "check run name")
	minutes := fs.Int("wait", 10, "minutes to wait")
	if err := fs.Parse(args); err != nil {
		return core.ExitNoResult
	}
	pos := fs.Args()
	if *appID == 0 && len(pos) >= 2 {
		v, err := strconv.ParseInt(pos[0], 10, 64)
		if err != nil {
			fmt.Fprintf(stderr, "✗ TBD: app id が不正: %s\n", pos[0])
			return core.ExitNoResult
		}
		*appID = v
		*name = pos[1]
		if len(pos) >= 3 {
			m, err := strconv.Atoi(pos[2])
			if err != nil {
				fmt.Fprintf(stderr, "✗ TBD: 分数が不正: %s\n", pos[2])
				return core.ExitNoResult
			}
			*minutes = m
		}
	}
	pollSec := 30
	if v := os.Getenv("TBD_POLL_SECONDS"); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil {
			fmt.Fprintf(stderr, "✗ TBD: TBD_POLL_SECONDS が不正: %s\n", v)
			return core.ExitNoResult
		}
		pollSec = n
	}
	if err := core.ValidateExternalCheckArgs(*appID, *name, *minutes, pollSec); err != nil {
		fmt.Fprintf(stderr, "✗ TBD: %v。結果が出ていないとして扱う\n", err)
		return core.ExitNoResult
	}

	root, err := currentRepoRoot()
	if err != nil {
		fmt.Fprintf(stderr, "✗ TBD: %v\n", err)
		return core.ExitNoResult
	}
	cfg, err := loadConfig(root)
	if err != nil {
		fmt.Fprintf(stderr, "✗ TBD: %v\n", err)
		return core.ExitNoResult
	}
	if needed := evalBuildNeeded(root, cfg, core.StageVerify, ""); !needed.Needed {
		fmt.Fprintf(stdout, "（%s の結果も待たない）\n", *name)
		judged = "true"
		return core.ExitOK
	}
	slug, err := resolveRepoSlug(root)
	if err != nil {
		fmt.Fprintf(stderr, "✗ TBD: %v\n", err)
		return core.ExitNoResult
	}
	sha, err := gitRevParse(root, "HEAD")
	if err != nil {
		fmt.Fprintf(stderr, "✗ TBD: %v\n", err)
		return core.ExitNoResult
	}

	gh := newGHClient()
	deadline := time.Now().Add(time.Duration(*minutes) * time.Minute)
	lastState := "none"
	for {
		runs, err := gh.listCheckRuns(slug, sha, *name, *appID)
		if err != nil {
			lastState = "（読めなかった）"
		} else {
			res := core.EvalExternalCheck(*appID, *name, runs)
			lastState = res.State
			if res.Done {
				if res.Judged {
					judged = "true"
				}
				if res.ExitCode == core.ExitOK {
					fmt.Fprintln(stdout, res.Message)
				} else {
					fmt.Fprintln(stderr, res.Message)
				}
				return res.ExitCode
			}
		}
		if !time.Now().Before(deadline) {
			break
		}
		fmt.Fprintf(stdout, "（%s: %s。%d 秒後にもう一度読む）\n", *name, lastState, pollSec)
		if pollSec > 0 {
			time.Sleep(time.Duration(pollSec) * time.Second)
		}
	}
	fmt.Fprintf(stderr, "✗ TBD: %s: %d 分待っても終わった run が無い（%s）。結果が出ていないとして扱う\n", *name, *minutes, lastState)
	return core.ExitNoResult
}
