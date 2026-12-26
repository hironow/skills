package core

import (
	"strings"
	"testing"
)

func TestLinesWithoutBreaksAtCommands(t *testing.T) {
	for _, tc := range []struct{ script, drop, want string }{
		{"a b; c d", "", "a b|; c d"},
		{"x=$(a; b | c); d", "", "x=|$(a|; b || c)|; d|a|; b || c)"},
		{"echo \"$(a; b)\"", "", "echo \"|$(a|; b)|\"|a|; b)"},
		{"git x $(a; b)", "", "git x $(a; b)|a|; b)"},
		{"a 'b c' d", "'b c'", "a  d"},
		{"git x \"$(a 'b c')\"", "\"$(a 'b c')\"", "git x |a 'b c')"},
		{"a \\\nb", "", "a b"},
		{"a; b", "; b", "a|"},
		{"echo $(a)", "", "echo |$(a)|a)"},
		{"case x in a) b ;; c) d ;; esac", "", "case x in a) b |;; c) d |;; esac"},
	} {
		facts := ParseBashScript(tc.script)
		var ranges []byteRange
		if at := strings.Index(tc.script, tc.drop); tc.drop != "" {
			ranges = []byteRange{{uint(at), uint(at + len(tc.drop))}}
		}
		if got := strings.Join(facts.linesWithout(ranges), "|"); got != tc.want {
			t.Errorf("linesWithout(%q, %q) = %q, want %q", tc.script, tc.drop, got, tc.want)
		}
	}
}
