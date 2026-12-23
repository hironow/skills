package main

import (
	"testing"

	"github.com/goccy/go-json"

	"github.com/hironow/skills/trunk-based-development/assets/tbd/core"
)

// An approval is not for agents. So the guard has to know each spelling that the queue takes, in the JSON of an MCP call.
func TestTheGuardStopsEveryApprovalThatTheQueueTakes(t *testing.T) {
	const sha = "0123456789ab"
	spaces := []string{" ", "  ", "\t", "\n", "\r\n", "\v", "\f", "\u0085", "\u00a0", "\u2028", "\u3000"}
	spelled := func(around, first, second string) string {
		return around + "/tbd" + first + "approve" + second + sha + around
	}
	if body := spelled("", " ", " "); core.ApprovalSHA(body) == "" {
		t.Errorf("the queue does not take %q", body)
	}
	for _, around := range append([]string{""}, spaces...) {
		for _, first := range spaces {
			for _, second := range spaces {
				body := spelled(around, first, second)
				if core.ApprovalSHA(body) == "" {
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
