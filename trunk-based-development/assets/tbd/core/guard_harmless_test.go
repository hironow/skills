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
