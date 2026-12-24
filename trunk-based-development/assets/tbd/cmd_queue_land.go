package main

import (
	"fmt"
	"io"
	"os"

	"github.com/hironow/skills/trunk-based-development/assets/tbd/core"
)

func runQueueLand(args []string, stdout, stderr io.Writer) int {
	if len(args) != 0 {
		fmt.Fprintln(stderr, "usage: tbd queue-land")
		return core.ExitConfigError
	}
	s, err := jobSettler(stdout, stderr)
	if err != nil {
		fmt.Fprintf(stderr, "tbd queue-land: %v\n", err)
		return core.ExitConfigError
	}
	sha, branch := core.FirstNonEmpty(os.Getenv("LAND_SHA"), os.Getenv("GITHUB_SHA")), os.Getenv("GITHUB_REF_NAME")
	if sha == "" || branch == "" {
		fmt.Fprintln(stderr, "tbd queue-land: LAND_SHA/GITHUB_SHA and GITHUB_REF_NAME are required")
		return core.ExitConfigError
	}
	if err := s.land(branch, sha); err != nil {
		fmt.Fprintf(stderr, "✗ TBD: %v\n", err)
		return core.ExitViolation
	}
	return core.ExitOK
}

// startPostLand starts the workflows that follow a landing, because the push of a job starts none.
func startPostLand(gh *ghClient, slug string, cfg *core.Config, stderr io.Writer) error {
	if err := gh.dispatchWorkflow(slug, "tbd-trunk.yaml", cfg.Trunk); err != nil {
		return fmt.Errorf("tbd-trunk.yaml を起動できなかった: %w", err)
	}
	for _, wf := range cfg.PostlandWorkflows {
		if err := gh.dispatchWorkflow(slug, wf, cfg.Trunk); err != nil {
			fmt.Fprintf(stderr, "! TBD: %s を起動できなかった（workflow_dispatch があるか確認する）\n", wf)
		}
	}
	return nil
}
