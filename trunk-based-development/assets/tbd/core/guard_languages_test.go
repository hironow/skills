package core

import "testing"

func TestDecideGuardReadsWhatAnEditorAndAwkDo(t *testing.T) {
	checkGuardCases(t, []guardCase{
		{`vim -c '!rm .githooks/pre-push' -c q`, DecisionAsk},
		{`vim -c 'silent !rm .githooks/pre-push' -c q`, DecisionAsk},
		{`nvim --headless +'!rm .githooks/pre-push' +q`, DecisionAsk},
		{`ex -s -c 'w .githooks/pre-push' a`, DecisionAsk},
		{`vim -es -c '%w! .githooks/pre-push' -c q a`, DecisionAsk},
		{`awk 'BEGIN{system("rm .githooks/pre-push")}'`, DecisionAsk},
		{`awk 'BEGIN { system("git push --force") }'`, DecisionBlock},
		{`awk '{print > ".githooks/pre-push"}' a`, DecisionAsk},
		{`awk '{print >> ".githooks/" $1}' a`, DecisionAsk},
		{`awk '{f = ".githooks/pre-push"; print > f}' a`, DecisionAsk},
		{`awk '{print | "tee .githooks/pre-push"}' a`, DecisionAsk},
		{`awk 'BEGIN{"rm .githooks/pre-push" | getline}'`, DecisionAsk},
		{`awk -F: '{system("rm " $1)}' list; ls .githooks`, DecisionAsk},
		{`gawk -e 'BEGIN{system("rm .githooks/pre-push")}'`, DecisionAsk},

		{`vim -c 'set nu' .gitignore`, DecisionAllow},
		{`awk '{ if ($1 > "abc") print }' .githooks/pre-push`, DecisionAllow},
		{`awk '{print $1 > "/tmp/out"}' .githooks/pre-push`, DecisionAllow},
		{`awk '{f = "/tmp/" $1; print > f}' .githooks/pre-push`, DecisionAllow},
		{`awk '$1 == ".githooks/pre-push" {print ($2 > max)}' a`, DecisionAllow},
		{`awk '{print | "sort -u"}' .githooks/pre-push`, DecisionAllow},
		{`awk '/system/ {print $2}' .githooks/pre-push`, DecisionAllow},
		{`awk 'BEGIN { while (("cat .githooks/pre-push" | getline l) > 0) print l }'`, DecisionAllow},
	})
}

func TestDecideGuardAsksAboutCodeThatChangesAGuardRail(t *testing.T) {
	checkGuardCases(t, []guardCase{
		{`python3 -c 'import os; os.remove(".githooks/pre-push")'`, DecisionAsk},
		{`python3 -c 'open(".githooks/pre-push", "w").write("x")'`, DecisionAsk},
		{"python3 - <<'EOF'\nfrom pathlib import Path\np = Path('.github/workflows/a.yaml')\np.write_text(p.read_text().replace('a', 'b'))\nEOF", DecisionAsk},
		{"uv run python - <<'EOF'\nopen('.claude/settings.json', mode='w')\nEOF", DecisionAsk},
		{"cat > /tmp/fix.py <<'EOF'\nopen('.claude/settings.json', 'a')\nEOF\npython3 /tmp/fix.py", DecisionAsk},
		{"cat <<'EOF' | node\nfs.writeFileSync('.githooks/pre-push', '')\nEOF", DecisionAsk},
		{`python3 -c 'import sys; open(sys.argv[1], "w")' .githooks/pre-push`, DecisionAsk},
		{`node -e 'require("fs").rmSync(".githooks/pre-push")'`, DecisionAsk},
		{`perl -e 'unlink ".githooks/pre-push"'`, DecisionAsk},
		{`perl -e 'open(F, ">.githooks/pre-push")'`, DecisionAsk},
		{`ruby -e 'File.delete(".githooks/pre-push")'`, DecisionAsk},
		{`docker run node -e 'fs.unlinkSync(".githooks/pre-push")'`, DecisionAsk},
		{`bun -e 'await Bun.write(".githooks/pre-push", "")'`, DecisionAsk},
		{`powershell -c 'Remove-Item .githooks/pre-push'`, DecisionAsk},
		{`cmd /c del .githooks/pre-push`, DecisionAsk},
		{`cmd.exe /c 'del .githooks\\pre-push'`, DecisionAsk},
		{`python3 -m json.tool a.json .claude/settings.json`, DecisionAsk},

		{`python3 -c 'print(open(".githooks/pre-push").read())'`, DecisionAllow},
		{`python3 -c 'import json; a = []; a.append(json.load(open(".claude/settings.json")))'`, DecisionAllow},
		{`node -p 'require("fs").readFileSync(".github/workflows/a.yaml", "utf8")'`, DecisionAllow},
		{`node -e 'process.stdout.write(fs.readFileSync(".githooks/pre-push"))'`, DecisionAllow},
		{`powershell -c 'Get-Content .githooks/pre-push'`, DecisionAllow},
		{`python3 -m json.tool .claude/settings.json`, DecisionAllow},
		{`python3 -m json.tool .claude/settings.json /tmp/a.json`, DecisionAllow},
		{"python3 - <<'EOF'\nopen('docs/a.md', 'w').write('see .githooks/pre-push for more')\nEOF", DecisionAllow},
		{"python3 - <<'EOF'\nopen('docs/a.md', 'w').write('x')\nEOF\ncat .githooks/pre-push", DecisionAllow},
		{"python3 - <<'EOF'\nopen('a_test.go', 'w').write(\"\"\"\nwrite(\".githooks/pre-push\")\n\"\"\")\nEOF", DecisionAllow},
		{"python3 - <<'EOF'\nopen('a_test.go', 'w').write('write(\".githooks/pre-push\", 1)')\nEOF", DecisionAllow},
		{"python3 - <<'EOF'\n# don't use it\nopen('.githooks/pre-push', 'w')\nEOF", DecisionAsk},
		{"python3 - <<'EOF'\nopen(f'{root}/.github/workflows/{name}.yaml', 'w')\nEOF", DecisionAsk},
	})
}

