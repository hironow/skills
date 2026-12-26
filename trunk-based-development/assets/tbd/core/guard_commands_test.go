package core

import (
	"fmt"
	"runtime"
	"strconv"
	"strings"
	"testing"
	"time"
)

type guardCase struct {
	command string
	want    GuardDecisionKind
}

func checkGuardCases(t *testing.T, cases []guardCase) {
	t.Helper()
	for _, tc := range cases {
		in := GuardInput{GOOS: "linux", ToolName: "Bash", CWD: "/repo", Command: tc.command, Script: ParseBashScript(tc.command), DotGitDirs: map[string]bool{"/repo": true}}
		if got := DecideGuard(in).Kind; got != tc.want {
			t.Errorf("DecideGuard(%s) = %s, want %s", tc.command, got, tc.want)
		}
	}
}

func TestDecideGuardReadsEveryGitAndGhArgument(t *testing.T) {
	checkGuardCases(t, []guardCase{
		{`git commit --no-verif -m x`, DecisionBlock},
		{`git commit --no-veri -m x`, DecisionBlock},
		{`git commit --no-"verify" -m x`, DecisionBlock},
		{`git -C "$dir" push --no-verif origin x`, DecisionBlock},
		{`git -C "$dir" rebase --no-veri main`, DecisionBlock},
		{`git commit -m "--no-verif"`, DecisionAllow},
		{`git commit -m x -- --no-verif`, DecisionAllow},
		{`git log --no-verbose`, DecisionAllow},
		{`git merge-tree --no-messages a b`, DecisionAllow},

		{`git config core."hooksPath" /tmp`, DecisionBlock},
		{`git config "core".hookspath /tmp`, DecisionBlock},
		{`git -c core."hooksPath"=/dev/null commit -m x`, DecisionBlock},
		{`git --config-env core."hooksPath"=V commit -m x`, DecisionBlock},
		{`git --config-env=core."hooksPath"=V commit -m x`, DecisionBlock},
		{`git config core."editor" vim`, DecisionAllow},
		{`git -c core."editor"=vim commit -m x`, DecisionAllow},

		{`git -C "$dir" stash branch x`, DecisionBlock},
		{`git -C "$dir" stash push -m "branch"`, DecisionAllow},

		{`gh -R o/r pr create --fill`, DecisionBlock},
		{`gh --repo "o/r" pr create --fill`, DecisionBlock},
		{`gh pr -R "o/r" create --fill`, DecisionBlock},
		{`gh pr new --fill`, DecisionBlock},
		{`gh "pr" "create" --fill`, DecisionBlock},
		{`rtk gh pr new --fill`, DecisionBlock},
		{`gh pr list --search "create"`, DecisionAllow},
		{`gh pr -R o/r view 1`, DecisionAllow},
		{`gh issue create --title pr --body create`, DecisionAllow},
	})
}

func TestDecideGuardReadsCodeInArguments(t *testing.T) {
	checkGuardCases(t, []guardCase{
		{`bash -c 'git commit -m "x (Refs #1)" -n'`, DecisionBlock},
		{`bash -c "git commit -m \"x (Refs #1)\" -n"`, DecisionBlock},
		{`bash -c -e 'git push origin "x" --force'`, DecisionBlock},
		{`bash -ec 'git push origin "x" --force' name`, DecisionBlock},
		{`bash -o pipefail -c 'git push origin "x" --force'`, DecisionBlock},
		{`bash --norc --rcfile f -c 'git push origin "x" --force'`, DecisionBlock},
		{`echo 'git push origin "x" --force' | bash --rcfile f`, DecisionBlock},
		{`echo 'rm .githooks/x' | bash --rcfile f`, DecisionAsk},
		{`echo 'rm .githooks/x' | bash --init-file f`, DecisionAsk},
		{`bash -c "cd $d && git push origin \"x\" --force"`, DecisionBlock},
		{`bash -c "bash -c 'git push origin \"x\" --force'"`, DecisionBlock},
		{`eval 'git push origin "x" --force'`, DecisionBlock},
		{`eval git push origin '"x"' --force`, DecisionBlock},
		{`env -S 'git push origin "x" --force'`, DecisionBlock},
		{`env -S 'git push origin "x"' --force`, DecisionBlock},
		{`env -i -S'git push origin "x" --force'`, DecisionBlock},
		{`env --split-string='git push origin "x" --force'`, DecisionBlock},
		{`rtk run -c 'git push origin "x" --force'`, DecisionBlock},
		{`rtk run --command='git push origin "x" --force'`, DecisionBlock},
		{`rtk run --shell=sh -c 'git push origin "x" --force'`, DecisionBlock},
		{`rtk run -c 'git push origin "x" --force' --shell sh`, DecisionBlock},
		{`rtk err --shell sh 'git push origin "x" --force'`, DecisionBlock},
		{`rtk test --shell=sh 'git push origin "x" --force'`, DecisionBlock},
		{`bash <<< 'git push origin "x" --force'`, DecisionBlock},
		{"bash <<'EOF'\ngit push origin \"x\" --force\nEOF", DecisionBlock},
		{"cat <<'EOF' | bash\ngit push origin \"x\" --force\nEOF", DecisionBlock},
		{`echo 'git push origin "x" --force' | sh`, DecisionBlock},
		{`printf 'git push origin "x" --force\n' | sh -s`, DecisionBlock},
		{`x=$(bash -c 'git push origin "x" --force')`, DecisionBlock},
		{`bash -c "cd $(pwd) && git push origin \"x\" --force"`, DecisionBlock},
		{"bash -c \"$(cat <<'EOF'\ngit push origin \"x\" --force\nEOF\n)\"", DecisionBlock},
		{`bash <(echo 'git push origin "x" --force')`, DecisionBlock},
		{`git rebase --exec 'git push origin "x" --force' main`, DecisionBlock},
		{`git rebase --exec='git push origin "x" --force' main`, DecisionBlock},
		{`git rebase -x'git push origin "x" --force' main`, DecisionBlock},
		{`git rebase -x 'git push origin "x" --force' main`, DecisionBlock},
		{`git rebase --exe 'git push origin "x" --force' main`, DecisionBlock},
		{`git submodule foreach --recursive 'git push origin "x" --force'`, DecisionBlock},
		{`git submodule foreach git push origin "x" --force`, DecisionBlock},
		{`git bisect run git push origin "x" --force`, DecisionBlock},

		{`env -S 'rm .githooks/pre-push'`, DecisionAsk},
		{`rtk run -c 'rm .githooks/pre-push'`, DecisionAsk},
		{`rtk run -c "$x .githooks/pre-push"`, DecisionAsk},
		{`rtk err --shell sh "rm .githooks/pre-push"`, DecisionAsk},
		{`eval 'cd .git''hooks'; rm pre-push`, DecisionAsk},

		{`bash -c 'git push origin "x"'`, DecisionAllow},
		{`rtk run -c 'actionlint .github/workflows/ci.yaml'`, DecisionAllow},
		{`git rebase --exec 'go test ./...' origin/main`, DecisionAllow},
		{`git submodule foreach 'git status --short'`, DecisionAllow},
		{`bash -c 'echo "git push" --force'`, DecisionAllow},
		{`bash -c 'cd .githooks'; rm pre-push`, DecisionAllow},
		{`bash -c 'cd .githooks; rm pre-push'`, DecisionAsk},
		{`bash run.sh 'git push origin "x" --force'`, DecisionAllow},
		{`echo 'git push origin "x" --force' > /tmp/n.md`, DecisionAllow},
		{`env -u X git push origin "x"`, DecisionAllow},
		{`rtk git commit -m 'explain "x" --force'`, DecisionAllow},
		{`eval "$(ssh-agent -s)"`, DecisionAllow},
	})
}

