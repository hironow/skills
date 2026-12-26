package core

import "testing"

func TestDecideGuardReadsGitArguments(t *testing.T) {
	for _, tc := range []struct {
		command string
		want    GuardDecisionKind
	}{
		{`git -C "$dir" push --force`, DecisionBlock},
		{`git -C "/tmp/x" push --force origin main`, DecisionBlock},
		{`git -C "$dir" push -f`, DecisionBlock},
		{`git -C "$dir" push -uf origin x`, DecisionBlock},
		{`git -C "$dir" push -fo ci.skip origin x`, DecisionBlock},
		{`git -C "$dir" push origin x --force-with-lease=x`, DecisionBlock},
		{`git -C "$dir" push origin "+HEAD:main"`, DecisionBlock},
		{`git -C "$dir" push origin -- "+$sha:main"`, DecisionBlock},
		{`echo "$(git -C "$dir" push -f)"`, DecisionBlock},
		{`git "${opts[@]}" push --force origin x`, DecisionBlock},
		{`git -C "$dir" "$flag" checkout -b x`, DecisionBlock},
		{`git "${opts[@]}" push origin x`, DecisionAllow},
		{`git -C "$dir" push origin HEAD:refs/heads/queue/x`, DecisionAllow},
		{`git -C "$dir" push --follow-tags --force-if-includes origin x`, DecisionAllow},
		{`git -C "$dir" push -o "-f" origin x`, DecisionAllow},
		{`git -C "$dir" push --push-option "+x" origin x`, DecisionAllow},
		{`git -C "$dir" stash push "+x"`, DecisionAllow},

		{`git -C "$dir" merge x`, DecisionBlock},
		{`git -C "$dir" merge-base a b`, DecisionAllow},

		{`git -C "$dir" commit -n -m x`, DecisionBlock},
		{`git -C "$dir" commit -anm x`, DecisionBlock},
		{`git -C "$dir" commit -m "x (Refs #1)" -n`, DecisionBlock},
		{`git -C "$dir" commit -m "how to push --force"`, DecisionAllow},
		{`git -C "$dir" commit -m "-n"`, DecisionAllow},
		{`git -C "$dir" commit -am "-n"`, DecisionAllow},
		{`git -C "$dir" commit --message "-n"`, DecisionAllow},
		{`git -C "$dir" commit -Fnotes.txt`, DecisionAllow},
		{`git -C "$dir" commit -m x -- -n`, DecisionAllow},

		{`git -C "$dir" worktree add ../wt`, DecisionBlock},
		{`git -C "$dir" worktree add -b x ../wt`, DecisionBlock},
		{`git -C "$dir" worktree add ../wt -- --detach`, DecisionBlock},
		{`git -C "$dir" worktree add --detach ../wt origin/main`, DecisionAllow},
		{`git -C "$dir" worktree add ../wt -d`, DecisionAllow},
		{`git -C "$dir" worktree add -fd ../wt origin/main`, DecisionAllow},
		{`git -C "$dir" worktree add --lock --reason --detach ../wt`, DecisionBlock},
		{`git -C "$dir" worktree list`, DecisionAllow},
		{`git -C "$dir" worktree remove ../wt`, DecisionAllow},

		{`git -C "$dir" commit -m "x (Refs #1)" -m "Reviewed-by: me"`, DecisionBlock},
		{`git -C "$dir" interpret-trailers --in-place "Reviewed-by: me" msg`, DecisionBlock},
		{`git -C "$dir" log --grep "Reviewed-by"`, DecisionAllow},

		{`git config core.hookspath /dev/null`, DecisionBlock},
		{`git config --unset CORE.HOOKSPATH`, DecisionBlock},
		{`git -c core.hookspath=/dev/null commit -m "x (Refs #1)"`, DecisionBlock},
		{`git config core.hookspath`, DecisionAllow},
		{`git config --get core.hookspath`, DecisionAllow},

		{`cd .githooks; command -v cd /tmp; rm pre-push`, DecisionAsk},
		{`cd .githooks; command -pV cd /tmp; rm pre-push`, DecisionAsk},
		{`cd .githooks; command -p cd /tmp; rm pre-push`, DecisionAllow},
	} {
		in := GuardInput{GOOS: "linux", ToolName: "Bash", CWD: "/repo", Command: tc.command, Script: ParseBashScript(tc.command), DotGitDirs: map[string]bool{"/repo": true}}
		if got := DecideGuard(in).Kind; got != tc.want {
			t.Errorf("DecideGuard(%s) = %s, want %s", tc.command, got, tc.want)
		}
	}
}

func TestDecideGuardKnowsWhatGitWritesFromAnotherCommit(t *testing.T) {
	checkGuardCases(t, []guardCase{
		{`git checkout HEAD~1 .`, DecisionAsk},
		{`git checkout HEAD~1 -- .`, DecisionAsk},
		{`git checkout HEAD~1 -- '*.yaml'`, DecisionAsk},
		{`git restore --source HEAD~1 .`, DecisionAsk},
		{`git restore --source=HEAD~1 -- ':(glob)**/*.yaml'`, DecisionAsk},
		{`git update-index --chmod=-x .githooks/pre-push`, DecisionAsk},
		{`git update-index --skip-worktree .githooks/pre-push`, DecisionAsk},
		{`git clean -fdx .claude`, DecisionAsk},
		{`git config include.path /tmp/x`, DecisionBlock},
		{`git config set includeIf.gitdir:/repo/.path /tmp/x`, DecisionBlock},
		{`git -c include.path=/tmp/x push`, DecisionBlock},

		{`git checkout HEAD~1 -- docs`, DecisionAllow},
		{`git checkout HEAD~1 -- '*.md'`, DecisionAllow},
		{`git restore --source=HEAD~1 -- docs ':!docs/a.md'`, DecisionAllow},
		{`git restore .`, DecisionAllow},
		{`git checkout -- .`, DecisionAllow},
		{`git update-index --refresh`, DecisionAllow},
		{`git clean -fdx`, DecisionAllow},
		{`git config --get include.path`, DecisionAllow},
		{`git config --global include.path ~/.gitconfig.local`, DecisionAllow},
	})
}

func TestDecideGuardReadsRareGitArguments(t *testing.T) {
	checkGuardCases(t, []guardCase{
		{"release.sh cut 1.2 'x", DecisionBlock},
		{"git restore -s HEAD~1 -S --worktree .githooks/pre-push", DecisionAsk},
		{"git restore -s HEAD~1 .githooks/pre-push", DecisionAsk},
		{"git restore -s HEAD~1 -SW .githooks/pre-push", DecisionAsk},
		{"git restore -s HEAD~1 --staged --worktree .githooks/pre-push", DecisionAsk},

		{"git diff --name-only -- | xargs rm", DecisionAllow},
		{"curl -X POST https://example.com/repos/o/r/pulls -d x", DecisionAllow},
		{"git diff -- docs | xargs rm", DecisionAllow},
		{`rm "$(git rev-parse --git-path)"`, DecisionAllow},
		{"git checkout -- -x .githooks/pre-push", DecisionAllow},
		{"git restore -s HEAD~1 -S .githooks/pre-push", DecisionAllow},
	})
}
