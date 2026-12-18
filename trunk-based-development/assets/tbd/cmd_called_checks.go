package main

import (
	"fmt"
	"io"
	"strconv"

	"github.com/hironow/skills/trunk-based-development/assets/tbd/core"
)

func runCalledChecks(args []string, stdout, stderr io.Writer) int {
	if len(args) < 1 {
		fmt.Fprintln(stderr, "usage: tbd called-checks <build> <result>...")
		return core.ExitConfigError
	}
	res := core.EvalCalledChecks(args[0], args[1:])
	for _, line := range res.Lines {
		fmt.Fprintln(stdout, line)
	}
	_ = writeGitHubOutput(map[string]string{"judged": strconv.FormatBool(res.Judged)})
	if !res.Passed {
		if !res.Judged {
			return core.ExitNoResult
		}
		return core.ExitViolation
	}
	return core.ExitOK
}
