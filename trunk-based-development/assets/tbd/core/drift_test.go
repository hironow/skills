package core

import (
	"reflect"
	"testing"
)

func TestMergeClaudeSettingsDropsTheV1Guard(t *testing.T) {
	const all = "Bash|Edit|Write|MultiEdit|NotebookEdit|mcp__.*"
	v1 := HookCommand{Type: "command", Command: `bash "$CLAUDE_PROJECT_DIR/.tbd/bin/claude-guard.sh"`}
	v2 := HookCommand{Type: "command", Command: `bash "$CLAUDE_PROJECT_DIR/.tbd/bin/tbd" guard-tool`}
	own := HookCommand{Type: "command", Command: "bash .tbd/bin/claude-guard.sh.local"}

	for _, tc := range []struct {
		name      string
		cur, want []HookMatcher
	}{
		{"only the v1 guard", []HookMatcher{{all, []HookCommand{v1}}}, []HookMatcher{{all, []HookCommand{v2}}}},
		{"a hook of the user beside it", []HookMatcher{{all, []HookCommand{v1, own}}}, []HookMatcher{{all, []HookCommand{own}}, {all, []HookCommand{v2}}}},
		{"an older matcher", []HookMatcher{{"Bash", []HookCommand{v1}}, {"Edit", []HookCommand{own}}}, []HookMatcher{{"Edit", []HookCommand{own}}, {all, []HookCommand{v2}}}},
		{"no v1 guard", []HookMatcher{{"Edit", []HookCommand{own}}, {"Read", nil}, {all, []HookCommand{v2}}}, []HookMatcher{{"Edit", []HookCommand{own}}, {"Read", nil}, {all, []HookCommand{v2}}}},
	} {
		merged := MergeClaudeSettingsMap(nil, ClaudeSettings{PreToolUse: tc.cur}, ClaudeSettings{PreToolUse: []HookMatcher{{all, []HookCommand{v2}}}})
		if got := merged["hooks"].(map[string]any)["PreToolUse"]; !reflect.DeepEqual(got, tc.want) {
			t.Errorf("%s: PreToolUse = %v, want %v", tc.name, got, tc.want)
		}
	}
}
