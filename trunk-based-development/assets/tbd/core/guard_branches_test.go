package core

import (
	"slices"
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
		{"git checkout feat", remote, nil, DecisionBlock, "リモートにだけある feat を checkout"},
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

func TestResolveGuardLookupsAsksOnlyForBranchesThatItCanName(t *testing.T) {
	for command, want := range map[string][]string{
		"git switch feat":                       {"feat"},
		"git switch feat; git switch other":     {"feat", "other"},
		"git switch feat; git switch feat":      {"feat"},
		`git switch "$b"`:                       nil,
		`git switch 'a$b'`:                      nil,
		"ssh host git switch feat":              nil,
		"cd docs && git switch feat":            {"feat"},
		"git switch -c feat":                    nil,
		"git switch feat && ssh host git pull":  {"feat"},
		"for b in a b; do git switch $b; done":  {"a", "b"},
		"git checkout feat":                     {"feat"},
		"git checkout --no-guess feat":          nil,
		"git checkout --detach feat":            nil,
		"git checkout -p feat":                  nil,
		"xargs git switch feat":                 nil,
		"git switch -":                          nil,
		"git switch main && git checkout docs/": {"docs/", "main"},
	} {
		in := GuardInput{GOOS: "linux", ToolName: "Bash", Command: command, Script: ParseBashScript(command), CWD: "/repo", DotGitDirs: map[string]bool{"/repo": true}}
		var names []string
		for _, key := range ResolveGuardLookups(in).RemoteBranches {
			names = append(names, key.Name)
		}
		slices.Sort(names)
		if !slices.Equal(names, want) {
			t.Errorf("ResolveGuardLookups(%s) asks for %q, want %q", command, names, want)
		}
	}
}
