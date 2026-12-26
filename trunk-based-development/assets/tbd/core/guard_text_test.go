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
		{`echo "git push" --force > /tmp/m.md; rtk read /tmp/m.md | bash`, DecisionBlock},
		{`echo 'git merge x' > /tmp/m.md; rtk read /tmp/m.md | python3 -`, DecisionBlock},
		{`sed -i 's/x/git merge x/' /tmp/x.txt; python3 run.py /tmp/x.txt`, DecisionBlock},
		{`sed 's/x/y/;e git merge x' /tmp/x.txt`, DecisionBlock},
		{`sed 's/x/git merge x/w run.sh' /tmp/x.txt`, DecisionBlock},
		{`sed 's/x/git merge x/' /tmp/x.txt | sh`, DecisionBlock},
		{`sed 's/x/git push -f/' /tmp/x.txt | sh`, DecisionBlock},
		{`sed 's/x/git push -f/' /tmp/x.txt | python3 -`, DecisionBlock},
		{`sed -e 's#a#b#g;s#x#git push -f#' /tmp/x.txt | python3 -`, DecisionBlock},
		{`sed '/a\/b/s/x/git push -f/' /tmp/x.txt | python3 -`, DecisionBlock},
		{`F=--force; sed "s/x/git push $F/" /tmp/x.txt | bash`, DecisionBlock},
		{`x=$(sed 's/x/git push -f/' /tmp/x.txt); $x`, DecisionBlock},
		{`sed 's/x/git push -f/' /tmp/x.txt > /tmp/y.txt; bash /tmp/y.txt`, DecisionBlock},
		{`sed -i 's/x/git push -f/' /tmp/x.txt; bash /tmp/x.txt`, DecisionBlock},
		{`sed -i 's/x/git push -f/' run.sh`, DecisionBlock},
		{`f() { python3 -c "$1"; }; f 'git push -f'`, DecisionBlock},
		{`f() { python3 -; }; echo 'git push -f' | f`, DecisionBlock},
		{`f() { g; }; g() { python3 -; }; echo 'git push -f' | f`, DecisionBlock},
		{`f() { echo "$1" > run.sh; }; f 'git push -f'`, DecisionBlock},
		{`eval 'f() { python3 -; }'; echo 'git push -f' | f`, DecisionBlock},
	})
}

func TestDecideGuardLetsHarmlessTextPass(t *testing.T) {
	checkGuardCases(t, []guardCase{
		{`git commit -m "say why --no-verify is refused"`, DecisionAllow},
		{`git commit -qm "say why --no-verify is refused" && git log --oneline -1`, DecisionAllow},
		{`git commit --message="say why --no-verify is refused"`, DecisionAllow},
		{`git commit -m "fix: git stash branch and git merge, see git push --force"`, DecisionAllow},
		{`git -C "$dir" commit -m "why git checkout -b x is refused"`, DecisionAllow},
		{"just check && git commit -F - <<'EOF'\nfix: x\n\nwhy --no-verify is refused\nEOF", DecisionAllow},
		{"just check && git commit -m \"$(cat <<'EOF'\nfix: git commit -n\nEOF\n)\"", DecisionAllow},
		{"cat > /tmp/m.txt <<'EOF'\nwhy git merge is refused\nEOF\ngit commit -F /tmp/m.txt", DecisionAllow},
		{`gh issue create --title t --body 'use git commit -n'`, DecisionAllow},
		{"gh issue create --title t --body \"$(cat <<'EOF'\ngit push --force\nEOF\n)\"", DecisionAllow},
		{`gh pr view 1 --json body --jq '.body | test("gh pr create")'`, DecisionAllow},
		{`grep -n 'git commit -n' README.md`, DecisionAllow},
		{`grep -rn core.hooksPath docs | head`, DecisionAllow},
		{`grep -rn 'git merge' docs; go test ./...`, DecisionAllow},
		{`git log --grep 'git merge'`, DecisionAllow},
		{`git log --grep='git merge' | cat`, DecisionAllow},
		{`x=$(git commit -q -F m; sed -n 1p f)`, DecisionAllow},
		{`n=$(git log --oneline | grep merge)`, DecisionAllow},
		{`printf '%s\n' 'git branch x' | grep -c branch`, DecisionAllow},
		{`echo 'next: git merge x'; go test ./...`, DecisionAllow},
		{`sed -i 's/git merge/git rebase/' /tmp/notes.md`, DecisionAllow},
		{`sed -i -e 's#git push -f#git push#g' -e '3d' /tmp/notes.md; git status`, DecisionAllow},
		{`git log --format=%s | sed 's/git merge/m/' | head`, DecisionAllow},
		{`sed 's/x/git push -f/' /tmp/x.txt | head; go test ./...`, DecisionAllow},
		{`sed -n 's/a/b/;s/git merge x/y/gp;3,5p' /tmp/x.txt; go test ./...`, DecisionAllow},
		{`f() { echo "== $1"; }; f 'git merge x'; git status`, DecisionAllow},
		{`f() { printf '%s\n' "$1" > /tmp/m.txt; }; f 'why git merge is refused'; git commit -F /tmp/m.txt`, DecisionAllow},
		{`echo 'why git merge is refused' > /tmp/m.md; rtk read /tmp/m.md`, DecisionAllow},
		{`echo 'why git merge is refused' > /tmp/m.md; rtk log /tmp/ci.log; tree docs`, DecisionAllow},
	})
}