func TestDecideGuardJudgesTheProgramsThatOtherCodeRuns(t *testing.T) {
	checkGuardCases(t, []guardCase{
		{`python3 -c 'import subprocess; subprocess.run(["git", "push", "--force"])'`, DecisionBlock},
		{`python3 -c 'subprocess.run(["git", "push", remote, "--force"], check=True)'`, DecisionBlock},
		{`python3 -c 'import os; os.system("git push --force")'`, DecisionBlock},
		{"python3 - <<'EOF'\nsubprocess.check_call([\n    'git', 'commit',\n    '--no-verify',\n])\nEOF", DecisionBlock},
		{`node -e 'require("child_process").execSync("git push --force")'`, DecisionBlock},
		{`node -e 'cp.spawnSync("git", ["commit", "--no-verify"])'`, DecisionBlock},
		{`perl -e 'system("git", "push", "--force")'`, DecisionBlock},
		{"ruby -e '`git push --force`'", DecisionBlock},
		{`python3 -c 'os.system("rm .githooks/pre-push")'`, DecisionAsk},
		{`python3 -c 'subprocess.run(["rm", ".githooks/pre-push"])'`, DecisionAsk},
		{`python3 -c 'from subprocess import run; run(["rm", ".githooks/pre-push"])'`, DecisionAsk},
		{`python3 -c 'd = ".githooks"; os.system(f"rm {d}/pre-push")'`, DecisionAsk},
		{`python3 -c 'subprocess.run(command + [".githooks/pre-push"])'`, DecisionAsk},
		{"bun -e 'await $`rm .githooks/pre-push`'", DecisionAsk},

		{`python3 -c 'import subprocess; subprocess.run(["ls", ".claude"])'`, DecisionAllow},
		{`python3 -c 'import subprocess; print(subprocess.check_output(["git", "log", "-1"])); open(".githooks/pre-push")'`, DecisionAllow},
		{"python3 - <<'EOF'\nopen('a.py', 'w').write('subprocess.run([\"git\", \"push\", \"--force\"])')\nEOF", DecisionAllow},
		{"node -e 'const { execSync } = require(\"child_process\"); execSync(\"cat .githooks/pre-push\")'", DecisionAllow},
	})
}

