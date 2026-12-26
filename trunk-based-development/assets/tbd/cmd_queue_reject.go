package main

import (
	"fmt"
	"io"
	"os"

	"github.com/hironow/skills/trunk-based-development/assets/tbd/core"
)

func runQueueReject(args []string, stdout, stderr io.Writer) int {
	if len(args) != 1 || (args[0] != "drop" && args[0] != "no-result") {
		fmt.Fprintln(stderr, "usage: tbd queue-reject <drop|no-result>")
		return core.ExitConfigError
	}
	s, err := jobSettler(stdout, stderr)
	if err != nil {
		fmt.Fprintf(stderr, "tbd queue-reject: %v\n", err)
		return core.ExitConfigError
	}
	branch, sha := os.Getenv("GITHUB_REF_NAME"), os.Getenv("GITHUB_SHA")
	if branch == "" || sha == "" {
		fmt.Fprintln(stderr, "tbd queue-reject: GITHUB_REF_NAME and GITHUB_SHA are required")
		return core.ExitConfigError
	}
	if args[0] == "drop" {
		err = s.reject(branch, sha)
	} else {
		err = s.finish(branch, sha, core.RunAttempt{Run: s.job, Attempt: currentAttempt()}, nil)
	}
	if err != nil {
		fmt.Fprintf(stderr, "✗ TBD: %v\n", err)
		return core.ExitViolation
	}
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
