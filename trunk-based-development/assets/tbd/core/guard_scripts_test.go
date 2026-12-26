package core

import "testing"

func TestDecideGuardJudgesTheReadablePartsOfAScript(t *testing.T) {
	checkGuardCases(t, []guardCase{
		{"rm -r .g*\nfi", DecisionAsk},
		{"rm $(find . -type f)\necho \"a", DecisionAsk},
		{"rm -r .g*; echo $((cd docs; ls))", DecisionAsk},
		{"if a; then\n  b\nfi\nrm -r .g*\nif c; then\n  d\n", DecisionAsk},
		{"cd .github\nrm -r w*\n)", DecisionAsk},
		{"print ${(f)x}\nrm -r .g*", DecisionAsk},
		{"x=(*(N))\nfor f in ${(k)x}; do\n  print $f\ndone\nrm -r .g*", DecisionAsk},
		{"bash -c 'rm -r .g*\nfi'", DecisionAsk},
		{"if rm -r .g*; then", DecisionAsk},

		{"rm -r docs\nfi", DecisionAllow},
		{"fi", DecisionAllow},
		{"print ${(f)x}\nrm -r docs", DecisionAllow},
		{"if rm -r docs; then", DecisionAllow},

		{")\ngh pr new --fill", DecisionBlock},
		{")\n)\ngh pr new --fill", DecisionBlock},
		{`gh pr new --fill; echo ${(k)x}`, DecisionBlock},
		{"x=push; git $x -f # a\nls )", DecisionBlock},
	})
}