func TestDecideGuardKeepsWhatItCannotReadOfAProgramCall(t *testing.T) {
	checkGuardCases(t, []guardCase{
		{`python3 -c 'os.system("rm " + ".githooks/pre-push")'`, DecisionAsk},
		{`python3 -c 'os.system("mv a " + ".githooks/pre-push")'`, DecisionAsk},
		{"python3 - <<'EOF'\nos.system('mv a '\n  '.githooks/pre-push')\nEOF", DecisionAsk},
		{`python3 -c 'os.system("rm .githooks/" + name)'`, DecisionAsk},
		{`python3 -c 'os.system("cd .githooks && rm " + name)'`, DecisionAsk},
		{`python3 -c 'subprocess.run(["mv", "a"] + [".githooks/pre-push"])'`, DecisionAsk},
		{`python3 -c 'subprocess.run(["mv", *files, ".githooks/pre-push"])'`, DecisionAsk},
		{`python3 -c 'subprocess.run(["rm", "pre-push"], cwd=".githooks")'`, DecisionAsk},
		{`python3 -c 'subprocess.run(["sh"], input=b"mv a .githooks/pre-push")'`, DecisionAsk},
		{`python3 -c 'subprocess.Popen(["sh"], stdin=PIPE).communicate(b"mv a .githooks/pre-push")'`, DecisionAsk},
		{`python3 -c 'os.chdir(".githooks"); os.system("rm pre-push")'`, DecisionAsk},
		{`node -e 'execSync("mv a " + ".githooks/pre-push")'`, DecisionAsk},
		{`node -e 'require("child_process").exec("mv a " + ".githooks/pre-push", done)'`, DecisionAsk},
		{`node -e 'spawn("mv", ["a"].concat(".githooks/pre-push"))'`, DecisionAsk},
		{`node -e 'spawnSync("rm", ["pre-push"], { cwd: ".githooks" })'`, DecisionAsk},
		{"node -e 'execSync(`rm .githooks/pre-push`)'", DecisionAsk},
		{"node -e 'execSync(`rm ${dir}/.githooks/pre-push`)'", DecisionAsk},
		{"node -e 'execSync(`git push --force`)'", DecisionBlock},
		{`perl -e 'system "mv a " . ".githooks/pre-push"'`, DecisionAsk},
		{`ruby -e 'system "mv", "a", *[".githooks/pre-push"]'`, DecisionAsk},

		{`python3 -c 'subprocess.run(["ls", ".claude"], check=True, stdout=subprocess.PIPE)'`, DecisionAllow},
		{`python3 -c 'subprocess.run("cat .githooks/pre-push", shell=True)'`, DecisionAllow},
		{`python3 -c 'os.system("ls .claude/" + name)'`, DecisionAllow},
		{`node -e 'exec("cat .githooks/pre-push", (e, out) => console.log(out))'`, DecisionAllow},
		{`node -e 'execFileSync("cat", [".githooks/pre-push"], { encoding: "utf8" })'`, DecisionAllow},
		{"node -e 'execSync(`cat .githooks/pre-push`)'", DecisionAllow},
		{`ruby -e 'system "ls .claude"; puts 1'`, DecisionAllow},
	})
}

func TestDecideGuardPutsThePartsOfACommandTogether(t *testing.T) {
	checkGuardCases(t, []guardCase{
		{`python3 -c 'subprocess.run(["git"] + ["push", "--force"])'`, DecisionBlock},
		{`python3 -c 'subprocess.run(["git", "push", *refs, "--force"], check=True)'`, DecisionBlock},
		{`python3 -c 'subprocess.run(["git", "push", str(ref), "--force"])'`, DecisionBlock},
		{`python3 -c 'os.system("git push origin " + ref + " --force")'`, DecisionBlock},
		{`python3 -c 'os.system("git " "push --force")'`, DecisionBlock},
		{`node -e 'spawnSync("git", ["push"].concat("--force"))'`, DecisionBlock},
		{`python3 -c 'os.system("rm " + root + "/.githooks/pre-push")'`, DecisionAsk},
		{`ruby -e 'system("rm -r #{dir}")'; ls .githooks`, DecisionAsk},
		{"ruby -e '`rm -r #{dir}`'; ls .githooks", DecisionAsk},

		{`python3 -c 'subprocess.run(["git", "push"] + refs, env={"X": "--force"})'`, DecisionAllow},
		{`python3 -c 'subprocess.run(["git", "status"] + args); print("--force")'`, DecisionAllow},
		{`python3 -c 'os.system("git push origin " + ref)'`, DecisionAllow},
		{`ruby -e 'system("rm docs/#{name}")'; ls .githooks`, DecisionAllow},
	})
}

