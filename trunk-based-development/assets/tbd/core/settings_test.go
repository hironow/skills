package core

import (
	"slices"
	"testing"
)

func TestWhatCountsAsDrift(t *testing.T) {
	current := DriftInput{LockValid: true, LockVersion: "0.2.0", BinaryVersion: "0.2.0", GOOS: "linux"}
	with := func(change func(*DriftInput)) DriftInput {
		in := current
		change(&in)
		return in
	}
	for _, tc := range []struct {
		name string
		in   DriftInput
		want []string
	}{
		{"nothing", current, nil},
		{"another binary", with(func(in *DriftInput) { in.BinaryVersion = "0.3.0" }), []string{"OUTDATED 0.2.0 0.3.0 problem"}},
		{"a development build", with(func(in *DriftInput) { in.BinaryVersion = "dev" }), nil},
		{"a build without a version", with(func(in *DriftInput) { in.BinaryVersion = "" }), nil},
		{"files", with(func(in *DriftInput) {
			in.Managed = []ManagedFileState{
				{Path: "same", Exists: true, Matches: true},
				{Path: "changed", Exists: true},
				{Path: "gone"},
				{Path: "fits", Exists: true, Matches: true, AllowFit: true},
				{Path: "fitted", Exists: true, AllowFit: true},
			}
		}), []string{"CHANGED changed problem", "MISSING gone problem", "FITTED fitted"}},
		{"a file of the repository and a stray one", with(func(in *DriftInput) {
			in.ExtraPaths, in.RepoFiles = []string{"ours", "stray"}, []string{"ours"}
		}), []string{"FITTED ours", "EXTRA stray problem"}},
		{"settings with more than ours", with(func(in *DriftInput) { in.SettingsFitted = true }), []string{"FITTED .claude/settings.json"}},
		{"settings without one of ours", with(func(in *DriftInput) { in.SettingsFitted, in.SettingsMissing = true, []string{"env.A"} }), []string{"MISSING .claude/settings.json:env.A problem"}},
	} {
		var got []string
		for _, item := range EvalDrift(tc.in).Items {
			s := item.Kind + " " + item.Target
			if item.Problem {
				s += " problem"
			}
			got = append(got, s)
		}
		if !slices.Equal(got, tc.want) {
			t.Errorf("%s: got %q, want %q", tc.name, got, tc.want)
		}
	}
}

func TestMissingSettings(t *testing.T) {
	onFailure := func(value, matcher, command string) []HookMatcher {
		return []HookMatcher{{Matcher: matcher, Hooks: []HookCommand{{Type: "command", Command: command, OnFailure: value}}}}
	}
	hook := func(matcher, command string) []HookMatcher { return onFailure("block", matcher, command) }
	env, deny, guard := map[string]string{"A": "1"}, []string{"Bash(x)"}, hook("Bash", "guard")
	leaky := []string{"hooks.PreToolUse:Bash:guard:onFailure=block"}
	for _, tc := range []struct {
		name string
		env  map[string]string
		deny []string
		pre  []HookMatcher
		want []string
	}{
		{"all there", env, deny, guard, nil},
		{"nothing there", nil, nil, nil, []string{"env.A", "permissions.deny:Bash(x)", "hooks.PreToolUse:Bash:guard"}},
		{"another value", map[string]string{"A": "2"}, deny, guard, []string{"env.A"}},
		{"the hook on another tool", env, deny, hook("Edit", "guard"), []string{"hooks.PreToolUse:Bash:guard"}},
		{"another hook on the tool", env, deny, hook("Bash", "other"), []string{"hooks.PreToolUse:Bash:guard"}},
		{"nothing about a hook that fails", env, deny, onFailure("", "Bash", "guard"), leaky},
		{"the tool runs when the hook fails", env, deny, onFailure("continue", "Bash", "guard"), leaky},
		{"only one of two hooks blocks when it fails", env, deny, slices.Concat(guard, onFailure("", "Bash", "guard")), leaky},
		{"another hook that lets a failure pass", env, deny, slices.Concat(guard, onFailure("", "Bash", "other")), nil},
	} {
		if got := MissingSettings(tc.env, tc.deny, tc.pre, env, deny, guard); !slices.Equal(got, tc.want) {
			t.Errorf("%s: got %q, want %q", tc.name, got, tc.want)
		}
	}
}

func TestEvalBuildNeededWithOneList(t *testing.T) {
	config := func(skip, include []string) *Config {
		return mustCompile(t, RawConfig{SchemaVersion: intPtr(1), Build: &RawBuildConfig{SkipPaths: skip, IncludePaths: include}})
	}
	docs, src := []string{`\.md$`}, []string{`^src/`}
	for _, tc := range []struct {
		name string
		cfg  *Config
		file string
		want bool
	}{
		{"no list", config([]string{}, nil), "a.md", true},
		{"to skip, a document", config(docs, nil), "a.md", false},
		{"to skip, code", config(docs, nil), "a.go", true},
		{"to build, code", config([]string{}, src), "src/a.go", true},
		{"to build, another file", config([]string{}, src), "a.go", false},
	} {
		if got := EvalBuildNeeded(tc.cfg, StageVerify, []string{tc.file}); got.Needed != tc.want {
			t.Errorf("%s: got %+v", tc.name, got)
		}
	}
}

func TestDirectModeBuildsAfterThePush(t *testing.T) {
	for _, tc := range []struct{ cmd, postland, want string }{
		{"a", "b", "a && b"}, {"a", "", "a"}, {"", "b", "b"}, {"", "", ""},
	} {
		cfg := mustCompile(t, RawConfig{SchemaVersion: intPtr(1), Mode: strPtr("direct"), Build: &RawBuildConfig{Cmd: strPtr(tc.cmd), PostlandCmd: strPtr(tc.postland)}})
		if plan, err := PlanBuild(cfg, StagePostland); err != nil || plan.Cmd != tc.want {
			t.Errorf("%q and %q: got %q, %v", tc.cmd, tc.postland, plan.Cmd, err)
		}
	}
}
