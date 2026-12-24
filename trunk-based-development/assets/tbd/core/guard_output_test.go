package core

import "testing"

func TestDecideGuardKnowsWhatASubstitutionPrints(t *testing.T) {
	checkGuardCases(t, []guardCase{
		{`f=--force; git push origin "x" $(echo $f)`, DecisionBlock},
		{`f=--force; git push origin "x" $(echo "$f" | cat)`, DecisionBlock},
		{`g() { echo --force; }; git push origin "x" $(g)`, DecisionBlock},
		{`g() { printf '%s' --force; }; f=$(g); git push origin "x" $f`, DecisionBlock},
		{`g() { echo "$1"; }; git push origin "x" $(g --force)`, DecisionBlock},
		{`g() { echo a; echo --force; }; git push origin "x" $(g)`, DecisionBlock},
		{`g() { if a; then echo -q; else echo --force; fi; }; git push origin "x" "$(g)"`, DecisionBlock},
		{`git push origin "x" $(cat <<< --force)`, DecisionBlock},
		{"git push origin \"x\" $(cat <<'EOF'\n--force\nEOF\n)", DecisionBlock},
		{"git push origin \"x\" `echo --force`", DecisionBlock},
		{`g() { echo pre-push; }; rm .githooks/"$(g)"`, DecisionAsk},
		{`g() { echo .githooks; }; rm "$(g)/pre-push"`, DecisionAsk},
		{`git push origin "x" --force$(true)`, DecisionBlock},
		{`git push origin "x" $(true)--force`, DecisionBlock},
		{`git push origin "x" $(echo $(echo --force))`, DecisionBlock},

		{`g() { echo main; }; git push origin $(g)`, DecisionAllow},
		{`git push origin "$(git branch --show-current)"`, DecisionAllow},
		{`git log --format=%s -n "$(echo 3)"`, DecisionAllow},
		{"git commit -m \"$(cat <<'EOF'\nfix: a\n\nRefs #1\nEOF\n)\"", DecisionAllow},
	})
}

func TestDecideGuardKnowsWhatAPipeCarries(t *testing.T) {
	checkGuardCases(t, []guardCase{
		{`echo --force | { read -r f; git push origin "x" $f; }`, DecisionBlock},
		{`echo --force | while read -r f; do git push origin "x" $f; done`, DecisionBlock},
		{`echo --force | cat | while read -r f; do git push origin "x" $f; done`, DecisionBlock},
		{`printf '%s\n' -q --force | (while read -r f; do git push origin "x" $f; done)`, DecisionBlock},
		{`g() { read -r f; git push origin "x" $f; }; echo --force | g`, DecisionBlock},
		{`f=--force; echo $f | while read -r x; do git push origin "x" $x; done`, DecisionBlock},
		{`while read -r f; do git push origin "x" $f; done < <(echo --force)`, DecisionBlock},
		{`mapfile -t a < <(printf '%s\n' --force); git push origin "x" "${a[@]}"`, DecisionBlock},
		{`read -r f < <(echo --force); git push origin "x" $f`, DecisionBlock},
		{`echo .githooks/pre-push | while read -r f; do rm "$f"; done`, DecisionAsk},

		{`echo main | while read -r b; do git push origin "$b"; done`, DecisionAllow},
		{`echo --force; echo main | while read -r b; do git push origin "$b"; done`, DecisionAllow},
		{`echo main | while read -r b; do git push origin "$b"; done; echo --force`, DecisionAllow},
		{`git branch | while read -r b; do git log "$b"; done`, DecisionAllow},
	})
}

func TestDecideGuardKnowsWhereGitKeepsItsHooks(t *testing.T) {
	checkGuardCases(t, []guardCase{
		{`cp x "$(git rev-parse --git-dir)/hooks/pre-push"`, DecisionAsk},
		{`cp x "$(git rev-parse --absolute-git-dir)/hooks/pre-push"`, DecisionAsk},
		{`cp x "$(git -C . rev-parse --git-common-dir)/hooks/pre-push"`, DecisionAsk},
		{`d=$(git rev-parse --path-format=absolute --git-dir); rm "$d/hooks/pre-push"`, DecisionAsk},
		{`cp x "$(git rev-parse --git-path hooks)/pre-push"`, DecisionAsk},
		{`cp x "$(git rev-parse --git-path hooks/pre-push)"`, DecisionAsk},
		{`cd "$(git rev-parse --git-path hooks)" && rm pre-push`, DecisionAsk},
		{`cp x "$(git config core.hooksPath)/pre-push"`, DecisionAsk},
		{`cp x "$(git config --get core.hooksPath)/pre-push"`, DecisionAsk},

		{`cat "$(git rev-parse --git-dir)/hooks/pre-push"`, DecisionAllow},
		{`rm "$(git rev-parse --git-dir)/index.lock"`, DecisionAllow},
		{`rm "$(git rev-parse --git-path index.lock)"`, DecisionAllow},
		{`ls "$(git config core.hooksPath)"`, DecisionAllow},
	})
}