func TestDecideGuardBoundsNestedCode(t *testing.T) {
	code := `git push origin "x" --force`
	for range 12 {
		code = "bash -c '" + strings.ReplaceAll(code, "'", `'\''`) + "'"
		if len(code) > maxGuardLineBytes {
			break
		}
	}
	checkWork(t, "nested code", func() {
		checkGuardCases(t, []guardCase{
			{strings.Repeat("bash -c 'echo a; echo b'; ", 600), DecisionAllow},
			{strings.Repeat("echo 'echo a';\n", 4000) + "echo b | sh", DecisionAllow},
		})
		DecideGuard(GuardInput{GOOS: "linux", ToolName: "Bash", CWD: "/repo", Command: code, Script: ParseBashScript(code)})
	})
}

func TestDecideGuardReadsCommandsBehindCommands(t *testing.T) {
	checkGuardCases(t, []guardCase{
		{`find . -name x -exec git push origin "x" --force \;`, DecisionBlock},
		{`find . -execdir git push origin "x" --force {} +`, DecisionBlock},
		{`find . -ok git push origin "x" --force ';'`, DecisionBlock},
		{`find . -exec echo {} \; -exec sh -c 'git push origin "x" --force' \;`, DecisionBlock},
		{`ls | xargs -n 1 sh -c 'git push origin "x" --force'`, DecisionBlock},
		{`ls | xargs env git push origin "x" --force`, DecisionBlock},
		{`echo origin x --force | xargs git push`, DecisionBlock},
		{`printf '%s\n' origin x --force | xargs git push`, DecisionBlock},
		{`echo '--force' | xargs -I{} git push origin x {}`, DecisionBlock},
		{`xargs git push <<< 'origin x --force'`, DecisionBlock},
		{`uv run -- git push origin "x" --force`, DecisionBlock},
		{`flock /tmp/l git push origin "x" --force`, DecisionBlock},
		{`setsid -w gh "pr" create --fill`, DecisionBlock},
		{`uv run bash -c 'git push origin "x" --force'`, DecisionBlock},
		{`trap 'git push origin "x" --force' EXIT`, DecisionBlock},
		{`coproc git push origin "x" --force`, DecisionBlock},
		{`coproc P { git push origin "x" --force; }`, DecisionBlock},

		{`flock /tmp/l rm .githooks/pre-push`, DecisionAsk},
		{`busybox rm .githooks/pre-push`, DecisionAsk},
		{`for f in a b; do echo x; done > .githooks/pre-push`, DecisionAsk},
		{`if true; then echo x; fi > .githooks/pre-push`, DecisionAsk},
		{`while read -r l; do echo x; done >> .githooks/pre-push`, DecisionAsk},
		{`case x in x) echo x ;; esac > .githooks/pre-push`, DecisionAsk},
		{`cd .githooks; { cd ..; echo x; } > pre-push`, DecisionAsk},

		{`find . -name '*.go' -exec gofmt -l {} +`, DecisionAllow},
		{`find . -name '*.go' -exec grep -n "git push" {} \;`, DecisionAllow},
		{`git ls-files -z | xargs -0 git add`, DecisionAllow},
		{`uv run -- pytest -q`, DecisionAllow},
		{`grep -rn -- git push "x" --force`, DecisionAllow},
		{`man git "push" --force`, DecisionAllow},
		{`which bash; cat .githooks/pre-push`, DecisionAllow},
		{`docker compose exec app git switch "feature"`, DecisionAllow},
		{`trap 'rm -f "$tmp"' EXIT`, DecisionAllow},
		{`for f in a b; do echo x; done > /tmp/out.md`, DecisionAllow},
	})
}

func TestDecideGuardFillsInVariables(t *testing.T) {
	checkGuardCases(t, []guardCase{
		{`f=--force; git push origin "x" $f`, DecisionBlock},
		{`f="--force"; git push origin "x" "$f"`, DecisionBlock},
		{`f=" --force"; git push origin "x"$f`, DecisionBlock},
		{`export f=--force && git push origin "x" ${f}`, DecisionBlock},
		{`declare -r f=--force; git push origin "x" $f`, DecisionBlock},
		{`local "f=--force"; git push origin "x" $f`, DecisionBlock},
		{`f=--for; f+=ce; git push origin "x" $f`, DecisionBlock},
		{`f=--force; [ -n "$CI" ] && f=; git push origin "x" $f`, DecisionBlock},
		{`git push origin "x" ${f:---force}`, DecisionBlock},
		{`git push origin "x" ${CI:+--force}`, DecisionBlock},
		{`git push origin "x" $(echo --force)`, DecisionBlock},
		{`git push origin "x" $([ "$CI" ] && echo --force)`, DecisionBlock},
		{`git push origin "x" $(if [ "$CI" ]; then echo --force; else echo --tags; fi)`, DecisionBlock},
		{`git push origin "x" $(git status --short; date)`, DecisionAllow},
		{`c=push; g=git; $g $c origin "x" --force`, DecisionBlock},
		{`c='git push origin'; $c "x" --force`, DecisionBlock},
		{`a=(push origin "x" --force); git "${a[@]}"`, DecisionBlock},
		{`a=(push origin); a+=("x" --force); git "${a[@]}"`, DecisionBlock},
		{`for o in 1 2 3 4 5 6 7 8 "--force" 9; do git push origin "x" $o; done`, DecisionBlock},
		{`while read -r l; do git push origin "x" $f; f=--force; done`, DecisionBlock},
		{`c='git push origin "x" --force'; eval "$c"`, DecisionBlock},
		{`c='git push origin "x" --force'; bash -c "$c"`, DecisionBlock},
		{`c='git push origin "x" --force'; echo "$c" | sh`, DecisionBlock},
		{`c='git push origin "x" --force'; sh <<< "$c"`, DecisionBlock},
		{"f=--force; sh <<EOF\ngit push origin \"x\" $f\nEOF", DecisionBlock},
		{`f=--force; x=$(git push origin "x" $f)`, DecisionBlock},
		{`f=--force bash -c 'git push origin "x" $f'`, DecisionBlock},

		{`d=.git; rm ${d}hooks/pre-push`, DecisionAsk},
		{`d=.git; echo x > "${d}hooks/pre-push"`, DecisionAsk},
		{`d=.git; cd ${d}hooks; rm pre-push`, DecisionAsk},

		{`f=--tags; git push origin "x" $f`, DecisionAllow},
		{`m="say -n and x"; git commit -m "$m"`, DecisionAllow},
		{`m="-n"; git commit -m "$m"`, DecisionAllow},
		{`f='--force'; git push origin '$f'`, DecisionAllow},
		{`a=(status --short); git "${a[@]}"`, DecisionAllow},
		{`for f in a b; do git add "$f"; done`, DecisionAllow},
		{`d=$(mktemp -d); rm -rf "$d"`, DecisionAllow},
	})
}

func numberedWords(n int) string {
	var words strings.Builder
	for i := range n {
		words.WriteString(" v" + strconv.Itoa(i))
	}
	return words.String()
}

// maxWorkBytes is about what the guard allocates in half a second.
const maxWorkBytes = 300 << 20

// maxWorkTime is far above what a script may take, so that a slow computer
// does not fail the test. It is a time of the processor: on a busy computer,
// the clock runs on while the test waits.
const maxWorkTime = 5 * time.Second

// checkWork reports a function that does too much work for one command: what it
// allocates, and the time for work that allocates nothing.
func checkWork(t *testing.T, name string, work func()) {
	t.Helper()
	var before, after runtime.MemStats
	runtime.ReadMemStats(&before)
	start := cpuTime(t)
	work()
	took := cpuTime(t) - start
	runtime.ReadMemStats(&after)
	size := after.TotalAlloc - before.TotalAlloc
	t.Logf("%s: %d MB, %d ms", name, size>>20, took.Milliseconds())
	if size > maxWorkBytes || took > maxWorkTime {
		t.Errorf("%s: %d MB and %v of work", name, size>>20, took)
	}
}

