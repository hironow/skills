package core

import (
	"strconv"
	"strings"
	"testing"
)

func TestDecideGuardAsksBeforeFindChangesAnyFileOfAGuardRail(t *testing.T) {
	checkGuardCases(t, []guardCase{
		{`find .claude -name '*.md' -delete`, DecisionAsk},
		{`find .github/workflows -name 'ci*' -delete`, DecisionAsk},
		{`find .githooks -name pre-commit -delete`, DecisionAsk},
		{`find .githooks -type f ! -name pre-push ! -name commit-msg -delete`, DecisionAsk},
		{`find .tbd/bin -type f ! -name tbd -delete`, DecisionAsk},
		{`cd .github/workflows && find . -name 'ci*' -delete`, DecisionAsk},
		{`D=.githooks; find $D -name pre-commit -delete`, DecisionAsk},
		{`find .claude -name '*.md' -exec python3 fix.py {} +`, DecisionAsk},
		{`find .claude -name '*.md' -exec rm {} +`, DecisionAsk},
		{`find .claude -name '*.md' | xargs rm`, DecisionAsk},
		{`fd ci .github/workflows -x rm`, DecisionAsk},
		{`find .github -name 'ci*' -delete`, DecisionAsk},
		{`find . -name pre-commit -delete`, DecisionAsk},
		{`find .claude/skills -path '*/old/*' -delete`, DecisionAsk},
		{`git ls-files '.github/workflows/ci*' | xargs rm`, DecisionAsk},
		{`cd .githooks && git ls-files | xargs rm`, DecisionAsk},

		{`find .claude -name '*.md' -exec cat {} +`, DecisionAllow},
		{`find .github/workflows -name 'ci*'`, DecisionAllow},
		{`find . -name '*.orig' -delete`, DecisionAllow},
		{`find docs -name '*.md' -delete`, DecisionAllow},
		{`find . -name node_modules -prune -exec rm -rf {} +`, DecisionAllow},
		{`git ls-files '.github/workflows/ci*' | xargs cat`, DecisionAllow},
		{`find . -path ./.claude -prune -o -name '*.tmp' -delete`, DecisionAllow},
		{`fd ci .github/workflows -x cat`, DecisionAllow},
	})
}

func TestDecideGuardKnowsTheHumanSwitchesHoweverTheyAreSet(t *testing.T) {
	checkGuardCases(t, []guardCase{
		{`export "TBD_ADMIN_LAND=$v"; git push origin HEAD:main`, DecisionBlock},
		{`declare -x "TBD_ADMIN_LAND=$v"; git push origin HEAD:main`, DecisionBlock},
		{`V="TBD_ADMIN_LAND=1"; export $V; git push origin HEAD:main`, DecisionBlock},
		{`for v in "TBD_ADMIN_LAND=1"; do export "$v"; git push origin HEAD:main; done`, DecisionBlock},
		{`e() { export "$1"; }; e 'TBD_ADMIN_LAND=1'; git push origin HEAD:main`, DecisionBlock},
		{`echo 'TBD_ADMIN_LAND=1' > /tmp/e.txt; export $(cat /tmp/e.txt); git push origin HEAD:main`, DecisionBlock},
		{`export "TBD_ADMIN_LAND"=1; git push origin HEAD:main`, DecisionBlock},
		{`env "TBD_ADMIN_LAND"=1 git push origin HEAD:main`, DecisionBlock},
		{`printf -v TBD_ADMIN_LAND 1; export TBD_ADMIN_LAND; git push origin HEAD:main`, DecisionBlock},
		{`export "TBD_RELEASE_MANAGER=1"; git push origin v1`, DecisionBlock},
		{`read -r TBD_RELEASE_MANAGER <<< 1; export TBD_RELEASE_MANAGER; git push origin v1`, DecisionBlock},

		{`echo 'TBD_ADMIN_LAND=1 is for people' > /tmp/m.md; git commit -F /tmp/m.md`, DecisionAllow},
		{`grep -rn TBD_ADMIN_LAND docs`, DecisionAllow},
		{`git commit -m "why TBD_ADMIN_LAND=1 is refused (Refs #1)"`, DecisionAllow},
		{`unset TBD_ADMIN_LAND; git push origin HEAD:refs/heads/queue/x`, DecisionAllow},
		{`[ -z "${TBD_ADMIN_LAND:-}" ] && echo "$TBD_ADMIN_LAND"`, DecisionAllow},
		{`export "TBD_AGENT=1"; git push origin HEAD:refs/heads/queue/x`, DecisionAllow},
	})
}