func TestDecideGuardReadsTheOtherQuotesOfPerlAndRuby(t *testing.T) {
	checkGuardCases(t, []guardCase{
		{`ruby -e '%x{rm .githooks/pre-push}'`, DecisionAsk},
		{`ruby -e '%x(git push --force)'`, DecisionBlock},
		{`ruby -e 'system(%q[mv a .githooks/pre-push])'`, DecisionAsk},
		{`ruby -e 'system(*%w[git push --force])'`, DecisionBlock},
		{`ruby -e 'File.delete(%q(.githooks/pre-push))'`, DecisionAsk},
		{"ruby -e '%x{rm .githooks/#{name}}'", DecisionAsk},
		{"ruby -e '%x(rm .githooks/#{name(1)})'", DecisionAsk},
		{"perl -e 'qx{git push @{[1]} --force}'", DecisionBlock},
		{`perl -e 'qx{rm .githooks/pre-push}'`, DecisionAsk},
		{`perl -e 'qx/git push --force/'`, DecisionBlock},
		{`perl -e 'system(qq{mv a .githooks/pre-push})'`, DecisionAsk},
		{`perl -e 'system qw(git push --force)'`, DecisionBlock},
		{`perl -e 'unlink q(.githooks/pre-push)'`, DecisionAsk},
		{`perl -e 'unlink qw(a .githooks/pre-push)'`, DecisionAsk},

		{`ruby -e 'puts %x{cat .githooks/pre-push}'`, DecisionAllow},
		{`ruby -e 'puts 7 % 3; puts File.read(%q(.githooks/pre-push))'`, DecisionAllow},
		{`perl -ne 'print if /q(uit|x)/' .githooks/pre-push`, DecisionAllow},
		{`perl -e 'print qx(git status)'`, DecisionAllow},
	})
}

func TestDecideGuardKnowsAModuleByItsOtherName(t *testing.T) {
	checkGuardCases(t, []guardCase{
		{`python3 -c 'import subprocess as sp; sp.run(["git", "push", "--force"])'`, DecisionBlock},
		{`python3 -c 'import subprocess as sp; sp.run(["mv", ".githooks/pre-push", "/tmp/x"])'`, DecisionAsk},
		{`python3 -c 'import subprocess as sp; sp.run(command + [".githooks/pre-push"])'`, DecisionAsk},
		{`python3 -c 'from subprocess import run as r; r(["git", "push", "--force"])'`, DecisionBlock},
		{`python3 -c 'from subprocess import run as r; r(["mv", ".githooks/pre-push", "/tmp/x"])'`, DecisionAsk},
		{`python3 -c 'r = subprocess.run; r(["git", "push", "--force"])'`, DecisionBlock},
		{`python3 -c 'import shutil as sh; sh.move("a", ".githooks/pre-push")'`, DecisionAsk},
		{`python3 -c 'from shutil import move; move("a", ".githooks/pre-push")'`, DecisionAsk},
		{`python3 -c 'from shutil import move as m; m("a", ".githooks/pre-push")'`, DecisionAsk},
		{`python3 -c 'import os as o; o.replace("a", ".githooks/pre-push")'`, DecisionAsk},
		{`python3 -c 'from os import remove as r; r(".githooks/pre-push")'`, DecisionAsk},
		{`python3 -c 'getattr(os, name)(".githooks/pre-push")'`, DecisionAsk},
		{`python3 -c '__import__("os").replace("a", ".githooks/pre-push")'`, DecisionAsk},
		{`node -e 'const c = require("child_process"); c.execSync("git push --force")'`, DecisionBlock},
		{`node -e 'const c = require("node:child_process"); c.exec(command + ".githooks/pre-push")'`, DecisionAsk},
		{`node -e 'const { execSync: x } = require("child_process"); x("git push --force")'`, DecisionBlock},
		{`node -e 'const { exec: x } = require("child_process"); x(command + ".githooks/pre-push")'`, DecisionAsk},
		{`bun -e 'import { execSync as x } from "child_process"; x("git push --force")'`, DecisionBlock},
		{`bun -e 'import * as c from "child_process"; c.execSync("git push --force")'`, DecisionBlock},

		{`python3 -c 'import subprocess as sp; sp.run(["ls", ".claude"])'`, DecisionAllow},
		{`python3 -c 'import numpy as np; np.array(json.load(open(".claude/settings.json")))'`, DecisionAllow},
	})
}