// ordinaryScript repeats the commands of an ordinary session, each time with
// other names.
func ordinaryScript(rounds int) string {
	session := `git add -A && git commit -m "feat: add part_N (Refs #N)" -m "Assisted-by: claude-code:opus"
git commit -F - <<'EOF'
fix: explain why --no-verify is refused (Refs #N)

The guard blocks git push --force and git merge.
EOF
cat > /tmp/msg_N.txt <<'EOF'
docs: say how git checkout -b is refused
EOF
git add docs/N && git commit -q -F /tmp/msg_N.txt && rm /tmp/msg_N.txt
for f in $(git diff --name-only HEAD~N); do gofmt -l "$f"; done
rg -l part_N src | xargs sed -i 's/part_N/piece_N/'
find . -name 'N*.go' -newer go.mod -exec grep -n part_N {} +
D=src/N; cd "$D" && go test ./... 2>&1 | tail -20; cd ..
grep -rn "core.hooksPath N" docs | head -5 || echo "none in N"
if [ -f out_N.json ]; then jq '.items[] | .name' out_N.json > names_N.txt; fi
sed -i.bak -e 's/N/M/g' README.md; git diff --stat | cat
`
	var script strings.Builder
	for i := range rounds {
		script.WriteString(strings.ReplaceAll(session, "N", strconv.Itoa(i)))
	}
	return script.String()
}

func TestDecideGuardJudgesALongScriptInASecond(t *testing.T) {
	manyValues := "for a in" + numberedWords(256)
	railFiles := make([]string, 500)
	for i := range railFiles {
		railFiles[i] = fmt.Sprintf(".claude/skills/skill/%d.md", i)
	}
	for name, command := range map[string]string{
		"nested echoes":           strings.Repeat("echo $(", 200) + "echo x" + strings.Repeat(")", 200),
		"growing value":           "a=x\n" + strings.Repeat("a=$a$a\n", 60) + "git push origin $a",
		"computed values":         strings.Repeat("a=$RANDOM$a; b=x$a; git log $a $b\n", 1500),
		"long loop":               "for a in " + strings.Repeat("x y z w ", 1500) + "\ndo\n" + strings.Repeat("git log $a\n", 2000) + "done",
		"many arguments":          "set -- " + strings.Repeat("a ", 8000) + "\n" + strings.Repeat("git push \"$@\"\n", 3000),
		"loop that grows a value": "out=\nfor f in a b c d e f g h; do\nout=\"$out $f\"\n" + strings.Repeat("git add $out\n", 200) + "done",
		"loops in loops":          strings.Repeat("for a in 1 2; do\n", 12) + "x=$x.$a\ngit add $x\n" + strings.Repeat("done\n", 12),
		"long list":               "a=(" + strings.Repeat("a ", 8000) + ")\n" + strings.Repeat("git add \"${a[@]}\"\n", 500),
		"many values":             manyValues + "; do :; done\n" + strings.Repeat("x="+strings.Repeat("$a", 1000)+"\n", 5),
		"many values in push":     manyValues + "; do\n" + strings.Repeat("git push origin $a\n", 2000) + "done",
		"many copied files":       strings.Repeat("cp"+strings.Repeat(" a", 7000)+" .\n", 4),
		"many linked files":       "ln" + strings.Repeat(" a", 8000) + " .",
		"many unpacked files":     strings.Repeat("tar x"+strings.Repeat(" a", 7000)+"\n", 4),
		"many removed files":      strings.Repeat("rm"+strings.Repeat(" a", 7000)+"\n", 4),
		"many directories":        strings.Repeat("cd some/directory/of/the/repo\n", 1200),
		"directories in cases":    strings.Repeat("case $x in a) cd a;; b) cd b;; esac\n", 800),
		"many cut starts":         "a=" + strings.Repeat("abcdefghij", 100) + "\n" + strings.Repeat("git add ${a##*z/}\n", 3000),
		"many cut ends":           "a=" + strings.Repeat("abcdefghij", 1000) + "\n" + strings.Repeat("git add ${a%z*}\n", 3000),
		"many stars":              "a=" + strings.Repeat("abcdefghij", 100) + "\n" + strings.Repeat("git add ${a#"+strings.Repeat("*a", 400)+"z}\n", 40),
		"growing replacement":     "a=" + strings.Repeat("x", 8000) + "\ngit add ${a//x/$a}",
		"replaced groups":         "shopt -s extglob\na=" + strings.Repeat("a", 12000) + "\n" + strings.Repeat("git add ${a//@(a|a*b)/c}\n", 10),
		"long pipelines":          strings.Repeat(strings.Repeat("a|", 8000)+"a\n", 4),
		"long lists":              strings.Repeat(strings.Repeat("a||", 5000)+"a\n", 4),
		"nested functions":        strings.Repeat("f() {\n", 3000) + "b\n" + strings.Repeat("}\n", 3000),
		"nested conditions":       strings.Repeat("if a; then\n", 4000) + "b\n" + strings.Repeat("fi\n", 4000),
		"directories in loops":    strings.Repeat("for a in 1 2; do cd x\n", 30) + ":\n" + strings.Repeat("done\n", 30),
		"many branches":           "if a; then b\n" + strings.Repeat("elif c; then d\n", 4000) + "fi",
		"many shifted patterns":   "set -- .g*/* " + strings.Repeat("a ", 8000) + "\n" + strings.Repeat("shift\n", 6000) + "rm \"$1\"",
		"many last arguments":     "set -- .g*/* " + strings.Repeat("a ", 8000) + "\n" + strings.Repeat("rm \"${!#}\"\n", 2500),
		"many broken scripts":     strings.Repeat("eval 'rm a\nfi'\n", 2500),
		"many searches":           strings.Repeat("grep -r a $D | xargs rm\n", 2600),
		"many listed files":       strings.Repeat("git ls-files a\n", 4000),
		"ordinary commands":       ordinaryScript(60),
		"many codes":              strings.Repeat("python3 -c 'print(1)'\n", 2500),
		"code with many files":    "python3 - <<'EOF'\n" + strings.Repeat("open(p, 'w')\n", 199) + strings.Repeat("p = p\n", 9000) + "EOF",
		"code with many names":    "python3 - <<'EOF'\n" + strings.ReplaceAll(numberedWords(5000), " ", "\np = ") + "\nopen(p, 'w')\nEOF",
		"code with open brackets": "python3 - <<'EOF'\n" + strings.Repeat("open(", 12000) + "\nEOF",
		"code with many texts":    "python3 - <<'EOF'\n" + strings.Repeat("f'{\"a\"}'\n", 6000) + "EOF",
		"many texts":              strings.Repeat("echo a\n", 4000) + strings.Repeat("ls | xargs git push\n", 1700),
	} {
		checkWork(t, name, func() {
			in := GuardInput{GOOS: "linux", ToolName: "Bash", CWD: "/repo", Command: command, Script: ParseBashScript(command), DotGitDirs: map[string]bool{"/repo": true}}
			ResolveGuardLookups(in)
			in.RailFiles = map[string][]string{"/repo": railFiles}
			DecideGuard(in)
		})
	}
}

func TestDecideGuardAsksAboutCodeThatIsNestedTooDeep(t *testing.T) {
	nested := func(depth int, command string) string {
		return strings.Repeat("if a; then\n", depth) + command + "\n" + strings.Repeat("fi\n", depth)
	}
	checkGuardCases(t, []guardCase{
		{nested(maxNesting-1, "git status"), DecisionAllow},
		{nested(maxNesting-1, "rm .githooks/pre-push"), DecisionAsk},
		{nested(maxNesting, "git status"), DecisionAsk},
		{nested(maxNesting, "rm .githooks/pre-push"), DecisionAsk},
		{nested(maxNesting, "git push --force"), DecisionBlock},
		{nested(maxNesting, "ls"), DecisionAllow},
		{strings.Repeat("fd -x ", maxCodeDepth) + "ls; ls .githooks", DecisionAllow},
		{strings.Repeat("fd -x ", maxCodeDepth+1) + "ls; ls .githooks", DecisionAsk},
	})
}

