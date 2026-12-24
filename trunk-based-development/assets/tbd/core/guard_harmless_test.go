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
