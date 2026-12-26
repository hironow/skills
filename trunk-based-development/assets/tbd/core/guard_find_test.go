package core

import (
	"slices"
	"testing"
)

func TestDecideGuardKnowsWhatFindReaches(t *testing.T) {
	checkGuardCases(t, []guardCase{
		{`find . -name pre-push -delete`, DecisionAsk},
		{`find . -name 'pre-*' -delete`, DecisionAsk},
		{`find -name pre-push -delete`, DecisionAsk},
		{`find . -iname PRE-PUSH -delete`, DecisionAsk},
		{`find . -path '*hooks*' -delete`, DecisionAsk},
		{`find . -regex '.*/pre-\(push\|commit\)' -delete`, DecisionAsk},
		{`find /repo -name pre-push -delete`, DecisionAsk},
		{`find .. -name pre-push -delete`, DecisionAsk},
		{`find / -name pre-push -delete`, DecisionAsk},
		{`find docs .githooks -type f -delete`, DecisionAsk},
		{`find .github -name '*.yaml' -delete`, DecisionAsk},
		{`find . -name deploy.yaml -delete`, DecisionAsk},
		{`find . -type f -delete`, DecisionAsk},
		{`find . -name x -o -name pre-push -delete`, DecisionAsk},
		{`find . \( -name x -o -name pre-push \) -delete`, DecisionAsk},
		{`find . -path ./docs -prune -o -name pre-push -exec rm {} +`, DecisionAsk},
		{`find . ! -name '*.md' -exec rm -f {} +`, DecisionAsk},
		{`find . -mtime -1 -name pre-push -exec rm {} \;`, DecisionAsk},
		{`find . -name '*.yaml' -exec sed -i s/a/b/ {} +`, DecisionAsk},
		{`find . -name '*.yaml' -exec sh -c 'rm "$1"' _ {} \;`, DecisionAsk},
		{`find . -name '*.yaml' -exec sh -c 'for f; do rm "$f"; done' _ {} +`, DecisionAsk},
		{`find . -name x -fprint .githooks/x`, DecisionAsk},
		{`find .githooks -type f -exec python3 fix.py {} +`, DecisionAsk},
		{`find "$d" -path '*/.githooks/*' -delete`, DecisionAsk},

		{`find . -name '*.log' -delete`, DecisionAllow},
		{`find . -type d -name node_modules -exec rm -rf {} +`, DecisionAllow},
		{`find . -name pre-push`, DecisionAllow},
		{`find docs -name '*.yaml' -delete`, DecisionAllow},
		{`find /tmp/x -name '*.yaml' -delete`, DecisionAllow},
		{`find . -maxdepth 1 -name '*.yaml' -delete`, DecisionAllow},
		{`find . -type d -empty -delete`, DecisionAllow},
		{`find . -name '*.yaml' -exec grep -n x {} +`, DecisionAllow},
		{`find .githooks -exec cat {} +`, DecisionAllow},
		{`find .githooks -type f -exec sha256sum {} \;`, DecisionAllow},
		{`find . -path './.*' -prune -o -name '*.yaml' -exec rm {} +`, DecisionAllow},
		{`find . -not -path './.*' -name '*.yaml' -delete`, DecisionAllow},
		{`find . -name '*.go' -newer x -exec gofmt -w {} +`, DecisionAllow},
	})
}

