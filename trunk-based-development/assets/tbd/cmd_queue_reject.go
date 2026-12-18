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
	if args[0] == "drop" {
		_, _ = gitRun(gitFetchTimeout, root, "push", "--quiet", "origin", "--delete", "refs/heads/"+refName)
		body := fmt.Sprintf("✗ queue（`%s`）で不合格のため trunk に入れなかった: %s", refName, runURL)
		_ = gh.createCommitComment(slug, sha, body)
		return core.ExitOK
	}
	body := fmt.Sprintf("⚠ queue（`%s`）の検証が結果を出す前に止まった（ランナーが落ちた、など）。不合格ではない。queue は残してある。人が原因を確かめてから `gh run rerun %s --failed` で検証をやり直す: %s", refName, runID, runURL)
	_ = gh.createCommitComment(slug, sha, body)
	return core.ExitOK
}

func currentRunURL(slug string) string {
	if u := os.Getenv("RUN_URL"); u != "" {
		return u
	}
	server := os.Getenv("GITHUB_SERVER_URL")
	if server == "" {
		server = "https://github.com"
	}
	return server + "/" + slug + "/actions/runs/" + os.Getenv("GITHUB_RUN_ID")
}
