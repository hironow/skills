package core

import (
	"slices"
	"testing"
)

func TestDecideGuardKnowsTheFilesThatProgramsWrite(t *testing.T) {
	checkGuardCases(t, []guardCase{
		{`curl -o .githooks/pre-push https://x.test/a`, DecisionAsk},
		{`curl -sSLo .githooks/pre-push https://x.test/a`, DecisionAsk},
		{`curl -o.githooks/pre-push https://x.test/a`, DecisionAsk},
		{`curl --output=.githooks/pre-push https://x.test/a`, DecisionAsk},
		{`cd .githooks && curl -sO https://x.test/pre-push`, DecisionAsk},
		{`cd .githooks && wget "$URL"`, DecisionAsk},
		{`wget -O .githooks/pre-push https://x.test/a`, DecisionAsk},
		{`wget -P .githooks https://x.test/a`, DecisionAsk},
		{`sort -o .githooks/pre-push a`, DecisionAsk},
		{`tar -xf a.tar -C .githooks`, DecisionAsk},
		{`tar xf a.tar .githooks`, DecisionAsk},
		{`tar cf .githooks/a.tar docs`, DecisionAsk},
		{`unzip -o a.zip -d .githooks`, DecisionAsk},
		{`rsync -a /tmp/x/ .githooks/`, DecisionAsk},
		{`patch .githooks/pre-push a.diff`, DecisionAsk},
		{`ex -s -c wq .githooks/pre-push`, DecisionAsk},
		{`echo x | sponge .githooks/pre-push`, DecisionAsk},
		{`awk -i inplace '{print}' .githooks/pre-push`, DecisionAsk},
		{`yq -i '.a = 1' .github/workflows/x.yaml`, DecisionAsk},
		{`sd a b .githooks/pre-push`, DecisionAsk},
		{`shfmt -w .githooks/pre-push`, DecisionAsk},
		{`bunx prettier --write .github/workflows/x.yaml`, DecisionAsk},
		{`ruff check --fix .claude/hooks/x.py`, DecisionAsk},
		{`dos2unix .githooks/pre-push`, DecisionAsk},
		{`mise exec -- curl -o .githooks/pre-push https://x.test/a`, DecisionAsk},
		{`flock l curl -o .githooks/pre-push https://x.test/a`, DecisionAsk},
		{`F=.githooks/pre-push; curl -o "$F" https://x.test/a`, DecisionAsk},

		{`curl -s https://x.test/.githooks/pre-push`, DecisionAllow},
		{`curl -o /tmp/pre-push https://x.test/.githooks/pre-push`, DecisionAllow},
		{`wget https://x.test/.githooks/pre-push`, DecisionAllow},
		{`sort .githooks/pre-push`, DecisionAllow},
		{`tar -cf /tmp/a.tar .githooks`, DecisionAllow},
		{`tar -tf .githooks/a.tar`, DecisionAllow},
		{`unzip -l .githooks/a.zip`, DecisionAllow},
		{`rsync -a .githooks/ /tmp/x/`, DecisionAllow},
		{`rsync -a a.txt host:.githooks/`, DecisionAllow},
		{`yq '.on' .github/workflows/x.yaml`, DecisionAllow},
		{`awk '{print}' .githooks/pre-push`, DecisionAllow},
		{`shfmt -d .githooks/pre-push`, DecisionAllow},
		{`shellcheck .githooks/pre-push`, DecisionAllow},
		{`bash .tbd/bin/tbd land`, DecisionAllow},

		{`wget https://x.test/.githooks`, DecisionAsk},
		{`wget "https://x.test/$f"; ls .githooks`, DecisionAllow},
	})
}

func TestDecideGuardKnowsTheNameOfACopy(t *testing.T) {
	checkGuardCases(t, []guardCase{
		{`cp -r /tmp/new/.githooks .`, DecisionAsk},
		{`cp -r /tmp/new/.githooks/ /repo`, DecisionAsk},
		{`cp -t . -r /tmp/new/.githooks`, DecisionAsk},
		{`cp --target-directory=. -r /tmp/new/.githooks`, DecisionAsk},
		{`cp -t.claude/agent x`, DecisionAsk},
		{`rsync -a /tmp/new/.githooks .`, DecisionAsk},
		{`cp /tmp/new/hooks .git`, DecisionAsk},
		{`cp -r /tmp/new/workflows .github/`, DecisionAsk},
		{`ln -s /repo/.githooks/pre-push /tmp/a.sh`, DecisionAsk},
		{`ln -s ../.githooks docs/h`, DecisionAsk},
		{`cp -al .githooks /tmp/h`, DecisionAsk},
		{`cp --symbolic-link /repo/.githooks/pre-push /tmp/a.sh`, DecisionAsk},

		{`cp -r .githooks /tmp/backup`, DecisionAllow},
		{`cp .githooks/pre-push /tmp/a.sh`, DecisionAllow},
		{`cp -r docs /tmp/backup`, DecisionAllow},
		{`cp .githooks/pre-push docs/`, DecisionAllow},
		{`ln -s /tmp/a docs/a`, DecisionAllow},
	})
}

