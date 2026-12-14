package core

import (
	"slices"
	"strings"
	"testing"
)

func TestParseDecisionsReadsEntriesAndSkipsCommentsAndBlankLines(t *testing.T) {
	// given a list with a comment, a blank line, and two entries
	text := "# decisions the shell keeps\n\napp/app.go\tRun\tlen(args) < 2\tbranch\tCLI usage check\r\n" +
		"app/app.go\tRun\tswitch resp.StatusCode\tswitch\tretry on HTTP 5xx is transport policy\n"

	// when it is parsed
	got, err := ParseDecisions([]byte(text))
	// then both entries come back with their reasons and line numbers
	if err != nil {
		t.Fatalf("ParseDecisions: %v", err)
	}
	want := []Listed{
		{Key: Key{File: "app/app.go", Decl: "Run", Expr: "len(args) < 2", Kind: KindBranch}, Reason: "CLI usage check", Line: 3},
		{Key: Key{File: "app/app.go", Decl: "Run", Expr: "switch resp.StatusCode", Kind: KindSwitch}, Reason: "retry on HTTP 5xx is transport policy", Line: 4},
	}
	if !slices.Equal(got, want) {
		t.Errorf("got %+v\nwant %+v", got, want)
	}
}

func TestParseDecisionsRefusesAMalformedEntry(t *testing.T) {
	for _, c := range []struct {
		name, line, wantErr string
	}{
		{"no reason", "a.go\tF\tx > 1\tbranch", "5"},
		{"a TAB inside a field", "a.go\tF\tx\t> 1\tbranch\treason", "5"},
		{"an empty field", "a.go\t\tx > 1\tbranch\treason", "field 2 is empty"},
		{"a blank reason", "a.go\tF\tx > 1\tbranch\t  ", "field 5 is empty"},
		{"an unknown kind", "a.go\tF\tx > 1\tunknown\treason", `kind "unknown"`},
	} {
		t.Run(c.name, func(t *testing.T) {
			// when a list with the entry is parsed
			_, err := ParseDecisions([]byte("# head\n" + c.line + "\n"))

			// then it is refused, naming the line
			if err == nil || !strings.Contains(err.Error(), "line 2") || !strings.Contains(err.Error(), c.wantErr) {
				t.Errorf("err = %v, want one naming line 2 and %q", err, c.wantErr)
			}
		})
	}
}

func TestAKeyWithATabOrNewlineReadsBackFromTheList(t *testing.T) {
	// given a decision whose expression holds a raw TAB, LF, and CR
	key := NewKey("app/app.go", "Run", "s == `a\tb\nc\rd`", KindBranch)

	// when its printed key gets a reason and is parsed as a list line
	got, err := ParseDecisions([]byte(key.String() + "\tlegacy parser\n"))
	// then the entry is the same key
	if err != nil {
		t.Fatalf("ParseDecisions: %v", err)
	}
	if len(got) != 1 || got[0].Key != key {
		t.Fatalf("got %+v, want the key %+v", got, key)
	}
	if want := `s == ` + "`a\\tb\\nc\\rd`"; key.Expr != want {
		t.Errorf("Expr = %q, want %q", key.Expr, want)
	}
}

func TestARawTabAndABackslashTMakeDifferentKeys(t *testing.T) {
	// given a listed decision on a raw string holding a real TAB
	tab := NewKey("app/app.go", "Run", "s == `a\tb`", KindBranch)
	list, err := ParseDecisions([]byte(tab.String() + "\tsplits a TSV row\n"))
	if err != nil {
		t.Fatalf("ParseDecisions: %v", err)
	}

	// when the code changes to the two characters backslash and t
	text := NewKey("app/app.go", "Run", "s == `a\\tb`", KindBranch)
	got := Compare([]Key{text}, list)

	// then the new decision is unlisted and the old entry is stale (`a\\tb`
	// sorts before `a\tb`)
	want := []Problem{
		{Kind: Unlisted, Key: text, Found: 1},
		{Kind: Gone, Key: tab, Listed: 1},
	}
	if !slices.Equal(got, want) {
		t.Errorf("got %+v\nwant %+v", got, want)
	}
}

func TestCompareFindsUnlistedGoneAndMiscountedDecisions(t *testing.T) {
	key := func(expr string) Key { return NewKey("app/app.go", "Run", expr, KindBranch) }
	listed := func(expr string) Listed { return Listed{Key: key(expr), Reason: "r"} }

	// given decisions found in the shell and the list
	found := []Key{key("a > 1"), key("b < 2"), key("c == 3"), key("c == 3"), key("d != 4")}
	list := []Listed{listed("b < 2"), listed("c == 3"), listed("d != 4"), listed("d != 4"), listed("gone > 0")}

	// when they are compared
	got := Compare(found, list)

	// then each disagreement is one problem, sorted by key
	want := []Problem{
		{Kind: Unlisted, Key: key("a > 1"), Found: 1},
		{Kind: CountMismatch, Key: key("c == 3"), Listed: 1, Found: 2},
		{Kind: CountMismatch, Key: key("d != 4"), Listed: 2, Found: 1},
		{Kind: Gone, Key: key("gone > 0"), Listed: 1},
	}
	if !slices.Equal(got, want) {
		t.Errorf("got %+v\nwant %+v", got, want)
	}
}

func TestProblemKindsReadAsSentences(t *testing.T) {
	for kind, want := range map[ProblemKind]string{
		Unlisted:      "is a shell decision and is not listed",
		Gone:          "is listed but no such decision exists",
		CountMismatch: "appears a different number of times than it is listed",
	} {
		if got := kind.String(); got != want {
			t.Errorf("%d.String() = %q, want %q", int(kind), got, want)
		}
	}
}
