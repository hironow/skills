package main

import (
	"testing"

	"github.com/goccy/go-json"

	"github.com/hironow/skills/trunk-based-development/assets/tbd/core"
)

// A person's command is not for agents. So the guard has to know each spelling that the queue takes, in the JSON of an
// MCP call.
func TestTheGuardStopsEveryCommandThatTheQueueTakes(t *testing.T) {
	t.Parallel()
	const sha = "0123456789ab"
	taken := func(body string) bool {
		verb, _ := core.ParseFreezeCommand(body)
		return verb != "" || core.ApprovalSHA(body) != ""
	}
	spaces := []string{" ", "  ", "\t", "\n", "\r\n", "\v", "\f", "\u0085", "\u00a0", "\u2028", "\u3000"}
	for _, command := range []struct{ verb, sha string }{{"approve", sha}, {"freeze", ""}, {"designate", sha}, {"unfreeze", ""}} {
		spelled := func(before, first, second, after string) string {
			if command.sha == "" {
				return before + "/tbd" + first + command.verb + after
			}
			return before + "/tbd" + first + command.verb + second + command.sha + after
		}
		if body := spelled("", " ", " ", ""); !taken(body) {
			t.Errorf("the queue does not take %q", body)
		}
		for _, around := range append([]string{""}, spaces...) {
			for _, first := range spaces {
				for _, second := range spaces {
					body := spelled(around, first, second, around)
					if !taken(body) {
						continue
					}
					call, err := json.Marshal(map[string]any{"tool_name": "mcp__github__add_issue_comment", "tool_input": map[string]string{"body": body}})
					if err != nil {
						t.Fatal(err)
					}
					if got, _, _ := evalDecision(t, string(call)); got != "block" {
						t.Errorf("the queue takes %q, and the guard lets an agent write it: %s", body, got)
					}
				}
			}
		}
	}
}