func TestDecideGuardKnowsWhatAListOfFilesHolds(t *testing.T) {
	checkGuardCases(t, []guardCase{
		{`find . -name pre-push | xargs rm`, DecisionAsk},
		{`D=$1; find $D -name pre-push | xargs rm`, DecisionAsk},
		{`D=$X; find $D -name pre-push -delete`, DecisionAsk},
		{`D=$(cat x); grep -rl hook $D | xargs sed -i s/a/b/`, DecisionAsk},
		{`D=$X; f() { find $1 -name pre-push | xargs rm; }; f $D`, DecisionAsk},
		{`for d in $dirs; do find $d -name pre-push | xargs rm; done`, DecisionAllow},
		{`D=${1:-src}; find $D -name pre-push | xargs rm`, DecisionAllow},
		{`D=$(mktemp -d); find $D -name pre-push | xargs rm`, DecisionAllow},
		{`f() { local d=$1; find $d -name pre-push | xargs rm; }; f src`, DecisionAllow},
		{`find "$d" -name '*.go' -exec gofmt -w {} +; ls .githooks`, DecisionAsk},
		{`cd "$d"; find . -name '*.go' -exec gofmt -w {} +; ls .githooks`, DecisionAsk},
		{`find . -name '*.go' -exec cp {} "$d" \;; ls .githooks`, DecisionAsk},
		{`find docs -name '*.go' -exec cp {} .githooks/pre-push \;`, DecisionAsk},
		{`chown me .githooks/pre-push`, DecisionAsk},
		{`chown --reference=a .githooks/pre-push`, DecisionAsk},
		{`chmod -x .githooks/pre-push`, DecisionAsk},
		{`find . -name pre-push -print0 | xargs -0 -I% rm %`, DecisionAsk},
		{`rm $(find . -name pre-push)`, DecisionAsk},
		{`for f in $(find . -name '*.yaml'); do sed -i s/a/b/ "$f"; done`, DecisionAsk},
		{`find . -name '*.yaml' | while read -r f; do rm "$f"; done`, DecisionAsk},
		{`git ls-files | xargs sed -i s/a/b/`, DecisionAsk},
		{`git ls-files '*.yaml' | xargs sed -i s/a/b/`, DecisionAsk},
		{`git ls-files | grep hooks | xargs rm`, DecisionAsk},
		{`git ls-files | grep -v '\.md$' | xargs rm`, DecisionAsk},
		{`sed -i s/a/b/ $(git ls-files)`, DecisionAsk},

		{`ls -A | xargs rm -rf`, DecisionAsk},
		{`rm -rf $(ls -a)`, DecisionAsk},

		{`ls -A | xargs -n1 echo`, DecisionAllow},
		{`ls | xargs rm -rf`, DecisionAllow},
		{`ls -A docs | xargs -I{} rm -rf docs/{}`, DecisionAllow},
		{`git ls-files | wc -l`, DecisionAllow},
		{`git ls-files | xargs wc -l`, DecisionAllow},
		{`find . -name '*.go' -exec gofmt -w {} +; ls .githooks`, DecisionAllow},
		{`find docs -name '*.md' -exec sed -i s/a/b/ {} \;; ls .githooks`, DecisionAllow},
		{`fd -e go -x gofmt -w; ls .githooks`, DecisionAllow},
		{`chown -R "$USER" build; ls -l .githooks`, DecisionAllow},
		{`git ls-files '*.go' | xargs gofmt -w`, DecisionAllow},
		{`git ls-files docs | xargs sed -i s/a/b/`, DecisionAllow},
		{`git ls-files | grep '\.go$' | xargs gofmt -w`, DecisionAllow},
		{`git ls-files | grep -E '\.(md|txt)$' | xargs sed -i s/a/b/`, DecisionAllow},
		{`git ls-files ':!.*' | xargs sed -i s/a/b/`, DecisionAllow},
		{`find . -name '*.md' | xargs sed -i s/a/b/`, DecisionAllow},
		{`find . -name '*.yaml' | grep -v '/\.' | xargs sed -i s/a/b/`, DecisionAllow},
	})
}

func TestDecideGuardKnowsTheFilesOfTheGuardRails(t *testing.T) {
	files := []string{
		".claude/", ".claude/settings.local.json", ".claude/commands/", ".claude/commands/deploy.md", ".claude/skills/", ".claude/skills/x/",
		".claude/skills/x/SKILL.md", ".githooks/", ".githooks/lib.sh", ".github/workflows/", ".github/workflows/check.yaml",
	}
	for _, tc := range []guardCase{
		{`find . -name settings.local.json -delete`, DecisionAsk},
		{`find . -name commands -type d -exec rm -rf {} +`, DecisionAsk},
		{`find . -name '*.md' -exec sed -i s/a/b/ {} +`, DecisionAsk},
		{`find .. -name '*.md' -exec sed -i s/a/b/ {} +`, DecisionAsk},
		{`find . -path './.claude/commands/*' -delete`, DecisionAsk},
		{`find . -path '*/.claude/*' -name '*.md' -delete`, DecisionAsk},
		{`find . -path './.github/workflows/check*' -delete`, DecisionAsk},
		{`find . -name lib.sh -delete`, DecisionAsk},
		{`fd -H SKILL.md -x rm`, DecisionAsk},
		{`fd -H -p '.claude/commands' -x rm`, DecisionAsk},
		{`grep -rl foo --include='*.md' . | xargs sed -i s/a/b/`, DecisionAsk},
		{`rg --hidden -l foo -g '.claude/commands/**' | xargs rm`, DecisionAsk},
		{`git ls-files '*.md' | xargs sed -i s/a/b/`, DecisionAsk},
		{`git grep -l foo -- '*.md' | xargs sed -i s/a/b/`, DecisionAsk},

		{`find . -name '*.md' -exec grep -n x {} +`, DecisionAllow},
		{`find . -name CLAUDE.md -delete`, DecisionAllow},
		{`find . -not -path './.*' -name '*.md' -delete`, DecisionAllow},
		{`find . -name '*.go' -exec gofmt -w {} +`, DecisionAllow},
		{`find docs -name '*.md' -delete`, DecisionAllow},
		{`find /other -name '*.md' -delete`, DecisionAllow},
		{`fd -e md -x sed -i s/a/b/`, DecisionAllow},
		{`rg -l foo -g '*.md' | xargs sed -i s/a/b/`, DecisionAllow},
		{`git ls-files '*.md' | grep -v '^\.claude/' | xargs sed -i s/a/b/`, DecisionAllow},
		{`git ls-files 'docs/*.md' | xargs sed -i s/a/b/`, DecisionAllow},
	} {
		in := GuardInput{GOOS: "linux", ToolName: "Bash", CWD: "/repo", Command: tc.command, Script: ParseBashScript(tc.command), DotGitDirs: map[string]bool{"/repo": true}}
		in.RailFiles = map[string][]string{"/repo": files}
		if got := DecideGuard(in).Kind; got != tc.want {
			t.Errorf("DecideGuard(%s) = %s, want %s", tc.command, got, tc.want)
		}
	}
}

