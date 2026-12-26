package core

import (
	"strings"
	"testing"
)

func TestDecideGuardJudgesANameByWhatGitSaysAboutIt(t *testing.T) {
	feat := RemoteBranchKey{Dir: "/repo", Name: "feat"}
	remote, unchecked := map[RemoteBranchKey]string{feat: "origin/feat"}, map[RemoteBranchKey]bool{feat: true}
	for _, tc := range []struct {
		command   string
		remote    map[RemoteBranchKey]string
		unchecked map[RemoteBranchKey]bool
		want      GuardDecisionKind
		reason    string
	}{
		{"git switch feat", remote, nil, DecisionBlock, "git checkout --detach origin/feat"},
		{"git switch feat", nil, unchecked, DecisionBlock, "git が時間内に答えず"},
		{"git switch feat", remote, unchecked, DecisionBlock, "git checkout --detach origin/feat"},
		{"git checkout feat; git checkout main", nil, unchecked, DecisionBlock, "feat"},
		{"git switch feat", nil, map[RemoteBranchKey]bool{feat: false}, DecisionAllow, ""},
		{"git switch other", remote, unchecked, DecisionAllow, ""},
		{"cd /elsewhere; git switch feat", remote, unchecked, DecisionAllow, ""},
		{"git switch --no-guess feat", remote, unchecked, DecisionAllow, ""},
	} {
		in := GuardInput{GOOS: "linux", ToolName: "Bash", CWD: "/repo", Command: tc.command, Script: ParseBashScript(tc.command), RemoteBranches: tc.remote, UncheckedBranches: tc.unchecked}
		if got := DecideGuard(in); got.Kind != tc.want || !strings.Contains(got.Reason, tc.reason) {
			t.Errorf("DecideGuard(%s) = %s (%s), want %s with %q", tc.command, got.Kind, got.Reason, tc.want, tc.reason)
		}
	}
}

func TestResolveKnownLookupsLooksAgainOnlyWhenTheFirstFoundSomething(t *testing.T) {
	const command = "git switch feat"
	in := GuardInput{GOOS: "linux", ToolName: "Bash", CWD: "/repo", Command: command, Script: ParseBashScript(command)}
	for _, tc := range []struct {
		first GuardLookups
		want  int
	}{
		{GuardLookups{RemoteBranches: []RemoteBranchKey{{Dir: "/repo", Name: "feat"}}}, 1},
		{GuardLookups{Repositories: []string{"/repo"}}, 1},
		{GuardLookups{Dirs: []string{"/repo"}}, 0},
	} {
		if got := ResolveKnownLookups(in, tc.first).RemoteBranches; len(got) != tc.want {
			t.Errorf("ResolveKnownLookups(%+v) asks for %v, want %d branches", tc.first, got, tc.want)
		}
	}
}
