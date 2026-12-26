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
	want := LineRefs{Commit: "bbb", Heads: map[string]string{"main": "aaa", "queue/line": "bbb", "queue/" + queued: "ccc"}, Queued: []string{queued}}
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

func TestTheSuccessorOfAnOldLine(t *testing.T) {
	old := NewLine()
	old, _, _ = old.Join("p", "w", start)
	old.Freeze, old.LastCommand = &Freeze{Issue: 9}, 5
	want := Line{Version: LineVersion, Next: 2, Freeze: old.Freeze, LastCommand: 5}
	retired, ok := old.Retire()
	if !ok || retired.CheckVersion() == nil {
		t.Errorf("an older tbd can still read %+v", retired)
	}
	if _, again := retired.Retire(); again {
		t.Error("retired twice")
	}
	for name, l := range map[string]Line{"in use": old, "retired": retired} {
		if got, err := l.Successor(); err != nil || !reflect.DeepEqual(got, want) {
			t.Errorf("%s: got %+v, %v, want %+v", name, got, err, want)
		}
	}
	for _, version := range []int{LineVersion - 1, retiredVersion + 1} {
		if _, err := (Line{Version: version}).Successor(); err == nil {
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
	line, c, _ := NewLine().Join("p", "w", 100)
	if got := line.Lend(c.Number, 100).Stack(c.Number, Submission{SHA: "c"}); got.Lease != nil {
		t.Errorf("the lease stays after the submission: %+v", got.Lease)
	}
}
