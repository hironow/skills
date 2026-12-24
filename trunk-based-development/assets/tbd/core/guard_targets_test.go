package core

import "testing"

func TestDecideGuardKnowsWhatAPatternInAVariableNames(t *testing.T) {
	checkGuardCases(t, []guardCase{
		{`for f in src/*.go; do gofmt -w "$f"; done; cat .tbd/config.yaml`, DecisionAllow},
		{`for f in docs/*.md; do prettier --write "$f"; done; ls .githooks`, DecisionAllow},
		{`for f in docs/*.md; do sed -i 's/a/b/' "$f"; done; ls .githooks`, DecisionAllow},
		{`D=src; for f in $D/*.go; do mv "$f" "$f.bak"; done; ls .githooks`, DecisionAllow},

		{`for f in .gith*/*; do sed -i 's/a/b/' "$f"; done`, DecisionAsk},
		{`for f in .g*; do rm -r "$f"; done`, DecisionAsk},
		{`shopt -s dotglob; for f in *; do rm -r "$f"; done`, DecisionAsk},
		{`for f in $x/*; do sed -i 's/a/b/' "$f"; done; ls .githooks`, DecisionAsk},
		{`for d in .gith*; do cd "$d"; rm pre-push; done`, DecisionAsk},
		{`for f in $(cat x) *.go; do rm "$f"; done; ls .githooks`, DecisionAsk},
	})
}
