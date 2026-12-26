package core

import (
	"slices"
	"testing"
)

func TestDecideGuardKnowsThatADirectoryCanBeMissing(t *testing.T) {
	for _, tc := range []guardCase{
		{`cd .githooks; cd /none; rm pre-push`, DecisionAsk},
		{"cd .githooks\ncd ../none\nrm pre-push", DecisionAsk},
		{`cd .githooks; pushd /none; rm pre-push`, DecisionAsk},
		{`cd .githooks; cd /none; cd sub; rm ../pre-push`, DecisionAsk},
		{`cd .githooks; cd /none; cd /tmp; cd -; rm pre-push`, DecisionAsk},
		{`cd .githooks/x; cd /none; cd ..; rm pre-push`, DecisionAsk},
		{`cd .githooks; cd /none || rm pre-push`, DecisionAsk},
		{`cd .githooks; ! cd /none && rm pre-push`, DecisionAsk},
		{`cd .githooks; if ! cd /none; then rm pre-push; fi`, DecisionAsk},
		{`cd .githooks; { ! cd /none; } && rm pre-push`, DecisionAsk},
		{`cd .githooks; cd /none && ls; rm pre-push`, DecisionAsk},
		{`cd .githooks; if cd /none; then ls; fi; rm pre-push`, DecisionAsk},
		{`cd .githooks; cd /none & rm pre-push`, DecisionAsk},
		{`cd .githooks; cd /none | rm pre-push`, DecisionAsk},
		{`cd .githooks; cd() { return 0; }; cd /none && rm pre-push`, DecisionAsk},
		{`cd() { builtin cd .githooks; }; cd /tmp; rm pre-push`, DecisionAsk},
		{`cd .githooks; for c in cd ls; do $c /none && rm pre-push; done`, DecisionAsk},
		{`cd .githooks; for d in /none /tmp; do cd $d || rm pre-push; done`, DecisionAsk},
		{`cd .githooks; cd /none; true && rm pre-push`, DecisionAsk},
		{`pushd /none; cd .githooks; popd; rm pre-push`, DecisionAsk},
		{`cd /none; pushd "$x"; popd; rm a; ls .githooks`, DecisionAllow},
		{`pushd .githooks; pushd /none; cd /tmp; popd; rm pre-push`, DecisionAsk},
		{`pushd .githooks; pushd /none; popd; pushd; rm pre-push`, DecisionAsk},
		{`cd .githooks; cd /none || true; rm pre-push`, DecisionAsk},
		{`cd .githooks; true || f() { cd /none || exit; }; f; rm pre-push`, DecisionAsk},
		{`cd .githooks; if false; then f() { cd /tmp; }; fi; f; rm pre-push`, DecisionAsk},
		{`cd .githooks; f() { cd /tmp; }; unset -f f; f; rm pre-push`, DecisionAsk},
		{`cd .githooks; f() { cd /tmp; }; unset -f "$n"; f; rm pre-push`, DecisionAsk},
		{`cd /none; ! cd .githooks && f() { :; } || rm pre-push`, DecisionAsk},
		{`cd /none; ! cd .githooks && true | f() { :; } || rm pre-push`, DecisionAsk},
		{`cd /none; ! cd .githooks && f() { :; } && g() { :; } || rm pre-push`, DecisionAsk},
		{`cd .githooks; cd /tmp; cd /none; cd -; rm pre-push`, DecisionAsk},
		{`cd /tmp; cd "$x"; cd /none; cd -; rm a; ls .githooks`, DecisionAsk},
		{`cd "$x"; pushd /none; popd; rm a; ls .githooks`, DecisionAsk},

		{`cd /tmp; cd /; cd /none; cd -; rm a; ls /repo/.githooks`, DecisionAllow},
		{`cd .githooks; cd /none; cd /tmp; rm pre-push`, DecisionAllow},
		{`cd .githooks; cd ..; rm notes.txt`, DecisionAllow},
		{`cd .githooks; cd /none && rm pre-push`, DecisionAllow},
		{`cd .githooks; cd /none 2>/dev/null && ls && rm pre-push`, DecisionAllow},
		{`cd .githooks; cd /none || exit; rm pre-push`, DecisionAllow},
		{`cd .githooks; cd /none || { echo no; exit 1; }; rm pre-push`, DecisionAllow},
		{`cd .githooks; if cd /none; then rm pre-push; fi`, DecisionAllow},
		{`cd .githooks; if ! cd /none; then exit; fi; rm pre-push`, DecisionAllow},
		{`cd .githooks; for d in /none /tmp; do cd $d && rm pre-push; done`, DecisionAllow},
		{`cd .githooks; f() { cd /none || exit; }; f; rm pre-push`, DecisionAllow},
		{`cd .githooks; f() { cd /tmp; }; false && f() { cd /tmp/x || exit; }; f; rm pre-push`, DecisionAllow},
		{`cd .githooks; f() { cd /tmp; }; unset g; f; rm pre-push`, DecisionAllow},
		{`pushd /tmp; cd /repo/.githooks; popd; rm notes.txt`, DecisionAllow},
		{`pushd /none; ls; popd; rm notes.txt; ls .githooks`, DecisionAllow},
		{`pushd "$x"; ls; popd; rm notes.txt; ls .githooks`, DecisionAllow},
		{`pushd "$x"; pushd "$y"; popd; popd; rm notes.txt; ls .githooks`, DecisionAllow},
		{`cd /none; rm notes.txt`, DecisionAllow},
		{`cd .githooks; cd /none && f() { :; } | rm pre-push`, DecisionAllow},
		{`cd .githooks; cd /none && f() { :; } && rm pre-push`, DecisionAllow},
		{`cd /none; cd -; rm notes.txt`, DecisionAllow},
		{`cd /none; git push origin HEAD:refs/heads/queue/x; rm notes.txt`, DecisionAllow},
	} {
		in := GuardInput{GOOS: "linux", ToolName: "Bash", CWD: "/repo", Command: tc.command, Script: ParseBashScript(tc.command)}
		if dirs := ResolveGuardLookups(in).Dirs; !slices.Contains(dirs, "/repo") {
			t.Fatalf("ResolveGuardLookups(%s) asks for %v, want /repo too", tc.command, dirs)
		}
		in.DotGitDirs = map[string]bool{"/repo": true}
		in.Directories = map[string]bool{"/": true, "/tmp": true, "/repo": true, "/repo/.githooks": true, "/repo/.githooks/x": true}
		if got := DecideGuard(in); got.Kind != tc.want {
			t.Errorf("DecideGuard(%s) = %s (%s), want %s", tc.command, got.Kind, got.Reason, tc.want)
		}
	}
}

