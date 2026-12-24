package core

import "testing"

func TestDecideGuardLetsCodeReadTheRails(t *testing.T) {
	checkGuardCases(t, []guardCase{
		{`bash -c 'cat .githooks/pre-push'`, DecisionAllow},
		{`bash -c 'cat .githooks/pre-push' > /tmp/o.txt`, DecisionAllow},
		{`bash -c 'ls .githooks | wc -l'`, DecisionAllow},
		{`bash -c 'cd .githooks && grep -n x pre-push'`, DecisionAllow},
		{`bash -c 'git log --oneline -- .githooks'`, DecisionAllow},
		{`bash -c 'git -C . diff HEAD~1 .githooks | head'`, DecisionAllow},
		{`bash -c 'sed -n 1,5p .githooks/pre-push'`, DecisionAllow},
		{`bash -c 'sort .githooks/pre-push | uniq -c'`, DecisionAllow},
		{`bash -c "bash -c 'cat .githooks/pre-push'"`, DecisionAllow},
		{`eval 'cat .githooks/pre-push'`, DecisionAllow},
		{`mise exec -- sh -c 'cat .githooks/pre-push'`, DecisionAllow},
		{`docker run --rm img sh -c 'cat .githooks/pre-push'`, DecisionAllow},
		{`cat .githooks/pre-push | xargs echo`, DecisionAllow},
		{`ls .githooks | xargs -I{} cat .githooks/{}`, DecisionAllow},
		{`grep -rl x .githooks | xargs -n1 basename`, DecisionAllow},
		{`cat f | xargs grep -n x .githooks/pre-push`, DecisionAllow},

		{`ls .githooks; mise exec -- sh -c 'command -v sh; uname -s'`, DecisionAllow},
		{`command -v rm .githooks/pre-push`, DecisionAllow},
		{`bash -c 'cd "$HOME/x"; git remote get-url origin; ls .githooks'`, DecisionAllow},
		{`bash -c 'git branch --show-current; git worktree list; git stash list; ls .githooks'`, DecisionAllow},

		{`command -p rm .githooks/pre-push`, DecisionAsk},
		{`env -v rm .githooks/pre-push`, DecisionAsk},
		{`bash -c 'git remote set-url origin x; ls .githooks'`, DecisionAsk},
		{`bash -c 'git worktree remove x; ls .githooks'`, DecisionAsk},
		{`bash -c 'rm .githooks/pre-push'`, DecisionAsk},
		{`bash -c 'cat a > .githooks/pre-push'`, DecisionAsk},
		{`bash -c "$x .githooks/pre-push"`, DecisionAsk},
		{`bash -c "cat $x; ls .githooks"`, DecisionAsk},
		{`bash -c 'dd if=/dev/null of=.githooks/pre-push'`, DecisionAsk},
		{`bash -c 'busybox rm .githooks/pre-push'`, DecisionAsk},
		{`bash -c 'python3 fix.py .githooks/pre-push'`, DecisionAsk},
		{`bash -c 'perl -e "unlink q(.githooks/pre-push)"'`, DecisionAsk},
		{`bash -c 'git diff --output=.githooks/pre-push'`, DecisionAsk},
		{`bash -c 'git stash push -- .githooks'`, DecisionAsk},
		{`bash -c 'gh release download v1 -O .githooks/pre-push'`, DecisionAsk},
		{`bash -c 'sort -o .githooks/pre-push a'`, DecisionAsk},
		{`bash -c 'sed -n "w .githooks/pre-push" a'`, DecisionAsk},
		{`bash -c 'git -c diff.external=x diff .githooks'`, DecisionAsk},
		{`bash -c 'rg --pre ./x a .githooks'`, DecisionAsk},
		{`eval "$x"; ls .githooks`, DecisionAsk},
		{`ls .githooks | xargs rm`, DecisionAsk},
		{`ls .githooks | xargs`, DecisionAllow},
		{`find .githooks -exec busybox rm {} +`, DecisionAsk},
		{`cat .githooks/pre-push | bash`, DecisionAsk},
	})
}
