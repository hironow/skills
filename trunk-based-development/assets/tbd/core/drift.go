package core

import (
	"bytes"
	"maps"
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
	// OtherCheckout says that a step uses another actions/checkout than the lock pins.
	OtherCheckout bool
	MustExec      bool
	AllowFit      bool
}

// WithoutCheckoutCRLF returns a file of the working tree with the line ends of the release: Git for Windows checks text out
// with CRLF. On another system the CRLF stays, because bash does not run such a script there.
func WithoutCheckoutCRLF(goos string, file []byte) []byte {
	if goos != "windows" {
		return file
	}
	return bytes.ReplaceAll(file, []byte("\r\n"), []byte("\n"))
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
		add("MISSING", LockPath, true)
	} else if in.BinaryVersion != "" && in.BinaryVersion != "dev" && in.LockVersion != in.BinaryVersion {
		add("OUTDATED", in.LockVersion+" "+in.BinaryVersion, true)
	}
	if in.ConfigMissing {
		add("MISSING", ConfigPath, true)
	} else if in.ConfigInvalid {
		add("CHANGED", ConfigPath, true)
	}
	for _, mf := range in.Managed {
		if !mf.Exists {
			add("MISSING", mf.Path, true)
			continue
		}
		if mf.OtherCheckout {
			add("CHANGED", mf.Path+":actions/checkout", true)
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

func MergeClaudeSettings(cur JSONObject, want ClaudeSettings) JSONObject {
	env := cur.object("env")
	for _, k := range slices.Sorted(maps.Keys(want.Env)) {
		env = env.with(k, want.Env[k])
	}

	perm := cur.object("permissions")
	deny := slices.Clone(perm.array("deny"))
	for _, d := range want.Deny {
		if !slices.Contains(deny, any(d)) {
			deny = append(deny, d)
		}
	}

	hooks := cur.object("hooks")
	pre := withoutV1Guard(hooks.array("PreToolUse"))
	for _, wm := range want.PreToolUse {
		if !slices.ContainsFunc(pre, func(v any) bool { return readHookMatcher(v).covers(wm) }) {
			pre = append(pre, hookMatcherJSON(wm))
		}
	}

	return cur.
		with("env", env).
		with("permissions", perm.with("deny", deny)).
		with("hooks", hooks.with("PreToolUse", pre))
}

const v1GuardCommand = `bash "$CLAUDE_PROJECT_DIR/.tbd/bin/claude-guard.sh"`

func withoutV1Guard(matchers []any) []any {
	var kept []any
	for _, v := range matchers {
		matcher, _ := v.(JSONObject)
		hooks := matcher.array("hooks")
		others := slices.DeleteFunc(slices.Clone(hooks), func(h any) bool {
			return readHookCommand(h).Command == v1GuardCommand
		})
		switch len(others) {
		case len(hooks):
			kept = append(kept, v)
		case 0:
		default:
			kept = append(kept, matcher.with("hooks", others))
		}
	}
	return kept
}

func readHookCommand(v any) HookCommand {
	hook, _ := v.(JSONObject)
	return HookCommand{Type: hook.text("type"), Command: hook.text("command")}
}

func readHookMatcher(v any) HookMatcher {
	matcher, _ := v.(JSONObject)
	out := HookMatcher{Matcher: matcher.text("matcher")}
	for _, h := range matcher.array("hooks") {
		out.Hooks = append(out.Hooks, readHookCommand(h))
	}
	return out
}

func hookMatcherJSON(m HookMatcher) JSONObject {
	var hooks []any
	for _, h := range m.Hooks {
		hooks = append(hooks, JSONObject{{Key: "type", Value: h.Type}, {Key: "command", Value: h.Command}})
	}
	return JSONObject{{Key: "matcher", Value: m.Matcher}, {Key: "hooks", Value: hooks}}
}

func (m HookMatcher) covers(want HookMatcher) bool {
	return m.Matcher == want.Matcher && !slices.ContainsFunc(want.Hooks, func(h HookCommand) bool { return !slices.Contains(m.Hooks, h) })
}