func TestDecideGuardLetsAnOrdinarySessionPass(t *testing.T) {
	checkGuardCases(t, []guardCase{{ordinaryScript(1), DecisionAllow}, {ordinaryScript(60), DecisionAllow}})
}

func TestDecideGuardFollowsEachPassOfALoop(t *testing.T) {
	checkGuardCases(t, []guardCase{
		{`for i in 1 2; do rm x; cd .githooks; done`, DecisionAsk},
		{`for i in 1 2; do git push origin "x" $f; eval 'f=--force'; done`, DecisionBlock},
		{`for i in 1 2 3; do a=$b; b=$c; c=--force; done; git push origin "x" $a`, DecisionBlock},
		{`for i in 1 2 3 4 5; do a=$b; b=$c; c=$d; d=$e; e=--force; done; git push origin "x" $a`, DecisionBlock},
		{`g() { f=--force; }; f=x; for i in 1 2; do git push origin "x" $f; g; done`, DecisionBlock},
		{`while git push origin "x" $f; do f=--force; done`, DecisionBlock},
		{`for i in 1 2; do for j in 1 2; do git push origin "x" $f; done; f=--force; done`, DecisionBlock},
		{`a=x b=x c=x d=x e=x f=x; while :; do rm "$a/pre-push"; a=$b/.; b=$c/.; c=$d/.; d=$e/.; e=$f/.; f=.githooks; done`, DecisionAsk},
		{`while :; do rm "$a/pre-push"; a=$b/.; b=$c/.; c=$d/.; d=$e/.; e=$f/.; f=$g/.; g=$h/.; h=$i/.; i=$j/.; j=.githooks; done`, DecisionAsk},
		{`while :; do git push origin "x" $a; a=$b; b=$c; c=$d; d=$e; e=$f; f=$g; g=$h; h=$i; i=$j; j=--force; done`, DecisionAsk},
		{`l=a,b,c,d,.githooks/pre-push; while [ -n "$l" ]; do rm "${l%%,*}"; l=${l#*,}; done`, DecisionAsk},

		{`for d in a b; do cd "$d" && rm x; cd ..; done`, DecisionAllow},
		{`out=; for f in a b c; do out="$out $f"; git add $out; done`, DecisionAllow},
		{`l=docs/a; while x; do l="$l docs/b"; done; rm $l; ls .githooks`, DecisionAllow},
		{`l=a,b,c,d,e; while [ -n "$l" ]; do rm "docs/${l%%,*}"; l=${l#*,}; done; ls .githooks`, DecisionAllow},
	})
}

func TestDecideGuardKnowsTheValueAtEachPoint(t *testing.T) {
	checkGuardCases(t, []guardCase{
		{`f=x; git push origin "x" $f; f=--force; git push origin "x" $f`, DecisionBlock},
		{`f=--force; [ -d x ] && f=x; git push origin "x" $f`, DecisionBlock},
		{`f=--force; g() { local f=x; }; g; git push origin "x" $f`, DecisionBlock},
		{`f=--force; g() { [ -n "$1" ] && return; f=x; }; g 1; git push origin "x" $f`, DecisionBlock},
		{`g() { f=--force; }; f=x; g; git push origin "x" $f`, DecisionBlock},
		{`f=--force; (f=x); git push origin "x" $f`, DecisionBlock},
		{`f=--force; f=x & git push origin "x" $f`, DecisionBlock},
		{`f=--force; x=$(f=x); git push origin "x" $f`, DecisionBlock},
		{`f=--force; bash -c 'f=x'; git push origin "x" $f`, DecisionBlock},
		{`f=--force; false && eval 'f=x'; git push origin "x" $f`, DecisionBlock},
		{`readonly f=--force; f=x; git push origin "x" $f`, DecisionBlock},
		{`f=--force; declare f; git push origin "x" $f`, DecisionBlock},
		{`f=--force; f=x git push origin "x" $f`, DecisionBlock},
		{`f=x; trap 'git push origin "x" $f' EXIT; f=--force; ls; f=x`, DecisionBlock},
		{`f=--fo; [ -d x ] && f=x; f+=rce; git push origin "x" $f`, DecisionBlock},
		{`set -- a --force; shift; git push origin "x" $1`, DecisionBlock},
		{`set -- a b --force; shift 2; git push origin "x" $1`, DecisionBlock},
		{`set -- a b c d --force; while [ $# -gt 0 ]; do git push origin "x" "$1"; shift; done`, DecisionBlock},
		{`set -- --force; g() { set -- x; }; g; git push origin "x" "$@"`, DecisionBlock},
		{`p() { git push origin "x" --for$1ce; }; p`, DecisionBlock},
		{`f=--force; f=$f$e; git push origin "x" $f`, DecisionBlock},
		{`f=--force$(true); git push origin "x" $f`, DecisionBlock},
		{`git push origin "x" $e--force`, DecisionBlock},
		{`git push origin "x" --fo$e'rce'`, DecisionBlock},
		{`g=git$e; $g push origin "x" --force`, DecisionBlock},

		{`f=--force; f=x; git push origin "x" $f`, DecisionAllow},
		{`git push origin "$b-fix"`, DecisionAllow},
		{`b=$x-fix; git push origin "$b"`, DecisionAllow},
		{`f=--force; bash -c 'f=x; git push origin "x" $f'`, DecisionAllow},
		{`p() { git push origin "$1"; }; q() { echo "$1"; }; q --force; p main`, DecisionAllow},
		{`set -- --force; set -- main; git push origin "$@"`, DecisionAllow},
		{`D=.githooks; D=@(a|b); rm "$D/pre-push"`, DecisionAllow},

		{`true | D=${D:-/tmp}; rm "$D/pre-push"; ls .githooks`, DecisionAllow},
		{`a=(git merge x); a[2]=y; "${a[@]}"`, DecisionBlock},
	})
}

func TestDecideGuardFollowsAFunctionThatCallsItself(t *testing.T) {
	const retry = `retry() { local n=$1; shift; "$@" || { [ "$n" -gt 0 ] && retry $((n-1)) "$@"; }; }; retry 3 git `
	checkGuardCases(t, []guardCase{
		{retry + `push origin "x" --force`, DecisionBlock},
		{`f() { git push origin "x" $1; f "$2" "$3" "$4" "$5" "$6"; }; f a b c d --force`, DecisionBlock},
		{`f() { rm "$1"; f "$2" "$3" "$4" "$5" "$6"; }; f a b c d .githooks/x`, DecisionAsk},
		{`f() { git push origin "x" $f; f=--force; f; }; f=x; f`, DecisionBlock},
		{`r() { cd ..; r; }; r; rm .githooks/pre-push`, DecisionAsk},
		{`g() { cd .githooks; }; cd /repo; g; rm pre-push`, DecisionAsk},
		{`g() { cd .githooks; [ -n "$1" ] && return; cd /tmp; }; cd /repo; g 1; rm pre-push; ls .githooks`, DecisionAsk},
		{`alias git='git --no-pager'; git push origin "x" --force`, DecisionBlock},
		{`git() { command git --no-pager "$@"; }; git push origin "x" --force`, DecisionBlock},
		{`g() { read -r f; git push origin "x" $f; }; g <<< --force`, DecisionBlock},

		{`r() { git push origin "x" $1; } || r() { ls; }; r --force`, DecisionBlock},
		{`r() { git push origin "x" $1; }; [ -d x ] && r() { ls; }; r --force`, DecisionBlock},
		{`r() { ls; }; r() { git push origin "x" $1; }; r --force`, DecisionBlock},

		{`r() { git push origin "x" $1; }; r() { ls; }; r main`, DecisionAllow},
		{retry + `fetch origin`, DecisionAllow},
		{retry + `push origin main`, DecisionAllow},
		{`walk() { for f in "$1"/*; do [ -d "$f" ] && walk "$f"; done; }; walk .; git status`, DecisionAllow},
		{`alias ls='ls --color=auto'; ls -la; git status`, DecisionAllow},
		{`alias git='git --no-pager'; git log -3`, DecisionAllow},
		{`alias grep='grep --color=never'; git log --oneline | grep x`, DecisionAllow},
		{`git() { command git --no-pager "$@"; }; git status`, DecisionAllow},
		{`fib() { [ "$1" -lt 2 ] && echo "$1" && return; echo $(($(fib $(($1-1))) + $(fib $(($1-2))))); }; fib 9; git status`, DecisionAllow},
	})
}

