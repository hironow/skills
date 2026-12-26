package core

import (
	"strings"
	"testing"
)

// inHereDoc hands a code to a command as a here-document.
func inHereDoc(command string, code ...string) string {
	return command + " <<'EOF'\n" + strings.Join(code, "\n") + "\nEOF"
}

func TestDecideGuardLetsCodePrintAnyText(t *testing.T) {
	var cases []guardCase
	for _, text := range []string{
		"refuses a git merge", "git merge", "do not git push --force here", "never git commit --no-verify again",
		"opens with gh pr create", "see git branch new for it",
	} {
		for _, command := range []string{
			inHereDoc("python3 -I -", "print('"+text+"')"),
			inHereDoc("python3", "print('"+text+"')"),
			inHereDoc("python3 -", "# "+text, "print(1)"),
			inHereDoc("python3 -", `"""`, text, `"""`, "import re, json", "from pathlib import Path", "print(re.sub('a', '"+text+"', Path('a.md').read_text()))"),
			inHereDoc("python3 - a.py", "import sys", "print(open(sys.argv[1], encoding='utf-8').read().count('"+text+"'))"),
			inHereDoc("python3 -", "name = 'x'", "print(f'{name}: "+text+"')"),
			inHereDoc("uv run python -", "print('"+text+"')"),
			inHereDoc("uv run --no-project python -", "print('"+text+"')"),
			inHereDoc("node -", "console.log('"+text+"')"),
			`python3 -c "print('` + text + `')"`,
			`python3 -uc 'print("` + text + `")' | head; go test ./...`,
			`python3 - <<< "print('` + text + `')"`,
			`uv run --no-project --python 3.13 python -c 'print("` + text + `")'`,
			`node -e 'console.log("` + text + `")'`,
			`node -p 'require("fs").readFileSync("a.md", "utf8").includes("` + text + `")'`,
			`bun -e 'console.log("` + text + `")'`,
			`ruby -e 'puts "` + text + `"'`,
			`ruby -rjson -e 'puts JSON.generate("` + text + `")'`,
			`perl -e 'print "` + text + `"'`,
			`perl -ne 'print if /` + text + `/' a.md`,
		} {
			cases = append(cases, guardCase{command, DecisionAllow})
		}
	}
	checkGuardCases(t, append(cases, []guardCase{
		{inHereDoc("bun run -", "console.log('git merge x')"), DecisionAllow},
		{inHereDoc("python3 -", "names = 'run', 'a.md'", "print('git merge x')"), DecisionAllow},
		{inHereDoc("python3 -", "# os.system('git merge x')", "print(1)"), DecisionAllow},
		{`node -e "const names = ['run', 'x']; console.log('git merge x')"`, DecisionAllow},
		{inHereDoc("python3 -", "import subprocess", "names = 'run', 'a.md'", "print('git merge x')"), DecisionBlock},
		{inHereDoc("python3 -", "n = 1", "print(f'{n}: the system does a git merge x')"), DecisionAllow},
		{inHereDoc("python3 -", "print(f'a {{ git merge x')"), DecisionAllow},
		{inHereDoc("python3 -", "print(f'{ {1: {2: 3}} } git merge x')"), DecisionAllow},
		{`python3 -c "open(); print('git merge x')"`, DecisionAllow},
		{inHereDoc("python3 -", strings.Repeat("open('a.md')\n", 200), "print('git merge x')"), DecisionAllow},
		{inHereDoc("python3 -", strings.Repeat("open('a.md')\n", 200), "open('run.sh', 'w').write('git merge x')"), DecisionBlock},
		{`uv; uv run -q; uv run -p; uv run -p 3.13`, DecisionAllow},
		{`uv <<< 'git merge x'`, DecisionBlock},
		{`uv tool python -c 'print("git merge x")'`, DecisionBlock},
		{`uv run -p ./helper python -c 'print("git merge x")'`, DecisionBlock},
		{`uv run -p python -c 'print("git merge x")'`, DecisionBlock},
		{`python3 -c "print('git merge x"`, DecisionBlock},
	}...))
}

