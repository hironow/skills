package core

import (
	"strings"
	"testing"
)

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
		{`d=docs; r=d; rm "${!r}/a"; ls .githooks`, DecisionAllow},
	})
}

func TestDecideGuardFindsAGuardRailThatIsSpelledInAnyCase(t *testing.T) {
	checkGuardCases(t, []guardCase{
		{`declare -l d=.GITHOOKS; rm "$d/pre-push"`, DecisionAsk},
		{`typeset -l d; d=.GITHOOKS; rm "$d/pre-push"`, DecisionAsk},
		{`echo .GITHOOKS/pre-push | tr A-Z a-z | xargs rm`, DecisionAsk},

		{`declare -l d=DOCS; rm "$d/a"`, DecisionAllow},
	})
}

func TestDecideGuardKnowsThatAVariableCanBeEmpty(t *testing.T) {
	checkGuardCases(t, []guardCase{
		{`rm "$x.githooks/pre-push"`, DecisionAsk},
		{`rm "${x}.githooks/pre-push"`, DecisionAsk},
		{`rm "docs/$x/../../$x.githooks/pre-push"`, DecisionAsk},

		{`rm "a$x.githooks/pre-push"`, DecisionAllow},
		{`rm "$x.githooks.md"`, DecisionAllow},
		{`rm -r "$x.git"`, DecisionAllow},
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
		{`D=docs; export {D,E}=.githooks; rm "$D/pre-push"`, DecisionAsk},

		{`n=f; declare "$n=main"; git push origin "$f"`, DecisionAllow},
	})
}

func TestDecideGuardComputesParameterOperations(t *testing.T) {
	checkGuardCases(t, []guardCase{
		{`f=xx--force; git push origin "x" ${f#xx}`, DecisionBlock},
		{`f=a/b/--force; git push origin "x" ${f##*/}`, DecisionBlock},
		{`f=--force.txt; git push origin "x" ${f%.txt}`, DecisionBlock},
		{`f=--force/a/b; git push origin "x" ${f%%/*}`, DecisionBlock},
		{`f=xx--force; git push origin "x" ${f:2}`, DecisionBlock},
		{`f=xx--forcexx; git push origin "x" ${f:2:7}`, DecisionBlock},
		{`f=xx--force; git push origin "x" ${f: -7}`, DecisionBlock},
		{`f=xx--force; git push origin "x" ${f:(-7)}`, DecisionBlock},
		{`f=xx--force; n=2; git push origin "x" ${f:n}`, DecisionBlock},
		{`f=xx--force; n=2; git push origin "x" ${f:$n}`, DecisionBlock},
		{`f=--xforce; git push origin "x" ${f/x/}`, DecisionBlock},
		{`f=__force; git push origin "x" ${f//_/-}`, DecisionBlock},
		{`f=//force; git push origin "x" ${f////-}`, DecisionBlock},
		{`f=xxforce; git push origin "x" ${f/#xx/--}`, DecisionBlock},
		{`f=--forxx; git push origin "x" ${f/%xx/ce}`, DecisionBlock},
		{`f=--FORCE; git push origin "x" ${f,,}`, DecisionBlock},
		{`f=--FORCE; git push origin "x" ${f@L}`, DecisionBlock},
		{`f='\x2d-force'; git push origin "x" ${f@E}`, DecisionBlock},
		{`p=xx; f=xx--force; git push origin "x" ${f#$p}`, DecisionBlock},
		{`f=--xforce; a=x; b=; git push origin "x" ${f/$a/$b}`, DecisionBlock},
		{`a=(xx--force xxy); git push origin "x" "${a[@]#xx}"`, DecisionBlock},
		{`y=--force; git push origin "x" ${f:-$y}`, DecisionBlock},
		{`y=--force; f=x; git push origin "x" ${f:+$y}`, DecisionBlock},
		{`y=--force; : ${f:=$y}; git push origin "x" $f`, DecisionBlock},
		{`git push origin "x" ${f:-$(echo --force)}`, DecisionBlock},
		{`g() { git push "${@:2}"; }; g x origin "x" --force`, DecisionBlock},
		{"f=" + strings.Repeat("x", 2000) + `--force; git push origin "x" ${f##*x}`, DecisionBlock},
		{"f=--force" + strings.Repeat("x", 2000) + `; git push origin "x" ${f%%x*}`, DecisionBlock},
		{`f=--forceaxbx; git push origin "x" ${f%a*x}`, DecisionBlock},
		{`f=axbx--force; git push origin "x" ${f#a*b?}`, DecisionBlock},
		{`f=.githooks/pre-push; rm "${f%/*}/a"`, DecisionAsk},
		{`f=.githooks/pre-push; rm -r ${f%/*}`, DecisionAsk},
		{`f=/tmp/.githooks; rm "${f#/tmp/}/a"`, DecisionAsk},

		{`f=--force; git push origin "x" ${f#--}`, DecisionAllow},
		{`f=--force; git push origin "x" ${f:2}`, DecisionAllow},
		{`f=/tmp/a.txt; rm "${f%.txt}.md"; ls .githooks`, DecisionAllow},
		{`f=/tmp/a.txt; rm "/tmp/${f##*/}"; ls .githooks`, DecisionAllow},
		{`g() { git push "${@:2}"; }; g --force origin main`, DecisionAllow},
		{`f=/tmp/a.txt; rm "${f%$x}"; ls .githooks`, DecisionAsk},
	})
}

