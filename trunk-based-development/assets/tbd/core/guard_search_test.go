package core

import (
	"strings"
	"testing"
)

func TestDecideGuardKnowsWhichFilesASearchNames(t *testing.T) {
	checkGuardCases(t, []guardCase{
		{`grep -rl foo . | xargs sed -i s/a/b/`, DecisionAsk},
		{`grep -rl foo | xargs sed -i s/a/b/`, DecisionAsk},
		{`grep -Rl -e foo -- . | xargs rm`, DecisionAsk},
		{`grep -d recurse -l foo . | xargs rm`, DecisionAsk},
		{`grep -rn foo . | cut -d: -f1 | xargs sed -i s/a/b/`, DecisionAsk},
		{`grep -rl --include='*.yaml' foo . | xargs sed -i s/a/b/`, DecisionAsk},
		{`grep -rl --include "$x" foo . | xargs sed -i s/a/b/`, DecisionAsk},
		{`grep -rl --exclude-dir=.git foo . | xargs sed -i s/a/b/`, DecisionAsk},
		{`grep -rl --exclude='.*' foo . | xargs sed -i s/a/b/`, DecisionAsk},
		{`grep -L foo .g*/* | xargs rm`, DecisionAsk},
		{`sed -i s/a/b/ $(grep -rl foo .)`, DecisionAsk},
		{`for f in $(grep -rl foo .); do sed -i s/a/b/ "$f"; done`, DecisionAsk},
		{`grep -rl foo . | while read -r f; do sed -i s/a/b/ "$f"; done`, DecisionAsk},
		{`grep -rl foo . > files.txt; xargs sed -i s/a/b/ < files.txt`, DecisionAsk},
		{`find . -type f -exec grep -l foo {} + | xargs sed -i s/a/b/`, DecisionAsk},
		{`rg --hidden -l foo | xargs sed -i s/a/b/`, DecisionAsk},
		{`rg -uul foo . | xargs sed -i s/a/b/`, DecisionAsk},
		{`rg --files -. | xargs sed -i s/a/b/`, DecisionAsk},
		{`rg -l foo -g '*' | xargs sed -i s/a/b/`, DecisionAsk},
		{`rg --hidden -l foo -t yaml | xargs sed -i s/a/b/`, DecisionAsk},
		{`rg --hidden -l foo -g '!.git' | xargs sed -i s/a/b/`, DecisionAsk},
		{`rg --hidden -l foo -g '!.git/**' | xargs sed -i s/a/b/`, DecisionAsk},
		{`rg --hidden -l foo -g '!pre-push/*' | xargs sed -i s/a/b/`, DecisionAsk},
		{`rg --hidden -l foo -g "$x" | xargs sed -i s/a/b/`, DecisionAsk},
		{`rg --hidden -l foo -g "!$x" | xargs sed -i s/a/b/`, DecisionAsk},
		{`rg --hidden -l foo --type-add 'x:pre-*' -tx | xargs sed -i s/a/b/`, DecisionAsk},
		{`cd .github && rg -l foo | xargs sed -i s/a/b/`, DecisionAsk},
		{`git grep -l foo | xargs sed -i s/a/b/`, DecisionAsk},
		{`git grep -le foo -- '*.yaml' | xargs sed -i s/a/b/`, DecisionAsk},
		{`git grep --name-only foo '.g*' | xargs rm`, DecisionAsk},
		{`git ls-tree -r --name-only HEAD | xargs rm`, DecisionAsk},
		{`ag --hidden -l foo | xargs sed -i s/a/b/`, DecisionAsk},
		{`ack -l foo | xargs sed -i s/a/b/`, DecisionAsk},

		{`grep -rl foo $D | xargs rm`, DecisionAsk},
		{`unset D; rm $(grep -rl foo ${D})`, DecisionAsk},
		{`grep -rl foo $D $E | xargs rm`, DecisionAsk},
		{`grep -rl foo $(cat dirs) | xargs rm`, DecisionAsk},
		{`grep -rl foo $1 | xargs rm`, DecisionAsk},
		{`f() { grep -rl foo $1 | xargs rm; }; f`, DecisionAsk},
		{`rg --hidden -l foo $D | xargs rm`, DecisionAsk},
		{`find $D -type f | xargs rm`, DecisionAsk},
		{`find $D -type f -delete`, DecisionAsk},
		{`find $D -name pre-push -exec rm {} +`, DecisionAsk},
		{`fd -H . $D | xargs rm`, DecisionAsk},
		{`ls -A $D | xargs rm -r`, DecisionAsk},

		{`grep -rl foo "$D" | xargs rm`, DecisionAllow},
		{`grep -rl foo $D src | xargs rm`, DecisionAllow},
		{`grep -rl foo src/$D | xargs rm`, DecisionAllow},
		{`f() { grep -rl foo $1 | xargs rm; }; f src`, DecisionAllow},
		{`f() { find $1 -type f -delete; }; f src`, DecisionAllow},
		{`f() { local d=$1; find $d -type f -delete; }; f src`, DecisionAllow},
		{`for d in $(cat dirs); do find $d -type f -delete; done`, DecisionAllow},
		{`find $D -name '*.o' -delete`, DecisionAllow},
		{`ls $D | xargs rm`, DecisionAllow},
		{`grep -l foo $D | xargs rm`, DecisionAllow},
		{`grep -rl foo src | xargs sed -i s/a/b/`, DecisionAllow},
		{`grep -rl foo . | xargs wc -l`, DecisionAllow},
		{`grep -rl --include='*.go' foo . | xargs sed -i s/a/b/`, DecisionAllow},
		{`grep -rl --include='*.go' --include '*.md' foo . | xargs sed -i s/a/b/`, DecisionAllow},
		{`grep -rl --exclude-dir='.*' foo . | xargs sed -i s/a/b/`, DecisionAllow},
		{`grep -rl foo . | grep '\.go$' | xargs sed -i s/a/b/`, DecisionAllow},
		{`grep -l foo *.md | xargs sed -i s/a/b/`, DecisionAllow},
		{`grep -rho 'x[0-9]*' . | xargs touch`, DecisionAllow},
		{`echo "$(grep -rl foo . | wc -l) files" > docs/count.md`, DecisionAllow},
		{`rg -l foo | xargs sed -i s/a/b/`, DecisionAllow},
		{`rg --files | xargs sed -i s/a/b/`, DecisionAllow},
		{`rg -l foo -g '*.yaml' | xargs sed -i s/a/b/`, DecisionAllow},
		{`rg --hidden -l foo -t go | xargs sed -i s/a/b/`, DecisionAllow},
		{`rg --hidden -l foo -g '*.go' | xargs sed -i s/a/b/`, DecisionAllow},
		{`rg --hidden -l foo -g '!.*' | xargs sed -i s/a/b/`, DecisionAllow},
		{`rg --hidden -l foo -g '!**/.*/**' -g '!.*/**' | xargs sed -i s/a/b/`, DecisionAllow},
		{`rg --files --hidden | rg '\.go$' | xargs sed -i s/a/b/`, DecisionAllow},
		{`git grep -l foo -- '*.go' | xargs sed -i s/a/b/`, DecisionAllow},
		{`git grep -l foo src docs | xargs sed -i s/a/b/`, DecisionAllow},
		{`git grep -l foo -- ':!.*' | xargs sed -i s/a/b/`, DecisionAllow},
		{`git grep -n foo`, DecisionAllow},
		{`git ls-tree -r --name-only HEAD src | xargs rm`, DecisionAllow},
		{`ag -l foo | xargs sed -i s/a/b/`, DecisionAllow},
		{`ack -l foo src | xargs sed -i s/a/b/`, DecisionAllow},
	})
}