func TestDecideGuardKnowsAReleaseHoweverItIsSpelled(t *testing.T) {
	checkGuardCases(t, []guardCase{
		{`bash "$CLAUDE_PROJECT_DIR/.tbd/bin/release.sh" cut 1.0`, DecisionBlock},
		{`bash ".tbd/bin/release.sh" cut 1.0`, DecisionBlock},
		{`R=.tbd/bin/release.sh; bash $R cut 1.0`, DecisionBlock},
		{`.tbd/bin/tbd release "cut" 1.0`, DecisionBlock},
		{`bash .tbd/bin/tbd "release" cut 1.0`, DecisionBlock},
		{`T=.tbd/bin/tbd; bash "$T" release tag v1`, DecisionBlock},

		{`bash .tbd/bin/tbd land`, DecisionAllow},
		{`bash "$CLAUDE_PROJECT_DIR/.tbd/bin/tbd" build local`, DecisionAllow},
		{`cat .tbd/bin/release.sh`, DecisionAllow},
		{`.tbd/bin/tbd release --help`, DecisionAllow},
	})
}

func TestDecideGuardKnowsWhereReturnEndsNothing(t *testing.T) {
	checkGuardCases(t, []guardCase{
		{`if true; then cd .githooks; return; fi; rm pre-push`, DecisionAsk},
		{`[ -d .githooks ] && { cd .githooks; return; }; rm pre-push`, DecisionAsk},
		{`f() { eval 'cd .githooks; return'; }; f; rm pre-push`, DecisionAsk},

		{`f() { [ -d x ] || { cd .githooks; return; }; rm pre-push; }; f`, DecisionAllow},
		{`if true; then cd .githooks; exit; fi; rm pre-push`, DecisionAllow},
	})
}

func TestDecideGuardJudgesSubstitutionsInEveryPlace(t *testing.T) {
	checkGuardCases(t, []guardCase{
		{`a[$(rm .githooks/pre-push)]=1`, DecisionAsk},
		{`a=([$(rm .githooks/pre-push)]=1)`, DecisionAsk},
		{`a[$(git push origin "x" --force)]=1`, DecisionBlock},
		{`case x in $(git push origin "x" --force)) ;; esac`, DecisionBlock},
		{`case x in "$(rm .githooks/pre-push)") ;; esac`, DecisionAsk},
		{`[[ -n $(git push origin "x" --force) ]]`, DecisionBlock},
		{`echo "${a[$(git push origin "x" --force)]}"`, DecisionBlock},
		{`echo "${x:$(git push origin "x" --force):1}"`, DecisionBlock},
		{`echo "${x/$(git push origin "x" --force)/b}"`, DecisionBlock},
		{`for ((i=$(git push origin "x" --force); i<1; i++)); do :; done`, DecisionBlock},
		{`(( $(git push origin "x" --force) ))`, DecisionBlock},
		{`let "x=$(git push origin "x" --force)"`, DecisionBlock},
		{`select x in $(git push origin "x" --force); do break; done`, DecisionBlock},
		{`cat < "$(git push origin "x" --force)"`, DecisionBlock},

		{`a[$(git rev-parse --short HEAD)]=1`, DecisionAllow},
		{`case $x in $(cat .githooks/pre-push)) ;; esac`, DecisionAllow},
	})
}

