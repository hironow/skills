package core

import (
	"strings"
	"testing"
)

func TestFormatPrintf(t *testing.T) {
	full := strings.Repeat("a", maxGuardTotalBytes)
	for _, tc := range []struct {
		args []string
		want string
	}{
		{nil, ""},
		{[]string{"x", "a"}, "x"},
		{[]string{`%s\n`, "a"}, "a\n"},
		{[]string{`%s\n`, "a", "b"}, "a\nb\n"},
		{[]string{"%s-%s ", "a", "b", "c"}, "a-b c- "},
		{[]string{"%b%%", `a\tb`}, "a\tb%"},
		{[]string{"%s", full, "b", "c"}, full + "b"},
	} {
		if got := formatPrintf(tc.args); got != tc.want {
			t.Errorf("formatPrintf(%.99q) = %.99q, want %.99q", tc.args, got, tc.want)
		}
	}
}

func TestUnescape(t *testing.T) {
	for text, want := range map[string]string{
		`a\nb\tc`:      "a\nb\tc",
		`\\ \' \"`:     `\ ' "`,
		`\x2fa`:        "/a",
		`\xg`:          `\xg`,
		`\u002f\U2f`:   "//",
		`\ug \Ug`:      `\ug \Ug`,
		`\057\0`:       "/\x00",
		`\7`:           "\a",
		`\8 \e \d`:     `\8 \e \d`,
		`a\`:           `a\`,
		"no backslash": "no backslash",
	} {
		if got := unescape(text); got != want {
			t.Errorf("unescape(%q) = %q, want %q", text, got, want)
		}
	}
}
