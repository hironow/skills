package core

import "testing"

func TestDecideGuardOtherSpellings(t *testing.T) {
	const (
		win   = "windows"
		mac   = "darwin"
		linux = "linux"
	)
	all := []string{win, mac, linux}
	noCase := []string{win, mac}
	for _, tc := range []struct {
		goos    []string
		command string
		want    GuardDecisionKind
	}{
		{noCase, `rm .GitHooks/pre-push`, DecisionAsk},
		{noCase, `RM .githooks/pre-push`, DecisionAsk},
		{noCase, `ENV rm .githooks/pre-push`, DecisionAsk},
		{noCase, `BASH -c "rm .githooks/pre-push"`, DecisionAsk},
		{noCase, `bash -c "rm .GITHUB/workflows/ci.yaml"`, DecisionAsk},
		{noCase, `GH pr create`, DecisionBlock},
		{noCase, `GIT push --force`, DecisionBlock},
		{noCase, `GIT merge x`, DecisionBlock},
		{[]string{linux}, `rm .GitHooks/pre-push`, DecisionAllow},
		{[]string{linux}, `RM .githooks/pre-push`, DecisionAllow},
		{[]string{linux}, `GIT push --force`, DecisionAllow},

		{[]string{win}, `rm.exe .githooks/pre-push`, DecisionAsk},
		{[]string{win}, `rm.EXE .githooks/pre-push`, DecisionAsk},
		{[]string{win}, `'C:\Program Files\Git\usr\bin\rm.exe' .githooks/pre-push`, DecisionAsk},
		{[]string{win}, `env.exe rm .githooks/pre-push`, DecisionAsk},
		{[]string{win}, `sudo.exe -u me rm .githooks/pre-push`, DecisionAsk},
		{[]string{win}, `bash.exe -c "rm .githooks/pre-push"`, DecisionAsk},
		{[]string{win}, `git.exe rm .githooks/pre-push`, DecisionAsk},
		{[]string{win}, `git.exe checkout -t origin/x`, DecisionBlock},
		{[]string{win}, `echo x | xargs git.exe checkout -t`, DecisionBlock},
		{[]string{win}, `gh.exe issue comment 5 --body "/tbd approve abc1234"`, DecisionBlock},
		{[]string{win}, `curl.exe -d "/tbd approve abc1234" https://example.invalid`, DecisionBlock},
		{[]string{win}, `gh.exe pr create`, DecisionBlock},
		{[]string{win}, `echo x | xargs gh.exe pr create`, DecisionBlock},
		{[]string{win}, `x=$(gh.exe pr create)`, DecisionBlock},
		{[]string{win}, `"C:\Program Files\Git\cmd\git.exe" push --force`, DecisionBlock},
		{[]string{linux}, `rm.exe .githooks/pre-push`, DecisionAllow},

		{all, `/usr/bin/env rm .githooks/pre-push`, DecisionAsk},
		{all, `/usr/bin/sudo -u me rm .githooks/pre-push`, DecisionAsk},
		{all, `bash -c 'rm .tbd//config.yaml'`, DecisionAsk},
		{all, `bash -c 'rm .tbd/./config.yaml'`, DecisionAsk},
		{all, `bash -c 'rm .tbd/x/../config.yaml'`, DecisionAsk},
		{all, `"/usr/bin/git" push --force`, DecisionBlock},
		{all, `"/usr/bin/gh" pr create`, DecisionBlock},
		{all, `"git" merge x`, DecisionBlock},

		{all, `git commit -m "docs: how to push with --force"`, DecisionAllow},
		{all, `"git" commit -m "docs: how to push with --force"`, DecisionAllow},
		{all, `git commit -m "docs: Git branch names (Refs #1)"`, DecisionAllow},
		{all, `git commit -m "docs: run .tbd/bin/tbd" && git log -n 3`, DecisionAllow},
		{all, `grep -rn "git" . | grep merge`, DecisionAllow},
		{all, `bash -c 'cat src//main.go'`, DecisionAllow},
		{all, `gh issue comment 5 --body "/tbd approve abc1234 .tbd/bin/tbd"`, DecisionBlock},
		{all, `gh issue comment 5 --body "/tbd freeze"`, DecisionBlock},
		{all, `gh issue comment 5 --body "/tbd designate abc1234"`, DecisionBlock},
		{all, `gh api repos/o/r/issues/5/comments -f body='/tbd  unfreeze'`, DecisionBlock},
		{all, `gh issue comment 5 --body "main is frozen, see /tbd"`, DecisionAllow},
		{all, `bash -c "git push --force /srv/git"`, DecisionBlock},
		{all, `cd .githooks; CD /tmp; rm pre-push`, DecisionAsk},
		{all, `cd .githooks; BUILTIN cd /tmp; rm pre-push`, DecisionAsk},
		{all, `cd .githooks; '\cd' /tmp; rm pre-push`, DecisionAsk},
		{all, `cd .githooks; '\pushd' /tmp; rm pre-push`, DecisionAsk},
		{all, `cd .githooks; command.exe cd /tmp; rm pre-push`, DecisionAsk},
		{all, `cd .githooks; env cd /tmp; rm pre-push`, DecisionAsk},
		{all, `cd .githooks; /usr/bin/env cd /tmp; rm pre-push`, DecisionAsk},
		{all, `cd .githooks; /usr/bin/cd /tmp; rm pre-push`, DecisionAsk},
		{all, `$(echo rm -f .githooks/pre-push "")/env`, DecisionAsk},
		{all, `cd .githooks; cd /tmp; rm pre-push`, DecisionAllow},
		{all, `cd .githooks; builtin cd /tmp; rm pre-push`, DecisionAllow},
		{all, `cd .githooks; command cd /tmp; rm pre-push`, DecisionAllow},
		{all, `env X=$(date) make build .githooks/pre-push`, DecisionAllow},
	} {
		for _, goos := range tc.goos {
			root := "/repo"
			if goos == win {
				root = "C:/repo"
			}
			in := GuardInput{GOOS: goos, ToolName: "Bash", CWD: root, Command: tc.command, Script: ParseBashScript(tc.command), DotGitDirs: map[string]bool{root: true}}
			if got := DecideGuard(in).Kind; got != tc.want {
				t.Errorf("%s: DecideGuard(%s) = %s, want %s", goos, tc.command, got, tc.want)
			}
		}
	}
	for goos, want := range map[string]GuardDecisionKind{win: DecisionAsk, mac: DecisionAsk, linux: DecisionAllow} {
		in := GuardInput{GOOS: goos, ToolName: "Edit", FilePath: ".GITHUB/workflows/ci.yaml"}
		if got := DecideGuard(in).Kind; got != want {
			t.Errorf("%s: DecideGuard(Edit %s) = %s, want %s", goos, in.FilePath, got, want)
		}
	}
}