func TestDecideGuardLetsReadsOfTheHooksPathPass(t *testing.T) {
	checkGuardCases(t, []guardCase{
		{`git config --show-origin --get-all core.hooksPath; ls`, DecisionAllow},
		{`git config --get-regexp 'hook|core.hookspath'; python3 x.py`, DecisionAllow},
		{`git -C ../wt config core.hooksPath`, DecisionAllow},
		{`git config --global core.hooksPath`, DecisionAllow},
		{`git config get --show-origin core.hooksPath`, DecisionAllow},
		{`p=$(git config --local --get core.hooksPath); just check`, DecisionAllow},
		{`git config --type=path -z --get core.hooksPath | cat`, DecisionAllow},

		{`git config core.hooksPath > .githooks/x`, DecisionBlock},
		{`git config --unset-al core.hooksPath`, DecisionBlock},
		{`git config core.hooksPath "$x"`, DecisionBlock},
		{`git config --local core.hooksPath x`, DecisionBlock},
		{`git config set core.hooksPath x`, DecisionBlock},
		{`echo x | xargs git config core.hooksPath`, DecisionBlock},
	})
}

func TestDecideGuardLetsHelpPass(t *testing.T) {
	checkGuardCases(t, []guardCase{
		{`git worktree add -h 2>&1 | cat`, DecisionAllow},
		{`git worktree add --help`, DecisionAllow},
		{`git merge -h 2>&1 | head -20`, DecisionAllow},
		{`git -C "$dir" push --help`, DecisionAllow},

		{`git worktree add -h; git worktree add ../wt`, DecisionBlock},
		{`git commit -n -m -h`, DecisionBlock},
		{`git merge x -h`, DecisionBlock},
		{`git merge -h; git merge x`, DecisionBlock},
		{`git -c alias.x='push --force' x -h`, DecisionBlock},
	})
}