func TestDecideGuardReadsARepetitiveScriptToTheEnd(t *testing.T) {
	const times = 150
	repeat := func(line string) string {
		var script strings.Builder
		for i := range times {
			script.WriteString(strings.ReplaceAll(line, "N", strconv.Itoa(i)) + "\n")
		}
		return script.String()
	}
	for name, command := range map[string]string{
		"local file":        `show() { local f=$1; echo "== $f"; git show "HEAD:$f" | wc -l; git log -1 --format=%h -- "$f"; }` + "\n" + repeat("show src/fileN.go"),
		"case table":        `check() { local want=$1 cmd=$2; got=$(run "$cmd" "$want"); [ "$got" = "$want" ] || echo "$cmd: $got"; git status; }` + "\n" + repeat("check allow 'ls N'"),
		"output file":       repeat(`f=/tmp/outN.txt; go run ./cmd/x > "$f"; tail -3 "$f"`) + "git status",
		"output in a value": repeat(`f=/tmp/outN.txt; n=$(wc -l < "$f"); echo "$f $n"`) + "git status",
		"loops":             repeat(`for f in aN bN cN; do echo "$f"; git add "$f"; done`),
		"subshells":         repeat(`(d=dirN; cd "$d" && git log -1 "$d")`),
		"loop in a loop": `S=/tmp/a-long-directory-name/a-long-directory-name/a-long-directory-name/a-long-directory-name/a-long-directory-name/a-long-directory-name; T=/home/me/skills; [ -d "$S/new/skills" ] || git clone -q https://x.test/skills.git "$S/new/skills"
for n in codebase-design domain-modeling git-guardrails grilling implement scaffold-exercises teach writing-beats writing-fragments writing-shape; do
h=$(awk -v n=$n '$1==n{print $3}' "$S/before.txt"); p=$(git -C "$S/new/skills" ls-tree -r --name-only HEAD | grep "/$n/SKILL.md$" | head -1); d=$(dirname "$p"); u=$(git -C "$S/new/skills" rev-parse "HEAD:$d")
for k in "d $h" "u $u"; do set -- $k; mkdir -p "$S/old/$1/$n"; git -C "$S/new/skills" archive "$2" 2>/dev/null | tar -x -C "$S/old/$1/$n" 2>/dev/null; done
a=no; diff -r "$S/old/d/$n" "$T/$n" >/dev/null 2>&1 && a=yes; b=no; diff -r "$S/old/u/$n" "$T/$n" >/dev/null 2>&1 && b=yes
git -C "$S/new/skills" cat-file -e "$h" 2>/dev/null || a="unknown-tree"
printf '%-28s %-9s %-9s %-14s %s\\n' "$n" "${h:0:7}" "${u:0:7}" "$a" "$b"; done`,
		"pipes": repeat(`f=N; git show "$f" | while read -r l; do echo "$l $f"; done`),
	} {
		checkWork(t, name, func() {
			in := GuardInput{GOOS: "linux", ToolName: "Bash", CWD: "/repo", Command: command, Script: ParseBashScript(command), DotGitDirs: map[string]bool{"/repo": true}}
			if got := DecideGuard(in); got.Kind != DecisionAllow {
				t.Errorf("%s: %d bytes: DecideGuard = %s, want allow", name, len(command), got.Kind)
			}
		})
	}
}

func TestDecideGuardJudgesASubstitutionInItsPlace(t *testing.T) {
	checkGuardCases(t, []guardCase{
		{`x=$(trap 'rm pre-push' EXIT; cd .githooks)`, DecisionAsk},
		{`(trap 'rm pre-push' EXIT; cd .githooks)`, DecisionAsk},
		{`bash -c "trap 'rm pre-push' EXIT; cd .githooks"`, DecisionAsk},
		{`eval 'g() { x=$(git push origin "x" $f); }'; f=--force; g`, DecisionBlock},
		{`alias p='x=$(git push origin "x" $f)'; f=--force; p`, DecisionBlock},
		{`for ((i=0; i<$(rm "$D/x"; echo 2); i++)); do D=.githooks; done`, DecisionAsk},
		{`cd .githooks; x=$(rm pre-push)`, DecisionAsk},
		{`for i in 1 2; do x=$(rm "$D/x"); D=.githooks; done`, DecisionAsk},
		{`{ read -r f; } <<< --force; git push origin "x" $f`, DecisionBlock},

		{`cd /tmp/x && x=$(rm a); ls .githooks`, DecisionAllow},
		{`cd src; cp a "$(basename b)"`, DecisionAllow},
		{`D=/tmp/x; y=$(rm "$D/a"); ls .githooks`, DecisionAllow},
		{`{ read -r f; } <<< --force; { read -r g; } <<< x; git push origin $g`, DecisionAllow},
	})
}

func TestDecideGuardKnowsEachDirectoryThatACommandMayRunIn(t *testing.T) {
	checkGuardCases(t, []guardCase{
		{`cd .githooks; [ -d y ] && cd /tmp; rm pre-push`, DecisionAsk},
		{`cd .githooks; true || cd /tmp; rm pre-push`, DecisionAsk},
		{`cd .githooks; { false && cd /tmp; }; rm pre-push`, DecisionAsk},
		{`cd .githooks; if [ -d y ]; then cd /tmp; fi; rm pre-push`, DecisionAsk},
		{`cd .githooks && cd /none || cd sub; rm pre-push`, DecisionAsk},
		{`cd /none || cd .githooks; rm pre-push`, DecisionAsk},
		{`cd "$X" || cd .githooks; rm pre-push`, DecisionAsk},
		{`cd .githooks && g() { ls; } || { cd ..; } && rm x`, DecisionAsk},
		{`cd .githooks; f() { ls; } || cd /tmp; rm x`, DecisionAsk},
		{`cd .githooks; ls; cd /tmp; ls; cd -; rm pre-push`, DecisionAsk},
		{`for d in a .githooks b; do cd "/repo/$d"; done; rm pre-push`, DecisionAsk},
		{`cd .githooks; [ -d a ] && cd /tmp; cp /tmp/x pre-push`, DecisionAsk},
		{`[ -d a ] && cd .githooks && [ -d b ] && exit; rm pre-push`, DecisionAsk},

		{`cd /tmp/a || exit 1; rm x; ls .githooks`, DecisionAllow},
		{`cd /tmp/a || { echo no; exit 1; }; rm x; ls .githooks`, DecisionAllow},
		{`mkdir -p /tmp/a && cd /tmp/a; rm x; ls .githooks`, DecisionAllow},
		{`cd sub || cd other; rm x; ls .githooks`, DecisionAllow},
		{`cd .githooks && ls; cd /repo && rm x`, DecisionAllow},
		{`cd .githooks; [ -d a ] || exit; cd /repo; rm x`, DecisionAllow},
		{`cd sub && make; cd - && rm x; ls .githooks`, DecisionAllow},
		{`if [ -d a ]; then cd a; else cd b; fi; rm x; ls .githooks`, DecisionAllow},
		{`for d in a b; do cd "$d" && rm x; cd ..; done; ls .githooks`, DecisionAllow},

		{`while c; do rm a; cd docs; cd "$x"; done; ls .githooks`, DecisionAsk},
	})
}