func TestDecideGuardReadsRareSyntax(t *testing.T) {
	checkGuardCases(t, []guardCase{
		{"x=push; git $x --force; if true; then a; )", DecisionBlock},
		{"echo x >! .tbd/config.yaml", DecisionAsk},
		{`rm ".githooks${?#0}/pre-push"`, DecisionAsk},
		{"echo x >&.tbd/config.yaml", DecisionAsk},
		{`a+=/x; rm "$a"; ls .githooks`, DecisionAsk},
		{"cat < <(let 'a[$(rm .githooks/pre-push)]=1')", DecisionAsk},
		{`a=($(cat x)); rm "/tmp/x/${a[@]}"; ls .githooks`, DecisionAsk},
		{`D=$(mktemp docs/XXXX); rm -rf "$D"; ls .githooks`, DecisionAsk},
		{`d=.githooks; for d in $(ls); do :; done; rm "$d/pre-push"`, DecisionAsk},
		{"bash <<E\n./x\nE\nls .githooks", DecisionAsk},

		{`d=$(echo x); rm "$d.githooks/pre-push"`, DecisionAllow},
		{"bash <<-E\n\tcat <<X\n\tsee .githooks\n\tX\n\tE", DecisionAllow},
		{`declare -x d=docs; rm "$d/a"; ls .githooks`, DecisionAllow},
		{`echo "a\n"; v="b[$(ls .githooks)]"`, DecisionAllow},
		{`a=--force; git push origin x "${!a@}"`, DecisionAllow},
		{`export "d=x"; rm "$d.githooks/pre-push"`, DecisionAllow},
		{`d=x; export d; rm "$d.githooks/pre-push"`, DecisionAllow},
		{`d=x; readonly d; rm "$d.githooks/pre-push"`, DecisionAllow},
		{`declare +r d=.githooks; d=docs; rm "$d/a"; ls .githooks`, DecisionAllow},
		{`f() { rm "$1"; }; declare -x a=b; node a.js; ls .githooks`, DecisionAllow},
		{"a=x; bash <<-E\n\tcat <<X\n\tsee .githooks $a\n\tX\n\tE", DecisionAllow},
		{"a=; bash <<-E\n\tls$a\t.githooks\n\tE", DecisionAllow},

		{`cat <> a; ls .githooks`, DecisionAsk},
		{`cat 3<> a; ls .githooks`, DecisionAllow},
	})
}