func TestDecideGuardJudgesTheCommandsThatOtherCodeHolds(t *testing.T) {
	checkGuardCases(t, []guardCase{
		{`python3 -c 'c = ["git", "push", "--force"]; subprocess.run(c)'`, DecisionBlock},
		{`python3 -c 'c = ["git", "push"]; c = c + ["--force"]; subprocess.run(["git", "commit", "--no-verify", *c])'`, DecisionBlock},
		{`python3 -c 'c = "mv a .githooks/pre-push"; os.system(c)'`, DecisionAsk},
		{`python3 -c 'c = "cd .githooks && mv a pre-push"; subprocess.run(c, shell=True)'`, DecisionAsk},
		{`python3 -c 'subprocess.run(shlex.split("mv a .githooks/pre-push"))'`, DecisionAsk},
		{`python3 -c 'os.system("""mv a .githooks/pre-push""")'`, DecisionAsk},
		{`python3 -c 'asyncio.run(asyncio.create_subprocess_exec("git", "push", "--force"))'`, DecisionBlock},
		{`python3 -c 'asyncio.create_subprocess_shell("mv a .githooks/pre-push")'`, DecisionAsk},
		{`python3 -c 'asyncio.create_subprocess_exec(*c, ".githooks/pre-push")'`, DecisionAsk},
		{`node -e 'const c = "mv a .githooks/pre-push"; execSync(c)'`, DecisionAsk},
		{`deno eval 'new Deno.Command("mv", { args: ["a", ".githooks/pre-push"] })'`, DecisionAsk},

		{`python3 -c 'c = ["ls", ".claude"]; subprocess.run(c); os.chdir("/tmp")'; rm .githooks/pre-push`, DecisionAsk},
		{`python3 -c 'subprocess.run(["git", "log", "--format=%h %s", "--", ".claude"], cwd=root, check=True)'`, DecisionAllow},
		{`python3 -c 'p = subprocess.run(["git", "status"], stdout=subprocess.PIPE); d = ".claude/settings.json"; print(open(d).read())'`, DecisionAllow},
		{`python3 -c 'note = "rm .githooks/pre-push"; open("/tmp/a", "w").write(note)'`, DecisionAllow},
		{"python3 - <<'EOF'\nopen('a.py', 'w').write('run([\"git\", \"push\", \"--force\"])')\nEOF", DecisionAllow},
		{"python3 - <<'EOF'\nopen('a.py', 'w').write('''\nc = [\"git\", \"push\", \"--force\"]\nsubprocess.run(c)\n''')\nEOF", DecisionAllow},
	})
}

func TestDecideGuardLetsOtherCodeReadAGuardRailAndWriteElsewhere(t *testing.T) {
	checkGuardCases(t, []guardCase{
		{`python3 -c 'import shutil; print(shutil.which("git")); print(open(".claude/settings.json").read())'`, DecisionAllow},
		{`python3 -c 'd = json.load(open(".claude/settings.json")); os.makedirs("out", exist_ok=True)'`, DecisionAllow},
		{`python3 -c 'print(open(".claude/settings.json", encoding="utf-8").read()); json.dump({}, open("/tmp/a.json", "w"))'`, DecisionAllow},
		{`python3 -c 'Path("/tmp/a").write_text(Path(".githooks/pre-push").read_text())'`, DecisionAllow},
		{`node -e 'fs.writeFileSync("/tmp/a", fs.readFileSync(".claude/settings.json", "utf8"))'`, DecisionAllow},

		{`python3 -c 'open(".claude/settings.json", "r+").write("x")'`, DecisionAsk},
		{`python3 -c 'open(".claude/settings.json").read(); open(".claude/settings.json", "w")'`, DecisionAsk},
		{`python3 -c 'Path(".githooks/pre-push").write_text("x")'`, DecisionAsk},
		{`python3 -c 'import shutil; shutil.copy("a", ".githooks/pre-push")'`, DecisionAsk},
		{`python3 -c 'os.truncate(open(".githooks/pre-push").fileno(), 0)'`, DecisionAsk},
		{`python3 -c 'f = open(".githooks/pre-push"); os.remove(f.name)'`, DecisionAsk},

		{`lua -e 'print("the system (x)"); print(".githooks/pre-push")'`, DecisionAllow},
	})
}

