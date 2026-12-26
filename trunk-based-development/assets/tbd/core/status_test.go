package core

import (
	"slices"
	"strconv"
	"strings"
	"testing"
)

// onOldTrunk is a line whose first change is on a commit that is not the end of "trunk" any more.
func onOldTrunk(line Line) Line {
	line.Changes = slices.Clone(line.Changes)
	line.Changes[0].Base = "old"
	return line
}

func TestStatusOfAChangeInTheLine(t *testing.T) {
	t.Parallel()
	waiting, _, _ := trainOf("").Join("p2", "w", nil, start)
	conflicting := trainOf("", "")
	conflicting = conflicting.Return(conflicting.Changes[1], ReasonConflictBelow, "変更 1", nil, start).Line
	stacked := trainOf("", "", "").Report(3, "c3", ResultFailed, "tbd-verify")
	belowMoved := stacked.Restack(Move{Change: stacked.Changes[1], Onto: "c1"}, "n2", ReasonBelowChanged, true, nil).Line
	const checksAgain = "検査に落ちた（tbd-verify）が、土台（trunk か、下に積んだ変更）が変わったので、積み直して検査し直す。次を待つ: "
	for name, tc := range map[string]struct {
		line   Line
		number int
		want   State
		says   string
	}{
		"no terminal submitted it yet":    {waiting, 2, StateWaiting, "順番を待っている"},
		"it is being checked":             {trainOf(""), 1, StateChecking, "検査中"},
		"it is being checked again":       {restacked(trainOf("")), 1, StateChecking, "trunk が先に進んだ"},
		"it passed behind another one":    {trainOf("", ResultPassed), 2, StatePassed, "先に出した変更 1"},
		"it passed":                       {trainOf(ResultPassed), 1, StatePassed, "CI の job"},
		"it passed during a freeze":       {frozen(trainOf(ResultPassed)), 1, StatePassed, "凍結中"},
		"it failed behind another one":    {trainOf("", "").Report(2, "c2", ResultFailed, "build", "lint"), 2, StateFailed, "（build、lint）。次を待つ: 先に出した変更 1"},
		"a person has to approve it":      {alone(NewLine(), "trunk", ResultAsked), 1, StateNeedsPerson, "承認"},
		"its run has no result":           {trainOf(ResultNone), 1, StateNeedsPerson, "run をやり直す"},
		"it is on top of a conflict":      {conflicting, 2, StateReturned, "衝突する: 変更 1"},
		"somebody marked it as withdrawn": {marked(trainOf(ResultPassed), 1), 1, StateWithdrawn, "取り下げた"},

		"it failed on the trunk":                                {trainOf(ResultFailed), 1, StateFailed, "検査に落ちた。次を待つ: CI の job"},
		"it failed on the trunk during a freeze":                {frozen(trainOf(ResultFailed)), 1, StateFailed, "検査に落ちた。次を待つ: trunk は凍結中"},
		"it failed, and nothing below it changed":               {stacked, 3, StateFailed, "次を待つ: 先に出した変更 1, 2 の結果"},
		"it failed, and the trunk moved":                        {onOldTrunk(trainOf("").Report(1, "c1", ResultFailed, "tbd-verify")), 1, StateWaiting, checksAgain + "CI の job"},
		"it failed, and the trunk moved during a freeze":        {frozen(onOldTrunk(trainOf("").Report(1, "c1", ResultFailed, "tbd-verify"))), 1, StateWaiting, checksAgain + "trunk は凍結中"},
		"it failed, and the trunk moved below the others":       {frozen(onOldTrunk(stacked)), 3, StateWaiting, checksAgain + "trunk は凍結中"},
		"it failed, and the one below it has another commit":    {belowMoved, 3, StateWaiting, checksAgain + "CI の job"},
		"it failed alone":                                       {frozen(alone(NewLine(), "trunk", ResultFailed)), 1, StateFailed, "次を待つ: trunk は凍結中"},
		"it failed alone, and the trunk moved":                  {frozen(alone(NewLine(), "old", "").Report(1, "alone", ResultFailed, "tbd-verify")), 1, StateWaiting, "積み直して検査し直す。次を待つ: trunk は凍結中"},
		"it repairs the incident, and failed on an old trunk":   {frozen(urgent(onOldTrunk(trainOf("").Report(1, "c1", ResultFailed, "tbd-verify")))), 1, StateWaiting, "積み直して検査し直す。次を待つ: CI の job"},
		"its build failed, and the trunk moved during a freeze": {frozen(onOldTrunk(trainOf("").Report(1, "c1", ResultFailed, "build"))), 1, StateFailed, "検査に落ちた（build）。次を待つ: trunk は凍結中"},
		"nobody knows what failed, and the trunk moved":         {onOldTrunk(trainOf(ResultFailed)), 1, StateFailed, "検査に落ちた。次を待つ: CI の job"},
		"it passed, and the trunk moved during a freeze":        {frozen(onOldTrunk(trainOf(ResultPassed))), 1, StatePassed, "検査に通った。次を待つ: trunk は凍結中"},
		"it is being checked, and the trunk moved":              {onOldTrunk(trainOf("")), 1, StateChecking, "検査中"},
		"a person has to approve it, and the trunk moved":       {alone(NewLine(), "old", ResultAsked), 1, StateNeedsPerson, "承認"},
		"somebody marked it as withdrawn, and the trunk moved":  {marked(onOldTrunk(trainOf(ResultFailed)), 1), 1, StateWithdrawn, "取り下げた"},
	} {
		c := tc.line.Changes[slices.IndexFunc(tc.line.Changes, func(c LineChange) bool { return c.Number == tc.number })]
		got := tc.line.Status(c, "trunk")
		if got.State != tc.want || !strings.Contains(got.Says, tc.says) || got.Number != tc.number || got.SHA != c.SHA || !slices.Equal(got.FailedChecks, c.FailedChecks) {
			t.Errorf("%s: %+v, want %s that says %q", name, got, tc.want, tc.says)
		}
	}
}

