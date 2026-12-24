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
