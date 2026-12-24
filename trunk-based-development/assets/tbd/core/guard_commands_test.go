package core

import "testing"

type guardCase struct {
	command string
	want    GuardDecisionKind
}

func checkGuardCases(t *testing.T, cases []guardCase) {
	t.Helper()
	for _, tc := range cases {
		in := GuardInput{GOOS: "linux", ToolName: "Bash", CWD: "/repo", Command: tc.command, Script: ParseBashScript(tc.command), DotGitDirs: map[string]bool{"/repo": true}}
		if got := DecideGuard(in).Kind; got != tc.want {
			t.Errorf("DecideGuard(%s) = %s, want %s", tc.command, got, tc.want)
		}
	}
}

func TestDecideGuardReadsEveryGitAndGhArgument(t *testing.T) {
	checkGuardCases(t, []guardCase{
		{`git commit --no-verif -m x`, DecisionBlock},
		{`git commit --no-veri -m x`, DecisionBlock},
		{`git commit --no-"verify" -m x`, DecisionBlock},
		{`git -C "$dir" push --no-verif origin x`, DecisionBlock},
		{`git -C "$dir" rebase --no-veri main`, DecisionBlock},
		{`git commit -m "--no-verif"`, DecisionAllow},
		{`git commit -m x -- --no-verif`, DecisionAllow},
		{`git log --no-verbose`, DecisionAllow},
		{`git merge-tree --no-messages a b`, DecisionAllow},

		{`git config core."hooksPath" /tmp`, DecisionBlock},
		{`git config "core".hookspath /tmp`, DecisionBlock},
		{`git -c core."hooksPath"=/dev/null commit -m x`, DecisionBlock},
		{`git --config-env core."hooksPath"=V commit -m x`, DecisionBlock},
		{`git --config-env=core."hooksPath"=V commit -m x`, DecisionBlock},
		{`git config core."editor" vim`, DecisionAllow},
		{`git -c core."editor"=vim commit -m x`, DecisionAllow},

		{`git -C "$dir" stash branch x`, DecisionBlock},
		{`git -C "$dir" stash push -m "branch"`, DecisionAllow},

		{`gh -R o/r pr create --fill`, DecisionBlock},
		{`gh --repo "o/r" pr create --fill`, DecisionBlock},
		{`gh pr -R "o/r" create --fill`, DecisionBlock},
		{`gh pr new --fill`, DecisionBlock},
		{`gh "pr" "create" --fill`, DecisionBlock},
		{`rtk gh pr new --fill`, DecisionBlock},
		{`gh pr list --search "create"`, DecisionAllow},
		{`gh pr -R o/r view 1`, DecisionAllow},
		{`gh issue create --title pr --body create`, DecisionAllow},
	})
}
