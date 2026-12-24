package core

import (
	"strings"
	"testing"
)

func TestDecideGuardExpandsBraces(t *testing.T) {
	checkGuardCases(t, []guardCase{
		{`git push origin "x" --{force,tags}`, DecisionBlock},
		{`git push origin "x" {-q,--force}`, DecisionBlock},
		{`git push origin "x" --f{orce,oo}`, DecisionBlock},
		{`git push origin "x" {--{for,ta}ce,-q}`, DecisionBlock},
		{`f=--force; git push origin "x" {$f,-q}`, DecisionBlock},
		{`{git,push,origin,"x",--force}`, DecisionBlock},
		{`for f in {-q,--force}; do git push origin "x" $f; done`, DecisionBlock},
		{`a=(--{tags,force}); git push origin "x" "${a[@]}"`, DecisionBlock},
		{`git push origin "x" $(echo {-q,--force})`, DecisionBlock},
		{`rm .git{hooks,x}/a`, DecisionAsk},
		{`rm {docs,.githooks}/a`, DecisionAsk},
		{`rm .githooks/pre-{o..q}ush`, DecisionAsk},
		{`cp x .{c..c}laude/settings.json`, DecisionAsk},
		{`mv {/tmp,.githooks}/pre-push`, DecisionAsk},

		{`rm docs/{a,b}.md; ls .githooks`, DecisionAllow},
		{`cp /tmp/{a,b}.md docs/; ls .githooks`, DecisionAllow},
		{`rm /tmp/{1..3}.log; ls .githooks`, DecisionAllow},
		{`for i in {1..100000}; do echo $i; done; git status`, DecisionAllow},
		{`git push origin "--{force,tags}"`, DecisionAllow},
		{`git push origin --\{force,tags\}`, DecisionAllow},
		{`git diff HEAD@{1} -- docs/{a,b}.md`, DecisionAllow},
		{`f=--{force,tags}; echo "$f"`, DecisionAllow},
	})
}

func TestDecideGuardBoundsBraces(t *testing.T) {
	command := `f=--force; git push origin "x" $f ` + strings.Repeat("{a,b}", 40)
	in := GuardInput{GOOS: "linux", ToolName: "Bash", CWD: "/repo", Command: command, Script: ParseBashScript(command)}
	if got := DecideGuard(in).Kind; got != DecisionBlock {
		t.Errorf("DecideGuard = %s, want %s", got, DecisionBlock)
	}
	command = strings.Repeat("{a,b}", 40) + ` git`
	in = GuardInput{GOOS: "linux", ToolName: "Bash", CWD: "/repo", Command: command, Script: ParseBashScript(command)}
	if got := DecideGuard(in).Kind; got != DecisionAsk {
		t.Errorf("DecideGuard = %s, want %s", got, DecisionAsk)
	}
}

func TestDecideGuardReadsEscapesInQuotes(t *testing.T) {
	checkGuardCases(t, []guardCase{
		{`git push origin "x" $'--force'`, DecisionBlock},
		{`git push origin "x" $'\x2d-force'`, DecisionBlock},
		{`git push origin "x" $'\55-force'`, DecisionBlock},
		{`git push origin "x" $'\u002d-force'`, DecisionBlock},
		{`git push origin "x" $'\U0000002d-force'`, DecisionBlock},
		{`git push origin "x" $"--force"`, DecisionBlock},
		{`f=$'\x2d-force'; git push origin "x" $f`, DecisionBlock},
		{`$'\x67it' push origin "x" $'\x2d-force'`, DecisionBlock},
		{`bash -c $'git push origin "x" \\\n --force'`, DecisionBlock},
		{`rm $'.\x67ithooks/pre-push'`, DecisionAsk},
		{`printf 'git push origin "x" \u002d-force' | sh`, DecisionBlock},

		{`git push origin '\x2d-force'`, DecisionAllow},
		{`git commit -m $'it\'s done\n\nRefs #1'`, DecisionAllow},
	})
}
