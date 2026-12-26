package core

import (
	"strings"
	"testing"

	"mvdan.cc/sh/v3/syntax"
)

func TestExpandBracesUpToTheLimit(t *testing.T) {
	for _, tc := range []struct {
		word  string
		limit int
		want  string
	}{
		{"{a,b}{c,d}", 4, "ac ad bc bd"},
		{"{a,b}{c,d}", 3, "too many"},
		{"{1..4}", 4, "1 2 3 4"},
		{"{1..4}", 3, "{1..4}"},
		{"{4..1..3}", 4, "4 1"},
		{"{3..3}", 1, "3"},
		{"{c..a}", 4, "c b a"},
	} {
		file, err := syntax.NewParser().Parse(strings.NewReader(tc.word), "")
		if err != nil {
			t.Fatal(err)
		}
		words, isWithin := expandBraces(file.Stmts[0].Cmd.(*syntax.CallExpr).Args[0], tc.limit)
		got := "too many"
		if isWithin {
			var texts []string
			for _, w := range words {
				var text strings.Builder
				for _, part := range w.Parts {
					if err := syntax.NewPrinter().Print(&text, part); err != nil {
						t.Fatal(err)
					}
				}
				texts = append(texts, text.String())
			}
			got = strings.Join(texts, " ")
		}
		if got != tc.want {
			t.Errorf("expandBraces(%s, %d) = %q, want %q", tc.word, tc.limit, got, tc.want)
		}
	}
}