func TestDiskPath(t *testing.T) {
	for _, tc := range []struct{ goos, dir, want string }{
		{"windows", "/c/work/repo", "c:/work/repo"},
		{"windows", "/c", "c:/"},
		{"windows", "/c/", "c:/"},
		{"windows", "C:/work", "C:/work"},
		{"windows", "/tmp", "C:/Temp"},
		{"windows", "/tmp/x", "C:/Temp/x"},
		{"windows", "/usr/bin", "/usr/bin"},
		{"windows", "/", "/"},
		{"windows", "~", "C:/home/me"},
		{"windows", "~/x", "C:/home/me/x"},
		{"linux", "/c/work", "/c/work"},
		{"linux", "/tmp/x", "/tmp/x"},
		{"linux", "~/x", "C:/home/me/x"},
		{"linux", "~other/x", "~other/x"},
	} {
		if got := DiskPath(tc.goos, tc.dir, "C:/home/me", "C:/Temp"); got != tc.want {
			t.Errorf("DiskPath(%s, %s) = %s, want %s", tc.goos, tc.dir, got, tc.want)
		}
	}
}

func TestResolveGuardLookupsAsksForTheHomeDirectory(t *testing.T) {
	command := `cd .githooks; cd ~; rm x.txt; cd ~/work; rm y.txt`
	in := GuardInput{GOOS: "linux", ToolName: "Bash", CWD: "/repo", Command: command, Script: ParseBashScript(command)}
	dirs := ResolveGuardLookups(in).Dirs
	in.Directories = map[string]bool{"/repo/.githooks": true}
	for _, dir := range []string{"~", "~/work"} {
		if !slices.Contains(dirs, dir) {
			t.Errorf("ResolveGuardLookups asks for %v, want %s too", dirs, dir)
		}
		in.Directories[dir] = true
	}
	if got := DecideGuard(in); got.Kind != DecisionAllow {
		t.Errorf("DecideGuard(%s) = %s (%s)", command, got.Kind, got.Reason)
	}
}

