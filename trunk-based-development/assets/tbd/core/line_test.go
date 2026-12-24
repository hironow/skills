package core

import (
	"reflect"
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
	got := ParseLineRefs("aaa\trefs/heads/main\nbbb\t"+LineRef+"\nccc\trefs/heads/queue/"+queued+"\nddd\trefs/tags/v1\n", "queue/")
	want := LineRefs{Commit: "bbb", Heads: map[string]string{"main": "aaa", "queue/" + queued: "ccc"}, Queued: []string{queued}}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got %+v, want %+v", got, want)
	}
}