func TestStatusOfAChangeThatLeftTheLine(t *testing.T) {
	t.Parallel()
	for name, tc := range map[string]struct {
		last             LineChange
		onTrunk, shallow bool
		want             State
		says             string
	}{
		"it landed":                               {LineChange{SHA: "c1", Result: ResultPassed}, true, true, StateLanded, "trunk に入った"},
		"it failed":                               {LineChange{SHA: "c1", Result: ResultFailed}, false, true, StateRejected, "trunk には入っていない"},
		"somebody withdrew it after it failed":    {LineChange{SHA: "c1", Result: ResultFailed, Withdrawn: true}, false, true, StateWithdrawn, "取り下げた"},
		"somebody deleted its branch":             {LineChange{SHA: "c1", Result: ResultPassed}, false, false, StateWithdrawn, "取り下げられた"},
		"its commit may be older than the clone":  {LineChange{SHA: "c1", Result: ResultPassed}, false, true, StateUnknown, "git fetch --unshallow"},
		"its author did not submit it again":      {LineChange{Reason: ReasonConflictTrunk}, false, true, StateReturned, "出し直されないまま"},
		"its author gave up before it was queued": {LineChange{}, false, true, StateWithdrawn, "取り下げられた"},
	} {
		if got := tc.last.Ended(tc.onTrunk, tc.shallow); got.State != tc.want || !strings.Contains(got.Says, tc.says) {
			t.Errorf("%s: %+v, want %s that says %q", name, got, tc.want, tc.says)
		}
	}
}

func TestNamed(t *testing.T) {
	t.Parallel()
	first := trainOf("", "", "")
	for i, sha := range []string{"aaaaaaa1", "bbbbbbb2", "1234567c"} {
		first.Changes[i].SHA = sha
	}
	failed := first.Report(2, "bbbbbbb2", ResultFailed)
	now := failed.Restack(Move{Change: first.Changes[2], Onto: "n"}, "ccccccc3", ReasonBelowChanged, true, nil).Line
	now.Changes = now.Changes[2:]
	past := []Line{failed, first}
	for name, want := range map[string]string{
		"": "3 | 2 1", "3": "3 |", "2": "| 2", "4": "|", "0": "|", "-1": "|",
		"ccccccc": "3 |", "1234567": "3 |", "bbbbbbb2": "| 2", "aaaaaa": "|", "ddddddd": "|",
	} {
		here, gone := now.Named(name, past)
		got := strings.TrimSpace(placesOfNumbers(here) + "| " + placesOfNumbers(gone))
		if got != want {
			t.Errorf("%q: got %q, want %q", name, got, want)
		}
		if len(gone) > 0 && gone[0].Number == 2 && gone[0].Result != ResultFailed {
			t.Errorf("%q: %+v, want the newest state", name, gone[0])
		}
	}
}

func TestNamedReadsANumberThatNoChangeHasAsSHA(t *testing.T) {
	t.Parallel()
	line := Line{Next: 1234567, Changes: []LineChange{{Number: 3, SHA: "1234567c"}}}
	if here, _ := line.Named("1234567", nil); len(here) != 1 {
		t.Errorf("got %v, want change 3", here)
	}
}

func placesOfNumbers(changes []LineChange) string {
	var numbers strings.Builder
	for _, c := range changes {
		numbers.WriteString(strconv.Itoa(c.Number) + " ")
	}
	return numbers.String()
}
