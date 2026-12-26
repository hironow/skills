package core

import (
	"reflect"
	"strings"
	"testing"
)

const start = int64(60_000)

func queuedSubmissions(line Line) []string {
	var names []string
	for _, c := range line.Changes {
		if c.SHA != "" {
			names = append(names, SubmissionName(c.Number, c.SHA))
		}
	}
	return names
}

func TestChangeNumber(t *testing.T) {
	for name, want := range map[string]int{
		"12-0123456789ab": 12, "1-0123456789ab": 1, "0123456789ab": 0, "revert-0123456789ab": 0, "012345678901": 0,
		"0-0123456789ab": 0, "12-xyz": 0, "12-0123456789abcd": 0, "99999999999999999999-0123456789ab": 0,
	} {
		if got := ChangeNumber(name); got != want {
			t.Errorf("%s: got %d, want %d", name, got, want)
		}
	}
	if got := SubmissionName(12, "0123456789abcdef"); got != "12-0123456789ab" {
		t.Errorf("got %s", got)
	}
}

func TestReadableLine(t *testing.T) {
	if err := NewLine().CheckVersion(); err != nil {
		t.Error(err)
	}
	if err := (Line{Version: LineVersion + 1}).CheckVersion(); err == nil {
		t.Error("a line of a newer tbd must not be read as if it were known")
	}
}

func TestParseLineRefs(t *testing.T) {
	const queued = "1-0123456789ab"
	got := ParseLineRefs("aaa\trefs/heads/main\neee\t"+OldLineRef+"\nbbb\trefs/heads/queue/line\nccc\trefs/heads/queue/"+queued+"\nddd\trefs/tags/v1\n", "queue/")
	want := LineRefs{Commit: "bbb", Old: "eee", Heads: map[string]string{"main": "aaa", "queue/" + queued: "ccc"}, Queued: []string{queued}}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got %+v, want %+v", got, want)
	}
	if err := got.CheckTrunk("main"); err != nil {
		t.Error(err)
	}
	if err := got.CheckTrunk("master"); err == nil || !strings.Contains(err.Error(), "master") {
		t.Errorf("err = %v, want one that names the missing trunk", err)
	}
}

func TestParseLineRefsBeforeTheLineIsABranch(t *testing.T) {
	got := ParseLineRefs("aaa\trefs/heads/main\neee\t"+OldLineRef+"\n", "queue/")
	if want := (LineRefs{Old: "eee", Heads: map[string]string{"main": "aaa"}}); !reflect.DeepEqual(got, want) {
		t.Errorf("got %+v, want %+v", got, want)
	}
}

func TestFollowTheLineOfAnOlderVersion(t *testing.T) {
	old, _, _ := NewLine().Join("p", "w", nil, start)
	old.Freeze, old.LastCommand = &Freeze{Issue: 9}, 5
	retired, ok := old.Retire()
	if !ok || retired.CheckVersion() == nil {
		t.Errorf("an older tbd can still read %+v", retired)
	}
	if _, again := retired.Retire(); again {
		t.Error("retired twice")
	}
	known := func(next int, lastCommand int64) Line {
		l := NewLine()
		l.Next, l.LastCommand = next, lastCommand
		return l
	}
	frozen := known(2, 5)
	frozen.Freeze = old.Freeze
	for name, tc := range map[string]struct{ line, want Line }{
		"the first line of the branch": {NewLine(), frozen},
		"the old line knows more":      {known(1, 4), frozen},
		"both know the same command":   {known(2, 5), known(2, 5)},
		"the branch knows more":        {known(7, 6), known(7, 6)},
	} {
		for state, l := range map[string]Line{"in use": old, "retired": retired} {
			if got, err := tc.line.Follow(l); err != nil || !reflect.DeepEqual(got, tc.want) {
				t.Errorf("%s, %s: got %+v, %v, want %+v", name, state, got, err, tc.want)
			}
		}
	}
	for _, version := range []int{LineVersion - 1, retiredVersion + 1} {
		if _, err := NewLine().Follow(Line{Version: version}); err == nil {
			t.Errorf("version %d is not known", version)
		}
	}
}

func TestLease(t *testing.T) {
	for _, tc := range []struct {
		name string
		line Line
		want bool
	}{
		{"nobody has it", NewLine(), false},
		{"another change has it", NewLine().Lend(1, 100), true},
		{"the change itself has it", NewLine().Lend(2, 100), false},
		{"it is over", NewLine().Lend(1, 100-leaseTime), false},
		{"its clock is ahead", NewLine().Lend(1, 101), false},
	} {
		if got := tc.line.IsLeased(2, 100); got != tc.want {
			t.Errorf("%s: leased = %v, want %v", tc.name, got, tc.want)
		}
	}
	line, c, _ := NewLine().Join("p", "w", nil, 100)
	if got := line.Lend(c.Number, 100).Stack(c.Number, Submission{SHA: "c"}); got.Lease != nil {
		t.Errorf("the lease stays after the submission: %+v", got.Lease)
	}
}

func TestALineCannotControlTheTerminal(t *testing.T) {
	bad := func(s string) string { return "\x1b[31m" + s + "\x07" }
	line := Line{Next: 3, Changes: []LineChange{{Number: 1, SHA: bad("c1"), Reason: Reason(bad("why")), Detail: bad("more"), FailedChecks: []string{bad("build")}, AwaitingApproval: []string{bad("c0")}}, {Number: 2}}}
	want := Line{Next: 3, Changes: []LineChange{{Number: 1, SHA: "c1", Reason: "why", Detail: "more", FailedChecks: []string{"build"}, AwaitingApproval: []string{"c0"}}, {Number: 2}}}
	if got := line.Printable(); !reflect.DeepEqual(got, want) {
		t.Errorf("got %+v, want %+v", got, want)
	}
	if line.Changes[0].Detail != bad("more") || line.Changes[0].FailedChecks[0] != bad("build") {
		t.Errorf("Printable changed its input: %+v", line)
	}
}

func TestCheckLine(t *testing.T) {
	const first, tenth = "1-0123456789ab", "10-0123456789ab"
	for name, tc := range map[string]struct {
		refs LineRefs
		old  Line
		want string
	}{
		"a numbered change without a line": {LineRefs{Queued: []string{"0123456789ab", first}}, Line{}, "queue/" + first},
		"the next number of the old line":  {LineRefs{Queued: []string{tenth}}, Line{Next: 10}, "queue/" + tenth},
		"a number that the old line gave":  {LineRefs{Queued: []string{tenth}}, Line{Next: 11}, ""},
		"a change without a number":        {LineRefs{Queued: []string{"0123456789ab"}}, Line{}, ""},
		"an empty queue":                   {LineRefs{}, Line{}, ""},
		"a numbered change next to a line": {LineRefs{Commit: "aaa", Queued: []string{first}}, Line{}, ""},
	} {
		err := tc.refs.CheckLine(tc.old, "queue/")
		if (err == nil) != (tc.want == "") || err != nil && !strings.Contains(err.Error(), tc.want) {
			t.Errorf("%s: err = %v, want one with %q", name, err, tc.want)
		}
	}
}
