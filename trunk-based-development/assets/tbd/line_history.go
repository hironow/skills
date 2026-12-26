package main

import (
	"fmt"
	"strings"

	"github.com/hironow/skills/trunk-based-development/assets/tbd/core"
)

// pastLines returns the line at commit and before it, the newest first. args limit which commits git log shows.
func pastLines(root, commit string, args ...string) ([]core.Line, error) {
	res, err := gitRun(gitFetchTimeout, root, append([]string{"log", "--no-show-signature", "-z", "--format=%B", commit}, args...)...)
	if err != nil {
		return nil, gitFailure("log "+commit, res, err)
	}
	var past []core.Line
	for message := range strings.SplitSeq(strings.TrimSuffix(string(res.stdout), "\x00"), "\x00") {
		line, err := parseLine(message)
		if err != nil {
			return nil, fmt.Errorf("列の履歴を読めない（%s の %d 個前）: %w", commit, len(past), err)
		}
		past = append(past, line)
	}
	return past, nil
}
