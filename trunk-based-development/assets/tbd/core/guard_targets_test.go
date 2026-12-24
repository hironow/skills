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

func TestDecideGuardKnowsWhereAnArchiveGoes(t *testing.T) {
	checkGuardCases(t, []guardCase{
		{`tar -xOf /tmp/h.tgz .githooks/pre-push | diff - .githooks/pre-push`, DecisionAllow},
		{`tar xf /tmp/h.tgz --to-stdout .githooks/pre-push`, DecisionAllow},
		{`tar xzf .githooks/old.tgz -C /tmp/out docs`, DecisionAllow},
		{`tar -x -T .githooks/list -f a.tgz -C /tmp/out`, DecisionAllow},
		{`unzip .githooks/old.zip docs/a.md -d /tmp/out`, DecisionAllow},
		{`unzip a.zip -x '.githooks/*' -d docs`, DecisionAllow},

		{`tar xzf a.tgz .githooks/pre-push`, DecisionAsk},
		{`tar -xfOld.tar .githooks/pre-push`, DecisionAsk},
		{`tar xzf a.tgz -C .github workflows/ci.yaml`, DecisionAsk},
		{`tar xzf a.tgz -C .tbd bin/tbd`, DecisionAsk},
		{`cd .githooks && tar xzf ../a.tgz`, DecisionAsk},
		{`unzip a.zip '.githooks/*'`, DecisionAsk},
		{`unzip a.zip bin/tbd -d .tbd`, DecisionAsk},
		{`7z x a.7z .githooks/pre-push`, DecisionAsk},
		{`7z x a.7z bin/tbd -o.tbd`, DecisionAsk},
	})
}
