package core

import (
	"fmt"
	"maps"
	"slices"
	"strings"
	"testing"
)

func details(findings []DetectFinding) []string {
	var out []string
	for _, f := range findings {
		out = append(out, f.String())
	}
	return out
}

func TestParseAdoptCatalog(t *testing.T) {
	got, err := ParseAdoptCatalog("# a comment\twith a tab\n\nexisting-ci\tremove it\n  \nforeign-tbd\task\n")
	if want := map[string]string{"existing-ci": "remove it", "foreign-tbd": "ask"}; err != nil || !maps.Equal(got, want) {
		t.Errorf("got %q, %v", got, err)
	}
	for _, line := range []string{"no tab", "\tno id", "no-guidance\t"} {
		if _, err := ParseAdoptCatalog(line); err == nil {
			t.Errorf("%q is accepted", line)
		}
	}
}

func TestClassifyDetectStart(t *testing.T) {
	found := []DetectFinding{{ID: "existing-ci", Detail: "a.yaml"}}
	for _, tc := range []struct {
		name         string
		dir, lock    bool
		findings     []DetectFinding
		want         string
		wantFindings []string
	}{
		{"an empty repository", false, false, nil, "A", nil},
		{"a repository with CI", false, false, found, "B", []string{"existing-ci a.yaml"}},
		{"a repository that has this TBD", true, true, found, "current", []string{"existing-ci a.yaml"}},
		{"a repository with another .tbd", true, false, found, "foreign", []string{"foreign-tbd", "existing-ci a.yaml"}},
	} {
		if got, findings := ClassifyDetectStart(tc.dir, tc.lock, tc.findings); got != tc.want || !slices.Equal(details(findings), tc.wantFindings) {
			t.Errorf("%s: got %s, %q", tc.name, got, details(findings))
		}
	}
}

func TestFormatDetectReport(t *testing.T) {
	catalog := map[string]string{"existing-ci": "remove it"}
	got, err := FormatDetectReport("B", []DetectFinding{{ID: "existing-ci", Detail: "a.yaml"}}, catalog)
	if want := "TBD-START B\nTBD-ADOPT-CHECK existing-ci a.yaml\n  対処: remove it\n"; err != nil || got != want {
		t.Errorf("got %q, %v", got, err)
	}
	if _, err := FormatDetectReport("B", []DetectFinding{{ID: "unknown"}}, catalog); err == nil || !strings.Contains(err.Error(), "unknown") {
		t.Errorf("a finding without guidance: got %v", err)
	}
}

func TestHooksThatRun(t *testing.T) {
	entries := []HookFile{
		{Path: "h/pre-commit", Executable: true}, {Path: "h/pre-push"}, {Path: "h/commit-msg.sample", Executable: true}, {Path: "h/lib", Dir: true, Executable: true},
	}
	for goos, want := range map[string][]string{"linux": {"h/pre-commit"}, "windows": {"h/pre-commit", "h/pre-push"}} {
		if got := HooksThatRun(goos, entries); !slices.Equal(got, want) {
			t.Errorf("%s: got %q, want %q", goos, got, want)
		}
	}
}

func TestIgnoredHooksWarning(t *testing.T) {
	const own = "/r/.git/hooks/pre-commit"
	for _, tc := range []struct {
		name, hooksPaths string
		ofClone          []string
		want             string
	}{
		{"no hook", "", nil, ""},
		{"only those of TBD", "local\t.githooks\n", nil, ""},
		{"the same folder in other words", "global\t./.githooks/\nlocal\t/r/.githooks\n", nil, ""},
		{"a folder that this worktree keeps", "worktree\t.mine\n", nil, ""},
		{"those of the clone", "local\t.githooks\n", []string{own}, own + "\n"},
		{"other folders too", "global\t~/hooks\nlocal\t\nlocal\t.husky/_\n", []string{own}, "core.hooksPath=~/hooks\ncore.hooksPath=.husky/_\n" + own + "\n"},
	} {
		message, hooks, _ := strings.Cut(IgnoredHooksWarning("/r", tc.hooksPaths, tc.ofClone), "\n")
		if hooks != tc.want || (message == "") != (tc.want == "") {
			t.Errorf("%s: %q about %q, want %q", tc.name, message, hooks, tc.want)
		}
	}
}

