package core

import (
	"slices"
	"testing"
)

func TestDecideGuardJudgesWhatAnMCPToolWrites(t *testing.T) {
	for input, want := range map[string]GuardDecisionKind{
		`{"body":"/tbd approve 0123456789"}`:        DecisionBlock,
		`{"body":"a person writes tbd's approval"}`: DecisionAllow,
	} {
		if got := DecideGuard(GuardInput{GOOS: "linux", ToolName: "mcp__github__add_issue_comment", RawInput: input}); got.Kind != want {
			t.Errorf("%s: got %v, want %v", input, got.Kind, want)
		}
	}
}

func TestResolveGuardLookupsAsksForTheDirectoriesOfAnEditedFile(t *testing.T) {
	for tool, want := range map[string]bool{"Edit": true, "Read": false} {
		dirs := ResolveGuardLookups(GuardInput{GOOS: "linux", ToolName: tool, FilePath: "/repo/docs/a.md"}).Dirs
		if got := slices.Contains(dirs, "/repo"); got != want {
			t.Errorf("%s: asks for %v, want /repo: %v", tool, dirs, want)
		}
	}
}
