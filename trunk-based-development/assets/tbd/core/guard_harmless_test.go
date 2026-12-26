package core

import "testing"

func TestDecideGuardTakesTheBracketForATest(t *testing.T) {
	checkGuardCases(t, []guardCase{
		{`n=$(grep -c 'git merge' docs/a.md); [ "$n" -gt 0 ] && echo found`, DecisionAllow},
		{`[ -f /tmp/a.md ] || echo "git merge is refused" > /tmp/a.md`, DecisionAllow},

		{`[ -f x ] && git merge "x"`, DecisionBlock},
		{`[ -n "$(git merge x)" ]`, DecisionBlock},
		{`[a-z]x 'git merge x'`, DecisionBlock},
	})
}

func TestDecideGuardKnowsMktemp(t *testing.T) {
	checkGuardCases(t, []guardCase{
		{"S=$(mktemp -d); cat > \"$S/b.md\" <<'EOF'\ngit merge is refused\nEOF\ngh issue comment 1 --body-file \"$S/b.md\"", DecisionAllow},
		{`f=$(mktemp); echo "git merge is refused" > "$f"; cat "$f"`, DecisionAllow},

		{`mktemp .githooks/pre-push.XXXX`, DecisionAsk},
		{`mktemp -p .githooks`, DecisionAsk},
		{`mktemp --tmpdir=.githooks x.XXXX`, DecisionAsk},
		{"S=$(mktemp -d); cat > \"$S/b.sh\" <<'EOF'\ngit merge x\nEOF\nbash \"$S/b.sh\"", DecisionBlock},
	})
}

func TestDecideGuardKnowsWhichGitCommandsRunHooks(t *testing.T) {
	checkGuardCases(t, []guardCase{
		{`git grep -n -e '--no-verify'`, DecisionAllow},
		{`git log -S '--no-verify' --oneline`, DecisionAllow},
		{`git log --grep '--no-verify'`, DecisionAllow},
		{`git tag -m "--no-verify" v1`, DecisionAllow},
		{`git stash push -m "--no-verify"`, DecisionAllow},

		{`git commit "--no-verify" -m x`, DecisionBlock},
		{`git push "--no-veri" origin x`, DecisionBlock},
		{`git rebase '--no-verify' origin/main`, DecisionBlock},
		{`git am '--no-verify' x.patch`, DecisionBlock},
		{`git ci '--no-verify'`, DecisionBlock},
	})
}

func TestDecideGuardLetsASearchFlowIntoAReader(t *testing.T) {
	checkGuardCases(t, []guardCase{
		{`find . -name '*.go' | xargs grep -l 'git merge'`, DecisionAllow},
		{`grep -rl 'git merge' docs | xargs -n 1 wc -l`, DecisionAllow},
		{`grep -rn 'git merge' docs | awk -F: '{print $1}'`, DecisionAllow},
		{`git log --grep 'git merge' --oneline | less -R`, DecisionAllow},
		{`echo "run: git push --force is refused" | fold -w 20`, DecisionAllow},
		{`printf 'a: %s\n' "git merge" | column -t`, DecisionAllow},
		{`zgrep "git merge" /tmp/a.gz; ag "git merge"; ack "git merge" docs`, DecisionAllow},
		{`git rev-list --count --grep 'git merge' HEAD`, DecisionAllow},

		{`echo 'git merge x' | xargs -I{} sh -c '{}'`, DecisionBlock},
		{`echo 'git merge x' | xargs env`, DecisionBlock},
		{`ag --pager 'git merge x' y`, DecisionBlock},
		{`actionlint -shellcheck 'git merge x'`, DecisionBlock},
		{`find . -name 'git merge x' -exec sh -c '{}' \;`, DecisionBlock},
		{`find . -fprintf /tmp/a.sh 'git merge x'; sh /tmp/a.sh`, DecisionBlock},
		{`echo 'git merge x' | awk '{system($0)}'`, DecisionBlock},
		{`echo 'git merge x' | awk '{print | "sh"}'`, DecisionBlock},
		{`echo 'git merge x' | awk '{print > "/tmp/a.sh"}'; sh /tmp/a.sh`, DecisionBlock},
		{`echo 'git merge x' | awk '{print}' | sh`, DecisionBlock},
		{`echo 'git merge x' | awk -f run.awk`, DecisionBlock},
		{`echo 'git merge x' | awk "$p"`, DecisionBlock},
		{`echo 'git merge x' | less '+!sh'`, DecisionBlock},
		{`echo 'git merge x' | less -o /tmp/a.sh; sh /tmp/a.sh`, DecisionBlock},
	})
}

