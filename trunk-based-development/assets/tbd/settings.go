package main

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"

	"github.com/goccy/go-json"

	"github.com/hironow/skills/trunk-based-development/assets/tbd/core"
)

const settingsRelPath = ".claude/settings.json"

type parsedSettings struct {
	Env         map[string]string `json:"env"`
	Permissions struct {
		Deny []string `json:"deny"`
	} `json:"permissions"`
	Hooks struct {
		PreToolUse []core.HookMatcher `json:"PreToolUse"`
	} `json:"hooks"`
}

func mergeClaudeSettings(root string, tmplRaw []byte) (string, error) {
	target := filepath.Join(root, filepath.FromSlash(settingsRelPath))
	if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
		return "", err
	}
	existingRaw, err := os.ReadFile(target) //nolint:gosec // G304: fixed repo-relative path
	if os.IsNotExist(err) {
		if err := os.WriteFile(target, tmplRaw, 0o644); err != nil { //nolint:gosec // G306: committed settings file
			return "", err
		}
		return "作成した", nil
	}
	if err != nil {
		return "", err
	}

	var cur map[string]any
	if err := json.Unmarshal(existingRaw, &cur); err != nil {
		return "", fmt.Errorf("parse %s: %w", settingsRelPath, err)
	}
	var want parsedSettings
	if err := json.Unmarshal(tmplRaw, &want); err != nil {
		return "", fmt.Errorf("parse settings template: %w", err)
	}
	var curTyped parsedSettings
	_ = json.Unmarshal(existingRaw, &curTyped)

	cur = core.MergeClaudeSettingsMap(cur,
		core.ClaudeSettings{Env: curTyped.Env, Deny: curTyped.Permissions.Deny, PreToolUse: curTyped.Hooks.PreToolUse},
		core.ClaudeSettings{Env: want.Env, Deny: want.Permissions.Deny, PreToolUse: want.Hooks.PreToolUse},
	)

	merged, err := json.MarshalIndent(cur, "", "  ")
	if err != nil {
		return "", err
	}
	merged = append(merged, '\n')
	if err := os.WriteFile(target, merged, 0o644); err != nil { //nolint:gosec // G306: committed settings file
		return "", err
	}
	return "既存の設定にマージした", nil
}

func inspectClaudeSettings(root string, tmplRaw []byte) (missing []string, fitted bool, err error) {
	target := filepath.Join(root, filepath.FromSlash(settingsRelPath))
	gotRaw, err := os.ReadFile(target) //nolint:gosec // G304: fixed repo-relative path
	if os.IsNotExist(err) {
		return []string{"file"}, false, nil
	}
	if err != nil {
		return nil, false, err
	}
	var got, want parsedSettings
	if err := json.Unmarshal(gotRaw, &got); err != nil {
		return nil, false, fmt.Errorf("parse %s: %w", settingsRelPath, err)
	}
	if err := json.Unmarshal(tmplRaw, &want); err != nil {
		return nil, false, err
	}
	missing = core.MissingSettings(got.Env, got.Permissions.Deny, got.Hooks.PreToolUse, want.Env, want.Permissions.Deny, want.Hooks.PreToolUse)
	fitted = canonicalJSON(gotRaw) != canonicalJSON(tmplRaw)
	return missing, fitted, nil
}

func canonicalJSON(raw []byte) string {
	var v any
	if err := json.Unmarshal(raw, &v); err != nil {
		return string(bytes.TrimSpace(raw))
	}
	out, err := json.Marshal(v)
	if err != nil {
		return string(bytes.TrimSpace(raw))
	}
	return string(out)
}
