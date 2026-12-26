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

		{`git commit {a--no-verify,-q} -m x`, DecisionAllow},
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

func TestDecideGuardKnowsWhatAPatternCanName(t *testing.T) {
	checkGuardCases(t, []guardCase{
		{`rm .gith*/pre-push`, DecisionAsk},
		{`rm .githook?/pre-push`, DecisionAsk},
		{`rm .git[a-z]ooks/pre-push`, DecisionAsk},
		{`rm -rf .g*`, DecisionAsk},
		{`rm -rf .??*`, DecisionAsk},
		{`rm -rf ./.*`, DecisionAsk},
		{`rm -rf /repo/.*`, DecisionAsk},
		{`rm .git/h*/pre-push`, DecisionAsk},
		{`rm .git/hook[s]/pre-push`, DecisionAsk},
		{`rm .gi?/conf*`, DecisionAsk},
		{`rm .tbd/*`, DecisionAsk},
		{`rm .tbd/*.lock`, DecisionAsk},
		{`rm -rf .github/*`, DecisionAsk},
		{`sed -i s/a/b/ .github/work*/ci.yaml`, DecisionAsk},
		{`mv .gith* /tmp`, DecisionAsk},
		{`cp /tmp/x .cl*/settings.json`, DecisionAsk},
		{`cp -r /tmp/new/.g* .`, DecisionAsk},
		{`echo x > .gith*/pre-push`, DecisionAsk},
		{`cd .github; rm w*/ci.yaml`, DecisionAsk},
		{`cd .gith*; rm pre-push`, DecisionAsk},
		{`d='.gith*'; rm $d/pre-push`, DecisionAsk},
		{`shopt -s extglob; rm @(.githooks|x)/pre-push`, DecisionAsk},
		{`shopt -s extglob; rm .!(x)/pre-push`, DecisionAsk},
		{`shopt -s extglob; rm -rf .github/!(x)`, DecisionAsk},
		{`shopt -s dotglob; rm -rf *`, DecisionAsk},
		{`setopt GLOB_DOTS; rm -rf *`, DecisionAsk},
		{`rm .git$X/pre-push`, DecisionAsk},
		{`rm ".tbd/$(cat name)"`, DecisionAsk},

		{`rm docs/*.md; ls .githooks`, DecisionAllow},
		{`rm -rf build/* dist/ *.log; ls .githooks`, DecisionAllow},
		{`rm -rf *; cat .githooks/pre-push`, DecisionAllow},
		{`rm -rf ./*; ls .githooks`, DecisionAllow},
		{`rm */pre-push`, DecisionAllow},
		{`shopt -s extglob; rm -rf !(docs); ls .githooks`, DecisionAllow},
		{`rm .*.swp; ls .githooks`, DecisionAllow},
		{`rm .tbd/x*; ls .githooks`, DecisionAllow},
		{`rm .git/*.orig; ls .githooks`, DecisionAllow},
		{`rm .github/ISSUE_TEMPLATE/*.yaml`, DecisionAllow},
		{`git add .g*`, DecisionAllow},
		{`cat .gith*/pre-push > /tmp/a.md`, DecisionAllow},
		{`cp .gith*/pre-push /tmp/a`, DecisionAllow},
		{`cp a "/tmp/.$X"`, DecisionAllow},
		{`cp a "$X/b"`, DecisionAllow},
		{`rm a$((1+1)); ls .githooks`, DecisionAllow},
	})
	for goos, want := range map[string]GuardDecisionKind{"windows": DecisionAsk, "darwin": DecisionAsk, "linux": DecisionAllow} {
		command := `rm .GITH*/pre-push`
		in := GuardInput{GOOS: goos, ToolName: "Bash", Command: command, Script: ParseBashScript(command)}
		if got := DecideGuard(in).Kind; got != want {
			t.Errorf("%s: DecideGuard(%s) = %s, want %s", goos, command, got, want)
		}
	}
}

