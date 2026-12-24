package core

import "testing"

func TestDecideGuardKnowsTheVariablesOfTheEnvironment(t *testing.T) {
	checkGuardCases(t, []guardCase{
		{`cat .tbd/config.yaml > "$HOME/config.bak"`, DecisionAllow},
		{`cat > $TEMP/x.py < a; ls .githooks`, DecisionAllow},
		{`cp a "${TMPDIR}/b"; ls .githooks`, DecisionAllow},
		{`echo "x=1" >> "$GITHUB_OUTPUT"; cat .tbd/config.yaml`, DecisionAllow},
		{`echo "$(cat .githooks/pre-push | wc -l) lines" >> "$GITHUB_STEP_SUMMARY"`, DecisionAllow},
		{`cp docs/a.md "$PWD/docs/b.md"; ls .githooks`, DecisionAllow},
		{`cd docs && rm "$PWD/a.md"; ls ../.githooks`, DecisionAllow},
		{`cd docs; cd "$OLDPWD"; rm a.md; ls .githooks`, DecisionAllow},
		{`bash -c 'echo x > "$HOME/a"'; ls .githooks`, DecisionAllow},
		{`BUILD=build; rm -rf "${BUILD:?}"/*; ls .githooks`, DecisionAllow},
		{`BUILD=build; rm -rf "${BUILD:?missing}/x"; ls .githooks`, DecisionAllow},

		{`cp x "$HOME/repo/.githooks/pre-push"`, DecisionAsk},
		{`HOME=.githooks; rm "$HOME/pre-push"`, DecisionAsk},
		{`[ -d x ] && TEMP=.githooks; rm "$TEMP/pre-push"`, DecisionAsk},
		{`cd .githooks; cd "$TMPDIR"; rm pre-push`, DecisionAsk},
		{`cd .githooks; rm "$TMPDIR/x" "${TMPDIR}pre-push"`, DecisionAsk},
		{`read -r TEMP < f; rm "$TEMP/x"; ls .githooks`, DecisionAsk},
		{`cd .githooks && rm "$PWD/pre-push"`, DecisionAsk},
		{`cd .githooks; cd /tmp; rm "$OLDPWD/pre-push"`, DecisionAsk},
		{`cd "$x"; rm "$PWD/a"; ls .githooks`, DecisionAsk},
		{`PWD=$x; rm "$PWD/a"; ls .githooks`, DecisionAsk},
		{`rm -rf "${BUILD:?}"/*; ls .githooks`, DecisionAsk},
		{`BUILD=.githooks; rm -rf "${BUILD:?}"/*`, DecisionAsk},
	})
}

func TestDecideGuardKnowsWhatACommandPrints(t *testing.T) {
	checkGuardCases(t, []guardCase{
		{`cd "$(git rev-parse --show-toplevel)" && rm -rf dist && ls .githooks`, DecisionAllow},
		{`ROOT=$(git rev-parse --show-toplevel); rm -rf "$ROOT/dist"; ls "$ROOT/.githooks"`, DecisionAllow},
		{`R=$(git rev-parse --show-toplevel 2>/dev/null || pwd); cd "$R"; echo a > docs/b.md; cat .tbd/config.yaml`, DecisionAllow},
		{`W=$(pwd); cp docs/a.md "$W/docs/b.md"; ls .githooks`, DecisionAllow},
		{`W=$(cd docs && pwd); rm "$W/b.md"; ls .githooks`, DecisionAllow},
		{`F=docs/a.md; cp "$F" "$(dirname "$F")/b.md"; ls .githooks`, DecisionAllow},
		{`F=docs/a.md; cp "$F" "/tmp/$(basename "$F" .md).txt"; ls .githooks`, DecisionAllow},
		{`f=/tmp/$(basename .githooks/pre-push); cp .githooks/pre-push "$f"`, DecisionAllow},
		{`out="docs/report-$(date +%F).md"; { echo "# hooks"; ls .githooks; } > "$out"`, DecisionAllow},
		{`cat > "$(cygpath -u "$TEMP")/x.py" < a; ls .githooks`, DecisionAllow},
		{`f=$(echo docs/a.md); rm "$f"; ls .githooks`, DecisionAllow},
		{`f=$(printf '%s/%s' docs a.md); rm "$f"; ls .githooks`, DecisionAllow},

		{`cd "$(git rev-parse --show-toplevel)/.githooks" && rm pre-push`, DecisionAsk},
		{`rm "$(pwd)/.githooks/pre-push"`, DecisionAsk},
		{`F=.githooks/pre-push; rm "$(dirname "$F")/commit-msg"`, DecisionAsk},
		{`cd .githooks; rm "$(basename a/pre-push)"`, DecisionAsk},
		{`rm "$(date +.githooks/pre-push)"`, DecisionAsk},
		{`rm "$(cygpath -u .githooks/pre-push)"`, DecisionAsk},
		{`rm "$(dirname "$x")/a"; ls .githooks`, DecisionAsk},
		{`rm "$(cat a)"; ls .githooks`, DecisionAsk},
		{`rm "$(echo 'a\x2fb')"; ls .githooks`, DecisionAsk},
		{`rm "$(printf '%b' 'a\x2fb')"; ls .githooks`, DecisionAsk},
		{`rm "$(printf '%.3s' abcdef)"; ls .githooks`, DecisionAsk},
		{`export TZ=x; rm "$(date +%Z)"; ls .githooks`, DecisionAsk},
		{`export GIT_WORK_TREE=x; rm "$(git rev-parse --show-toplevel)/a"; ls .githooks`, DecisionAsk},
		{`rm "$(realpath a)"; ls .githooks`, DecisionAsk},
		{`rm "$(echo a; cat b)"; ls .githooks`, DecisionAsk},
		{`rm "$(echo a | tr a b)"; ls .githooks`, DecisionAsk},
		{`rm "$(x=$(cat b); echo "$x")"; ls .githooks`, DecisionAsk},
		{`pwd() { cat a; }; rm "$(pwd)/b"; ls .githooks`, DecisionAsk},
		{`rm "$(echo -e 'a\x2fb' "$x")"; ls .githooks`, DecisionAsk},
	})
}

func TestDecideGuardKnowsThatACalculationGivesANumber(t *testing.T) {
	checkGuardCases(t, []guardCase{
		{`i=0; for c in a b; do i=$((i+1)); echo "$c" > "../review/$i.diff"; done; ls .githooks`, DecisionAllow},
		{`rm "a$((1+2))" "b$#" "c$?" "d$$" "e${#x}"; ls .githooks`, DecisionAllow},

		{`rm "a$(($(rm .githooks/pre-push; echo 1)+1))"`, DecisionAsk},
		{`rm ".githooks/$((1+2))"`, DecisionAsk},
		{`set -- a b --force; shift $((1+1)); git push origin "x" $1`, DecisionBlock},
		{`n=$((1+1)); set -- a b --force; shift $n; git push origin "x" $1`, DecisionBlock},
		{`n=$((1+1)); ((x=n)); rm "$x$y"; ls .githooks`, DecisionAsk},
		{`f=--force; g=${f:$((0))}; git push origin "x" $g`, DecisionBlock},
		{`f=--force; n=$((0)); git push origin "x" ${f:n}`, DecisionBlock},
		{`f=.githooks; n=$((0)); rm "${f:$n}/pre-push"`, DecisionAsk},
		{`f=.githoo; n=$((9)); rm "${f%$n}ks/pre-push"`, DecisionAsk},
		{`set -- a --force; git push origin "x" "${@:$#}"`, DecisionBlock},
	})
}