func TestDecideGuardKnowsAGuardRailThatOtherCodeSpellsInParts(t *testing.T) {
	checkGuardCases(t, []guardCase{
		{`python3 -c 'open("\x2egithooks/pre-push", "w")'`, DecisionAsk},
		{`python3 -c 'os.remove(".\147ithooks/pre-push")'`, DecisionAsk},
		{`node -e 'fs.unlinkSync("\u002egithooks/pre-push")'`, DecisionAsk},
		{`node -e 'fs.unlinkSync("\u{2e}githooks/pre-push")'`, DecisionAsk},
		{`perl -e 'unlink "\x{2e}githooks/pre-push"'`, DecisionAsk},
		{`python3 -c 'open(".git" + "hooks/pre-push", "w")'`, DecisionAsk},
		{`python3 -c 'open(".git"+r"hooks/pre-push", "w")'`, DecisionAsk},
		{`echo '"""a note"""; open(".git" + "hooks/pre-push", "w")' | python3`, DecisionAsk},
		{`php -r 'unlink(".git" . "hooks/pre-push");'`, DecisionAsk},
		{`python3 -c 'os.remove(".git" "hooks/pre-push")'`, DecisionAsk},
		{`lua -e 'os.remove(".git" .. "hooks/pre-push")'`, DecisionAsk},
		{"node -e 'fs.unlinkSync(\".git\" + `hooks/pre-push`)'", DecisionAsk},
		{`powershell -c 'Remove-Item (".git" + "hooks\pre-push")'`, DecisionAsk},
		{`python3 -c 'eval("os.rem" + "ove")(".githooks/pre-push")'`, DecisionAsk},

		{`python3 -c 'print(open(".git" + "hooks/pre-push").read())'`, DecisionAllow},
		{`python3 -c 'print(open("\x2egithooks/pre-push").read())'`, DecisionAllow},
		{`python3 -c 'open("a.md", "w").write("a" + "b")'; ls .githooks`, DecisionAllow},
		{`python3 -c 'open(r"\x2egithooks/pre-push", "w")'`, DecisionAllow},
	})
}

func TestDecideGuardReadsRareCallsOfOtherCode(t *testing.T) {
	checkGuardCases(t, []guardCase{
		{`python3 -c 'os.system("rm docs/a " + 5)'; ls .githooks`, DecisionAsk},
		{`echo 'open(".githooks/x", "w")' | python3 -`, DecisionAsk},
		{`./run python3 -c 'open(".githooks/pre-push", "w")'`, DecisionAsk},
		{`node -e 'execFileSync("rm", ["docs/a", x])'; ls .githooks`, DecisionAsk},

		{"node -e 'fs.writeFileSync(\"docs/a\", `rm .githooks/pre-push`)'", DecisionAllow},
		{`python3 -c 'os.system("git push origin " + ref, "--force")'`, DecisionAllow},
		{`perl -e 'system "mv a " . "docs/b"'; ls .githooks`, DecisionAllow},
		{`python3 -c 'os.system("rm docs/" + a, x)'; ls .githooks`, DecisionAllow},
	})
}

func TestCommandOfCall(t *testing.T) {
	for _, tc := range []struct {
		items   []string
		want    string
		isWhole bool
	}{
		{[]string{`"rm a"`}, "rm a", true},
		{[]string{`"rm"`, `'a b'`}, "rm 'a b'", true},
		{[]string{`"rm"`, "x"}, `rm "$argument"`, false},
		{[]string{"x", `"a"`}, `"$argument" a`, false},
		{[]string{`f"{x}"`, `"a"`}, "'{x}' a", false},
		{[]string{`f"rm"`, `"{x}"`}, "rm '{x}'", true},
		{[]string{`"$x"`, `"a"`}, "'$x' a", false},
		{[]string{`f"rm {x}"`}, "rm {x}", false},
	} {
		if got, isWhole := commandOfCall(tc.items); got != tc.want || isWhole != tc.isWhole {
			t.Errorf("commandOfCall(%q) = %s, %t, want %s, %t", tc.items, got, isWhole, tc.want, tc.isWhole)
		}
	}
}

func TestRestOfCall(t *testing.T) {
	for _, tc := range []struct {
		after    string
		isInList bool
		want     string
	}{
		{` + ref)`, false, "$argument"},
		{` + ref, "--force")`, false, "$argument"},
		{` + "a b" + c)`, false, "a b$argument"},
		{`, "a b", c)`, false, ` 'a b' $argument`},
		{`, "a b", c], cwd=d)`, true, ` 'a b' $argument`},
		{` + ref, "a"], "b")`, true, " $argument a"},
		{`)`, false, "$argument"},
	} {
		if got := restOfCall(tc.after, tc.isInList); got != tc.want {
			t.Errorf("restOfCall(%s, %t) = %q, want %q", tc.after, tc.isInList, got, tc.want)
		}
	}
}