func TestDecideGuardReadsWordsAtTheEdge(t *testing.T) {
	checkGuardCases(t, []guardCase{
		{`ls {,docs}`, DecisionAllow},
		{`ls {a,}`, DecisionAllow},
		{`ls {,}`, DecisionAllow},
		{`for s in {,.bak}; do ls "a$s"; done`, DecisionAllow},
		{`a=({,b}); ls "${a[@]}"`, DecisionAllow},
		{`git push origin x {,--force}`, DecisionBlock},
		{`{,git} push origin "x" --force`, DecisionBlock},

		{`env -C`, DecisionAllow},
		{`nice -n`, DecisionAllow},
		{`rtk env -C; git push origin "x" --force`, DecisionBlock},

		{`echo {9223372036854775806..9223372036854775807}`, DecisionAllow},
		{`echo {-1..9223372036854775807}`, DecisionAllow},
		{`echo {9223372036854775807..-9223372036854775808..-9223372036854775808}`, DecisionAllow},
		{`rm .githooks/{9223372036854775807..9223372036854775806}`, DecisionAsk},
	})
}

func TestDecideGuardSeesTheCodeOfASubscript(t *testing.T) {
	checkGuardCases(t, []guardCase{
		{`test -v 'a[$(rm .githooks/pre-push)]'`, DecisionAsk},
		{`unset 'a[$(rm .githooks/pre-push)]'`, DecisionAsk},
		{`printf -v 'a[$(rm .githooks/pre-push)]' x`, DecisionAsk},
		{`[[ 'a[$(rm .githooks/pre-push)]' -eq 0 ]]`, DecisionAsk},
		{`let 'a[$(rm .githooks/pre-push)]=1'`, DecisionAsk},
		{`x='a[$(rm .githooks/pre-push)]'; echo $((x))`, DecisionAsk},
		{`x="a[\$(rm .githooks/pre-push)]"; ((x))`, DecisionAsk},
		{"x='1+a[`rm .githooks/pre-push`]'; ((x))", DecisionAsk},
		{`declare -i y='a[$(git push --force)]'`, DecisionBlock},

		{`grep -c 'core[$(]' .githooks/pre-push`, DecisionAllow},
		{`grep -c 'a[0-9]$(b)' .githooks/pre-push`, DecisionAllow},
		{`awk '{ n[$(NF)]++ }' .githooks/pre-push`, DecisionAllow},
		{`jq '.a[0].b' .claude/settings.json; x="a[$i]"; echo "$x"`, DecisionAllow},
		{"cat > a.js <<'EOF'\nx[$(this).id] = 1\nEOF\ncat .githooks/pre-push", DecisionAllow},
	})
}

func TestByteRangeHolds(t *testing.T) {
	outer := byteRange{2, 6}
	for inner, want := range map[byteRange]bool{{2, 6}: true, {3, 5}: true, {2, 3}: true, {5, 6}: true, {1, 3}: false, {5, 7}: false, {7, 8}: false} {
		if got := outer.holds(inner); got != want {
			t.Errorf("%v holds %v = %t, want %t", outer, inner, got, want)
		}
	}
}

func TestTextBetween(t *testing.T) {
	for _, tc := range []struct {
		start, end int
		unknown    [][2]int
		want       string
	}{
		{0, 6, nil, "abcdef"},
		{0, 6, [][2]int{{3, 4}, {0, 1}}, "bcef"},
		{0, 2, [][2]int{{3, 4}}, "ab"},
		{2, 6, [][2]int{{0, 1}, {5, 6}}, "cde"},
	} {
		if got := textBetween("abcdef", tc.start, tc.end, tc.unknown); got != tc.want {
			t.Errorf("textBetween(%d, %d, %v) = %q, want %q", tc.start, tc.end, tc.unknown, got, tc.want)
		}
	}
}

func TestQuoteWord(t *testing.T) {
	for value, want := range map[string]string{"": "''", "a/b.md": "a/b.md", "a b": "'a b'", "it's": `'it'\''s'`} {
		if got := quoteWord(value); got != want {
			t.Errorf("quoteWord(%q) = %s, want %s", value, got, want)
		}
	}
}
