package main

import (
	"bytes"
	"fmt"
	"io"
	"os"

	"github.com/hironow/skills/trunk-based-development/assets/tbd/core"
)

func runTrunkPolicy(args []string, stdout, stderr io.Writer) int {
	if len(args) != 0 {
		fmt.Fprintln(stderr, "usage: tbd trunk-policy")
		return core.ExitConfigError
	}
	root, err := currentRepoRoot()
	if err != nil {
		fmt.Fprintf(stderr, "tbd trunk-policy: %v\n", err)
		return core.ExitConfigError
	}
	cfg, err := loadConfig(root)
	if err != nil {
		fmt.Fprintf(stderr, "tbd trunk-policy: %v\n", err)
		return core.ExitConfigError
	}
	ev, err := loadGitHubEvent()
	if err != nil {
		fmt.Fprintf(stderr, "tbd trunk-policy: %v\n", err)
		return core.ExitConfigError
	}
	before := ev.Before
	after := ev.After
	if after == "" {
		after = os.Getenv("GITHUB_SHA")
	}
	if after == "" {
		fmt.Fprintln(stderr, "tbd trunk-policy: missing push after SHA")
		return core.ExitConfigError
	}
	var revArgs []string
	if before == "" || core.IsZeroSHA(before) {
		revArgs = []string{after, "-n", "1"}
	} else {
		_, exists, _ := gitShowFile(root, before, configRelPath)
		if !exists {
			fmt.Fprintln(stdout, "TBD を導入する push。ポリシーは導入時の人のレビューで確認済みとして見ない")
			return core.ExitOK
		}
		revArgs = []string{before + ".." + after}
	}

	var buf bytes.Buffer
	rc := runCheckCommitsWithConfig(root, cfg, revArgs, false, &buf, &buf)
	if ev.Forced {
		fmt.Fprintln(&buf, "✗ trunk への force push")
		rc = core.ExitViolation
	}
	fmt.Fprint(stdout, buf.String())
	if rc != core.ExitOK {
		if slug, err := resolveRepoSlug(root); err == nil {
			body := "### ✗ TBD ポリシー違反\n```\n" + buf.String() + "```\n"
			_ = newGHClient().createCommitComment(slug, after, body)
		}
		return core.ExitViolation
	}
	return core.ExitOK
}