func TestDecideGuardKnowsWhatRareListsHold(t *testing.T) {
	checkGuardCases(t, []guardCase{
		{"fd -H -d x push -x rm", DecisionAsk},
		{`git ls-files | grep "$X" | xargs rm`, DecisionAsk},
		{"ls .githooks | grep '/x$' | xargs rm", DecisionAsk},
		{"git ls-files | egrep '^(docs|.githooks)/' | xargs rm", DecisionAsk},
		{"fd -H -d 2 push -x rm", DecisionAsk},
		{`fd -H -E "$X" push -x rm`, DecisionAsk},
		{"git diff -- . | xargs rm", DecisionAsk},
		{`git ls-files | grep 'a\' | xargs rm`, DecisionAsk},
		{"git ls-files | grep -e docs | xargs rm", DecisionAsk},
		{"ls .claude/settings.json | grep 'json$' | xargs rm", DecisionAsk},
		{"< a | xargs rm; ls .githooks", DecisionAsk},

		{"fd -H -t f hooks -x rm", DecisionAllow},
		{"git ls-files docs ':^.githooks' | xargs rm", DecisionAllow},
		{"fd -H -g 'push' -x rm", DecisionAllow},
		{"rg -u -l foo | xargs rm", DecisionAllow},
		{"echo x | rg --hidden -l foo | xargs rm", DecisionAllow},
		{"git ls-files | fgrep '.git.ooks' | xargs rm", DecisionAllow},
		{"grep -rl -e foo src | xargs rm; ls .githooks", DecisionAllow},
		{"ls docs | { exec > a; xargs rm; }; ls .githooks", DecisionAllow},
		{"fd . .githooks/pre-push -x cat; ls docs | xargs rm", DecisionAllow},
		{`echo '../.githooks/pre-push' | { rm "docs/$(> /tmp/a)"; }`, DecisionAllow},
		{"ls .githook? | grep x | xargs rm", DecisionAllow},
		{"git diff --name-only . -- docs | xargs rm", DecisionAllow},

		{`git ls-files | grep -E '(docs|.githooks)' | xargs rm`, DecisionAsk},
		{`git ls-files | grep -i GITHOOKS | xargs rm`, DecisionAsk},
		{`echo a | grep -rl x | xargs rm`, DecisionAsk},
		{`cd $(ls d*); rm a; ls .githooks`, DecisionAsk},
		{`git ls-files | grep '(docs|.githooks)' | xargs rm`, DecisionAllow},
		{`git ls-files | grep GITHOOKS | xargs rm`, DecisionAllow},
		{`git ls-files .git | xargs rm`, DecisionAllow},
		{`ls -d d* | xargs rm -r`, DecisionAllow},
		{`rm -r $(ls .)`, DecisionAllow},
	})
}