func TestCheckHooksFolder(t *testing.T) {
	const remove = "git config --worktree --unset-all core.hooksPath"
	for _, tc := range []struct {
		name, inForce string
		says          []string
	}{
		{"the setting of the clone", "local\tfile:.git/config\t.githooks\n", nil},
		{"the same folder in other words", "worktree\tfile:.git/config.worktree\t/r/.githooks/\n", nil},
		{"a worktree with its own folder", "worktree\tfile:/r/.git/worktrees/w/config.worktree\t.mine\n", []string{"\nworktree\tfile:/r/.git/worktrees/w/config.worktree\t.mine\n", remove}},
		{"a file that the clone includes", "local\tfile:.git/../shared\t.mine\n", []string{"\nlocal\tfile:.git/../shared\t.mine\n"}},
		{"a folder whose name ends with a space", "local\tfile:.git/../shared\t.githooks \n", []string{"\t.githooks \n"}},
	} {
		got := fmt.Sprint(CheckHooksFolder("/r", tc.inForce))
		if (got == "<nil>") != (tc.says == nil) || strings.Contains(got, remove) != slices.Contains(tc.says, remove) {
			t.Errorf("%s: got %q, want %q", tc.name, got, tc.says)
		}
		for _, part := range tc.says {
			if !strings.Contains(got, part) {
				t.Errorf("%s: %q is not in %q", tc.name, part, got)
			}
		}
	}
}

func TestDetectWorkflowTriggers(t *testing.T) {
	for _, tc := range []struct {
		doc  map[string]any
		want string
	}{
		{map[string]any{"on": "push"}, "on=push dispatch=no"},
		{map[string]any{"on": []any{"push", 1, "schedule"}}, "on=push,schedule dispatch=no"},
		{map[string]any{"on": "workflow_dispatch"}, "on=none dispatch=yes"},
		{map[string]any{"true": "push"}, "on=push dispatch=no"}, // YAML 1.1 reads the key on as true
		{map[string]any{}, "on=none dispatch=no"},
	} {
		if got := DetectWorkflowFindings([]WorkflowFile{{Rel: "a.yaml", Doc: tc.doc}}); !slices.Equal(details(got), []string{"existing-ci a.yaml " + tc.want}) {
			t.Errorf("%v: got %q", tc.doc, details(got))
		}
	}
}

func TestDetectBranchFindings(t *testing.T) {
	const local, live = "main\n feat\n\n", "abc\trefs/heads/main\ndef\trefs/heads/q\nno-ref\n"
	const refs = "refs/remotes/origin/stale\nrefs/remotes/origin/main\nrefs/remotes/upstream/dev\nrefs/remotes/upstream/HEAD\nrefs/remotes/odd\n"
	const worktrees = "worktree /w/main\nbranch refs/heads/main\n\nworktree /w/b\nbranch refs/heads/b\n"
	for _, tc := range []struct {
		live bool
		want []string
	}{
		{true, []string{"local feat", "remote origin/q", "remote upstream/dev", "worktree b /w/b"}},
		{false, []string{"local feat", "remote origin/stale", "remote upstream/dev", "worktree b /w/b"}},
	} {
		want := slices.Clone(tc.want)
		for i := range want {
			want[i] = "other-branches " + want[i]
		}
		if got := details(DetectBranchFindings("main", local, live, tc.live, refs, worktrees)); !slices.Equal(got, want) {
			t.Errorf("origin answers %v: got %q, want %q", tc.live, got, want)
		}
	}
}

func TestWhichRequiredCheckIsOurs(t *testing.T) {
	anyApp, actions, other := int64(-1), int64(GitHubActionsAppID), int64(99)
	for _, tc := range []struct {
		name    string
		context string
		app     *int64
		classic bool
		ruleset bool
	}{
		{"ours without an app", VerifyCheckContext, nil, false, false},
		{"ours by GitHub Actions", VerifyCheckContext, &actions, false, false},
		{"ours by another app", VerifyCheckContext, &other, true, true},
		{"another check", "lint", nil, true, true},
		{"another check by GitHub Actions", "lint", &actions, true, true},
	} {
		classic := DetectClassicProtectionFindings(ClassicProtection{Contexts: []string{tc.context}, Checks: []ClassicProtectionCheck{{tc.context, tc.app}}})
		if got := len(classic); got != map[bool]int{true: 1}[tc.classic] {
			t.Errorf("%s, classic protection: got %q", tc.name, details(classic))
		}
		ruleset := DetectBranchRuleFindings([]BranchRule{{Type: "required_status_checks", RequiredStatusChecks: []BranchRuleCheck{{tc.context, tc.app}}}})
		if got := len(ruleset); got != map[bool]int{true: 1}[tc.ruleset] {
			t.Errorf("%s, ruleset: got %q", tc.name, details(ruleset))
		}
	}
	// Only classic protection writes -1 for any app.
	if got := DetectClassicProtectionFindings(ClassicProtection{Checks: []ClassicProtectionCheck{{VerifyCheckContext, &anyApp}}}); len(got) != 0 {
		t.Errorf("ours by any app: got %q", details(got))
	}
	if got := DetectClassicProtectionFindings(ClassicProtection{Contexts: []string{VerifyCheckContext, "a", "a/b"}}); len(got) != 2 {
		t.Errorf("only names: got %q", details(got))
	}
}
