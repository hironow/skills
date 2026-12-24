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

func TestDecideGuardKnowsAListOfFiles(t *testing.T) {
	checkGuardCases(t, []guardCase{
		{`git ls-files '*.go' | xargs gofmt -w; cat .githooks/pre-push`, DecisionAllow},
		{`gofmt -w $(git ls-files '*.go') && cat .githooks/pre-push`, DecisionAllow},
		{`files=$(git ls-files '*.go'); gofmt -w $files; cat .githooks/pre-push`, DecisionAllow},
		{`for f in $(git ls-files 'docs/*.md'); do sed -i s/a/b/ "$f"; done; ls .githooks`, DecisionAllow},
		{`git ls-files '*.md' | while read -r f; do sed -i s/a/b/ "$f"; done; ls .githooks`, DecisionAllow},
		{`git ls-files -z '*.md' | while IFS= read -r -d '' f; do rm "$f"; done; ls .githooks`, DecisionAllow},
		{`rg -l old src docs | xargs sed -i s/a/b/; cat .githooks/pre-push`, DecisionAllow},
		{`grep -rl old src | sort -u | head -n 5 | xargs sed -i s/a/b/; cat .githooks/pre-push`, DecisionAllow},
		{`find . -name '*.go' | xargs gofmt -w; ls .githooks`, DecisionAllow},
		{`find docs -name '*.md' -print0 | xargs -0 rm; ls .githooks`, DecisionAllow},
		{`fd -e go | xargs gofmt -w; ls .githooks`, DecisionAllow},
		{`git grep -l old -- '*.go' | grep -v _test | xargs sed -i s/a/b/; ls .githooks`, DecisionAllow},
		{`gofmt -w $(git diff --name-only -- '*.go'); ls .githooks`, DecisionAllow},
		{`git ls-files .githooks | xargs -I{} cp {} /tmp/copy/`, DecisionAllow},

		{`git ls-files | xargs sed -i s/a/b/; ls .githooks`, DecisionAsk},
		{`git ls-files | while read -r f; do rm "$f"; done`, DecisionAsk},
		{`git ls-files '*.md' | while read -r f; do rm ".githooks/$f"; done`, DecisionAsk},
		{`IFS=: ; git ls-files '*.md' | while read -r f; do rm "$f"; done; ls .githooks`, DecisionAsk},
		{`git ls-files '*.md' | while read -r f g; do rm "$f"; done; ls .githooks`, DecisionAsk},
		{`git ls-files '*.md' | (cd .githooks && xargs rm)`, DecisionAsk},
		{`git ls-files '*.md' | (cd .githooks; while read -r f; do rm "$f"; done)`, DecisionAsk},
		{`git ls-files '*.md' | (cd "$D" && xargs rm); ls .githooks`, DecisionAsk},
		{`git ls-files '*.md' | { exec < list; xargs rm; }; ls .githooks`, DecisionAsk},
		{`git ls-files '*.md' | while read -r -d e f; do rm "$f"; done; ls .githooks`, DecisionAsk},
		{`git ls-files '*.md' | while read -rn 9 f; do rm "$f"; done; ls .githooks`, DecisionAsk},
		{`sort() { cat list; }; git ls-files '*.md' | sort | xargs rm; ls .githooks`, DecisionAsk},
		{`git ls-files '*.md' | grep -n a | xargs rm; ls .githooks`, DecisionAsk},
		{`git ls-files '*.md' | head -c 9 | xargs rm; ls .githooks`, DecisionAsk},
		{`git ls-files '*.md' | uniq -c | xargs rm; ls .githooks`, DecisionAsk},
		{`find -files0-from list | xargs rm; ls .githooks`, DecisionAsk},
		{`git ls-files '*.md' | while read -r f; do read -r f < x; rm "$f"; done; ls .githooks`, DecisionAsk},
		{`cat list | xargs rm; ls .githooks`, DecisionAsk},
		{`cat list | sort | xargs rm; ls .githooks`, DecisionAsk},
		{`git ls-files '*.md' | xargs rm < list; ls .githooks`, DecisionAsk},
		{`git ls-files '*.md' | xargs -a list rm; ls .githooks`, DecisionAsk},
		{`git ls-files '*.md' | sed 's/x/y/' | xargs rm; ls .githooks`, DecisionAsk},
		{`git ls-files '*.md' | sort - list | xargs rm; ls .githooks`, DecisionAsk},
		{`git ls-files '*.md' | grep -o 'h.*' | xargs rm; ls .githooks`, DecisionAsk},
		{`{ git ls-files '*.md'; cat list; } | xargs rm; ls .githooks`, DecisionAsk},
		{`{ sort; git ls-files '*.md' | sort; } | xargs rm; ls .githooks`, DecisionAsk},
		{`git ls-files '*.md' | sort; cat list | xargs rm; ls .githooks`, DecisionAsk},
		{`git ls-files $x | xargs rm; ls .githooks`, DecisionAsk},
		{`git ls-files --others | xargs rm; ls .githooks`, DecisionAsk},
		{`git diff --name-only | xargs rm; ls .githooks`, DecisionAsk},
		{`git diff --name-only -- . | xargs rm`, DecisionAsk},
		{`find "$D" -name '*.go' | xargs rm; ls .githooks`, DecisionAsk},
		{`find . -name '*.go' -printf '%f' | xargs rm; ls .githooks`, DecisionAsk},
		{`rg old src | xargs rm; ls .githooks`, DecisionAsk},
		{`git() { cat list; }; git ls-files '*.md' | xargs rm; ls .githooks`, DecisionAsk},
		{`git ls-files '*.md' | xargs sh -c 'rm "$x"'; ls .githooks`, DecisionAsk},
		{`git ls-files '*.md' | xargs git checkout HEAD~1 --; ls .githooks`, DecisionAsk},
	})
}

