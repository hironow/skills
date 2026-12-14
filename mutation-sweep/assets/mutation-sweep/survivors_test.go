package main

import (
	"slices"
	"testing"
)

func TestParseSurvivors(t *testing.T) {
	// given a list with a comment, a blank line and two entries
	text := "# file\tdecl\texpr\toperator\treason\n" +
		"\n" +
		"r.go\tShort\tlen(hex) > 12\t> -> >=\tequivalent: hex[:12] of 12 characters is hex\n" +
		"d.go\tF\ta == b\t== -> !=\tunreachable\n"

	// when it is parsed
	got, err := ParseSurvivors([]byte(text))
	// then each entry keeps its key, its reason and its line
	if err != nil {
		t.Fatalf("ParseSurvivors: %v", err)
	}
	want := []Expected{
		{Key: key("r.go", "Short", "len(hex) > 12", "> -> >="), Reason: "equivalent: hex[:12] of 12 characters is hex", Line: 3},
		{Key: key("d.go", "F", "a == b", "== -> !="), Reason: "unreachable", Line: 4},
	}
	if !slices.Equal(got, want) {
		t.Errorf("got %+v, want %+v", got, want)
	}
}

func TestParseSurvivorsRefusesAMalformedEntry(t *testing.T) {
	tests := map[string]string{
		"no reason":                      "r.go\tShort\tlen(hex) > 12\t> -> >=\t\n",
		"a reason of spaces only":        "r.go\tShort\tlen(hex) > 12\t> -> >=\t  \n",
		"four fields":                    "r.go\tShort\tlen(hex) > 12\t> -> >=\n",
		"a TAB in the key or the reason": "r.go\tShort\tlen(hex)\t> 12\t> -> >=\tequivalent\n",
		"an empty key field":             "r.go\t\tlen(hex) > 12\t> -> >=\tequivalent\n",
	}
	for name, text := range tests {
		t.Run(name, func(t *testing.T) {
			if got, err := ParseSurvivors([]byte(text)); err == nil {
				t.Errorf("accepted %+v", got)
			}
		})
	}
}

func TestCompare(t *testing.T) {
	a := key("d.go", "F", "a == b", "== -> !=")
	b := key("d.go", "G", "x < y", "< -> <=")
	gone := key("d.go", "H", "p || q", "|| -> &&")
	listed := func(keys ...Key) []Expected {
		var out []Expected
		for _, k := range keys {
			out = append(out, Expected{Key: k, Reason: "because"})
		}
		return out
	}
	tests := []struct {
		name     string
		all      []Key
		survived []Key
		expected []Expected
		want     []Problem
	}{
		{
			name: "every survivor is listed",
			all:  []Key{a, b}, survived: []Key{a}, expected: listed(a),
		},
		{
			name: "the same key twice in one declaration, both survive and both are listed",
			all:  []Key{a, a, b}, survived: []Key{a, a}, expected: listed(a, a),
		},
		{
			name: "a survivor nobody listed",
			all:  []Key{a, b}, survived: []Key{a, b}, expected: listed(a),
			want: []Problem{{Kind: Unlisted, Key: b, Listed: 0, Survived: 1}},
		},
		{
			name: "a listed survivor the tests now catch",
			all:  []Key{a, b}, survived: nil, expected: listed(a),
			want: []Problem{{Kind: NowCaught, Key: a, Listed: 1, Survived: 0}},
		},
		{
			name: "a listed key that no longer exists",
			all:  []Key{a}, survived: []Key{a}, expected: listed(a, gone),
			want: []Problem{{Kind: Gone, Key: gone, Listed: 1, Survived: 0}},
		},
		{
			name: "listed twice, one of the two survives",
			all:  []Key{a, a}, survived: []Key{a}, expected: listed(a, a),
			want: []Problem{{Kind: CountMismatch, Key: a, Listed: 2, Survived: 1}},
		},
		{
			name: "listed once, both of two survive",
			all:  []Key{a, a}, survived: []Key{a, a}, expected: listed(a),
			want: []Problem{{Kind: CountMismatch, Key: a, Listed: 1, Survived: 2}},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := Compare(tt.all, tt.survived, tt.expected)

			if !slices.Equal(got, tt.want) {
				t.Errorf("got %+v, want %+v", got, tt.want)
			}
		})
	}
}
