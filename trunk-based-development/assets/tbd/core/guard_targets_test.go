package core

import "testing"

func TestDecideGuardKnowsWhatAPatternInAVariableNames(t *testing.T) {
	checkGuardCases(t, []guardCase{
		{`for f in src/*.go; do gofmt -w "$f"; done; cat .tbd/config.yaml`, DecisionAllow},
		{`for f in docs/*.md; do prettier --write "$f"; done; ls .githooks`, DecisionAllow},
		{`for f in docs/*.md; do sed -i 's/a/b/' "$f"; done; ls .githooks`, DecisionAllow},
		{`D=src; for f in $D/*.go; do mv "$f" "$f.bak"; done; ls .githooks`, DecisionAllow},

		{`for f in .gith*/*; do sed -i 's/a/b/' "$f"; done`, DecisionAsk},
		{`for f in .g*; do rm -r "$f"; done`, DecisionAsk},
		{`shopt -s dotglob; for f in *; do rm -r "$f"; done`, DecisionAsk},
		{`for f in $x/*; do sed -i 's/a/b/' "$f"; done; ls .githooks`, DecisionAsk},
		{`for d in .gith*; do cd "$d"; rm pre-push; done`, DecisionAsk},
		{`for f in $(cat x) *.go; do rm "$f"; done; ls .githooks`, DecisionAsk},
	})
}

func TestDecideGuardKnowsWhereAnArchiveGoes(t *testing.T) {
	checkGuardCases(t, []guardCase{
		{`tar -xOf /tmp/h.tgz .githooks/pre-push | diff - .githooks/pre-push`, DecisionAllow},
		{`tar xf /tmp/h.tgz --to-stdout .githooks/pre-push`, DecisionAllow},
		{`tar xzf .githooks/old.tgz -C /tmp/out docs`, DecisionAllow},
		{`tar -x -T .githooks/list -f a.tgz -C /tmp/out`, DecisionAllow},
		{`unzip .githooks/old.zip docs/a.md -d /tmp/out`, DecisionAllow},
		{`unzip a.zip -x '.githooks/*' -d docs`, DecisionAllow},

		{`tar xzf a.tgz .githooks/pre-push`, DecisionAsk},
		{`tar -xfOld.tar .githooks/pre-push`, DecisionAsk},
		{`tar xzf a.tgz -C .github workflows/ci.yaml`, DecisionAsk},
		{`tar xzf a.tgz -C .tbd bin/tbd`, DecisionAsk},
		{`cd .githooks && tar xzf ../a.tgz`, DecisionAsk},
		{`unzip a.zip '.githooks/*'`, DecisionAsk},
		{`unzip a.zip bin/tbd -d .tbd`, DecisionAsk},
		{`7z x a.7z .githooks/pre-push`, DecisionAsk},
		{`7z x a.7z bin/tbd -o.tbd`, DecisionAsk},
	})
}

func TestDecideGuardTellsAProgramFromAFile(t *testing.T) {
	checkGuardCases(t, []guardCase{
		{`yq -i '.a = {"b": 1}' docs/x.yaml; ls .githooks`, DecisionAllow},
		{`yq eval -i '.a = "$x"' docs/x.yaml; ls .githooks`, DecisionAllow},
		{`awk -i inplace '{print}' docs/a.md; ls .githooks`, DecisionAllow},
		{`awk -i inplace -F: -v x=1 '{print $x}' docs/a.md; ls .githooks`, DecisionAllow},
		{`split -l 100 .githooks/pre-push /tmp/part-`, DecisionAllow},

		{`yq -i '.a = 1' .github/workflows/ci.yaml`, DecisionAsk},
		{`yq eval -i '.a = 1' .github/workflows/ci.yaml`, DecisionAsk},
		{`yq -i --from-file e.yq .github/workflows/ci.yaml`, DecisionAsk},
		{`yq -i .github/workflows/ci.yaml`, DecisionAsk},
		{`awk -i inplace '{print}' .githooks/pre-push`, DecisionAsk},
		{`awk -i inplace -f p.awk .githooks/pre-push`, DecisionAsk},
		{`split -l 100 x .githooks/pre-`, DecisionAsk},
		{`cd .githooks; split -b 1k ../x`, DecisionAsk},
		{`split --filter='git push origin "x" --force' x`, DecisionBlock},
	})
}