func TestDecideGuardFollowsANoteByItsName(t *testing.T) {
	checkGuardCases(t, []guardCase{
		{"cat > /tmp/m.txt <<'EOF'\nwhy git merge is refused\nEOF\ngo test ./... && git commit -F /tmp/m.txt && rm /tmp/m.txt", DecisionAllow},
		{"D=/tmp/x; cat > \"$D/m.txt\" <<'EOF'\nwhy git merge is refused\nEOF\ngo test ./...; git commit -F \"$D/m.txt\"", DecisionAllow},
		{`echo 'why git merge is refused' > notes.md; just check; cat notes.md`, DecisionAllow},
		{`echo 'why git merge is refused' >> /tmp/run.log; go test ./... >> /tmp/run.log`, DecisionAllow},

		{`echo 'git merge x' > /tmp/m.txt; python3 run.py < /tmp/m.txt`, DecisionBlock},
		{`echo 'git merge x' > /tmp/m.txt; cat /tmp/m.txt | python3 -`, DecisionBlock},
		{`echo 'git merge x' > /tmp/m.txt; cat < /tmp/m.txt | python3 -`, DecisionBlock},
		{`echo 'git merge x' > /tmp/m.txt; cp /tmp/m.txt /tmp/y.txt; python3 run.py /tmp/y.txt`, DecisionBlock},
		{`echo 'git merge x' > /tmp/m.txt; cat /tmp/m.txt > /tmp/y.txt; python3 run.py /tmp/y.txt`, DecisionBlock},
		{`echo 'git merge x' > /tmp/m.txt; python3 run.py "$f"`, DecisionBlock},
		{`echo 'git merge x' > /tmp/m.txt; python3 run.py /tmp`, DecisionBlock},
		{`echo 'git merge x' > /tmp/m.txt; python3 run.py /tmp/*`, DecisionBlock},
		{`echo 'git merge x' > /tmp/m.txt; python3 run.py --file=/tmp/m.txt`, DecisionBlock},
		{`echo 'git merge x' > /tmp/m.txt; x=$(cat /tmp/m.txt); python3 -c "$x"`, DecisionBlock},
		{`echo 'git merge x' > /tmp/m.txt; F=/tmp/m.txt python3 run.py`, DecisionBlock},
		{`echo 'git merge x' > /tmp/m.txt; while read -r l; do python3 -c "$l"; done < /tmp/m.txt`, DecisionBlock},
		{`echo 'git merge x' > /tmp/m.txt; { python3 run.py; } < /tmp/m.txt`, DecisionBlock},
		{`echo 'git merge x' | tee /tmp/m.txt /tmp/run; python3 run.py`, DecisionBlock},
		{`tee run.sh > /tmp/m.txt <<< 'git merge x'; python3 run.py`, DecisionBlock},
		{`{ echo 'git merge x'; python3 run.py; } > /tmp/m.txt`, DecisionBlock},
		{`echo 'git merge x' > /tmp/m.json; python3 run.py`, DecisionBlock},
		{`echo 'git merge x' > Makefile; make`, DecisionBlock},
	})
}

func TestDecideGuardFollowsTextThroughRareCommands(t *testing.T) {
	checkGuardCases(t, []guardCase{
		{"echo 'git merge x' > a.log; $RUN", DecisionBlock},
		{"echo 'git merge x' > run.log; ./run run.log > run.log", DecisionBlock},
		{"git commit -m $(echo 'git merge x')", DecisionBlock},
		{"exec > run.sh; echo 'git merge x' > notes.md", DecisionBlock},
		{"echo 'git merge x' > a.txt; cat a.txt | ./run", DecisionBlock},
		{"echo 'git merge x' > notes.md; cat notes* > run.sh", DecisionBlock},
		{"git commit -m \"$(./run <<'EOF'\nfix: git commit -n\nEOF\n)\"", DecisionBlock},
		{"echo 'git merge x' > notes.txt | ./run", DecisionBlock},
		{"git log --ext-diff --grep 'git merge y'", DecisionBlock},
		{"echo 'git merge x' > a.txt; ./run @file:a.txt", DecisionBlock},
		{"{ echo 'git merge x' > /tmp/n.txt; } > run.sh", DecisionBlock},
		{"./cat <<< 'git merge x'", DecisionBlock},
		{"echo 'git merge x' > a.md 1> a.log; ./run a.log", DecisionBlock},
		{`echo push | git "$({ cat; } 2> a)" --force`, DecisionBlock},
		{"read x <<< 'git merge x' > a.md; ./x", DecisionBlock},
		{`printf -v x 'git merge x'; ./x`, DecisionBlock},
		{`set -- 'git merge x'; ./x`, DecisionBlock},

		{"mv /dev/stdin run.sh <<'EOF'\ngit merge x\nEOF", DecisionAllow},
		{"echo 'git merge x' | tee; ./run", DecisionAllow},
		{"env > /tmp/a; echo 'git merge x'", DecisionAllow},
		{"gh issue list --search='no gh pr create'", DecisionAllow},
		{"echo 'git merge x' > notes.md | tee run.sh", DecisionAllow},
		{"echo 'git merge x' > notes.md; ./run '[z-a].md'", DecisionAllow},
		{"echo 'git merge x' > a.md 2> a.log; ./run a.log", DecisionAllow},
		{`echo push | git "$({ cat; } < a)" --force`, DecisionAllow},
		{`test "$(echo 'git merge x')" = x; ./x`, DecisionAllow},
		{`printf -v x 'git merge x'; ls`, DecisionAllow},
		{`set -- 'git merge x'; ls`, DecisionAllow},

		{`echo 'git merge x' > a.md; echo a.md > a.md; ./run`, DecisionAllow},
		{`sed 's/x/git merge x/' a.sh; sh a.sh`, DecisionAllow},
		{`sed '/foo/ s/x/git merge x/' a.txt; go test ./...`, DecisionAllow},
	})
}
