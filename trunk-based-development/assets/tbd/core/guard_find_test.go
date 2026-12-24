package core

import "testing"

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
