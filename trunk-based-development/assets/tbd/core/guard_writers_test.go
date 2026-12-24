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