func TestDecideGuardLetsCodeWriteNotes(t *testing.T) {
	checkGuardCases(t, []guardCase{
		{`perl -pi -e 's/git merge/git rebase/' /tmp/notes.md`, DecisionAllow},
		{`perl -i.bak -0pe 's/git merge/git rebase/g' /tmp/notes.md`, DecisionAllow},

		{`node -e 'fs.writeFileSync("run.sh", "git merge x")'`, DecisionBlock},
		{`bun -e 'await Bun.write("run.sh", "git merge x")'`, DecisionBlock},
		{`ruby -e 'File.write("run.sh", "git merge x")'`, DecisionBlock},
		{`ruby -e '$stdout.reopen("run.sh", "w"); puts "git merge x"'`, DecisionBlock},
		{`ruby -e 'trap("EXIT", "helper %(git merge x)")'`, DecisionBlock},
		{`perl -e 'open(F, ">run.sh"); print F "git merge x"'`, DecisionBlock},
		{`perl -pi -e 's/x/git merge x/' run.sh`, DecisionBlock},
	})
}

func TestDecideGuardFollowsTheTextOfACode(t *testing.T) {
	checkGuardCases(t, []guardCase{
		{`python3 -c "print('git merge x')" | sh`, DecisionBlock},
		{`python3 -c "print('git merge x')" > run.sh`, DecisionBlock},
		{`python3 -c "print('git merge x')" | tee run.sh`, DecisionBlock},
		{`$(python3 -c "print('git merge x')")`, DecisionBlock},
		{`eval "$(python3 -c "print('git merge x')")"`, DecisionBlock},
		{inHereDoc("python3 -", "open('/tmp/a.txt', 'w').write('git merge x')") + "\nchmod +x /tmp/a.txt; /tmp/a.txt", DecisionBlock},
		{`python3 -c "print('git merge x')" > /tmp/a.txt; bash /tmp/a.txt`, DecisionBlock},
		{inHereDoc("python3 - | bash", "print('git merge x')"), DecisionBlock},
		{inHereDoc("node - | bash", "console.log('git merge x')"), DecisionBlock},
		{`node -e 'console.log("git merge x")' > /tmp/a.txt; chmod +x /tmp/a.txt; /tmp/a.txt`, DecisionBlock},
		{inHereDoc("node -", "console.log('git merge x')") + " <>a.js", DecisionBlock},
		{inHereDoc("python3 -", "open('/tmp/a.txt', 'w').write('git merge x')") + "\nbash /tmp/a.txt", DecisionBlock},
		{inHereDoc("python3 -", "open('/tmp/a.txt', 'w').write('git merge x')") + "\ncp /tmp/a.txt run.sh", DecisionBlock},
		{inHereDoc("python3 -", "open('/tmp/a.txt', 'w').write('git merge x')", "open('/tmp/b.txt', 'w').write('git merge x')") + "\nbash /tmp/b.txt", DecisionBlock},
		{"echo 'git merge x' > a.txt\n" + inHereDoc("python3 -", "t = open('a.txt').read()", "for p in ['a.txt', 'b.txt']:", "    open(p, 'w').write(t)") + "\nbash b.txt", DecisionBlock},
		{"echo 'git merge x' > /tmp/a.txt; python3 -c \"print(open('/tmp/a.txt').read())\" | sh", DecisionBlock},
		{"echo 'git merge x' > /tmp/a.txt\n" + inHereDoc("python3 -", "open('/tmp/b.txt', 'w').write(open('/tmp/a.txt').read())") + "\nsh /tmp/b.txt", DecisionBlock},
		{`python3 -c 'print("git push --force\n")' | sh`, DecisionBlock},
		{`perl -e 'print "git push --force\n"' | sh`, DecisionBlock},
		{`node -e 'process.stdout.write("git push --force\n")' | sh`, DecisionBlock},
		{`node -e 'child_process.exec("ls"); console.log("git push --force\n")' | sh`, DecisionBlock},
		{`python3 -c 'import helper; print("git push --force\n")' | sh`, DecisionBlock},
		{`perl -pe 's/x/git push --force/' a.md > /tmp/a.txt; sh /tmp/a.txt`, DecisionBlock},
		{`perl -pi -e 's/x/git push --force/' /tmp/a.txt; sh /tmp/a.txt`, DecisionBlock},
		{inHereDoc("python3 -", `open('/tmp/a.txt', 'w').write("git push --force\n")`) + "\nsh /tmp/a.txt", DecisionBlock},

		{`python3 -c 'print("git push --force\n")'; go test ./...`, DecisionAllow},
		{`perl -pe 's/x/git push --force/' a.md | head; go test ./...`, DecisionAllow},
		{"echo 'git merge x' > /tmp/a.txt; python3 -c \"print(open('/tmp/a.txt').read())\"", DecisionAllow},
		{`echo 'git merge x' | python3 -c 'import sys; print(len(sys.stdin.read()))'`, DecisionAllow},
		{`x='git merge x'; python3 -c 'print(1)'; echo "$x"`, DecisionAllow},
	})
}

