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

// trunkCheck is the workflow that checks the trunk after a landing.
const trunkCheck = "tbd-trunk.yaml"

func postLandWorkflows(cfg *core.Config) []string {
	return append([]string{trunkCheck}, cfg.PostlandWorkflows...)
}

// startPostLand starts the workflows that follow a landing, because the push of a job starts none. Only the check of the trunk has
// to start.
func startPostLand(gh *ghClient, slug, trunk string, workflows []string, stderr io.Writer) (err error) {
	for _, workflow := range workflows {
		switch failed := gh.dispatchWorkflow(slug, workflow, trunk); {
		case failed == nil:
		case workflow == trunkCheck:
			err = fmt.Errorf("%s を起動できなかった: %w", workflow, failed)
		default:
			fmt.Fprintf(stderr, "! TBD: %s を起動できなかった（workflow_dispatch があるか確認する）\n", workflow)
		}
	}
	return err
}
