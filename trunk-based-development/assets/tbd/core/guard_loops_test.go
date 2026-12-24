package core

import "testing"

func TestDecideGuardKnowsWhenAVariableGetsItsValue(t *testing.T) {
	checkGuardCases(t, []guardCase{
		{`i=0; while [ $i -lt 3 ]; do echo $i; i=$((i+1)); done; ls .githooks`, DecisionAllow},
		{`x=none; echo "$x"; x=$(wc -l < .tbd/config.yaml); echo "$x"`, DecisionAllow},
		{`st=0; echo "$st"; go test ./... || st=$?; echo "$st"; ls .githooks`, DecisionAllow},
		{`W=../wt; git -C "$W" status; source .venv/bin/activate; pytest; cat .githooks/pre-push`, DecisionAllow},
		{`T=/tmp/x; rm -rf "$T"; T=$(mktemp -d); cat .githooks/pre-push`, DecisionAllow},
		{`F=/tmp/x; i=0; while :; do echo $i >> "$F"; i=$((i+1)); done; ls .githooks`, DecisionAllow},
		{`i=0; while [ $i -lt 3 ]; do i=$((i+1)); done; git commit -m "why git merge is refused"`, DecisionAllow},

		{`cd .githooks; x=/tmp; while :; do rm "$x/pre-push"; x=$(cat z); done`, DecisionAsk},
		{`cd .githooks; x=/tmp; while :; do rm "$x/pre-push"; read -r x; done`, DecisionAsk},
		{`cd .githooks; x=/tmp; while :; do rm "$x/pre-push"; . ./env; done`, DecisionAsk},
		{`cd .githooks; a=/tmp; while :; do rm "$a/pre-push"; a=$b; b=$c; c=$d; d=$e; e=$(cat z); done`, DecisionAsk},
		{`cd .githooks; a=/tmp; while :; do rm "$a/x"; a=${b}/; b=${c}/; c=${d}/; d=${e}/; e=$(cat z); done`, DecisionAsk},
		{`cd .githooks; x=/tmp; for i in 1 2; do for j in 1 2; do rm "$x/pre-push"; done; x=$(cat z); done`, DecisionAsk},
		{`cd .githooks; f() { rm "$x/pre-push"; }; x=/tmp; f; x=$(cat z); f`, DecisionAsk},
		{`cd .githooks; f() { rm "$x/pre-push"; x=$(cat z); [ -f y ] && f; }; x=/tmp; f`, DecisionAsk},
		{`cd .githooks; x=/tmp; trap 'rm "$x/pre-push"' EXIT; x=$(cat z)`, DecisionAsk},
		{`x=ls; while :; do y=$(echo "$x"); rm $y; x=$(cat z); done; ls .githooks`, DecisionAsk},
		{`x=a; while :; do echo "$x" | xargs rm; x=$(cat z); done; ls .githooks`, DecisionAsk},
		{`x=a; while :; do eval "$x"; x=$(cat z); done; ls .githooks`, DecisionAsk},
	})
}