func TestDecideGuardReadsAScriptThatTheCommandWrites(t *testing.T) {
	checkGuardCases(t, []guardCase{
		{`printf '%s\n' 'git push origin "x" --force' > /tmp/a.sh; bash /tmp/a.sh`, DecisionBlock},
		{`echo 'git push origin "x" --force' > /tmp/a.sh && sh /tmp/a.sh`, DecisionBlock},
		{`echo 'git push origin "x" --force' > /tmp/a.sh; bash -eu /tmp/a.sh`, DecisionBlock},
		{`echo 'git push origin "x" --force' > /tmp/a.sh; bash < /tmp/a.sh`, DecisionBlock},
		{`echo 'git push origin "x" --force' > /tmp/a.sh; cat /tmp/a.sh | bash`, DecisionBlock},
		{`echo 'git push origin "x" --force' > /tmp/a.sh; eval "$(cat /tmp/a.sh)"`, DecisionBlock},
		{`echo 'git push origin "x" --force' > /tmp/a.sh; chmod +x /tmp/a.sh; /tmp/a.sh`, DecisionBlock},
		{`echo 'git push origin "x" --force' > a.sh; chmod +x a.sh; ./a.sh`, DecisionBlock},
		{`cd /tmp; echo 'git push origin "x" --force' > a.sh; cd /repo; bash ../tmp/a.sh`, DecisionBlock},
		{`echo 'git push origin "x" --force' | tee /tmp/a.sh; . /tmp/a.sh`, DecisionBlock},
		{`echo 'rm .githooks/x' > a.sh; echo ls | tee -a a.sh; bash a.sh`, DecisionAsk},
		{`echo 'rm .githooks/x' > a.sh; echo ls | tee --append a.sh; bash a.sh`, DecisionAsk},
		{`echo 'git push origin "x" --force' > /tmp/a.sh; cp /tmp/a.sh /tmp/b.sh; source /tmp/b.sh`, DecisionBlock},
		{`echo 'git push origin "x" --force' > /tmp/a.sh; mv /tmp/a.sh /tmp/b; bash /tmp/b/a.sh`, DecisionBlock},
		{`echo 'git push origin "x" $1' > /tmp/a.sh; bash /tmp/a.sh --force`, DecisionBlock},
		{`echo 'git push origin "x" "$@"' > /tmp/a.sh; /tmp/a.sh --force`, DecisionBlock},
		{`echo 'f=--force' > /tmp/env; . /tmp/env; git push origin "x" $f`, DecisionBlock},
		{`echo --force > /tmp/f; git push origin "x" $(cat /tmp/f)`, DecisionBlock},
		{`echo --force > /tmp/f; git push origin "x" $(< /tmp/f)`, DecisionBlock},
		{`echo --force > /tmp/f; read -r f < /tmp/f; git push origin "x" $f`, DecisionBlock},
		{`echo --force > /tmp/f; while read -r f; do git push origin "x" $f; done < /tmp/f`, DecisionBlock},
		{`echo --force > /tmp/f; xargs git push origin "x" < /tmp/f`, DecisionBlock},
		{`echo --force > /tmp/f; xargs -a /tmp/f git push origin "x"`, DecisionBlock},
		{`echo 'git push origin' > /tmp/a.sh; echo '"x" --force' >> /tmp/a.sh; bash /tmp/a.sh`, DecisionAllow},
		{`printf 'git push origin "x" ' > /tmp/a.sh; echo --force >> /tmp/a.sh; bash /tmp/a.sh`, DecisionBlock},
		{`{ echo set -e; echo 'git push origin "x" --force'; } > /tmp/a.sh; bash /tmp/a.sh`, DecisionBlock},
		{`f() { echo 'git push origin "x" --force'; }; f > /tmp/a.sh; bash /tmp/a.sh`, DecisionBlock},
		{`S=$(mktemp); echo 'git push origin "x" --force' > "$S"; bash "$S"`, DecisionBlock},
		{`echo 'git push origin "x" --force' > "$S/a.sh"; bash "$S/a.sh"`, DecisionBlock},
		{`echo 'rm .githooks/pre-push' > /tmp/a.sh; bash /tmp/a.sh`, DecisionAsk},
		{`echo 'rm "$1"' > /tmp/a.sh; bash /tmp/a.sh .githooks/pre-push`, DecisionAsk},
		{`set -- --force; echo 'git push origin x $1' > /tmp/a.sh; source /tmp/a.sh $D`, DecisionBlock},
		{`set -- --force; echo 'git push origin x $1' > /tmp/a.sh; source /tmp/a.sh a`, DecisionAllow},
		{"cat > /tmp/a.sh <<'EOF'\ngit push origin \"x\" \\\n  --force\nEOF\nbash /tmp/a.sh", DecisionBlock},
		{"cat > /tmp/a.sh <<EOF\nf=--force\ngit push origin \"x\" \\$f\nEOF\ntimeout 5 bash /tmp/a.sh", DecisionBlock},
		{"F=--force; cat > /tmp/f <<EOF\n$F\nEOF\ngit push origin \"x\" $(cat /tmp/f)", DecisionBlock},
		{"for F in -q --force; do cat > /tmp/$F <<EOF\n${F}\nEOF\ndone; git push origin \"x\" $(cat /tmp/--force)", DecisionBlock},
		{"cat <<'EOF' | tee /tmp/a.sh > /dev/null\ngit push origin \"x\" --force\nEOF\nbash /tmp/a.sh", DecisionBlock},

		{`echo 'git push origin main' > /tmp/a.sh; bash /tmp/a.sh`, DecisionAllow},
		{`echo 'ls .githooks' > /tmp/a.sh; bash /tmp/a.sh > /tmp/a.log`, DecisionAllow},
		{`echo 'rm "$1"' > /tmp/a.sh; bash /tmp/a.sh /tmp/x`, DecisionAllow},
		{`echo a > /tmp/a.md; cat /tmp/a.md`, DecisionAllow},
		{`echo x > /tmp/f; f=$(cat /tmp/f); git push origin "$f"`, DecisionAllow},
		{`echo 'bash /tmp/a.sh' > /tmp/a.sh; bash /tmp/a.sh`, DecisionAllow},

		{"cat > a <<'E'\n#!/bin/sh\nrm .githook[s]/pre-push\nE\n./a", DecisionAsk},
		{"cat > a <<'E'\n#!/usr/bin/python3\nrm .githook[s]/pre-push\nE\n./a", DecisionAllow},
		{"x=$(cat f); y=.githooks; cat > a.sh <<E\n$x b\nE\nsh a.sh", DecisionAsk},
	})
}