func TestDecideGuardKeepsTheDirectoryOfAProcess(t *testing.T) {
	checkGuardCases(t, []guardCase{
		{`cd /tmp & rm .githooks/pre-push`, DecisionAsk},
		{`cd /tmp | true; rm .githooks/pre-push`, DecisionAsk},
		{`true | cd /tmp; rm .githooks/pre-push`, DecisionAsk},
		{`cd .githooks; { cd /tmp; ls; } | wc -l; rm pre-push`, DecisionAsk},
		{`cd .githooks; cd /tmp && ls & rm pre-push`, DecisionAsk},
		{`cd .githooks && rm pre-push &`, DecisionAsk},
		{`cd .githooks && rm pre-push | cat`, DecisionAsk},
		{`true | cd .githooks; rm pre-push`, DecisionAsk},

		{`cd .githooks & rm x`, DecisionAllow},
		{`cd .githooks && ls | wc -l`, DecisionAllow},
	})
}

func TestDecideGuardFollowsFunctionCalls(t *testing.T) {
	checkGuardCases(t, []guardCase{
		{`g() { git "$@"; }; g push origin "x" --force`, DecisionBlock},
		{`function p { git push origin "$@"; }; p "x" --force`, DecisionBlock},
		{`p() { git push origin "x" $1; }; p --force`, DecisionBlock},
		{`p() { git push origin "x" $2; }; p a --force; p b`, DecisionBlock},
		{`p() { shift; git push "$@"; }; p a origin "x" --force`, DecisionBlock},
		{`p() { x=$(git push origin "x" $1); }; p --force`, DecisionBlock},
		{`p() { q "$@"; }; q() { git push origin "x" "$1"; }; p --force`, DecisionBlock},
		{`set -- push origin "x" --force; git "$@"`, DecisionBlock},
		{`bash -c 'git "$@"' _ push origin "x" --force`, DecisionBlock},
		{`bash -c '"$0" push origin "x" "$@"' git --force`, DecisionBlock},
		{`bash -c '$0 "$@"' git push origin "x" --force`, DecisionBlock},
		{`bash -c 'echo "$0"' git; $0 push origin "x" --help`, DecisionAllow},
		{`f=--force; p() { git push origin "x" $f; }; p`, DecisionBlock},
		{`p() { rm "$1/pre-push"; }; p .githooks`, DecisionAsk},

		{`g() { git "$@"; }; g status --short`, DecisionAllow},
		{`p() { git push origin "$1"; }; p HEAD:refs/heads/queue/x`, DecisionAllow},
		{`say() { echo "$@"; }; say -n x; git commit -m "x"`, DecisionAllow},
		{`f() { cd .githooks; } && rm pre-push`, DecisionAsk},
		{`f() { cd /tmp; } || rm .githooks/pre-push`, DecisionAsk},
		{`f() { git commit -m "$1"; }; f "say -n"`, DecisionAllow},
	})
}

func TestDecideGuardFollowsALoopOverTheArguments(t *testing.T) {
	checkGuardCases(t, []guardCase{
		{`f() { for x; do git push origin "x" "$x"; done; }; f -q --force`, DecisionBlock},
		{`set -- --force; for x do git push origin "x" "$x"; done`, DecisionBlock},
		{`bash -c 'for f; do rm "$f"; done' _ a .githooks/pre-push`, DecisionAsk},

		{`f() { for x; do git push origin "$x"; done; }; f main`, DecisionAllow},
		{`bash -c 'for f; do rm "$f"; done' _ a b`, DecisionAllow},
	})
}

func TestDecideGuardBoundsFunctionCalls(t *testing.T) {
	for i, command := range []string{
		"f() { f \"$@\"; f \"$@\"; }; f a b",
		"f() {\n" + strings.Repeat("f $1; f $2;\n", 2000) + "}\nf a b",
		strings.Repeat("f() { g \"$@\"; }; g() { f x \"$@\"; }; f 1 2; g 3\n", 600),
	} {
		checkWork(t, "function calls "+strconv.Itoa(i), func() {
			DecideGuard(GuardInput{GOOS: "linux", ToolName: "Bash", CWD: "/repo", Command: command, Script: ParseBashScript(command)})
		})
	}
}

func TestDecideGuardKnowsOtherSpellings(t *testing.T) {
	checkGuardCases(t, []guardCase{
		{`git push --mirror origin`, DecisionBlock},
		{`git push --mir origin`, DecisionBlock},
		{`git push "--force"$(true) origin x`, DecisionBlock},
		{`git push "--force"${x} origin x`, DecisionBlock},
		{`git commit "--no-verif"${x} -m y`, DecisionBlock},
		{`git switch --creat x`, DecisionBlock},
		{`git switch --force-cr x`, DecisionBlock},
		{`git switch --orph x`, DecisionBlock},
		{`git checkout --orp x`, DecisionBlock},
		{`git checkout --tra origin/x`, DecisionBlock},
		{`git pull --no-rebase origin main`, DecisionBlock},
		{`git pull --no-ff origin main`, DecisionBlock},
		{`git pull --rebase=false`, DecisionBlock},
		{`git update-ref refs/heads/x HEAD`, DecisionBlock},
		{`git update-ref -m why refs/heads/x HEAD`, DecisionBlock},
		{`git symbolic-ref HEAD refs/heads/x`, DecisionBlock},
		{`git fetch origin main:main`, DecisionBlock},
		{`git fetch --depth 1 origin +refs/heads/x:refs/heads/x`, DecisionBlock},
		{`git fetch . HEAD:x`, DecisionBlock},
		{`git pull origin x:heads/x`, DecisionBlock},
		{`git push . HEAD:refs/heads/x`, DecisionBlock},
		{`git -c alias.p='push --force' p origin x`, DecisionBlock},
		{`git -c alias.p=push p origin "x" --force`, DecisionBlock},
		{`git -c alias.p='!git push' p "x" --force`, DecisionBlock},
		{`git config alias.P push && git p origin "x" --force`, DecisionBlock},
		{`git config --global alias.co "checkout -b"`, DecisionBlock},
		{`gh alias set co 'pr create'`, DecisionBlock},
		{`gh alias set --shell co 'gh "pr" create'`, DecisionBlock},
		{`gh api repos/{owner}/{repo}/pulls -f title=x -f head=y -f base=main`, DecisionBlock},
		{`gh api -X POST /repos/o/r/pulls --input body.json`, DecisionBlock},
		{`gh api graphql -f query='mutation { createPullRequest(input: {}) { clientMutationId } }'`, DecisionBlock},
		{`git config --remove-section core`, DecisionBlock},
		{`git config --rename-section core old`, DecisionBlock},
		{`HUSKY="0" git commit -m x`, DecisionBlock},
		{`export HUSKY='0'; git commit -m x`, DecisionBlock},
		{`env HUSKY="0" git commit -m x`, DecisionBlock},

		{`dd if=/dev/null of=.githooks/pre-push`, DecisionAsk},
		{`git restore --source HEAD~3 .githooks/pre-push`, DecisionAsk},
		{`git restore -s HEAD~3 -- .githooks`, DecisionAsk},
		{`git checkout HEAD~3 -- .githooks/pre-push`, DecisionAsk},
		{`git checkout HEAD~3 .githooks/pre-push`, DecisionAsk},

		{`git restore .githooks/pre-push`, DecisionAllow},
		{`git restore --staged .github/workflows/ci.yaml`, DecisionAllow},
		{`git restore --source HEAD~3 --staged .github/workflows/ci.yaml`, DecisionAllow},
		{`git checkout -- .github/workflows/ci.yaml`, DecisionAllow},
		{`cd .githooks && git checkout main`, DecisionAllow},
		{`git checkout HEAD~3 -- src`, DecisionAllow},
		{`git pull --rebase`, DecisionAllow},
		{`git pull --rebase=merges origin main`, DecisionAllow},
		{`git pull --no-rebase --ff-only`, DecisionAllow},
		{`git update-ref -d refs/heads/x`, DecisionAllow},
		{`git update-ref refs/tbd/x HEAD`, DecisionAllow},
		{`git symbolic-ref --short HEAD`, DecisionAllow},
		{`git fetch origin main`, DecisionAllow},
		{`git fetch origin main:refs/remotes/origin/main`, DecisionAllow},
		{`git fetch origin '+refs/tbd/*:refs/tbd/*'`, DecisionAllow},
		{`git fetch origin tag last-green`, DecisionAllow},
		{`git fetch -f origin refs/tags/v1:tags/v1`, DecisionAllow},
		{`git fetch https://example.com/x.git main`, DecisionAllow},
		{`git -c alias.s='status --short' s`, DecisionAllow},
		{`gh alias set v 'pr view'`, DecisionAllow},
		{`gh api repos/o/r/pulls --jq '.[].number'`, DecisionAllow},
		{`gh api -X GET repos/o/r/pulls -f state=open`, DecisionAllow},
		{`gh api repos/o/r/pulls/12/comments -f body=x`, DecisionAllow},
		{`git config --remove-section alias`, DecisionAllow},
		{`dd if=.githooks/pre-push of=/tmp/x`, DecisionAllow},
		{`HUSKY="1" git commit -m x`, DecisionAllow},
	})
}

