package core

import (
	"slices"
	"testing"
)

func TestWhyRestacked(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name      string
		change    LineChange
		knownBase bool
		want      Reason
	}{
		{"it passed on the trunk while others were on their way", LineChange{Base: "trunk", Alone: true}, true, ReasonBehindTrain},
		{"its base was the trunk", LineChange{Base: "old"}, true, ReasonTrunkMoved},
		{"alone, and its base was the trunk", LineChange{Base: "old", Alone: true}, true, ReasonTrunkMoved},
		{"its base was a change that left the queue", LineChange{Base: "gone"}, false, ReasonBelowChanged},
		{"another change comes before it now", LineChange{Base: "trunk"}, true, ReasonBelowChanged},
	} {
		if got := (Move{Change: tc.change}).WhyRestacked("trunk", tc.knownBase); got != tc.want {
			t.Errorf("%s: got %s, want %s", tc.name, got, tc.want)
		}
	}
}

func TestWhyConflicting(t *testing.T) {
	t.Parallel()
	if why, detail := (Move{Onto: "0123456789abcdef"}).WhyConflicting("0123456789abcdef"); why != ReasonConflictTrunk || detail != "trunk の 0123456789ab" {
		t.Errorf("got %s, %q", why, detail)
	}
	if why, detail := (Move{Onto: "c4", Below: 4}).WhyConflicting("trunk"); why != ReasonConflictBelow || detail != "変更 4" {
		t.Errorf("got %s, %q", why, detail)
	}
}

func TestEveryReasonHasWords(t *testing.T) {
	t.Parallel()
	for _, r := range []Reason{ReasonTrunkMoved, ReasonBelowChanged, ReasonBehindTrain, ReasonConflictTrunk, ReasonConflictBelow, ReasonTrunkRed, ReasonPushRefused, ReasonNeedsSignature} {
		if r.Words() == string(r) {
			t.Errorf("%s has no words", r)
		}
	}
	if got := Reason("later").Words(); got != "later" {
		t.Errorf("a reason of a newer tbd reads %q", got)
	}
}

func TestRefusedBranch(t *testing.T) {
	t.Parallel()
	const workflow = "refusing to allow a GitHub App to create or update workflow `.github/workflows/x.yaml` without `workflows` permission"
	const output = "remote: a rule\nTo https://github.com/owner/repo\n" +
		" ! [remote rejected] 1234 -> queue/line (atomic transaction failed)\n" +
		" ! [remote rejected] 5678 -> queue/2-0123456789ab (" + workflow + ")\n" +
		" ! [remote rejected] 5678 -> queue/4-0123456789ab (push declined due to repository rule violations)\n" +
		" ! [remote rejected] 5678 -> queue/5-0123456789ab (Internal Server Error)\n"
	for branch, want := range map[string]string{
		"queue/2-0123456789ab": workflow, "queue/4-0123456789ab": "push declined due to repository rule violations",
		"queue/5-0123456789ab": "", "queue/line": "", "queue/3-0123456789ab": "", "2-0123456789ab": "",
	} {
		if got := RefusedBranch(output, branch); got != want {
			t.Errorf("%s: got %q, want %q", branch, got, want)
		}
	}
	if got := RefusedBranch("fatal: unable to access: could not resolve host", "queue/line"); got != "" {
		t.Errorf("a network failure counts as a refusal: %q", got)
	}
}

func TestLacksWorkflowPermission(t *testing.T) {
	t.Parallel()
	const refused = " ! [remote rejected] 1234 -> refs/tbd/last-green (refusing to allow a GitHub App to create or update workflow `.github/workflows/x.yaml` without `workflows` permission)"
	for _, tc := range []struct {
		name, output, ref string
		want              bool
	}{
		{"the workflow files", "To https://github.com/owner/repo\n" + refused, LastGreenRef, true},
		{"the workflow files of another ref", refused, "refs/tbd/line", false},
		{"a rule", " ! [remote rejected] 1234 -> refs/tbd/last-green (push declined due to repository rule violations)", LastGreenRef, false},
		{"the network", "fatal: unable to access: could not resolve host", LastGreenRef, false},
	} {
		if got := LacksWorkflowPermission(tc.output, tc.ref); got != tc.want {
			t.Errorf("%s: got %v", tc.name, got)
		}
	}
}

func TestRestacked(t *testing.T) {
	t.Parallel()
	line := trainOf("", "", ResultPassed, "")
	for i := range 3 {
		line.Changes[i].Restacked = true
	}
	line = marked(line, 2)
	if got := line.Restacked(); len(got) != 1 || got[0].Number != 1 {
		t.Errorf("got %+v, want only change 1", got)
	}
}

func TestLeftBranches(t *testing.T) {
	t.Parallel()
	const a, b = "aaaaaaaaaaaa", "bbbbbbbbbbbb"
	line := Line{Next: 5, Changes: []LineChange{{Number: 1, SHA: a}, {Number: 2}, {Number: 4, SHA: a, Withdrawn: true}}}
	old := Line{Next: 4, Changes: []LineChange{{Number: 3, SHA: b}}}
	queued := []string{"1-" + a, "1-" + b, "2-" + a, "3-" + a, "3-" + b, "4-" + a, "5-" + a, a, "revert"}
	if got, want := line.LeftBranches(queued, old).Branches, []string{"1-" + b, "2-" + a, "3-" + a}; !slices.Equal(got, want) {
		t.Errorf("got %q, want %q", got, want)
	}
}
