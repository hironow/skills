package core

import (
	"fmt"
	"reflect"
	"testing"
)

func TestMergeClaudeSettingsHooks(t *testing.T) {
	const all = "Bash|Edit|Write|MultiEdit|NotebookEdit|mcp__.*"
	hook := func(command string) JSONObject {
		return JSONObject{{"type", "command"}, {"command", command}}
	}
	matcher := func(name string, hooks ...any) JSONObject {
		return JSONObject{{"matcher", name}, {"hooks", hooks}}
	}
	guard := HookCommand{Type: "command", Command: `bash "$CLAUDE_PROJECT_DIR/.tbd/bin/tbd" guard-tool`, OnFailure: "block"}
	v1 := hook(`bash "$CLAUDE_PROJECT_DIR/.tbd/bin/claude-guard.sh"`)
	leaky := hook(guard.Command)
	v2 := leaky.with("onFailure", "block")
	slowV2 := v2.with("timeout", "30")
	own := hook("bash .tbd/bin/claude-guard.sh.local")
	bare := JSONObject{{"matcher", "Read"}}

	for _, tc := range []struct {
		name      string
		cur, want []any
	}{
		{"only the v1 guard", []any{matcher(all, v1)}, []any{matcher(all, v2)}},
		{"a hook of the user beside it", []any{matcher(all, v1, own)}, []any{matcher(all, own), matcher(all, v2)}},
		{"an older matcher", []any{matcher("Bash", v1), matcher("Edit", own)}, []any{matcher("Edit", own), matcher(all, v2)}},
		{"no v1 guard", []any{matcher("Edit", own), bare, matcher(all, v2)}, []any{matcher("Edit", own), bare, matcher(all, v2)}},
		{"the v2 guard with more fields", []any{matcher(all, own, slowV2)}, []any{matcher(all, own, slowV2)}},
		{"the v2 guard on another matcher", []any{matcher("Bash", v2)}, []any{matcher("Bash", v2), matcher(all, v2)}},
		{"a v2 guard from before onFailure", []any{matcher("Edit", leaky), matcher(all, own, leaky)}, []any{matcher("Edit", leaky), matcher(all, own, v2)}},
		{"two v2 guards that let a failure pass", []any{matcher(all, leaky.with("onFailure", "continue")), matcher(all, leaky, own, leaky)}, []any{matcher(all, v2), matcher(all, v2, own, v2)}},
		{"entries it cannot read", []any{"x", matcher(all, "y")}, []any{"x", matcher(all, "y"), matcher(all, v2)}},
	} {
		cur := JSONObject{{"hooks", JSONObject{{"PreToolUse", tc.cur}}}}
		before := fmt.Sprint(cur)
		merged := MergeClaudeSettings(cur, ClaudeSettings{PreToolUse: []HookMatcher{{all, []HookCommand{guard}}}})
		if after := fmt.Sprint(cur); after != before {
			t.Errorf("%s: the input was changed to %s", tc.name, after)
		}
		if got := merged.object("hooks").get("PreToolUse"); !reflect.DeepEqual(got, any(tc.want)) {
			t.Errorf("%s: PreToolUse = %v, want %v", tc.name, got, tc.want)
		}
	}
}

func TestMergeClaudeSettingsEditsTheMemberThatCounts(t *testing.T) {
	cur := JSONObject{{"env", JSONObject{{"K", "first"}, {"K", "last"}}}, {"model", "opus"}}
	merged := MergeClaudeSettings(cur, ClaudeSettings{Env: map[string]string{"K": "V", "A": "B"}, Deny: []string{"x"}})
	want := JSONObject{
		{"env", JSONObject{{"K", "first"}, {"K", "V"}, {"A", "B"}}},
		{"model", "opus"},
		{"permissions", JSONObject{{"deny", []any{"x"}}}},
		{"hooks", JSONObject{{"PreToolUse", []any(nil)}}},
	}
	if !reflect.DeepEqual(merged, want) {
		t.Errorf("merged = %v, want %v", merged, want)
	}
	if got := cur.object("env").get("K"); got != "last" {
		t.Errorf("the input was changed: K = %v", got)
	}
}
