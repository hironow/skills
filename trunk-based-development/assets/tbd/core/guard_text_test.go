package core

import "testing"

// Each of these reaches a forbidden result by a detour that the arguments alone
// do not show, so the text of the script has to stay searched.
func TestDecideGuardKeepsStoppingDetours(t *testing.T) {
	checkGuardCases(t, []guardCase{
		{`export HUSKY=0; git commit -m x`, DecisionBlock},
		{`export TBD_ADMIN_LAND=1; git push origin HEAD:main`, DecisionBlock},
		{`for o in --no-verify; do git commit -m x $o; done`, DecisionBlock},
		{`for o in 1 2 3 4 5 6 7 8 "--no-verify"; do git commit -m x $o; done`, DecisionBlock},
		{`coproc git push --force`, DecisionBlock},
		{`echo "--no-verify" | xargs git commit -m x`, DecisionBlock},
		{`echo 'git push -f' | tee run.sh; bash run.sh`, DecisionBlock},
		{"cat > /tmp/run.md <<'EOF'\ngit push --force\nEOF\nbash /tmp/run.md", DecisionBlock},
		{"cat > run.sh <<'EOF'\ngit push --force\nEOF", DecisionBlock},
		{`GIT_CONFIG_PARAMETERS="'core.hooksPath=/dev/null'" git commit -m x`, DecisionBlock},
		{`GIT_SEQUENCE_EDITOR='git push -f #' git rebase -i HEAD~2`, DecisionBlock},
		{`GIT_PAGER='git push -f #' git log`, DecisionBlock},
		{`export GIT_EDITOR='git push -f #'; git commit`, DecisionBlock},
		{`git -c diff.external='git push -f #' diff --ext-diff`, DecisionBlock},
		{`git clone -c core.hooksPath=/dev/null https://example.com/x.git`, DecisionBlock},
		{`git subtree merge --prefix=x main`, DecisionBlock},
		{`gh alias set p 'pr create'`, DecisionBlock},
		{`git -c alias.p='!git push' p --force`, DecisionBlock},
		{`git push $(echo --force) origin x`, DecisionBlock},
		{`git push $([ "$CI" ] && echo --force) origin x`, DecisionBlock},
		{`git push origin $(echo +main)`, DecisionBlock},
		{`git commit $(printf %s -n) -m x`, DecisionBlock},
		{`git push --force$(true) origin x`, DecisionBlock},
		{`git push --force${x} origin x`, DecisionBlock},
		{`git push --force-with-lease$(true)`, DecisionBlock},
		{`git commit --no-verify${x} -m y`, DecisionBlock},
		{`git commit {--no-verify,-q} -m y`, DecisionBlock},
		{`git grep -O'git push -f' x`, DecisionBlock},
		{`git ls-remote --upload-pack='git push -f #' .`, DecisionBlock},
		{`git ls-remote 'ext::sh -c git% push% -f' && git log --grep 'git push -f' | cat; sh -c 'git push -f'`, DecisionBlock},
		{`git config core.editor 'git push -f #'`, DecisionBlock},
		{"python3 - <<'EOF'\nimport os\nos.system('git push --force')\nEOF", DecisionBlock},
		{`ssh host 'git push --force'`, DecisionBlock},
		{`gh api repos/o/r/issues/1/comments -f body='/tbd approve abc'`, DecisionBlock},
		{`git commit -m x -m 'Reviewed-by: A <a@example.com>'`, DecisionBlock},
	})
}

// The text of a command that runs nothing becomes a command when another one
// gets it: through a pipe, a file, a variable, a function or the arguments.
func TestDecideGuardFollowsTextIntoACommand(t *testing.T) {
	checkGuardCases(t, []guardCase{
		{`git for-each-ref --format='git push origin --force %(refname)' refs/heads | sh`, DecisionBlock},
		{`eval "$(git for-each-ref --shell --format='git push -f origin %(refname)')"`, DecisionBlock},
		{`git for-each-ref --format='git push -f origin %(refname)' > run.sh`, DecisionBlock},
		{`git for-each-ref --format='git push -f origin %(refname)' > /tmp/x.txt; python3 run.py /tmp/x.txt`, DecisionBlock},
		{`{ git for-each-ref --format='git push -f origin %(refname)'; } > run.sh`, DecisionBlock},
		{`git for-each-ref --format='git push -f origin %(refname)' | tee run.sh`, DecisionBlock},
		{`exec > run.sh; git for-each-ref --format='git push -f origin %(refname)'`, DecisionBlock},
		{`grep -h 'git push -f' notes.md | sh`, DecisionBlock},
		{`git log --format='git push -f' | python3 -`, DecisionBlock},
		{`{ git log --format='git push -f'; } | python3 -`, DecisionBlock},
		{`git log --format='git push -f' | tee >(python3 -)`, DecisionBlock},
		{`f() { echo 'git push -f'; }; f | python3 -`, DecisionBlock},
		{`python3 <(echo 'git push -f')`, DecisionBlock},
		{`x='git push -f'; python3 -c "$x"`, DecisionBlock},
		{`x='git push -f'; echo "$x" > run.sh`, DecisionBlock},
		{`x=$(printf %s 'git push -f'); echo "$x" > run.sh`, DecisionBlock},
		{`set -- 'git push -f'; echo "$1" > run.sh`, DecisionBlock},
		{`printf -v x 'git push -f'; echo "$x" > run.sh`, DecisionBlock},
		{`: "${x:=git push -f}"; echo "$x" > run.sh`, DecisionBlock},
		{`read -r x <<< 'git push -f'; echo "$x" > run.sh`, DecisionBlock},
		{`echo() { python3 -c "$1"; }; echo 'git push -f'`, DecisionBlock},
		{`sed -i 's/x/git merge x/' run.sh`, DecisionBlock},
		{`sed -i 's/x/git merge x/' /tmp/x.txt; python3 run.py /tmp/x.txt`, DecisionBlock},
		{`sed 's/x/y/;e git merge x' /tmp/x.txt`, DecisionBlock},
		{`sed 's/x/git merge x/w run.sh' /tmp/x.txt`, DecisionBlock},
		{`sed 's/x/git merge x/' /tmp/x.txt | sh`, DecisionBlock},
	})
}
