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
			inHereDoc("node -", "console.log('"+text+"')"),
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
		{`node -e "const names = ['run', 'x']; console.log('git merge x')"`, DecisionAllow},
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
		{inHereDoc("node - | bash", "console.log('git merge x')"), DecisionBlock},
		{`node -e 'console.log("git merge x")' > /tmp/a.txt; chmod +x /tmp/a.txt; /tmp/a.txt`, DecisionBlock},
		{inHereDoc("node -", "console.log('git merge x')") + " <>a.js", DecisionBlock},
		{`perl -e 'print "git push --force\n"' | sh`, DecisionBlock},
		{`node -e 'process.stdout.write("git push --force\n")' | sh`, DecisionBlock},
		{`node -e 'child_process.exec("ls"); console.log("git push --force\n")' | sh`, DecisionBlock},
		{`perl -pe 's/x/git push --force/' a.md > /tmp/a.txt; sh /tmp/a.txt`, DecisionBlock},
		{`perl -pi -e 's/x/git push --force/' /tmp/a.txt; sh /tmp/a.txt`, DecisionBlock},

		{`perl -pe 's/x/git push --force/' a.md | head; go test ./...`, DecisionAllow},
	})
}

// Each of these runs a text, or can: the code calls a program or another code, or
// the guard cannot tell what the code is.
func TestDecideGuardKeepsSearchingCodeThatCanRunAText(t *testing.T) {
	var cases []guardCase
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
		{`NODE_OPTIONS='--import data:text/javascript,sh("git%20merge");"git merge x"' node -e 1`, DecisionBlock},
		{`PERL5OPT='-Mhelper=git merge x' perl -e 1`, DecisionBlock},
		{`NODE_PATH=. node -e 'console.log("git merge x")'`, DecisionBlock},
		{`PERL5LIB=. perl -e 'print "git merge x"'`, DecisionBlock},
		{`PERLLIB=. perl -e 'print "git merge x"'`, DecisionBlock},
		{`RUBYLIB=. ruby -rjson -e 'puts "git merge x"'`, DecisionBlock},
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