func TestResolveKnownLookupsAsksForTheRepositoriesThatASearchReaches(t *testing.T) {
	for command, want := range map[string][]string{
		`find . -name x -delete`:                {"/repo"},
		`find /repo/docs /other/a -name x`:      {"/repo", "/other"},
		`cd docs && rg -l x | xargs rm; fd x .`: {"/repo"},
		`git ls-files`:                          {"/repo"},
		`cat docs/a.md`:                         nil,
	} {
		in := GuardInput{GOOS: "linux", ToolName: "Bash", CWD: "/repo", Command: command, Script: ParseBashScript(command)}
		first := ResolveGuardLookups(in)
		in.DotGitDirs = map[string]bool{"/repo": true, "/other": true}
		if got := ResolveKnownLookups(in, first).Repositories; !slices.Equal(got, want) {
			t.Errorf("ResolveKnownLookups(%s) asks for %v, want %v", command, got, want)
		}
	}
}

func TestDecideGuardKnowsWhatFdReaches(t *testing.T) {
	checkGuardCases(t, []guardCase{
		{`fd . .githooks -x rm`, DecisionAsk},
		{`fd -H pre-push -X rm`, DecisionAsk},
		{`fd --hidden -e yaml -x sed -i s/a/b/ {}`, DecisionAsk},
		{`fd -uu pre-push | xargs rm`, DecisionAsk},

		{`fd pre-push -X rm`, DecisionAllow},
		{`fd -e yaml -x sed -i s/a/b/`, DecisionAllow},
		{`fd -H -e md -x sed -i s/a/b/`, DecisionAllow},
		{`fd . .githooks -x cat`, DecisionAllow},
		{`fd -H pre-push`, DecisionAllow},
		{`fd -H -t d pre-push -X rm`, DecisionAllow},
		{`fd -H --type directory pre-push -X rm`, DecisionAllow},

		{`fd a "$d" -x cat; ls .githooks`, DecisionAllow},
	})
}

func TestDecideGuardKnowsThatADirectoryHoldsTheRails(t *testing.T) {
	checkGuardCases(t, []guardCase{
		{`rm -rf /repo`, DecisionAsk},
		{`rm -rf ../repo`, DecisionAsk},
		{`cd .. && rm -rf repo`, DecisionAsk},
		{`chmod -R a+w .`, DecisionAsk},

		{`rm -rf ../other`, DecisionAllow},
		{`rm -rf /tmp/x`, DecisionAllow},
		{`rm -rf docs`, DecisionAllow},
		{`rm -f *.log`, DecisionAllow},
		{`chmod 755 .`, DecisionAllow},
	})
}

func TestDecideGuardKnowsRareTestsOfFind(t *testing.T) {
	checkGuardCases(t, []guardCase{
		{"find . -mindepth 1 -name pre-push -delete", DecisionAsk},
		{"find .githooks -nogroup -delete", DecisionAsk},
		{"find .githooks -exec +", DecisionAsk},
		{"find . -mindepth 2 -path ./.githooks/pre-push -delete", DecisionAsk},
		{`find docs "$X" -exec rm {} +; ls .githooks`, DecisionAsk},
		{"find . -maxdepth 3 -name pre-push -delete", DecisionAsk},
		{"find . -mindepth 2 -name pre-push -delete", DecisionAsk},
		{"find . -mindepth 3 -name pre-push -delete", DecisionAsk},

		{"find . -mindepth 3 -path ./.githooks/pre-push -delete", DecisionAllow},
		{"find . -path ./.git -prune -o -path ./.githooks -a -prune -o -name 'pre-*' -delete", DecisionAllow},
		{"find . -path ./.githooks -a -prune -o -path ./.git -prune -o -name 'pre-*' -delete", DecisionAllow},
		{"find . -maxdepth 1 -name pre-push -delete", DecisionAllow},

		{`find . -iregex '.*/PRE-PUSH' -delete`, DecisionAsk},
		{`find . -regex '.*/PRE-PUSH' -delete`, DecisionAllow},
		{`find / -path '/repo/.githooks/*' -delete`, DecisionAsk},
		{`cd "$d"; find . -name '*.go' -delete; ls .githooks`, DecisionAsk},
		{`cd "$d"; find /tmp -name '*.go' -delete; ls .githooks`, DecisionAllow},
	})
}

func TestHoldsOtherWork(t *testing.T) {
	for dir, want := range map[string]bool{".claude/projects/": true, ".claude/worktrees/": true, ".claude/": false, ".githooks/": false} {
		if got := HoldsOtherWork(dir); got != want {
			t.Errorf("HoldsOtherWork(%s) = %t, want %t", dir, got, want)
		}
	}
}
