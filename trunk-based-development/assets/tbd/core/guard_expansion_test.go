package core

import "testing"

func TestDecideGuardFollowsAReferenceToAVariable(t *testing.T) {
	checkGuardCases(t, []guardCase{
		{`f=--force; r=f; git push origin "x" ${!r}`, DecisionBlock},
		{`f=--force; r=f; g=${!r}; git push origin "x" $g`, DecisionBlock},
		{`set -- x --force; i=2; git push origin "$1" ${!i}`, DecisionBlock},
		{`f=--force; declare -n r=f; git push origin "x" $r`, DecisionBlock},
		{`f=x; declare -n r=f; r=--force; git push origin "x" $f`, DecisionBlock},
		{`declare -n r=f; f=--force; git push origin "x" $r`, DecisionBlock},
		{`typeset -n r=f; f=--force; git push origin "x" $r`, DecisionBlock},
		{`g() { local -n out=$1; out=--force; }; g f; git push origin "x" $f`, DecisionBlock},
		{`g() { local -n out=$1; out+=(--force); }; a=(origin x); g a; git push "${a[@]}"`, DecisionBlock},
		{`f=x; n=f; declare -n "r=$n"; r=--force; git push origin "x" $f`, DecisionBlock},
		{`declare -n r; r=f; f=--force; git push origin "x" $r`, DecisionBlock},
		{`D=.githooks; r=D; rm "${!r}/pre-push"`, DecisionAsk},
		{`declare -n D=E; E=.githooks; rm "$D/pre-push"`, DecisionAsk},

		{`f=--force; r=g; g=main; git push origin ${!r}`, DecisionAllow},
		{`f=--force; declare -n r=g; g=main; git push origin $r`, DecisionAllow},
		{`f=--force; export -n f; git push origin main`, DecisionAllow},
	})
}

func TestDecideGuardFollowsANameThatIsComputed(t *testing.T) {
	checkGuardCases(t, []guardCase{
		{`n=f; declare "$n=--force"; git push origin "x" $f`, DecisionBlock},
		{`e=--force; export "f=$e"; git push origin "x" $f`, DecisionBlock},
		{`n=f; printf -v "$n" %s --force; git push origin "x" $f`, DecisionBlock},
		{`n=f; read -r "$n" <<< --force; git push origin "x" $f`, DecisionBlock},
		{`n=f; eval "$n=--force"; git push origin "x" $f`, DecisionBlock},
		{`n=D; declare "$n=.githooks"; rm "$D/pre-push"`, DecisionAsk},

		{`n=f; declare "$n=main"; git push origin "$f"`, DecisionAllow},
	})
}