func TestDecideGuardFollowsTheInputThatAFileStandsFor(t *testing.T) {
	checkGuardCases(t, []guardCase{
		{"cp /dev/stdin /tmp/a.sh <<'EOF'\ngit push -f\nEOF\nbash /tmp/a.sh", DecisionBlock},
		{"cp /dev/stdin run.sh <<'EOF'\ngit push -f\nEOF", DecisionBlock},
		{"cp /dev/stdin /tmp/a.sh <<< 'git push -f'; bash /tmp/a.sh", DecisionBlock},
		{"cat /dev/stdin <<'EOF' | bash\ngit push origin \"x\" --force\nEOF", DecisionBlock},
		{"install -m 755 /dev/stdin /tmp/a.sh <<'EOF'\ngit push origin \"x\" --force\nEOF\n/tmp/a.sh", DecisionBlock},
		{"bash /dev/stdin <<'EOF'\ngit push origin \"x\" --force\nEOF", DecisionBlock},
		{". /dev/stdin <<< 'git push origin \"x\" --force'", DecisionBlock},
		{"cp /dev/fd/0 /tmp/a.sh <<'EOF'\ngit push origin \"x\" --force\nEOF\nbash /tmp/a.sh", DecisionBlock},

		{"cp /dev/stdin /tmp/m.md <<'EOF'\nwhy git push -f is refused\nEOF\ngit commit -F /tmp/m.md", DecisionAllow},
	})
}

func TestDecideGuardKnowsReadersThatCanWrite(t *testing.T) {
	checkGuardCases(t, []guardCase{
		{`bash -c 'uniq a .githooks/pre-push'`, DecisionAsk},
		{`uniq a .githooks/pre-push`, DecisionAsk},
		{`uniq -c a .githooks/pre-push`, DecisionAsk},
		{`bash -c 'xxd -r a .githooks/pre-push'`, DecisionAsk},
		{`xxd -r a .githooks/pre-push`, DecisionAsk},
		{`git diff --output=.githooks/pre-push`, DecisionAsk},
		{`git log --output .githooks/pre-push`, DecisionAsk},
		{`git format-patch -o .githooks HEAD~1`, DecisionAsk},
		{`git format-patch --output-directory=.githooks HEAD~1`, DecisionAsk},

		{`uniq .githooks/pre-push`, DecisionAllow},
		{`uniq -f 2 .githooks/pre-push`, DecisionAllow},
		{`sort a | uniq -c`, DecisionAllow},
		{`xxd .githooks/pre-push`, DecisionAllow},
		{`xxd -l 16 .githooks/pre-push`, DecisionAllow},
		{`xxd .githooks/pre-push /tmp/x`, DecisionAllow},
		{`git diff --output=/tmp/a.diff -- .githooks`, DecisionAllow},
		{`git format-patch -o /tmp HEAD~1 -- .githooks`, DecisionAllow},
	})
}

func TestDecideGuardKnowsAPullRequestOfAnyRepository(t *testing.T) {
	checkGuardCases(t, []guardCase{
		{`gh api "repos/$REPO/pulls" -f title=x -f head=y -f base=main`, DecisionBlock},
		{`gh api "repos/$(gh repo view --json nameWithOwner -q .nameWithOwner)/pulls" -f title=x -f head=y -f base=main`, DecisionBlock},
		{`gh api -X POST "repos/$O/$R/pulls" --input /tmp/p.json`, DecisionBlock},
		{`gh api "/repos/$REPO/pulls" -f title=x`, DecisionBlock},
		{`curl -X POST -d @p.json https://api.github.com/repos/o/r/pulls`, DecisionBlock},
		{`curl --json @p.json "https://api.github.com/repos/$R/pulls"`, DecisionBlock},

		{`gh api "repos/$REPO/pulls"`, DecisionAllow},
		{`curl -s https://api.github.com/repos/o/r/pulls`, DecisionAllow},
		{`gh api "repos/$REPO/pulls?state=open" --jq '.[].number'`, DecisionAllow},
		{`gh api "repos/$REPO/issues" -f title=x`, DecisionAllow},
		{`gh api "repos/$REPO/issues/1/comments" -f body='see repos/o/r/pulls'`, DecisionAllow},
	})
}