func TestDecideGuardCountsCharactersOrBytes(t *testing.T) {
	checkGuardCases(t, []guardCase{
		{`f=あ--force; git push origin "x" ${f:1}`, DecisionBlock},
		{`f=あ--force; git push origin "x" ${f:3}`, DecisionBlock},
		{`f=あ--force; git push origin "x" ${f#?}`, DecisionBlock},
		{`f=あ--force; git push origin "x" ${f#???}`, DecisionBlock},
		{`f=--forceあ; git push origin "x" ${f%?}`, DecisionBlock},
		{`f=--forceあ; git push origin "x" ${f%???}`, DecisionBlock},
		{`f=あ--force; git push origin "x" ${f/?/}`, DecisionBlock},
		{`f=あ--force; git push origin "x" ${f/???/}`, DecisionBlock},
		{`f=.githooks/あ; rm "${f%/?}/pre-push"`, DecisionAsk},

		{`f=あmain; git push origin ${f:1}`, DecisionAllow},
		{`f=/tmp/あ.txt; rm "${f%?????}"; ls .githooks`, DecisionAllow},

		{`x='あ/../.gith'; rm "${x/???????.gith/&ooks/pre-push}"`, DecisionAsk},
	})
}

func TestDecideGuardPutsTheMatchInAReplacement(t *testing.T) {
	checkGuardCases(t, []guardCase{
		{`f=force; git push origin "x" ${f/f/--&}`, DecisionBlock},
		{`f=force; git push origin "x" ${f/#*/--&}`, DecisionBlock},
		{`f=githooks; rm "${f/g/.&}/pre-push"`, DecisionAsk},

		{`f=main; git push origin ${f/m/&}`, DecisionAllow},
	})
}

func TestDecideGuardComputesRareOperations(t *testing.T) {
	checkGuardCases(t, []guardCase{
		{`d=xgithooks; rm "${d//@(x)/.}/pre-push"`, DecisionAsk},
		{`a=(.githooks/pre-push); rm "${a[@]:0}"`, DecisionAsk},
		{`d=.githooks; rm "${d/""/docs}/pre-push"`, DecisionAsk},
		{"set -- a .githooks/pre-push; rm ${*:2}", DecisionAsk},
		{`a=docs/a; rm "${a: +2}"; ls .githooks`, DecisionAsk},
		{`a=docs/a; rm "${a:~-3}"; ls .githooks`, DecisionAsk},
		{`a=docs/a; rm "${a: -(8+8)}"; ls .githooks`, DecisionAsk},

		{`a=(docs/a); rm "${a[@]: -5}"; ls .githooks`, DecisionAllow},
		{`a=; rm "docs/${a^}"`, DecisionAllow},
		{`a=.githooks; rm "${a:0:0}/pre-push"`, DecisionAllow},
		{`set -- docs/a; rm "${@:0}"; ls .githooks`, DecisionAllow},
		{`f() { rm "${@: -2:1}"; }; f push a .githooks/pre-push`, DecisionAllow},
		{`a=docs/a; rm "${a: -2}"; ls .githooks`, DecisionAllow},

		{`x=.githooks.d; rm "${x}/pre-push" "${x%.d}/pre-push"`, DecisionAsk},
		{`x='[a].githooks'; rm "${x#"[a]"}/pre-push"`, DecisionAsk},
		{`x=a.githooks; rm "${x#"[a]"}/pre-push"`, DecisionAllow},
		{"a=" + strings.Repeat("x", 12000) + "; git add ${a//x/y}", DecisionAllow},
	})
}
