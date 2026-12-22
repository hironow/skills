package core

import (
	"slices"
	"strings"
)

type DriftItem struct {
	Kind    string // MISSING, CHANGED, EXTRA, OUTDATED, FITTED
	Target  string
	Problem bool
}

type ManagedFileState struct {
	Path       string
	Exists     bool
	Executable bool
	Matches    bool
	MustExec   bool
	AllowFit   bool
}

type DriftInput struct {
	LockVersion     string
	BinaryVersion   string
	GOOS            string
	LockValid       bool
	Managed         []ManagedFileState
	ExtraPaths      []string
	RepoFiles       []string
	SettingsMissing []string
	SettingsFitted  bool
	ConfigMissing   bool
	ConfigInvalid   bool
}

type DriftResult struct {
	Items    []DriftItem
	Problems int
	Fits     int
}

func EvalDrift(in DriftInput) DriftResult {
	var res DriftResult
	add := func(kind, target string, problem bool) {
		res.Items = append(res.Items, DriftItem{Kind: kind, Target: target, Problem: problem})
		if problem {
			res.Problems++
		} else {
			res.Fits++
		}
	}
	if !in.LockValid {
		add("MISSING", ".tbd/tbd.lock", true)
	} else if in.BinaryVersion != "" && in.BinaryVersion != "dev" && in.LockVersion != in.BinaryVersion {
		add("OUTDATED", in.LockVersion+" "+in.BinaryVersion, true)
	}
	if in.ConfigMissing {
		add("MISSING", ".tbd/config.yaml", true)
	} else if in.ConfigInvalid {
		add("CHANGED", ".tbd/config.yaml", true)
	}
	for _, mf := range in.Managed {
		if !mf.Exists {
			add("MISSING", mf.Path, true)
			continue
		}
		if mf.AllowFit {
			if !mf.Matches {
				add("FITTED", mf.Path, false)
			}
			continue
		}
		if !mf.Matches || (in.GOOS != "windows" && mf.MustExec && !mf.Executable) {
			add("CHANGED", mf.Path, true)
		}
	}
	for _, m := range in.SettingsMissing {
		add("MISSING", ".claude/settings.json:"+m, true)
	}
	if len(in.SettingsMissing) == 0 && in.SettingsFitted {
		add("FITTED", ".claude/settings.json", false)
	}
	for _, extra := range in.ExtraPaths {
		if slices.Contains(in.RepoFiles, extra) {
			add("FITTED", extra, false)
		} else {
			add("EXTRA", extra, true)
		}
	}
	return res
}

type HookCommand struct {
	Type    string `json:"type"`
	Command string `json:"command"`
}

type HookMatcher struct {
	Matcher string        `json:"matcher"`
	Hooks   []HookCommand `json:"hooks"`
}

func MissingSettings(env map[string]string, deny []string, preTool []HookMatcher, wantEnv map[string]string, wantDeny []string, wantPreTool []HookMatcher) []string {
	var missing []string
	var envKeys []string
	for k := range wantEnv {
		envKeys = append(envKeys, k)
	}
	slices.Sort(envKeys)
	for _, k := range envKeys {
		if env[k] != wantEnv[k] {
			missing = append(missing, "env."+k)
		}
	}
	for _, d := range wantDeny {
		if !slices.Contains(deny, d) {
			missing = append(missing, "permissions.deny:"+d)
		}
	}
	for _, wm := range wantPreTool {
		for _, wh := range wm.Hooks {
			if !hasHookCommand(preTool, wm.Matcher, wh.Command) {
				missing = append(missing, "hooks.PreToolUse:"+wm.Matcher+":"+wh.Command)
			}
		}
	}
	return missing
}

func hasHookCommand(matchers []HookMatcher, matcher, command string) bool {
	for _, m := range matchers {
		if m.Matcher != matcher {
			continue
		}
		for _, h := range m.Hooks {
			if h.Command == command {
				return true
			}
		}
	}
	return false
}

func FormatDriftLine(item DriftItem) string {
	return "TBD-DRIFT-" + item.Kind + " " + strings.TrimSpace(item.Target)
}

func FormatDriftLines(items []DriftItem) []string {
	out := make([]string, len(items))
	for i, item := range items {
		out[i] = FormatDriftLine(item)
	}
	return out
}

type ClaudeSettings struct {
	Env        map[string]string
	Deny       []string
	PreToolUse []HookMatcher
}

func MergeClaudeSettingsMap(cur map[string]any, curTyped, want ClaudeSettings) map[string]any {
	if cur == nil {
		cur = make(map[string]any)
	}
	envMap, _ := cur["env"].(map[string]any)
	if envMap == nil {
		envMap = make(map[string]any)
	}
	for k, v := range want.Env {
		envMap[k] = v
	}
	cur["env"] = envMap

	permMap, _ := cur["permissions"].(map[string]any)
	if permMap == nil {
		permMap = make(map[string]any)
	}
	deny := slices.Clone(curTyped.Deny)
	for _, d := range want.Deny {
		if !slices.Contains(deny, d) {
			deny = append(deny, d)
		}
	}
	slices.Sort(deny)
	permMap["deny"] = deny
	cur["permissions"] = permMap

	hooksMap, _ := cur["hooks"].(map[string]any)
	if hooksMap == nil {
		hooksMap = make(map[string]any)
	}
	pre := withoutV1Guard(curTyped.PreToolUse)
	for _, wm := range want.PreToolUse {
		if !containsHookMatcher(pre, wm) {
			pre = append(pre, wm)
		}
	}
	hooksMap["PreToolUse"] = pre
	cur["hooks"] = hooksMap
	return cur
}

const v1GuardCommand = `bash "$CLAUDE_PROJECT_DIR/.tbd/bin/claude-guard.sh"`

func withoutV1Guard(matchers []HookMatcher) []HookMatcher {
	var kept []HookMatcher
	for _, m := range matchers {
		hooks := slices.DeleteFunc(slices.Clone(m.Hooks), func(h HookCommand) bool {
			return h.Command == v1GuardCommand
		})
		if len(hooks) > 0 || len(m.Hooks) == 0 {
			kept = append(kept, HookMatcher{Matcher: m.Matcher, Hooks: hooks})
		}
	}
	return kept
}

func containsHookMatcher(list []HookMatcher, want HookMatcher) bool {
	for _, m := range list {
		if m.Matcher != want.Matcher {
			continue
		}
		all := true
		for _, wh := range want.Hooks {
			if !slices.Contains(m.Hooks, wh) {
				all = false
				break
			}
		}
		if all {
			return true
		}
	}
	return false
}
