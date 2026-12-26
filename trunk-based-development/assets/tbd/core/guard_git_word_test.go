package core

import (
	"strings"
	"testing"
)

// gitTextRules holds commands for every rule that looks for git in a text.
var gitTextRules = []string{
	"commit -n -m x",
	"push -f origin main",
	"checkout -b y",
	"switch -c y",
	"branch y",
	"worktree add ../w y",
	"merge y",
	"commit -m x, Reviewed-by: a",
}

func checkGitTextRules(t *testing.T, forms []string, want GuardDecisionKind) {
	t.Helper()
	for _, rule := range gitTextRules {
		for _, form := range forms {
			checkGuardCases(t, []guardCase{{strings.ReplaceAll(form, "RULE", rule), want}})
		}
	}
}

func TestDecideGuardKnowsGitFromAWordThatHoldsIt(t *testing.T) {
	checkGitTextRules(t, []string{
		`mytool "digit RULE"`,
		`mytool "a legitimate RULE"`,
		`mytool "libgit2 RULE"`,
		`mytool "see .github/workflows/a.yaml and RULE"`,
		`mytool "the .gitignore and RULE"`,
		`mytool "C:\src\legit RULE"`,
	}, DecisionAllow)
	checkGuardCases(t, []guardCase{
		{`codex exec "see .github/workflows/a.yaml and the queue branch now"`, DecisionAllow},
		{`mytool "the .gitignore of this branch is fine"`, DecisionAllow},
		{`mytool "legitimate branch names"`, DecisionAllow},
	})
}

func TestDecideGuardFindsGitInATextForAnUnknownProgram(t *testing.T) {
	checkGitTextRules(t, []string{
		`mytool "git RULE"`,
		`mytool "cd x;git RULE"`,
		`mytool "/usr/bin/git RULE"`,
		`mytool "git.exe RULE"`,
		`mytool "C:\Program Files\Git\cmd\git.exe RULE"`,
		`mytool "git -C ../x RULE"`,
		`mytool "run_git RULE"`,
		`mytool "$git_program RULE"`,
		`mytool '-cgit RULE'`,
		`mytool "cmd /cgit RULE"`,
		`cmd //cgit RULE`,
	}, DecisionBlock)
}

func TestDecideGuardFindsGitBehindAnEscape(t *testing.T) {
	checkGitTextRules(t, []string{
		`mytool $'cd x\ngit RULE'`,
		`mytool "cd x\n\tgit RULE"`,
		`mytool $'cd x\xagit RULE'`,
		`mytool $'cd x\x0agit RULE'`,
		`mytool $'cd x\012git RULE'`,
		`mytool $'cd x\u000agit RULE'`,
		`mytool $'cd x\U0000000agit RULE'`,
		`mytool $'cd x\cJgit RULE'`,
	}, DecisionBlock)
}

func TestDecideGuardEndsAGitCommandWithTheParenthesisAroundIt(t *testing.T) {
	const heading = `echo "head $(git log -1 --format=%h) branch $(git branch --show-current)"`
	checkGuardCases(t, []guardCase{
		{`bash -c '` + heading + `'`, DecisionAllow},
		{`wsl.exe -e bash -c '` + heading + `'`, DecisionAllow},
		{`mytool '` + heading + `'`, DecisionAllow},
	})
	checkGitTextRules(t, []string{
		`mytool 'echo $(git log -1) RULE'`,
		`mytool 'echo $( git log -1 ) RULE'`,
		`mytool 'echo $(git) RULE'`,
		`mytool 'echo $(cd x && git log -1) RULE'`,
		`mytool "echo \$(git log -1 --format='%h %cd') RULE"`,
	}, DecisionAllow)
}

func TestDecideGuardFindsGitAroundAParenthesis(t *testing.T) {
	checkGitTextRules(t, []string{
		`bash -c 'git -C $(pwd) RULE'`,
		`wsl.exe -e bash -c 'git -C $(pwd) RULE'`,
		`mytool 'cd x; git -C $(pwd) RULE'`,
		`mytool 'cd x; git -C $(dirname $(pwd)) RULE'`,
		`mytool 'cd x; git -C $(case $y in a) echo b ;; esac) RULE'`,
		"mytool 'cd x; git -C `case $y in a) echo b ;; esac` RULE'",
		`mytool 'cd x; git -C y\) RULE'`,
		`mytool 'cd x; git -C ${y:-)} RULE'`,
		`mytool "cd x; git -C 'y)' RULE"`,
		`mytool 'cd x; git -C $(pwd RULE'`,
		`mytool 'echo $(git log -1) && git RULE'`,
		`mytool 'echo $(git RULE)'`,
		`mytool 'echo $(cd x; git RULE)'`,
		`mytool 'cd x || git RULE'`,
		`mytool '$(which git) RULE'`,
		`mytool '$(which git | head -1) RULE'`,
	}, DecisionBlock)
}