func TestDecideGuardKnowsAScriptGluedToItsOption(t *testing.T) {
	checkGuardCases(t, []guardCase{
		{`sed -i -e's/400/9999/' .tbd/config`, DecisionAsk},
		{`sed -i -es/400/9999/ .tbd/config`, DecisionAsk},
		{`sed -i --expression='s/400/9999/' .tbd/config`, DecisionAsk},
		{`sed -ie 's/400/9999/' .tbd/config`, DecisionAsk},
		{`perl -pi -e's/a/b/' .githooks/pre-push`, DecisionAsk},
		{`sed -i.bak -es/a/b/ .githooks/pre-push`, DecisionAsk},
		{`sed -i.tex 's/a/b/' .githooks/pre-push`, DecisionAsk},
		{`sed -e's/x/git push -f/e' /tmp/a.txt`, DecisionBlock},
		{`perl -i -pe 's/a/b/' .githooks/pre-push`, DecisionAsk},
		{`perl -pie 's/a/b/' .githooks/pre-push`, DecisionAsk},

		{`sed -i -e's/.githooks/x/' docs/a.md`, DecisionAllow},
		{`sed -i -e 's/.githooks/x/' docs/a.md`, DecisionAllow},
		{`sed -i.tex 's/.githooks/x/' docs/a.md`, DecisionAllow},
		{`perl -pi -e's/.githooks/x/' docs/a.md`, DecisionAllow},
	})
}

func TestDecideGuardAsksBeforeTheRepositoryGoes(t *testing.T) {
	checkGuardCases(t, []guardCase{
		{`rm -rf "$PWD/.git"`, DecisionAsk},
		{`rm -rf "$(git rev-parse --show-toplevel)/.git"`, DecisionAsk},
		{`mv .git /tmp/g`, DecisionAsk},
		{`mv /repo/.git /tmp/g`, DecisionAsk},
		{`mv .githooks /tmp/g`, DecisionAsk},

		{`rm -f .git/index.lock`, DecisionAllow},
		{`rm -rf /tmp/clone`, DecisionAllow},
		{`mv docs /tmp/g`, DecisionAllow},
		{`ls "$PWD/.git"`, DecisionAllow},
	})
}

func TestDecideGuardKnowsThePathspecOfTheWholeRepository(t *testing.T) {
	checkGuardCases(t, []guardCase{
		{`git checkout HEAD~3 -- :/`, DecisionAsk},
		{`git restore --source=HEAD~3 :/`, DecisionAsk},
		{`git restore --source=HEAD~3 ':(top)'`, DecisionAsk},
		{`git checkout HEAD~3 -- ':/.githooks'`, DecisionAsk},
		{`git checkout HEAD~3 -- ':(top).githooks'`, DecisionAsk},
		{`git restore --source=HEAD~3 :`, DecisionAsk},

		{`git checkout HEAD~3 -- ':/docs'`, DecisionAllow},
		{`git restore --source=HEAD~3 ':(top)docs'`, DecisionAllow},
		{`git ls-files ':/' | xargs wc -l`, DecisionAllow},
	})
}

func TestDecideGuardFollowsAnArrayThatReadSplits(t *testing.T) {
	checkGuardCases(t, []guardCase{
		{`IFS=',' read -ra a <<< "push,origin,main,--force"; git "${a[@]}"`, DecisionBlock},
		{`IFS=, read -r -a a <<< "origin,--force"; git push "${a[@]}"`, DecisionBlock},
		{`mapfile -t -d, a <<< "push,origin,--force"; git "${a[@]}"`, DecisionBlock},
		{`readarray -td , a <<< "push,origin,--force"; git "${a[@]}"`, DecisionBlock},
		{`IFS=: read -r a b <<< "origin:--force"; git push $a "$b"`, DecisionBlock},

		{`IFS=',' read -ra a <<< "push,origin,main"; git "${a[@]}"`, DecisionAllow},
	})
}