func TestDecideGuardReadsTheFilesOfAPatch(t *testing.T) {
	checkGuardCases(t, []guardCase{
		{"git apply <<'EOF'\n--- a/.githooks/pre-push\n+++ b/.githooks/pre-push\n@@ -1 +1 @@\n-a\n+b\nEOF", DecisionAsk},
		{"patch -p1 <<'EOF'\n--- a/.githooks/pre-push\n+++ b/.githooks/pre-push\n@@ -1 +1 @@\n-a\n+b\nEOF", DecisionAsk},
		{"cat > /tmp/a.diff <<'EOF'\n--- /dev/null\n+++ b/.claude/settings.json\n@@ -0,0 +1 @@\n+{}\nEOF\ngit apply /tmp/a.diff", DecisionAsk},
		{"git am <<'EOF'\nrename from docs/a\nrename to .githooks/a\nEOF", DecisionAsk},
		{"apply_patch <<'EOF'\n*** Update File: .githooks/pre-push\nEOF", DecisionAsk},

		{"git apply <<'EOF'\n--- a/docs/a.md\n+++ b/docs/a.md\n@@ -1 +1 @@\n-a\n+see .githooks/pre-push\nEOF", DecisionAllow},
		{"git apply --stat <<'EOF'\n--- a/.githooks/pre-push\n+++ b/.githooks/pre-push\nEOF", DecisionAllow},
		{"cat > /tmp/a.diff <<'EOF'\n--- a/.githooks/pre-push\n+++ b/.githooks/pre-push\nEOF", DecisionAllow},
	})
}

func TestDecideGuardKnowsACopyIntoAnotherRepository(t *testing.T) {
	command := `cp -r /tmp/new/.githooks /other/wt`
	in := GuardInput{GOOS: "linux", ToolName: "Bash", CWD: "/repo", Command: command, Script: ParseBashScript(command)}
	if dirs := ResolveGuardLookups(in).Dirs; !slices.Contains(dirs, "/other/wt") {
		t.Fatalf("ResolveGuardLookups asks for %v, want /other/wt too", dirs)
	}
	in.DotGitDirs = map[string]bool{"/repo": true, "/other/wt": true}
	if got := DecideGuard(in).Kind; got != DecisionAsk {
		t.Errorf("DecideGuard(%s) = %s, want ask", command, got)
	}
}

func TestDecideGuardKnowsTheFilesThatAScriptOfSedWrites(t *testing.T) {
	checkGuardCases(t, []guardCase{
		{`sed -n 'w .githooks/pre-push' /tmp/x`, DecisionAsk},
		{`sed 's/a/b/w .githooks/pre-push' /tmp/x`, DecisionAsk},
		{`sed -e p -e '1,3W .githooks/pre-push' /tmp/x`, DecisionAsk},
		{`sed --expression='$w .tbd/config.yaml' /tmp/x`, DecisionAsk},
		{`sed '1e rm .githooks/pre-push' /tmp/x`, DecisionAsk},
		{`sed 's/x/rm \.githooks\/pre-push/e' /tmp/x`, DecisionAsk},
		{`sed 's/x/git push -f/e' /tmp/x.txt`, DecisionBlock},
		{`sed 's|x|git push -f|ge' /tmp/x.txt`, DecisionBlock},
		{`sed '1,3s/a\/b/git push -f/Ie' /tmp/x.txt`, DecisionBlock},

		{`sed -n '1,5p;w /tmp/y' .githooks/pre-push`, DecisionAllow},
		{`sed 's/w $x/y/' .githooks/pre-push`, DecisionAllow},
		{`sed -n '/use .githooks/p' docs/a.md`, DecisionAllow},
	})
}

func TestDecideGuardKnowsTheFilesThatAnArchiveOrACopyWrites(t *testing.T) {
	checkGuardCases(t, []guardCase{
		{`7z x a.zip -o.githooks`, DecisionAsk},
		{`cd .githooks && 7z e /tmp/a.zip`, DecisionAsk},
		{`tree -o .githooks/pre-push docs`, DecisionAsk},
		{`rsync -a --delete /tmp/x/ .`, DecisionAsk},
		{`rsync -a --delete-after /tmp/x/ /repo/`, DecisionAsk},
		{`rm -rf .git`, DecisionAsk},
		{`rm -rf /repo/.git && git init`, DecisionAsk},

		{`7z a /tmp/a.zip .githooks`, DecisionAllow},
		{`rsync -a --exclude .githooks src/ dst/`, DecisionAllow},
		{`rsync -a -f '- .githooks' --exclude-from .githooks src/ dst/`, DecisionAllow},
		{`rsync -a --delete /tmp/x/ docs/`, DecisionAllow},
		{`rsync -a /tmp/x/ .`, DecisionAllow},
		{`rm -rf /tmp/x/.git`, DecisionAllow},
	})
}

func TestDecideGuardKnowsTheDirectoryThatEnvEnters(t *testing.T) {
	checkGuardCases(t, []guardCase{
		{`env -C .githooks rm pre-push`, DecisionAsk},
		{`env --chdir=.githooks rm pre-push`, DecisionAsk},
		{`env --chdir .githooks rm pre-push`, DecisionAsk},
		{`sudo -D .githooks rm pre-push`, DecisionAsk},

		{`env -C .githooks cat pre-push; rm x`, DecisionAllow},
		{`env -C docs rm x`, DecisionAllow},
	})
}

func TestDecideGuardKnowsTheFilesBehindRareFlags(t *testing.T) {
	checkGuardCases(t, []guardCase{
		{"echo x | xargs find .githooks -fls a", DecisionAsk},

		{"tar --ext -f .githooks", DecisionAllow},
		{"echo x | xargs find .githooks -name x", DecisionAllow},
		{"parallel ::: .githooks", DecisionAllow},
	})
}
