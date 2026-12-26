package main

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

const (
	settingsWanted = `{
  "env": {"TBD_AGENT": "claude-code"},
  "permissions": {"deny": ["Bash(new:*)", "Bash(a:*)", "Bash(b:*)"]},
  "hooks": {"PreToolUse": [{"matcher": "Bash|Edit", "hooks": [{"type": "command", "command": "guard \"$X\"", "onFailure": "block"}]}]}
}`
	settingsBefore = `{
  "permissions": {
    "deny": [
      "Bash(z:*)",
      "Bash(a:*)"
    ],
    "allow": [
      "Read"
    ]
  },
  "hooks": {
    "Stop": [
      {
        "hooks": [
          {
            "type": "command",
            "command": "x && y > \"z\"",
            "timeout": 3
          }
        ]
      }
    ],
    "PreToolUse": [
      {
        "note": "mine",
        "matcher": "Bash",
        "hooks": [
          {
            "timeout": 7,
            "type": "command",
            "command": "my-check",
            "ratio": 1.50
          },
          {
            "type": "command",
            "command": "bash \"$CLAUDE_PROJECT_DIR/.tbd/bin/claude-guard.sh\""
          }
        ]
      }
    ]
  },
  "model": "opus",
  "env": {
    "Z": "1",
    "A": "あ"
  }
}
`
	settingsAfter = `{
  "permissions": {
    "deny": [
      "Bash(z:*)",
      "Bash(a:*)",
      "Bash(new:*)",
      "Bash(b:*)"
    ],
    "allow": [
      "Read"
    ]
  },
  "hooks": {
    "Stop": [
      {
        "hooks": [
          {
            "type": "command",
            "command": "x && y > \"z\"",
            "timeout": 3
          }
        ]
      }
    ],
    "PreToolUse": [
      {
        "note": "mine",
        "matcher": "Bash",
        "hooks": [
          {
            "timeout": 7,
            "type": "command",
            "command": "my-check",
            "ratio": 1.50
          }
        ]
      },
      {
        "matcher": "Bash|Edit",
        "hooks": [
          {
            "type": "command",
            "command": "guard \"$X\"",
            "onFailure": "block"
          }
        ]
      }
    ]
  },
  "model": "opus",
  "env": {
    "Z": "1",
    "A": "あ",
    "TBD_AGENT": "claude-code"
  }
}
`
)

// settingsBeforeOnFailure is the template of a release whose guard let a tool run when the guard failed.
func settingsBeforeOnFailure(t *testing.T) (tmpl []byte, before string) {
	t.Helper()
	tmpl, err := readTemplate("templates/claude/settings.json")
	if err != nil {
		t.Fatal(err)
	}
	const field = ",\n            \"onFailure\": \"block\""
	if strings.Count(string(tmpl), field) != 1 {
		t.Fatalf("the guard of the template does not block when it fails:\n%s", tmpl)
	}
	return tmpl, strings.Replace(string(tmpl), field, "", 1)
}

func TestDriftTellsWhenTheGuardLetsAFailurePass(t *testing.T) {
	tmpl, before := settingsBeforeOnFailure(t)
	for name, tc := range map[string]struct {
		settings string
		want     []string
		fitted   bool
	}{
		"the template":                 {string(tmpl), nil, false},
		"the template of an older tbd": {before, []string{"hooks.PreToolUse:Bash|Edit|Write|MultiEdit|NotebookEdit|mcp__.*:bash \"$CLAUDE_PROJECT_DIR/.tbd/bin/tbd\" guard-tool:onFailure=block"}, true},
	} {
		root := t.TempDir()
		writeFile(t, filepath.Join(root, ".claude", "settings.json"), tc.settings, 0o644)
		missing, fitted, err := inspectClaudeSettings(root, tmpl)
		if err != nil || !slices.Equal(missing, tc.want) || fitted != tc.fitted {
			t.Errorf("%s: missing %q, fitted %v, %v, want %q, %v", name, missing, fitted, err, tc.want, tc.fitted)
		}
	}
}

func TestInitKeepsTheUsersClaudeSettings(t *testing.T) {
	tmpl, before := settingsBeforeOnFailure(t)
	for _, tc := range []struct{ name, wanted, before, after string }{
		{"fields and order", settingsWanted, settingsBefore, settingsAfter},
		{"nothing set yet", string(tmpl), "{}", string(tmpl)},
		{"the settings of an older tbd", string(tmpl), before, string(tmpl)},
	} {
		t.Run(tc.name, func(t *testing.T) {
			root := t.TempDir()
			target := filepath.Join(root, ".claude", "settings.json")
			writeFile(t, target, tc.before, 0o644)
			for _, run := range []string{"first run", "second run"} {
				if _, err := mergeClaudeSettings(root, []byte(tc.wanted)); err != nil {
					t.Fatalf("%s: %v", run, err)
				}
				got, err := os.ReadFile(target)
				if err != nil {
					t.Fatal(err)
				}
				if string(got) != tc.after {
					t.Fatalf("%s:\n%s\nwant:\n%s", run, got, tc.after)
				}
			}
		})
	}
}

func TestInitRefusesBrokenClaudeSettings(t *testing.T) {
	for _, broken := range []string{`{"env":{}`, `{"env":{}} x`, `{"env":{},}`, `[]`} {
		root := t.TempDir()
		target := filepath.Join(root, ".claude", "settings.json")
		writeFile(t, target, broken, 0o644)
		if _, err := mergeClaudeSettings(root, []byte(settingsWanted)); err == nil || !strings.Contains(err.Error(), settingsRelPath) {
			t.Errorf("%s: err = %v, want one that names %s", broken, err, settingsRelPath)
		}
		if got, _ := os.ReadFile(target); string(got) != broken {
			t.Errorf("%s: the file was changed to %s", broken, got)
		}
	}
}