func TestResolveGuardLookupsAsksForBothDirectories(t *testing.T) {
	command := `cd /none; rm sub/x`
	in := GuardInput{GOOS: "linux", ToolName: "Bash", CWD: "/repo", Command: command, Script: ParseBashScript(command)}
	dirs := ResolveGuardLookups(in).Dirs
	for _, want := range []string{"/none", "/none/sub", "/repo/sub"} {
		if !slices.Contains(dirs, want) {
			t.Errorf("ResolveGuardLookups(%s) asks for %v, want %s too", command, dirs, want)
		}
	}
}

func TestDecideGuardFollowsPushdAndPopd(t *testing.T) {
	checkGuardCases(t, []guardCase{
		{`pushd docs >/dev/null && rm old.md; popd; rm README.bak; ls .githooks`, DecisionAllow},
		{`pushd .githooks; ls; popd; rm pre-push`, DecisionAllow},
		{`pushd a; pushd b; popd; popd; rm x; ls .githooks`, DecisionAllow},
		{`for d in a b; do pushd "$d"; rm x; popd; done; rm y; ls .githooks`, DecisionAllow},

		{`cd .githooks; pushd /tmp; popd; rm pre-push`, DecisionAsk},
		{`cd .githooks; pushd /tmp; pushd; rm pre-push`, DecisionAsk},
		{`cd .githooks; pushd /tmp; pushd +1; rm pre-push`, DecisionAsk},
		{`cd .githooks; pushd /tmp; pushd /; popd +0; popd; rm pre-push`, DecisionAsk},
		{`cd .githooks; pushd /tmp; popd -n; rm pre-push`, DecisionAsk},
		{`cd .githooks; pushd -n /tmp; rm pre-push`, DecisionAsk},
		{`cd .githooks; pushd /tmp; cd /; popd; rm pre-push`, DecisionAsk},
		{`cd .githooks; [ -d x ] && pushd /tmp; popd; rm pre-push`, DecisionAsk},
		{`cd .githooks; pushd /tmp; (popd; rm pre-push)`, DecisionAsk},
		{`popd; rm x; ls .githooks`, DecisionAsk},
		{`cd .githooks; pushd /tmp; pushd /; dirs -c; popd; rm pre-push`, DecisionAsk},
		{`cd .githooks; pushd /tmp; popd; cd -; cd -; rm pre-push`, DecisionAsk},

		{`cd .githooks; popd /tmp; rm pre-push`, DecisionAsk},
		{`pushd "$x"; popd; cd -; rm a; ls .githooks`, DecisionAsk},
		{`pushd docs; popd; cd -; rm a; ls .githooks`, DecisionAllow},
	})
}

func TestDecideGuardKnowsRarePlaces(t *testing.T) {
	checkGuardCases(t, []guardCase{
		{`f() { cd "$1"; }; "$X" .githooks; rm pre-push`, DecisionAsk},
		{`rm "~/$n"; ls .githooks`, DecisionAsk},
		{"cd ../..; rm -rf repo", DecisionAsk},
		{`rm "$X"; ls .tbd//bin`, DecisionAsk},
		{"git -C '$X' rm a; ls .githooks", DecisionAsk},
		{`cd /tmp && rm "$X"; ls .githooks`, DecisionAsk},
		{"ls docs | { xargs rm; } < a; ls .githooks", DecisionAsk},

		{"x=; { echo a; } > $x", DecisionAllow},

		{`cd "$x"; cd docs; rm a; ls .githooks`, DecisionAsk},
		{`cd "$x"; cd /tmp; rm a; ls .githooks`, DecisionAllow},
	})
}

func TestWorkDirsEquals(t *testing.T) {
	same := func() workDirs {
		return workDirs{cwd: "/a", otherDirs: []string{"/b"}, left: []workDirs{{cwd: "/c"}}}
	}
	if !same().equals(same()) {
		t.Error("the same directories differ")
	}
	for name, change := range map[string]func(*workDirs){
		"another directory":       func(d *workDirs) { d.cwd = "/x" },
		"an unknown directory":    func(d *workDirs) { d.cwdUnresolved = true },
		"a pushd that can fail":   func(d *workDirs) { d.leaves.canFail = true },
		"another possible one":    func(d *workDirs) { d.otherDirs = []string{"/x"} },
		"another one left behind": func(d *workDirs) { d.left = []workDirs{{cwd: "/x"}} },
	} {
		changed := same()
		change(&changed)
		if same().equals(changed) || changed.equals(same()) {
			t.Errorf("%s makes no difference", name)
		}
	}
}