func TestDecideGuardSkipsComments(t *testing.T) {
	checkGuardCases(t, []guardCase{
		{"# do not git merge here: rebase instead\ngit fetch origin && git rebase origin/main", DecisionAllow},
		{`git status # not git push --force`, DecisionAllow},
		{"x=$(git status # not git merge\n); echo \"$x\"", DecisionAllow},
		{"for f in a; do\n  # git commit --no-verify is refused\n  make \"$f\"\ndone", DecisionAllow},

		{"# rebase\ngit merge x", DecisionBlock},
		{`git merge x # rebase`, DecisionBlock},
		{`echo \# ; git merge x`, DecisionBlock},
		{`echo a#b; git merge x`, DecisionBlock},
		{"bash <<'EOF'\n# x\ngit merge x\nEOF", DecisionBlock},

		{"rm \"$x\" # a\nls .githooks", DecisionAsk},
	})
}

func TestDecideGuardKnowsTheVariablesThatNameNoProgram(t *testing.T) {
	checkGuardCases(t, []guardCase{
		{`GIT_AUTHOR_DATE=2026-01-01 git commit -m "why git merge is refused"`, DecisionAllow},
		{`export GIT_TERMINAL_PROMPT=0; git commit -m "why git merge is refused"`, DecisionAllow},
		{`timeout -s KILL 60 grep -rn 'git merge x' docs`, DecisionAllow},
		{`timeout -k 5 60 grep -rn 'git merge x' docs`, DecisionAllow},
		{`git branch --sort committerdate`, DecisionAllow},
		{`git branch --format '%(refname)'`, DecisionAllow},
		{`GH_REPO=o/r gh issue comment 1 --body "git merge is refused"`, DecisionAllow},
		{`GH_TOKEN=x gh issue create --title t --body "git merge is refused"`, DecisionAllow},
		{`GIT_EDITOR=true git commit --amend -m "why git merge is refused"`, DecisionAllow},
		{`GIT_EDITOR='code --wait' git commit --amend -m "why git merge is refused"`, DecisionAllow},
		{`GIT_PAGER=cat git log --grep 'git merge'`, DecisionAllow},
		{`export GIT_PAGER='less -R' LESS=-FRX LESSCHARSET=utf-8; git log --grep 'git merge'`, DecisionAllow},
		{`GIT_PAGER=' ' git status`, DecisionAllow},
		{`GH_PAGER= gh issue list --search "git merge"`, DecisionAllow},
		{`unset GIT_DIR; git commit -m "why git merge is refused"`, DecisionAllow},
		{`GIT_DIR=/tmp/r/.git git log --grep 'git merge'`, DecisionAllow},
		{`export PATH="$HOME/go/bin:/usr/local/bin:$PATH"; git commit -m "why git merge is refused"`, DecisionAllow},

		{`GIT_EDITOR='git merge x' git commit`, DecisionBlock},
		{`GIT_EDITOR='vim -c x' git commit -m 'git merge x'`, DecisionBlock},
		{`GIT_PAGER='less +!sh' git log --grep 'git merge x'`, DecisionBlock},
		{`GIT_PAGER=sh git log --grep 'git merge x'`, DecisionBlock},
		{`GIT_PAGER=$x git log --grep 'git merge x'`, DecisionBlock},
		{`GIT_PAGER=cat; read -r GIT_PAGER < f; export GIT_PAGER; git log --grep 'git merge x'`, DecisionBlock},
		{`LESS='+!sh' git log --grep 'git merge x'`, DecisionBlock},
		{`PATH=./bin:$PATH git log --grep 'git merge x'`, DecisionBlock},
		{`PATH=$x:$PATH git log --grep 'git merge x'`, DecisionBlock},
		{`cp x /tmp/bin/cat; PATH=/tmp/bin:$PATH; cat 'git merge x'`, DecisionBlock},
		{`GIT_SSH_COMMAND='git merge x' git fetch origin`, DecisionBlock},
		{`GH_PAGER='git merge x' gh issue list`, DecisionBlock},
		{`GIT_SEQUENCE_EDITOR='git merge x' git rebase origin/main`, DecisionBlock},
	})
}

