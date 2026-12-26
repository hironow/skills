package core

import "testing"

func TestResolvePathWithoutADirectory(t *testing.T) {
	for _, tc := range []struct{ goos, cwd, target, want string }{
		{"linux", "", "../../x", "../../x"},
		{"linux", "", "~/../x", "~/../x"},
		{"linux", "/a", "../../x", "/x"},
		{"linux", "a", "../../x", "../x"},
		{"windows", "C:/a", "C:b", "C:/a/b"},
		{"windows", "C:/a", "D:", "C:/a/D:"},
	} {
		if got := resolvePath(tc.goos, tc.cwd, tc.target); got != tc.want {
			t.Errorf("resolvePath(%s, %q, %q) = %q, want %q", tc.goos, tc.cwd, tc.target, got, tc.want)
		}
	}
}

func TestIsDriveAbs(t *testing.T) {
	for _, tc := range []struct {
		goos, path string
		want       bool
	}{
		{"windows", "c:/a", true},
		{"windows", "c:", false},
		{"windows", "c/a", false},
		{"windows", "ab:/x", false},
		{"linux", "c:/a", false},
	} {
		if got := isDriveAbs(tc.goos, tc.path); got != tc.want {
			t.Errorf("isDriveAbs(%s, %s) = %t, want %t", tc.goos, tc.path, got, tc.want)
		}
	}
}

func TestDecideGuardOnADriveOfWindows(t *testing.T) {
	for command, want := range map[string]GuardDecisionKind{"rm C:": DecisionAllow, `rm 'C:\repo\.githooks\pre-push'`: DecisionAsk, "rm c:.githooks/pre-push": DecisionAsk} {
		in := GuardInput{GOOS: "windows", ToolName: "Bash", CWD: "C:/repo", Command: command, Script: ParseBashScript(command), DotGitDirs: map[string]bool{"C:/repo": true}}
		if got := DecideGuard(in).Kind; got != want {
			t.Errorf("DecideGuard(%s) = %s, want %s", command, got, want)
		}
	}
}

func TestRepoRootOfARepositoryInsideAGuardRail(t *testing.T) {
	for dir, want := range map[string]string{
		"/x/.claude/plugins/m":   "",
		"/x/.claude/worktrees/w": "/x/.claude/worktrees/w",
	} {
		if got := newGuardPaths("linux", map[string]bool{dir: true}).repoRoot(dir + "/a"); got != want {
			t.Errorf("repoRoot(%s/a) = %q, want %q", dir, got, want)
		}
	}
}
