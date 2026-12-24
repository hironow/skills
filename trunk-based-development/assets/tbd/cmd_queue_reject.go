package main

import (
	"fmt"
	"io"
	"os"

	"github.com/hironow/skills/trunk-based-development/assets/tbd/core"
)

func runQueueReject(args []string, stderr io.Writer) int {
	if len(args) != 1 || (args[0] != "drop" && args[0] != "no-result") {
		fmt.Fprintln(stderr, "usage: tbd queue-reject <drop|no-result>")
		return core.ExitConfigError
	}
	root, err := currentRepoRoot()
	if err != nil {
		fmt.Fprintf(stderr, "tbd queue-reject: %v\n", err)
		return core.ExitConfigError
	}
	cfg, err := loadConfig(root)
	if err != nil {
		fmt.Fprintf(stderr, "tbd queue-reject: %v\n", err)
		return core.ExitConfigError
	}
	slug, err := resolveRepoSlug(root)
	if err != nil {
		fmt.Fprintf(stderr, "tbd queue-reject: %v\n", err)
		return core.ExitConfigError
	}
	refName := os.Getenv("GITHUB_REF_NAME")
	sha := os.Getenv("GITHUB_SHA")
	runID := os.Getenv("GITHUB_RUN_ID")
	runURL := currentRunURL(slug)
	if refName == "" || sha == "" {
		fmt.Fprintln(stderr, "tbd queue-reject: GITHUB_REF_NAME and GITHUB_SHA are required")
		return core.ExitConfigError
	}
	gh := newGHClient()
	sub := newSubmission(root, cfg, refName, sha)
	if args[0] == "drop" {
		why, err := sub.whyStale()
		if err != nil {
			sub.release(stderr)
			fmt.Fprintf(stderr, "✗ TBD: 不合格か、trunk が先に進んだだけか分からない: %v\n", err)
			return core.ExitConfigError
		}
		if why != "" && sub.number != 0 {
			if _, err := sub.overtaken(why, gh, slug, stderr); err != nil {
				fmt.Fprintf(stderr, "✗ TBD: %v\n", err)
				return core.ExitConfigError
			}
			return core.ExitOK
		}
		sub.record(stderr, func(line core.Line, _ int64) core.Line { return line.Leave(sub.number, sha) })
		sub.drop()
		body := fmt.Sprintf("✗ queue（`%s`）で不合格のため trunk に入れなかった: %s", refName, runURL)
		_ = gh.createCommitComment(slug, sha, body)
		return core.ExitOK
	}
	sub.record(stderr, func(line core.Line, now int64) core.Line { return line.Release(sub.number, sha, now) })
	body := fmt.Sprintf("⚠ queue（`%s`）の検証が結果を出す前に止まった（ランナーが落ちた、など）。不合格ではない。queue は残してある。人が原因を確かめてから `gh run rerun %s --failed` で検証をやり直す: %s", refName, runID, runURL)
	_ = gh.createCommitComment(slug, sha, body)
	return core.ExitOK
}

func currentRunURL(slug string) string {
	if u := os.Getenv("RUN_URL"); u != "" {
		return u
	}
	return runURL(slug, os.Getenv("GITHUB_RUN_ID"))
}

func runURL(slug, runID string) string {
	return core.FirstNonEmpty(os.Getenv("GITHUB_SERVER_URL"), "https://github.com") + "/" + slug + "/actions/runs/" + runID
}