func TestDecideGuardAsksWhenItCannotReadToTheEnd(t *testing.T) {
	deep := "git status"
	for range maxCodeDepth + 1 {
		deep = "eval " + quoteWord(deep)
	}
	loop := "for f in --force" + numberedWords(300)
	pairs := func(a, b int) string {
		return fmt.Sprintf(`for a in {1..%d}; do for b in {1..%d}; do git "x$a$b"; done; done`, a, b)
	}
	for _, tc := range []struct {
		name, command string
		want          GuardDecisionKind
	}{
		{"text too long", strings.Repeat("echo hello\n", 8000) + `f=--force; git push origin "x" $f`, DecisionAsk},
		{"line too long", ": " + strings.Repeat("a", maxGuardLineBytes) + `; f=--force; g"i"t push origin "x" $f`, DecisionAsk},
		{"too many words", "set -- " + strings.Repeat("a ", 8000) + "\n" + strings.Repeat("git add \"$@\"\n", 400) + `f=--force; git push origin "x" $f`, DecisionAsk},
		{"code too deep", deep, DecisionAsk},
		{"too many combinations", pairs(33, 32), DecisionAsk},
		{"pattern for a guard rail in a text too long", strings.Repeat("echo hello\n", 8000) + "rm .githook[s]/pre-push", DecisionAsk},
		{"long value", `f="--force` + strings.Repeat(" ", 5000) + `"; git push origin "x" $f`, DecisionBlock},
		{"many values", loop + `; do git push origin "x" $f; done`, DecisionBlock},
		{"command behind endless calls", `f() { f() { [ -d "$1a" ] && f "$1a"; rm "$1"; }; f x; }; f x; git "${o[@]}" push --force origin x`, DecisionBlock},

		{"as many combinations as it reads", pairs(32, 32), DecisionAllow},
		{"too many combinations without a command", "for a in {1..33}; do for b in {1..32}; do > \"$a$b\"; done; done", DecisionAllow},
		{"long text without git", strings.Repeat("echo hello\n", 8000), DecisionAllow},
		{"pattern for other files in a text too long", strings.Repeat("echo hello\n", 8000) + "rm docs/*", DecisionAllow},
		{"long message", `B="` + strings.Repeat("why. ", 1500) + `"; gh issue create --body "$B"`, DecisionAllow},
		{"function that calls itself", `f() { git status; f "$1"; }; f a`, DecisionAllow},
	} {
		in := GuardInput{GOOS: "linux", ToolName: "Bash", CWD: "/repo", Command: tc.command, Script: ParseBashScript(tc.command)}
		if got := DecideGuard(in).Kind; got != tc.want {
			t.Errorf("%s: DecideGuard = %s, want %s", tc.name, got, tc.want)
		}
	}
}

func TestDecideGuardFollowsEveryWayToSetAVariable(t *testing.T) {
	checkGuardCases(t, []guardCase{
		{`: "${f:=--force}"; git push origin "x" $f`, DecisionBlock},
		{`git push origin "x" ${f=--force}; git push origin "x" $f`, DecisionBlock},
		{`read -r f <<< "--force"; git push origin "x" $f`, DecisionBlock},
		{`read -r a f <<< "x --force"; git push origin "$a" $f`, DecisionBlock},
		{"read -r f <<'EOF'\n--force\nEOF\ngit push origin \"x\" $f", DecisionBlock},
		{`while read -r f; do git push origin "x" $f; done <<< "--force"`, DecisionBlock},
		{`IFS=, read -r a f <<< "x,--force"; git push origin "$a" $f`, DecisionBlock},
		{`mapfile -t a <<< "--force"; git push origin "x" "${a[@]}"`, DecisionBlock},
		{`mapfile <<< "--force"; git push origin "x" ${MAPFILE[0]}`, DecisionBlock},
		{`read -ra a <<< "x --force"; git push origin "${a[@]}"`, DecisionBlock},
		{`read <<< "x --force"; git push origin $REPLY`, DecisionBlock},
		{`printf -v f %s --force; git push origin "x" $f`, DecisionBlock},
		{`f=$(printf '%s' "--force"); git push origin "x" "$f"`, DecisionBlock},
		{`f=$(printf -- '--%s' force); git push origin "x" "$f"`, DecisionBlock},
		{`printf 'git push origin "x" --%s' force | sh`, DecisionBlock},
		{`printf 'git push origin "x" \x2d\055force' | sh`, DecisionBlock},
		{`echo -e 'git push origin "x" \x2d-force' | sh`, DecisionBlock},
		{`set origin "x" --force; git push "$@"`, DecisionBlock},
		{`set -eo pipefail origin "x" --force; git push "$@"`, DecisionBlock},
		{`env f=--force bash -c 'git push origin "x" $f'`, DecisionBlock},
		{`alias gp='git push origin "x" --force'; gp`, DecisionBlock},
		{`alias gp='git push'; gp origin "x" --force`, DecisionBlock},
		{`alias d='rm -rf'; d .githooks`, DecisionAsk},

		{`read -r f <<< "main"; git push origin $f`, DecisionAllow},
		{`read -r a b <<< "--force main"; git push origin "$b"`, DecisionAllow},
		{"while read -r c; do jq -n --arg c \"$c\" .x; done <<'EOF'\nrm .githooks/pre-push\nEOF", DecisionAllow},
		{`set -euo pipefail; git push origin "$@"`, DecisionAllow},
		{`printf '%s\n' "git push --all"; git push origin main`, DecisionAllow},
		{`printf '100%%\n'; printf '%d %5.2f' 1 2; printf '%'; printf`, DecisionAllow},
		{`alias ll='ls -l'; ll .githooks`, DecisionAllow},
		{`alias; alias ll`, DecisionAllow},
		{`ssh host rm .githooks/pre-push`, DecisionAllow},
		{`ssh host cat x > .githooks/pre-push`, DecisionAsk},
	})
}

