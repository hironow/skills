package core

import "testing"

func TestDecideGuardNamesOfTheSameFile(t *testing.T) {
	const (
		win   = "windows"
		mac   = "darwin"
		linux = "linux"
	)
	dotGit := map[string]bool{"/repo": true, "C:/repo": true, "/mnt/c/repo": true, "/mnt/data/repo": true, "/mnt/c/repo/.Claude/plugins/p": true, "/mnt/c/repo/.Claude/Worktrees/w": true}
	for _, tc := range []struct {
		goos, tool, cwd, input string
		want                   GuardDecisionKind
	}{
		// Windows drops the dots and spaces that a name ends with.
		{win, "Edit", "", "C:/repo/.claude./settings.json", DecisionAsk},
		{win, "Edit", "", "C:/repo/.claude /settings.json", DecisionAsk},
		{win, "Edit", "", "C:/repo/.tbd/config.yaml. .", DecisionAsk},
		{win, "Edit", "", "C:/repo./.githooks/pre-push", DecisionAsk},
		{win, "Bash", "C:/repo", "rm .claude./settings.json", DecisionAsk},
		{win, "Bash", "C:/repo", "rm '.claude /settings.json'", DecisionAsk},
		{win, "Bash", "C:/repo", `rm '.claude.\settings.json'`, DecisionAsk},
		{win, "Bash", "C:/repo", "echo x > .tbd/config.yaml.", DecisionAsk},
		{win, "Bash", "C:/repo", "cd .claude. && rm settings.json", DecisionAsk},
		{win, "Bash", "C:/repo/.claude.", "rm settings.json", DecisionAsk},
		{win, "Bash", "C:/repo", `bash -c "rm .claude./settings.json"`, DecisionAsk},
		{win, "Edit", "", "C:/repo/src./main.go", DecisionAllow},
		{win, "Edit", "", "C:/repo/.../main.go", DecisionAllow},
		{win, "Edit", "", "C:/repo/.tbd/...", DecisionAllow},
		{win, "Bash", "C:/repo", `echo "git push --force" > notes.md.`, DecisionAllow},
		{win, "Bash", "C:/repo/.githooks", "rm ../src/main.go", DecisionAllow},
		{linux, "Edit", "", "/repo/.claude./settings.json", DecisionAllow},
		{mac, "Bash", "/repo", "rm .claude./settings.json", DecisionAllow},

		// NTFS: name:stream:type is a part of the file or directory name.
		{win, "Edit", "", "C:/repo/.tbd/config.yaml::$DATA", DecisionAsk},
		{win, "Edit", "", "C:/repo/.claude::$INDEX_ALLOCATION/settings.json", DecisionAsk},
		{win, "Bash", "C:/repo", "echo x > '.tbd/config.yaml::$DATA'", DecisionAsk},
		{win, "Bash", "C:/repo", "rm '.claude:$I30:$INDEX_ALLOCATION/settings.json'", DecisionAsk},
		{win, "Edit", "", "C:/repo/.tbd/config.yaml.::$DATA.", DecisionAsk},
		{win, "Edit", "", "C:/repo/src/main.go::$DATA", DecisionAllow},
		{win, "Bash", "C:/repo", "rm .[[:alpha:]]laude/settings.json", DecisionAsk},
		{linux, "Edit", "", "/repo/.tbd/config.yaml::$DATA", DecisionAllow},
		{win, "Bash", "C:/repo/.claude/projects", "rm x:$P", DecisionAsk},
		{win, "Bash", "C:/repo/.claude/projects", "rm x:$(cat f)", DecisionAsk},

		// WSL mounts the Windows drives at /mnt/<letter>, where case is ignored.
		{linux, "Edit", "", "/mnt/c/repo/.Claude/settings.json", DecisionAsk},
		{linux, "Edit", "", "/mnt/c/repo/.GITHUB/workflows/a.yaml", DecisionAsk},
		{linux, "Bash", "/mnt/c/repo", "rm .Claude/settings.json", DecisionAsk},
		{linux, "Bash", "/mnt/c/repo", `bash -c "rm .Claude/settings.json"`, DecisionAsk},
		{linux, "Bash", "/repo", `cd /mnt/c/repo && bash -c "rm .Claude/settings.json"`, DecisionAsk},
		{linux, "Bash", "/repo", `bash -c "rm /mnt/c/repo/.Claude/settings.json"`, DecisionAsk},
		{linux, "Bash", "/repo", `bash -c "cd /mnt/c/repo && rm .Claude/settings.json"`, DecisionAsk},
		{linux, "Bash", "/repo", `bash -c "rm /mnt//c/repo/.Claude/settings.json"`, DecisionAsk},
		{linux, "Bash", "/repo", "D=/mnt/c/repo; rm $D/.Claude/settings.json", DecisionAsk},
		{linux, "Bash", "/mnt/c/repo", `python3 -c "open('.Claude/settings.json','w')"`, DecisionAsk},
		{linux, "Bash", "/repo", `python3 -c "open('/mnt/c/repo/.Claude/settings.json','w')"`, DecisionAsk},
		{linux, "Bash", "/mnt/c/repo", "echo 'git push --force' > A.txt; bash a.txt", DecisionBlock},
		{linux, "Bash", "/repo", "echo 'git push --force' > A.txt; bash a.txt", DecisionAllow},
		{linux, "Bash", "/mnt/c/repo", "rm .CL*/settings.json", DecisionAsk},
		{linux, "Bash", "/repo", "rm /mnt/?/repo/.Claude/settings.json", DecisionAsk},
		{linux, "Bash", "/repo", "rm /mnt/$L/repo/.Claude/settings.json", DecisionAsk},
		{linux, "Edit", "", "/mnt/c/repo/.Claude/Worktrees/w/src/main.go", DecisionAllow},
		{linux, "Bash", "/mnt/c/repo", "rm /repo/.Claude/settings.json", DecisionAllow},
		{linux, "Bash", "/repo", "(cd /mnt/c/repo && ls); rm .Claude/settings.json", DecisionAllow},
		{linux, "Edit", "", "/mnt/C/repo/.Claude/settings.json", DecisionAsk},
		{linux, "Edit", "", "/mnt/c/repo/.Claude/plugins/p/x", DecisionAsk},
		{linux, "Edit", "", "/mnt/c/repo/src/main.go", DecisionAllow},
		{linux, "Edit", "", "/repo/.Claude/settings.json", DecisionAllow},
		{linux, "Edit", "", "/mnt/data/repo/.Claude/settings.json", DecisionAllow},
		{linux, "Bash", "/repo", `bash -c "rm .Claude/settings.json"`, DecisionAllow},

		// Windows reads C:name from the current directory of the drive.
		{win, "Edit", "", "C:.claude/settings.json", DecisionAsk},
		{win, "Bash", "C:/repo", "rm c:.claude/settings.json", DecisionAsk},
		{win, "Bash", "C:/repo", `rm 'C:.claude\settings.json'`, DecisionAsk},
		{win, "Bash", "C:/repo", "echo x > C:.tbd/config.yaml", DecisionAsk},
		{win, "Bash", "C:/repo", "rm C:src/main.go", DecisionAllow},
		{linux, "Bash", "/repo", "rm C:.claude/settings.json", DecisionAllow},

		// A patch names files too.
		{win, "Bash", "C:/repo", "git apply <<'EOF'\n+++ b/.claude./settings.json\nEOF", DecisionAsk},
		{win, "Bash", "C:/repo", "patch -p1 <<'EOF'\n+++ b/src./main.go\nEOF", DecisionAllow},
		{linux, "Bash", "/mnt/c/repo", "git apply <<'EOF'\n+++ b/.Claude/settings.json\nEOF", DecisionAsk},
		{linux, "Bash", "/repo", "git -C /mnt/c/repo apply <<'EOF'\n+++ b/.Claude/settings.json\nEOF", DecisionAsk},
		{linux, "Bash", "/repo", "git apply <<'EOF'\n+++ b/.Claude/settings.json\nEOF", DecisionAllow},
		{linux, "Bash", "/repo", "git apply <<'EOF'\n+++ b/a.sql\n--- see .githooks/pre-push first\nEOF", DecisionAllow},
		{win, "Bash", "C:/repo", "git apply <<'EOF'\n*** Update File: .claude.\\settings.json\nEOF", DecisionAsk},

		// The repository and its .git go as a whole.
		{win, "Bash", "C:/repo", "rm -rf .GIT", DecisionAsk},
		{win, "Bash", "C:/repo", "rm -rf /c/Repo", DecisionAsk},
		{win, "Bash", "C:/repo", "rm -rf $D/.git.", DecisionAsk},
		{mac, "Bash", "/repo", "rm -rf /Repo", DecisionAsk},
		{mac, "Bash", "/repo", "rm -rf $D/.GIT", DecisionAsk},
		{mac, "Bash", "/repo", "rm -rf /Repo/src", DecisionAllow},
		{linux, "Bash", "/mnt/c/repo", "rm -rf /mnt/c/repo/.GIT", DecisionAsk},
		{linux, "Bash", "/mnt/c/repo", "rm -rf /mnt/c/REPO", DecisionAsk},
		{linux, "Bash", "/mnt/c/repo", "find /mnt/c/REPO -delete", DecisionAsk},
		{linux, "Bash", "/repo", "rm -rf /REPO", DecisionAllow},
		{linux, "Bash", "/repo", "rm -rf .GIT", DecisionAllow},

		// Code in another language can go to a drive, and Windows programs are on one.
		{linux, "Bash", "/repo", `python3 -c "os.chdir('/mnt/c/repo'); open('.Claude/settings.json','w')"`, DecisionAsk},
		{linux, "Bash", "/repo", `python3 -c "os.chdir('/mnt/c/repo'); open('/repo/.Claude/settings.json','w')"`, DecisionAllow},
		{linux, "Bash", "/repo", `python3 -c "os.chdir('/srv/repo'); open('.Claude/settings.json','w')"`, DecisionAllow},
		{linux, "Bash", "/repo", `cmd.exe /c "del C:\repo\.Claude\settings.json"`, DecisionAsk},
		{linux, "Bash", "/repo", `cmd.exe /c "del C:\repo\.claude.\settings.json"`, DecisionAsk},
		{linux, "Bash", "/repo", `powershell.exe -c "Remove-Item C:\repo\.GitHub\workflows\a.yaml"`, DecisionAsk},
		{linux, "Bash", "/repo", `powershell.exe -c "Remove-Item C:\repo\src\main.go"`, DecisionAllow},
		{linux, "Bash", "/repo", `python.exe -c "open(r'C:\repo\.claude\settings.json','w')"`, DecisionAsk},
		{linux, "Bash", "/repo", `node.exe -e "fs.writeFileSync('C:\\repo\\.Tbd\\config.yaml','')"`, DecisionAsk},
		{linux, "Bash", "/repo", `python.exe -c "open(r'C:\repo\src\main.go','w')"`, DecisionAllow},
	} {
		in := GuardInput{GOOS: tc.goos, ToolName: tc.tool, CWD: tc.cwd, DotGitDirs: dotGit}
		if tc.tool == "Bash" {
			in.Command, in.Script = tc.input, ParseBashScript(tc.input)
		} else {
			in.FilePath = tc.input
		}
		if got := DecideGuard(in).Kind; got != tc.want {
			t.Errorf("%s, in %q: DecideGuard(%s %s) = %s, want %s", tc.goos, tc.cwd, tc.tool, tc.input, got, tc.want)
		}
	}
}
