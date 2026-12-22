package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const (
	settingsWanted = `{
  "env": {"TBD_AGENT": "claude-code"},
  "permissions": {"deny": ["Bash(new:*)", "Bash(a:*)", "Bash(b:*)"]},
  "hooks": {"PreToolUse": [{"matcher": "Bash|Edit", "hooks": [{"type": "command", "command": "guard \"$X\""}]}]}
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
            "command": "guard \"$X\""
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

func TestInitKeepsTheUsersClaudeSettings(t *testing.T) {
	tmpl, err := readTemplate("templates/claude/settings.json")
	if err != nil {
		t.Fatal(err)
	}
	// A Windows checkout embeds the template with CRLF line ends; init writes LF.
	fresh := strings.ReplaceAll(string(tmpl), "\r\n", "\n")
	for _, tc := range []struct{ name, wanted, before, after string }{
		{"fields and order", settingsWanted, settingsBefore, settingsAfter},
		{"nothing set yet", string(tmpl), "{}", fresh},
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