func TestDecideGuardLetsGitUndoAnUncommittedChange(t *testing.T) {
	checkGuardCases(t, []guardCase{
		{`git checkout HEAD -- .githooks/pre-push`, DecisionAllow},
		{`git restore --source=HEAD .githooks/pre-push`, DecisionAllow},
		{`git restore -s HEAD -- .githooks`, DecisionAllow},
		{`git checkout @ -- .githooks/pre-push`, DecisionAllow},

		{`git checkout HEAD~1 -- .githooks/pre-push`, DecisionAsk},
		{`git restore --source=HEAD^ .githooks/pre-push`, DecisionAsk},
		{`git restore -s origin/main .githooks`, DecisionAsk},
		{`git checkout "$c" -- .githooks/pre-push`, DecisionAsk},
	})
}

func TestDecideGuardKnowsWhatACommandDoesWithAFoundFile(t *testing.T) {
	checkGuardCases(t, []guardCase{
		{`fd . .githooks -x bash -n {}`, DecisionAllow},
		{`find .githooks -type f -exec bash -n {} \;`, DecisionAllow},
		{`fd . .githooks -x cp {} /tmp/x/`, DecisionAllow},
		{`find .githooks -type f -exec cp {} /tmp/x/ \;`, DecisionAllow},
		{`fd -e yaml . .github -x yq .name`, DecisionAllow},
		{`git ls-files .githooks | xargs git add`, DecisionAllow},
		{`find .github -name '*.yaml' -exec sh -c 'head -3 "$1"' _ {} \;`, DecisionAllow},

		{`fd . /tmp/x -x cp {} .githooks/`, DecisionAsk},
		{`fd . .githooks -x mv {} /tmp/x/`, DecisionAsk},
		{`fd . .githooks -x rm`, DecisionAsk},
		{`find .githooks -type f -exec sh -c 'rm "$1"' _ {} \;`, DecisionAsk},
		{`find .githooks -type f -exec sh -c 'echo > "$0"' {} \;`, DecisionAsk},
		{`find .githooks -type f -exec sh -c "$c" _ {} \;`, DecisionAsk},
		{`find .githooks -type f -exec sh -c 'edit "$1"' _ {} \;`, DecisionAsk},
		{`fd -e yaml . .github -x yq -i .name=1`, DecisionAsk},
		{`find .githooks -type f -exec bash {} \;`, DecisionAsk},
		{`find .githooks -type f -exec edit {} \;`, DecisionAsk},
	})
}

func TestDecideGuardLeavesTheNotesOfClaudeCodeAlone(t *testing.T) {
	checkGuardCases(t, []guardCase{
		{`echo "- a" >> ~/.claude/projects/repo/memory/MEMORY.md`, DecisionAllow},
		{`for f in $(cat list); do rm "$f"; done; ls ~/.claude/projects`, DecisionAllow},
		{`cp notes.md "$HOME/.claude/projects/repo/memory/"`, DecisionAllow},
		{`rm ~/.claude/projects/repo/memory/*.md`, DecisionAllow},

		{`rm ~/.claude/projects/../settings.json`, DecisionAsk},
		{`cd ~/.claude/projects && rm ../settings.json`, DecisionAsk},
		{`rm ".claude/projects/$x/settings.json"`, DecisionAsk},
		{`rm .claude/projects/.*/settings.json`, DecisionAsk},
		{`rm .claude/p*/../settings.json`, DecisionAsk},
		{`rm .claude/projects/a/.claude/settings.json`, DecisionAsk},
		{`rm .claude/projects.sh`, DecisionAsk},
		{`rm -r .claude/*`, DecisionAsk},
	})
}

func TestDecideGuardKnowsAPlaceApartFromTheRepository(t *testing.T) {
	checkGuardCases(t, []guardCase{
		{`tar czf "/tmp/b-$(date +%F).tgz" .githooks`, DecisionAllow},
		{`cp .githooks/pre-push "/tmp/x/$n"`, DecisionAllow},
		{`for i in $(seq 3); do cat .githooks/pre-push > "/tmp/out-$i.log"; done`, DecisionAllow},
		{`echo x > "docs/$n.md"; ls .githooks`, DecisionAllow},

		{`cp x "$D/pre-push"; ls .githooks`, DecisionAsk},
		{`cp x "/$n"; ls .githooks`, DecisionAsk},
		{`cp x "/repo/$n"; ls .githooks`, DecisionAsk},
		{`cp x "./$n"; ls .githooks`, DecisionAsk},
		{`cp x ".github/$n"; ls .githooks`, DecisionAsk},
		{`cp x "/tmp/$n/../$m"; ls .githooks`, DecisionAsk},
		{`cp x "/tmp/$n/.githooks/pre-push"`, DecisionAsk},
		{`cp x "~/$n"; ls .githooks`, DecisionAsk},
		{`cd "$d"; cp x "docs/$n"; ls .githooks`, DecisionAsk},
	})
}