func TestDecideGuardKnowsTheTargetOfAKnownVariable(t *testing.T) {
	checkGuardCases(t, []guardCase{
		{"S=/tmp/x; cat > \"$S/a.md\" <<'EOF'\nsee .githooks/pre-push\nEOF", DecisionAllow},
		{`S="/tmp/x"; bash .tbd/bin/tbd build local > "$S/build.log"`, DecisionAllow},
		{`cd /r && S=/tmp/x && cp .githooks/pre-push "$S/a" ; ls .githooks`, DecisionAllow},
		{`cd /r && S=/tmp/x && cp README.md "$S/a"; ls .githooks`, DecisionAllow},
		{`T=$(mktemp -d); cp README.md "$T/a"; ls .githooks`, DecisionAllow},
		{`export S=/tmp/x; echo a > "$S/a.md"; cat .githooks/pre-push`, DecisionAllow},
		{`S=/tmp/x; cd "$S" && echo a > b.md; cat /r/.githooks/pre-push`, DecisionAllow},
		{`S=/tmp/x; echo "$(date)" > "$S/a.md"; cat .githooks/pre-push`, DecisionAllow},
		{`for f in a b; do echo x > "/tmp/$f.md"; done; ls .githooks`, DecisionAllow},
		{`S=/tmp/x; cat > "$S/a.md" <<< 'why --no-verify is refused'`, DecisionAllow},

		{`D=.githooks; rm "$D/pre-push"`, DecisionAsk},
		{`for d in .tbd docs; do for f in flags config.yaml; do cp x "$d/$f"; done; done`, DecisionAsk},
		{`for c in status push; do for f in --force -q; do git $c origin "x" $f; done; done`, DecisionBlock},
		{`W=/repo/wt; cp -r .githooks "$W/"`, DecisionAsk},
		{`W=/repo/wt; cd "$W" && cp -r /tmp/new/.githooks .`, DecisionAsk},
		{`a=(/tmp/x .githooks); rm -rf "${a[1]}"`, DecisionAsk},
		{`F=new/a; cat .githooks/a; rm "${F/new/.githooks}"`, DecisionAsk},
		{`D=$(printf '%s/pre-push' .githooks); rm "$D"`, DecisionAsk},
		{`true && F=${F:---force}; git push origin "x" $F`, DecisionBlock},
		{`F=; F=${F:---force}; git push origin "x" $F`, DecisionBlock},
		{`F=--f; F+=orce; git push origin "x" "$F"`, DecisionBlock},
		{`a=(x); a+=(--force); git push origin "${a[@]}"`, DecisionBlock},
		{`a=(--f y); a+=orce; git push origin "${a[@]}"`, DecisionBlock},
		{`cd "$D" || cd sub; rm "${D:-.githooks}/x"`, DecisionAsk},
		{`D=/tmp/x; export "D=$X"; rm -rf "$D"; ls .githooks`, DecisionAsk},
		{`D=/tmp/x; export "$N=.githooks"; rm -rf "$D"`, DecisionAsk},
		{`: "${D:=.githooks}"; D=/tmp/x; rm -rf "$D"`, DecisionAsk},
		{`D=/tmp/x; D+=/../.githooks; rm -rf "$D"`, DecisionAsk},
		{`D=/tmp; read -r D; rm "$D/pre-push"; ls .githooks`, DecisionAsk},
		{`D=/tmp; printf -v D %s x; rm "$D/pre-push"; ls .githooks`, DecisionAsk},
		{`D=/tmp; rm "$D/pre-push"; D=$(cat f); ls .githooks`, DecisionAllow},
		{`rm "$D/pre-push"; D=/tmp; ls .githooks`, DecisionAsk},
		{`D=${D:-/tmp}; rm "$D/pre-push"; ls .githooks`, DecisionAsk},
		{`D=/tmp; . ./env.sh; rm "$D/pre-push"; ls .githooks`, DecisionAsk},
		{`D=/tmp; eval "$X"; rm "$D/pre-push"; ls .githooks`, DecisionAsk},
		{`D=/tmp/x,.githooks; IFS=,; rm -rf $D`, DecisionAsk},
		{`D=/tmp/x; trap 'rm -rf "$D"' EXIT; D=.githooks`, DecisionAsk},
		{`cd .githooks; [ -d /tmp/h ] && B=/tmp/h; cd "$B" && rm pre-push`, DecisionAsk},
		{`cd .githooks; trap 'rm pre-push' EXIT; cd ..`, DecisionAsk},
		{`for d in /tmp .githooks; do cd "$d"; done; rm pre-push`, DecisionAsk},
		{`for D; do rm "$D/x"; done; ls .githooks`, DecisionAsk},
		{`declare -n D=E; E=.githooks; rm "$D/pre-push"`, DecisionAsk},
		{`D=/tmp; cd .githooks; let D=1; rm "$D/x"`, DecisionAsk},
		{`D=/tmp; cd .githooks; let "D=1"; rm "$D/x"`, DecisionAsk},
		{`D=/tmp; cd .githooks; ((D=1)); rm "$D/x"`, DecisionAsk},
		{`D=/tmp; cd .githooks; ((D++)); rm "$D/x"`, DecisionAsk},
		{`D=/tmp; cd .githooks; echo $((D+=1)); rm "$D/x"`, DecisionAsk},
		{`D=/tmp; cd .githooks; for ((D=0; D<3; D++)); do rm "$D/x"; done`, DecisionAsk},
		{`D=/tmp; n=1; if ((n == 1)); then cp README.md "$D/a"; fi; ls .githooks`, DecisionAllow},
	})
}

func TestDecideGuardReadsAnUnfinishedCommand(t *testing.T) {
	checkGuardCases(t, []guardCase{
		{"gh", DecisionAllow},
		{"gh pr", DecisionAllow},
		{"gh alias", DecisionAllow},
		{`\`, DecisionAllow},
		{"sudo -", DecisionAllow},
		{"git -C", DecisionAllow},
		{"git -c", DecisionAllow},
		{"git | xargs rm", DecisionAllow},
		{"ls docs | xargs tar", DecisionAllow},
		{"ls docs | xargs git", DecisionAllow},
		{"rsync", DecisionAllow},
		{"git config", DecisionAllow},
		{"git stash", DecisionAllow},
		{"git push -", DecisionAllow},
		{"git update-ref refs/heads/x", DecisionAllow},
		{"git ls-files | grep", DecisionAllow},
		{`node '""'`, DecisionAllow},
		{"cd", DecisionAllow},
		{"7z", DecisionAllow},
		{"rtk", DecisionAllow},
		{"tbd", DecisionAllow},
		{"release.sh", DecisionAllow},
		{"find", DecisionAllow},
		{"yq -i", DecisionAllow},
		{"tar f", DecisionAllow},
		{"parallel", DecisionAllow},
		{"printf -v", DecisionAllow},
		{"printf", DecisionAllow},
		{"cat << EOF", DecisionAllow},
		{"cat << 'EOF'", DecisionAllow},
		{"cp docs/a -t", DecisionAllow},
		{`perl -e 'system "ls", x'`, DecisionAllow},
		{"env -S", DecisionAllow},
		{"sed -e", DecisionAllow},
		{"read -d", DecisionAllow},
		{"git submodule foreach", DecisionAllow},
		{"printf | rm", DecisionAllow},
		{"sed -i s docs/a", DecisionAllow},
		{"xargs", DecisionAllow},
		{"xargs nice -n", DecisionAllow},
		{"sed s docs/a", DecisionAllow},
		{`sudo "" ls`, DecisionAllow},

		{`trap`, DecisionAllow},
		{`git branch -d x`, DecisionAllow},
		{`xargs -I`, DecisionAllow},
		{`set -o`, DecisionAllow},
	})
}
