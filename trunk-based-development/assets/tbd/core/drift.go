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
	// OnFailure tells Claude Code what to do with the tool call when the hook cannot start or gives no answer.
	OnFailure string `json:"onFailure"`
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
			name := "hooks.PreToolUse:" + wm.Matcher + ":" + wh.Command
			switch found := hooksThatRun(preTool, wm.Matcher, wh.Command); {
			case len(found) == 0:
				missing = append(missing, name)
			case slices.ContainsFunc(found, func(h HookCommand) bool { return h.OnFailure != wh.OnFailure }):
				missing = append(missing, name+":onFailure="+wh.OnFailure)
			}
		}
	}
	return missing
}

func hooksThatRun(matchers []HookMatcher, matcher, command string) []HookCommand {
	var found []HookCommand
	for _, m := range matchers {
		if m.Matcher != matcher {
			continue
		}
		for _, h := range m.Hooks {
			if h.Command == command {
				found = append(found, h)
			}
		}
	}
	return found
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
		covered := false
		for i, v := range pre {
			if readHookMatcher(v).covers(wm) {
				pre[i], covered = withOnFailure(v, wm), true
			}
		}
		if !covered {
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
	return HookCommand{Type: hook.text("type"), Command: hook.text("command"), OnFailure: hook.text("onFailure")}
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
		hooks = append(hooks, JSONObject{{Key: "type", Value: h.Type}, {Key: "command", Value: h.Command}, {Key: "onFailure", Value: h.OnFailure}})
	}
	return JSONObject{{Key: "matcher", Value: m.Matcher}, {Key: "hooks", Value: hooks}}
}

// covers reports whether m runs every hook of want for the same tools. The hooks may differ in OnFailure.
func (m HookMatcher) covers(want HookMatcher) bool {
	return m.Matcher == want.Matcher && !slices.ContainsFunc(want.Hooks, func(h HookCommand) bool { return !slices.ContainsFunc(m.Hooks, h.runsLike) })
}

func (h HookCommand) runsLike(o HookCommand) bool { return h.Type == o.Type && h.Command == o.Command }

// withOnFailure gives the hooks of matcher that want has too the OnFailure of want, and leaves everything else as it is.
func withOnFailure(matcher any, want HookMatcher) JSONObject {
	m, _ := matcher.(JSONObject)
	hooks := slices.Clone(m.array("hooks"))
	for i, v := range hooks {
		hook, _ := v.(JSONObject)
		for _, h := range want.Hooks {
			if h.runsLike(readHookCommand(v)) {
				hooks[i] = hook.with("onFailure", h.OnFailure)
			}
		}
	}
	return m.with("hooks", hooks)
}