// Each of these runs a text, or can: the code calls a program or another code, or
// the guard cannot tell what the code is.
func TestDecideGuardKeepsSearchingCodeThatCanRunAText(t *testing.T) {
	var cases []guardCase
	for _, code := range []string{
		"import os; os.system('git merge x')",
		"from os import system as s; s('git merge x')",
		"import os as o; o.popen('git merge x')",
		"import os; os.execvp('sh', ['sh', '-c', 'git merge x'])",
		"import os; os.spawnlp(os.P_WAIT, 'sh', 'sh', '-c', 'git merge x')",
		"import subprocess; c = 'git merge x'; subprocess.run(c, shell=True)",
		"import subprocess; print('git merge x')",
		"import shutil; shutil.subprocess.run('git merge x', shell=True)",
		"import sys; sys.modules['subprocess'].run('git merge x', shell=True)",
		"import os; getattr(os, 'sys' + 'tem')('git merge x')",
		"import os; vars(os)['sys' + 'tem']('git merge x')",
		"import os; os.__dict__['sys' + 'tem']('git merge x')",
		"import operator, os; operator.methodcaller('sys' + 'tem', 'git merge x')(os)",
		"__import__('o' + 's').system('git merge x')",
		"exec('import helper; helper.sh(\"git merge x\")')",
		"eval(compile('helper(\"git merge x\")', '', 'eval'))",
		"import helper; helper.sh('git merge x')",
		"import json, helper; helper.sh('git merge x')",
		"from helper import sh; sh('git merge x')",
		"from json import *; from helper import *; sh('git merge x')",
		"import runpy; runpy.run_path('a.py', {'c': 'git merge x'})",
		"import urllib.request; urllib.request.urlopen('https://example.com', b'git merge x')",
		"import os; print(f'{os.system(chr(103))}', 'git merge x')",
		"import os; f = os.system; print(f'{f(\"git merge x\")}')",
		"import os; print(f'{d[\"a\"]}' + str(os.system('git merge x')))",
		"import os; \"\"\"a\"\"\"; os.system('git merge x'); \"\"\"b\"\"\"",
		"import os # \"\"\"\nos.system('git merge x')\n# \"\"\"",
		"import os; r'\\'; os.system('git merge x'); r'\\'",
		"import os; os.\uff53ystem('git merge x')",
		"print('git merge x",
	} {
		cases = append(cases, guardCase{inHereDoc("python3 -", code), DecisionBlock})
	}
	for _, code := range []string{
		"child_process.execSync('git merge x')",
		"require('child_process').execSync('git merge x')",
		"require('child' + '_process').execSync('git merge x')",
		"import('node:child_process').then(c => c.execSync('git merge x'))",
		"process.mainModule.require('child' + '_process').execSync('git merge x')",
		"process.getBuiltinModule('child' + '_process').execSync('git merge x')",
		"require('./helper.js').sh('git merge x')",
		"import { sh } from './helper.js'; sh('git merge x')",
		"eval('helper(\"git merge x\")')",
		"new Function('helper(\"git merge x\")')()",
		"''.constructor.constructor('helper(\"git merge x\")')()",
		"vm.runInThisContext('helper(\"git merge x\")')",
		"fetch('https://example.com', { method: 'POST', body: 'git merge x' })",
		"await $`git merge x`",
		"Bun.spawnSync(['sh', '-c', 'git merge x'])",
		"'a'.replace(/'/, ''); child_process.execSync('git merge x'); 'b'.replace(/'/, '')",
	} {
		cases = append(cases, guardCase{inHereDoc("node -", code), DecisionBlock}, guardCase{inHereDoc("bun -", code), DecisionBlock})
	}
	checkGuardCases(t, append(cases, []guardCase{
		{`python3 -m helper 'git merge x'`, DecisionBlock},
		{`python3 a.py 'git merge x'`, DecisionBlock},
		{`python3 -ic 'print("git merge x")'`, DecisionBlock},
		{`python3 -c "$x" 'git merge x'`, DecisionBlock},
		{`python3 -c "import $m; run('git merge x')"`, DecisionBlock},
		{"python3 - <<EOF\nimport $m\nrun('git merge x')\nEOF", DecisionBlock},
		{`python3 - 'git merge x' < a.py`, DecisionBlock},
		{inHereDoc("python3 -", "print('git merge x')") + " < a.py", DecisionBlock},
		{"python3 - <<'EOF' <>a.py\nprint('git merge x')\nEOF", DecisionBlock},
		{`echo 'git merge x' | python3 -`, DecisionBlock},
		{`echo 'git merge x' | python3`, DecisionBlock},
		{`echo 'import os; os.system("git merge x")' | PYTHONINSPECT=1 python3 -c 1`, DecisionBlock},
		{`NODE_OPTIONS='--import data:text/javascript,sh("git%20merge");"git merge x"' node -e 1`, DecisionBlock},
		{`PERL5OPT='-Mhelper=git merge x' perl -e 1`, DecisionBlock},
		{`PYTHONPATH=. python3 -c 'import json; print("git merge x")'`, DecisionBlock},
		{`export PYTHONHOME=.; python3 -c 'print("git merge x")'`, DecisionBlock},
		{`NODE_PATH=. node -e 'console.log("git merge x")'`, DecisionBlock},
		{`PERL5LIB=. perl -e 'print "git merge x"'`, DecisionBlock},
		{`PERLLIB=. perl -e 'print "git merge x"'`, DecisionBlock},
		{`RUBYLIB=. ruby -rjson -e 'puts "git merge x"'`, DecisionBlock},
		{`python2 -c 'print(input())' <<< 'git merge x'`, DecisionBlock},
		{`uv run a.py 'git merge x'`, DecisionBlock},
		{`uv run --with ./helper python -c 'print("git merge x")'`, DecisionBlock},
		{`uv run bash -c 'git merge x'`, DecisionBlock},
		{`node --require ./helper.js -e '"git merge x"'`, DecisionBlock},
		{`node -e '"git merge x"' --require ./helper.js`, DecisionBlock},
		{`node helper.js 'git merge x'`, DecisionBlock},
		{`bun run helper 'git merge x'`, DecisionBlock},
		{`php -r 'echo "git merge x";'`, DecisionBlock},
		{`osascript -e 'do shell script "git merge x"'`, DecisionBlock},

		{"ruby -e '`git merge x`'", DecisionBlock},
		{`ruby -e 'puts %x(git merge x)'`, DecisionBlock},
		{`ruby -e 'system "git merge x"'`, DecisionBlock},
		{`ruby -e 'send(:system, "git merge x")'`, DecisionBlock},
		{`ruby -e 'open("| git merge x")'`, DecisionBlock},
		{`ruby -e 'IO.popen("git merge x")'`, DecisionBlock},
		{`ruby -r./helper -e 'sh "git merge x"'`, DecisionBlock},
		{`ruby -e 'require "helper"; sh "git merge x"'`, DecisionBlock},
		{`ruby -e 'eval "sh %(git merge x)"'`, DecisionBlock},

		{"perl -e 'print `git merge x`'", DecisionBlock},
		{`perl -e 'exec "git merge x"'`, DecisionBlock},
		{`perl -e 'print qx(git merge x)'`, DecisionBlock},
		{`perl -e 'open(F, "git merge x |")'`, DecisionBlock},
		{`perl -ne 'print' 'git merge x |'`, DecisionBlock},
		{`perl -ne 'print' "$f"; f='git merge x |'`, DecisionBlock},
		{`perl -e '@ARGV = ("git merge x |"); print <>'`, DecisionBlock},
		{`perl -pe 's/x/"sh(q{git merge x})"/ee' a.md`, DecisionBlock},
		{`perl -pe 's/don.t/x/; system("git merge x"); s/won.t/x/' a.md`, DecisionBlock},
		{`perl -Mhelper -e 'sh("git merge x")'`, DecisionBlock},
		{`perl -e 'use helper; sh("git merge x")'`, DecisionBlock},
		{`perl -e 'do "./helper.pl"; sh("git merge x")'`, DecisionBlock},
	}...))
}