func TestDecideGuardTellsACommandThatWritesFilesFromCode(t *testing.T) {
	checkGuardCases(t, []guardCase{
		{`rg -l a src | xargs sed -i 's/a/b/'; grep -rn 'core.hooksPath x' docs`, DecisionAllow},
		{`rg -l a src | xargs sed -i 's/git merge/git rebase/'`, DecisionAllow},
		{`cat list | xargs rm; grep -rn 'git merge' docs`, DecisionAllow},
		{`go list ./... | xargs gofmt -w; grep -rn 'git merge' docs`, DecisionAllow},
		{`find $d -name '*.bak' -delete; grep -rn 'git merge' docs`, DecisionAllow},
		{`find $d -name '*.bak' -exec rm {} +; grep -rn 'git merge' docs`, DecisionAllow},
		{`fd -e bak . $d -x rm; grep -rn 'git merge' docs`, DecisionAllow},

		{`echo x | xargs echo 'git merge' | xargs -I{} sh -c '{}'`, DecisionBlock},
		{`echo merge x | xargs echo git | xargs -I{} sh -c '{}'`, DecisionBlock},
		{`echo a | xargs echo b | xargs -I{} sh -c '{}'; echo merge x | xargs echo git | xargs -I{} sh -c '{}'`, DecisionBlock},
		{`echo merge x | xargs echo git | cat; echo merge x | xargs echo git | xargs -I{} sh -c '{}'`, DecisionBlock},
		{`ls | xargs sed -i 's/x/git merge x/'`, DecisionBlock},
		{`printf '.git%s\n' hooks/pre-push | xargs rm`, DecisionAsk},
		{`cat a | sed 's/x/hooks/' | xargs printf '.git%s\n' | xargs rm`, DecisionAsk},
		{`ls -a | xargs rm`, DecisionAsk},
		{`ls -a .github | xargs rm`, DecisionAllow},
		{`cat list | xargs rm; ls .githooks`, DecisionAsk},
		{`cat list | xargs sed -i 's/a/b/'; ls .githooks`, DecisionAsk},
		{`find $d -name '*.bak' -delete; ls .githooks`, DecisionAsk},
		{`find $d -name '*.bak' -exec rm {} +; ls .githooks`, DecisionAsk},
		{`fd -e bak . $d -x rm; ls .githooks`, DecisionAsk},
		{`cat list | xargs sh; grep -rn 'git merge main' docs`, DecisionBlock},
		{`cat list | xargs sed -i -f x; grep -rn 'git merge main' docs`, DecisionBlock},
		{`cat list | xargs sed -i 's/a/b/e'; grep -rn 'git merge main' docs`, DecisionBlock},
		{`find $d -name x -exec sh {} +; grep -rn 'git merge main' docs`, DecisionBlock},
		{`fd -e x . $d -x sh; grep -rn 'git merge main' docs`, DecisionBlock},
	})
}

func TestDecideGuardKnowsTheCommandsForTexts(t *testing.T) {
	checkGuardCases(t, []guardCase{
		{`gh search issues 'git push --force' --repo o/r`, DecisionAllow},
		{`gh search prs --repo o/r 'gh pr create'`, DecisionAllow},
		{`gh project item-create 1 --title "say git merge is refused"`, DecisionAllow},
		{`gh gist create -d "git merge notes" /tmp/a.md`, DecisionAllow},
		{`gh repo edit --description "no git merge"`, DecisionAllow},
		{`grep -rln 'git push --force' docs | while read -r f; do echo "$f"; done`, DecisionAllow},
		{`git log --grep 'git merge' --format=%H | while read -r h; do git show --stat "$h"; done`, DecisionAllow},
		{`read -r M <<< "why git merge is refused"; git commit -q -m "$M"`, DecisionAllow},
		{`sed -i '1i # git merge is refused' docs/a.md`, DecisionAllow},
		{`sed -i '$a git merge is refused' docs/a.md`, DecisionAllow},
		{`echo "git merge" | pbcopy`, DecisionAllow},

		{`gh alias set p 'git merge x'`, DecisionBlock},
		{`gh repo clone o/r -- -c 'alias.x=!git merge x'`, DecisionBlock},
		{`read -r c <<< 'git merge x'; $c`, DecisionBlock},
		{`echo 'git merge x' | while read -r c; do eval "$c"; done`, DecisionBlock},
		{`mapfile -c 1 -C 'git merge x' a < b`, DecisionBlock},
		{`sed '1i git merge x' a | sh`, DecisionBlock},
		{`sed -i '1i git merge x' a.sh; sh a.sh`, DecisionBlock},
		{`sed '1i git merge\
 x' a > b; sh b`, DecisionBlock},
		{`echo 'git merge x' | pbcopy; pbpaste | sh`, DecisionBlock},
	})
}

func TestDecideGuardKnowsTheFileOfAMessage(t *testing.T) {
	const message = "cat > /tmp/m <<'EOF'\ngit merge x\nEOF\ngit commit -F /tmp/m"
	checkGuardCases(t, []guardCase{
		{message, DecisionAllow},
		{message + " && rm /tmp/m", DecisionAllow},
		{"S=$(mktemp -d); cat > \"$S/m\" <<'EOF'\ngit merge x\nEOF\ngit commit -F \"$S/m\"", DecisionAllow},
		{`echo "git merge is refused" > /tmp/b; gh issue create --title t --body-file=/tmp/b`, DecisionAllow},
		{`echo "git merge is refused" > /tmp/b; gh api repos/o/r/issues/1/comments -F body=@/tmp/b`, DecisionAllow},

		{message + "; sh /tmp/m", DecisionBlock},
		{message + "; cd /tmp; sh m", DecisionBlock},
		{message + "; sh -c '. ./m'", DecisionBlock},
		{message + "; sh /tmp/?", DecisionBlock},
		{message + `; sh "$x"`, DecisionBlock},
		{message + "; mv /tmp/m /tmp/run", DecisionBlock},
		{message + "; cat /tmp/m > /tmp/run", DecisionBlock},
		{`echo 'git merge x' > /tmp/run; git commit -F /tmp/m`, DecisionBlock},
	})
}
