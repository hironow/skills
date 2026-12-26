package core

import "testing"

func TestLastKnown(t *testing.T) {
	t.Parallel()
	first := trainOf("", "")
	past := []Line{NewLine(), first.Return(first.Changes[1], ReasonConflictBelow, "", nil, start).Line, restacked(first), first}
	for number, want := range map[int]string{1: "c1", 2: "c2", 3: ""} {
		if got, found := LastKnown(past, number); got.SHA != want || found != (want != "") {
			t.Errorf("change %d: got %+v, %v, want %q", number, got, found, want)
		}
	}
	if got, _ := LastKnown(past[2:], 1); got.SHA != "n1" {
		t.Errorf("got %+v, want the newest commit", got)
	}
}