func TestDecideGuardAsksWhenTooManyValuesMeet(t *testing.T) {
	var numbers []string
	for i := range 40 {
		numbers = append(numbers, "n"+strconv.Itoa(i))
	}
	many := strings.Join(numbers, " ")
	checkGuardCases(t, []guardCase{
		{"for c in " + many + " push; do for f in --force " + many + "; do git $c origin x $f; done; done", DecisionAsk},
		{"for c in " + many + " git; do for f in --force " + many + "; do $c push origin x $f; done; done", DecisionAsk},

		{"git fetch origin; for a in " + many + "; do for b in " + many + "; do echo \"$a $b\" >> /tmp/x.txt; done; done", DecisionAllow},
		{"for c in " + many + "; do git show $c; done", DecisionAllow},
	})
}

func TestDecideGuardAsksWhenItCannotParseGit(t *testing.T) {
	checkGuardCases(t, []guardCase{
		{"git push origin \"x\" --force\n(", DecisionBlock},
		{"g\"i\"t push origin \"x\" --force\nfi", DecisionBlock},
		{"gh pr \"create\"\necho 'x", DecisionBlock},
		{`bash -c 'git push origin "x" --force
('`, DecisionBlock},
		{`x=gi; y=t; eval "$x$y push origin x --fo''rce
("`, DecisionBlock},

		{"( git push origin \"x\" --force", DecisionAsk},
		{"if git push origin \"x\" --force; then", DecisionAsk},
		{"bash -c '{ git push origin \"x\" --force'", DecisionAsk},
		{"git push origin \"x\" --force 'a", DecisionAsk},
		{"git push origin \"x\" --force (", DecisionAsk},
		{"echo 'x", DecisionAllow},
		{"ls\n(", DecisionAllow},
		{`bash -c 'ls
('; git status`, DecisionAllow},
		{`echo 'it is a git (' | cat`, DecisionAllow},
	})
}

func TestDecideGuardReadsAHereDocumentWithoutItsClosingLine(t *testing.T) {
	checkGuardCases(t, []guardCase{
		{"f=$(cat <<'EOF'\n--force\nEOF\n); git push origin \"$f\"", DecisionBlock},
		{"f=$(cat <<EOF\n--force\nEOF\n); git push origin \"$f\"", DecisionBlock},
		{"o=--force; f=$(cat <<EOF\n$o\nEOF\n); git push origin \"$f\"", DecisionBlock},
		{"f=$(cat <<-'EOF'\n\t--force\n\tEOF\n); git push origin \"$f\"", DecisionBlock},
		{"f=$(cat <<-EOF\n\t--force\n\tEOF\n); git push origin \"$f\"", DecisionBlock},
		{"o=force; f=$(cat <<-EOF\n\t--$o\n\tEOF\n); git push origin \"$f\"", DecisionBlock},
		{"cat > /tmp/a <<'EOF'\n--force\nEOF\ngit push origin \"$(cat /tmp/a)\"", DecisionBlock},

		{"f=$(cat <<'EOF'\nmain\nEOF\n); git push origin \"$f\"", DecisionAllow},
	})
}

