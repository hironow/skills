package core

import "testing"

func TestDecideGuardAsksBeforeFindChangesAnyFileOfAGuardRail(t *testing.T) {
	checkGuardCases(t, []guardCase{
		{`find .claude -name '*.md' -delete`, DecisionAsk},
		{`find .github/workflows -name 'ci*' -delete`, DecisionAsk},
		{`find .githooks -name pre-commit -delete`, DecisionAsk},
		{`find .githooks -type f ! -name pre-push ! -name commit-msg -delete`, DecisionAsk},
		{`find .tbd/bin -type f ! -name tbd -delete`, DecisionAsk},
		{`cd .github/workflows && find . -name 'ci*' -delete`, DecisionAsk},
		{`D=.githooks; find $D -name pre-commit -delete`, DecisionAsk},
		{`find .claude -name '*.md' -exec python3 fix.py {} +`, DecisionAsk},
		{`find .claude -name '*.md' -exec rm {} +`, DecisionAsk},
		{`find .claude -name '*.md' | xargs rm`, DecisionAsk},
		{`fd ci .github/workflows -x rm`, DecisionAsk},
		{`find .github -name 'ci*' -delete`, DecisionAsk},
		{`find . -name pre-commit -delete`, DecisionAsk},
		{`find .claude/skills -path '*/old/*' -delete`, DecisionAsk},
		{`git ls-files '.github/workflows/ci*' | xargs rm`, DecisionAsk},
		{`cd .githooks && git ls-files | xargs rm`, DecisionAsk},

		{`find .claude -name '*.md' -exec cat {} +`, DecisionAllow},
		{`find .github/workflows -name 'ci*'`, DecisionAllow},
		{`find . -name '*.orig' -delete`, DecisionAllow},
		{`find docs -name '*.md' -delete`, DecisionAllow},
		{`find . -name node_modules -prune -exec rm -rf {} +`, DecisionAllow},
		{`git ls-files '.github/workflows/ci*' | xargs cat`, DecisionAllow},
		{`find . -path ./.claude -prune -o -name '*.tmp' -delete`, DecisionAllow},
		{`fd ci .github/workflows -x cat`, DecisionAllow},
	})
}
