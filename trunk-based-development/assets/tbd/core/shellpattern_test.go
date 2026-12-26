package core

import "testing"

func TestMatchesPattern(t *testing.T) {
	for _, tc := range []struct {
		pattern, text string
		want          bool
	}{
		{"a.md", "a.md", true},
		{"a.md", "aXmd", false},
		{"*.md", "a.md", true},
		{"*.md", "a.mdx", false},
		{"a?c", "abc", true},
		{"a?c", "ac", false},
		{"[abc]x", "bx", true},
		{"[a-c]x", "dx", false},
		{"[!a-c]x", "dx", true},
		{"[^a-c]x", "ax", false},
		{"[]a]", "]", true},
		{"[!]a]", "]", false},
		{"[[:digit:]-]", "4", true},
		{"[[:digit:]-]", "-", true},
		{"[[:digit:]-]", "a", false},
		{`[\]`, `\`, true},
		{"[[]", "[", true},
		{"[a", "[a", true},
		{"[", "[", true},
		{"[!", "[!", true},
		{`a\`, `a\`, true},
		{`\*`, "*", true},
		{`\*`, "a", false},
		{"@(a|b)c", "bc", true},
		{"@(a|b)c", "abc", false},
		{"?(a)b", "b", true},
		{"*(ab)c", "ababc", true},
		{"+(a)", "", false},
		{"@(a|*(b)c)", "bbc", true},
		{"a|b", "a|b", true},
		{"a)", "a)", true},
		{"a\nb*", "a\nbc", true},
		{"@(a", "@(a", true},
	} {
		if got, _ := matchesPattern(tc.pattern, tc.text, false); got != tc.want {
			t.Errorf("matchesPattern(%q, %q) = %t, want %t", tc.pattern, tc.text, got, tc.want)
		}
	}
	if got, isExact := matchesPattern("!(a)b", "xb", false); !got || isExact {
		t.Errorf("matchesPattern(!(a)b, xb) = %t, %t, want true, false", got, isExact)
	}
	if got, _ := matchesPattern("A*", "ab", true); !got {
		t.Error("matchesPattern does not ignore the case")
	}
}