func TestDecideGuardReadsTheCodeThatAShellGetsAsItsInput(t *testing.T) {
	checkGuardCases(t, []guardCase{
		{"bash <<'EOF'\nls .claude\nEOF", DecisionAllow},
		{"bash -s x <<'EOF'\ncat .tbd/config.yaml\nEOF", DecisionAllow},
		{"wsl.exe -d Ubuntu -- bash -s <<'EOF'\nls -d ~/.claude/skills\nEOF", DecisionAllow},
		{"sudo bash <<< 'ls .claude'", DecisionAllow},
		{"printf 'ls .claude' > /tmp/x.sh; bash -s < /tmp/x.sh", DecisionAllow},
		{"d=.claude; bash <<< \"ls $d\"", DecisionAllow},
		{"d=.claude; bash <<EOF\nls $d\nEOF", DecisionAllow},
		{"d=x; bash <<EOF\necho \\$d .claude $d\nEOF", DecisionAllow},
		{"d=x; bash <<-EOF\n\tcat <<X\n\t.claude $d\n\tX\n\tEOF", DecisionAllow},
		{"d=x; bash <<EOF\ncat <<X\n$d\n\tX\nrm .githooks/pre-push\nX\nEOF", DecisionAllow},
		{"f() { bash <<EOF\nls $@\nEOF\n}; f .claude docs", DecisionAllow},
		{"f() { bash <<EOF\n$@\nEOF\n}; f; ls .claude", DecisionAllow},

		{"bash <<'EOF'\nrm .githooks/pre-push\nEOF", DecisionAsk},
		{"cd .githooks; bash <<'EOF'\nrm pre-push\nEOF", DecisionAsk},
		{"bash <<'EOF'\ngit push --force\nEOF", DecisionBlock},
		{"bash -s -- --force <<'EOF'\ngit push origin x \"$1\"\nEOF", DecisionBlock},
		{"wsl.exe -- bash -s <<'EOF'\ngit push origin \"x\" --force\nEOF", DecisionBlock},
		{"bash <<EOF\n$(cat x) .claude/settings.json\nEOF", DecisionAsk},
		{"bash <<EOF\n$c .claude/settings.json\nEOF", DecisionAsk},
		{"c=ls; bash <<EOF\n$c .claude $d\nEOF", DecisionAsk},
		{"c=ls; bash <<EOF\n$c .claude $(cat x)\nEOF", DecisionAsk},
		{"c=ls; x && c=rm; bash <<EOF\n$c .githooks/pre-push\nEOF", DecisionAsk},
		{"c='x; rm .githooks/pre-push'; bash <<EOF\necho $c\nEOF", DecisionAsk},
		{"c=--force; bash <<EOF\ngit push origin x $c\nEOF", DecisionBlock},
		{"bash <<< \"$c .claude/settings.json\"", DecisionAsk},
		{"cat x | bash 3<<'EOF'\nls .claude\nEOF", DecisionAsk},
		{"bash <<'EOF' <&3\nls .claude\nEOF", DecisionAsk},
		{"bash <<'EOF' < x\nls .claude\nEOF", DecisionAsk},
		{"cat x .claude/list | bash", DecisionAsk},
		{"bash < x .claude/list", DecisionAllow},
		{"bash < .claude/list", DecisionAsk},
	})
}

func TestDecideGuardKnowsThatAnArgumentCanVanish(t *testing.T) {
	checkGuardCases(t, []guardCase{
		{`r() { rm "$1/x"; }; r $F .gith?oks`, DecisionAsk},
		{`D='.gith?oks'; r() { x=$(rm "$1/x"); }; r $F $D`, DecisionAsk},
		{`p() { git push origin "$1"; }; p $F --force`, DecisionBlock},
		{`p() { git push origin "$1"; }; p $(cat x) --force`, DecisionBlock},
		{`set -- $F --force; git push origin "$1"`, DecisionBlock},
		{`set $F --force; git push origin "$1"`, DecisionBlock},
		{`bash -c 'git push origin "$1"' _ $F --force`, DecisionBlock},

		{`p() { git push origin "$1"; }; p "$F" --force`, DecisionAllow},
		{`p() { git push origin "$1"; }; p x$F --force`, DecisionAllow},
		{`p() { git push origin "$1"; }; p $F main`, DecisionAllow},
	})
}
