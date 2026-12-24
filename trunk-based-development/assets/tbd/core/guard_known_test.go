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