func TestDecideGuardKnowsTheNamesOfATypeOfFiles(t *testing.T) {
	for _, tc := range []guardCase{
		{`rg --hidden -t yaml -l foo | xargs rm`, DecisionAsk},
		{`rg --hidden -t yml -l foo | xargs rm`, DecisionAsk},
		{`rg --hidden -t go -l foo | xargs rm`, DecisionAllow},
	} {
		in := GuardInput{GOOS: "linux", ToolName: "Bash", CWD: "/repo", Command: tc.command, Script: ParseBashScript(tc.command), DotGitDirs: map[string]bool{"/repo": true}}
		in.RailFiles = map[string][]string{"/repo": {".github/workflows/old.yml"}}
		if got := DecideGuard(in).Kind; got != tc.want {
			t.Errorf("DecideGuard(%s) = %s, want %s", tc.command, got, tc.want)
		}
	}
}

func TestSearchNamesFiles(t *testing.T) {
	for command, want := range map[string]bool{
		"grep x a":               false,
		"grep x a b":             true,
		"grep x":                 false,
		"grep -r x a":            true,
		"grep -H x a":            true,
		"grep -l x a":            true,
		"grep -h x a b":          false,
		"grep -q x a b":          false,
		"rg x":                   true,
		"rg --no-filename x a b": false,
	} {
		var words []Word
		for text := range strings.FieldsSeq(command) {
			words = append(words, Word{Value: text})
		}
		if got := newSearch(words[0].Value, words[1:]).namesFiles(); got != want {
			t.Errorf("%s names files = %t, want %t", command, got, want)
		}
	}
}