func TestDecideGuardKnowsTheVariablesOfAProcess(t *testing.T) {
	checkGuardCases(t, []guardCase{
		{`bash -c 'D=build; echo x > "$D/a"'; ls .githooks`, DecisionAllow},
		{`bash -c 'for f in a b; do echo x > "$f"; done'; ls .githooks`, DecisionAllow},
		{`bash -c '[ -d x ] && { D=build; echo x > "$D/a"; }'; ls .githooks`, DecisionAllow},
		{"cat > x.sh <<'EOF'\nD=/tmp/x\necho a > \"$D/a\"\nrm \"$D/a\"\nEOF\nbash x.sh; ls .githooks", DecisionAllow},

		{`bash -c 'D=.githooks; echo x > "$D/pre-push"'`, DecisionAsk},
		{`D=build; bash -c 'echo x > "$D/a"'; ls .githooks`, DecisionAsk},
		{`D=$x; bash -c '[ -d x ] && D=build; rm "$D/a"'; ls .githooks`, DecisionAsk},
		{`D=a; bash -c '[ -d x ] && D=build; echo x > "$D/a"'; ls .githooks`, DecisionAsk},
		{`bash -c 'D=build; read D < f; echo x > "$D/a"'; ls .githooks`, DecisionAsk},
		{`bash -c 'D=build; . ./env; echo x > "$D/a"'; ls .githooks`, DecisionAsk},
		{`bash -c 'D=build; bash -c "echo x > \"\$D/a\""'; ls .githooks`, DecisionAsk},
		{`bash -c 'D=build'; bash -c 'echo x > "$D/a"'; ls .githooks`, DecisionAsk},
		{`bash -c 'D=build; echo x > "$1"' _ "$x"; ls .githooks`, DecisionAsk},
		{`bash -c 'D=build; D=$x; echo x > "$D/a"'; ls .githooks`, DecisionAsk},
		{`bash -c 'D=build; unset D; echo x > "$D/a"'; ls .githooks`, DecisionAsk},
		{`D=a; bash -c 'f() { D=build; }; f; echo x > "$D/a"'; ls .githooks`, DecisionAsk},
	})
}
