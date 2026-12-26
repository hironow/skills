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
	asked := func(trunk string) Line {
		return alone(NewLine(), trunk, "").Ask(LineChange{Number: 1, SHA: "alone"}, []ApprovalPlan{{SHA: "alone"}})
	}
	const checksAgain = "検査に落ちた（tbd-verify）が、土台（trunk か、下に積んだ変更）が変わったので、積み直して検査し直す。次を待つ: "
	for name, tc := range map[string]struct {
		line   Line
		number int
		want   State
		says   string
	}{
		"no terminal submitted it yet":    {waiting, 2, StateWaiting, "queue に出す途中"},
		"it is being checked":             {trainOf(""), 1, StateChecking, "検査中"},
		"it is being checked again":       {restacked(trainOf("")), 1, StateChecking, "trunk が先に進んだ"},
		"it passed behind another one":    {trainOf("", ResultPassed), 2, StatePassed, "先に出した変更 1"},
		"it passed":                       {trainOf(ResultPassed), 1, StatePassed, "CI の job"},
		"it passed during a freeze":       {frozen(trainOf(ResultPassed)), 1, StatePassed, "凍結中"},
		"it failed behind another one":    {trainOf("", "").Report(2, "c2", ResultFailed, "build", "lint"), 2, StateFailed, "（build、lint）。次を待つ: 先に出した変更 1"},
		"a person has to approve it":      {asked("trunk"), 1, StateNeedsPerson, "人の承認を待つ"},
		"approved, but its run stands":    {asked("trunk").Report(1, "alone", ResultAsked), 1, StateNeedsPerson, "人を待つ。することは、"},
		"its run has no result":           {trainOf(ResultNone), 1, StateNeedsPerson, "run をやり直す"},
		"it is on top of a conflict":      {conflicting, 2, StateReturned, "衝突する: 変更 1"},
		"it can be over already":          {conflicting, 2, StateReturned, "tbd withdraw 2 で消す"},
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
		"a person has to approve it, and the trunk moved":       {asked("old"), 1, StateNeedsPerson, "人の承認を待つ"},
		"somebody marked it as withdrawn, and the trunk moved":  {marked(onOldTrunk(trainOf(ResultFailed)), 1), 1, StateWithdrawn, "取り下げた"},
	} {
		c := tc.line.Changes[slices.IndexFunc(tc.line.Changes, func(c LineChange) bool { return c.Number == tc.number })]
		got := tc.line.Status(c, "trunk")
		if got.State != tc.want || !strings.Contains(got.Says, tc.says) || got.Number != tc.number || got.SHA != c.SHA || !slices.Equal(got.FailedChecks, c.FailedChecks) {
			t.Errorf("%s: %+v, want %s that says %q", name, got, tc.want, tc.says)
		}
	}
}

func TestStatusListsTheCommitsThatWaitForAnApproval(t *testing.T) {
	t.Parallel()
	asked := alone(NewLine(), "trunk", "").Ask(LineChange{Number: 1, SHA: "alone"}, []ApprovalPlan{{SHA: "a"}, {SHA: "b"}})
	withdrawn := marked(asked, 1)
	for name, tc := range map[string]struct {
		got  ChangeStatus
		want []string
	}{
		"it waits":             {asked.Status(asked.Changes[0], "trunk"), []string{"a", "b"}},
		"somebody withdrew it": {withdrawn.Status(withdrawn.Changes[0], "trunk"), nil},
		"it left the line":     {NewLine().Ended(asked.Changes[0], []Line{asked}, false, false, nil), nil},
	} {
		if !slices.Equal(tc.got.AwaitingApproval, tc.want) {
			t.Errorf("%s: %+v, want the commits %q", name, tc.got, tc.want)
		}
	}
}

func TestStatusOfAChangeThatLeftTheLine(t *testing.T) {
	t.Parallel()
	undone := ReadReverts("5e5e5e5e5e\nrevert: it\n\nThis reverts commit c1c1c1c.\n")
	for name, tc := range map[string]struct {
		last             LineChange
		onTrunk, shallow bool
		want             State
		says             string
	}{
		"it landed":                              {LineChange{SHA: "c1", Result: ResultPassed}, true, true, StateLanded, "trunk に入った"},
		"it failed":                              {LineChange{SHA: "c1", Result: ResultFailed}, false, true, StateRejected, "trunk には入っていない"},
		"it failed, and its author has to act":   {LineChange{SHA: "c1", Result: ResultFailed}, false, true, StateRejected, "直して、もう一度 tbd land を実行する"},
		"a later commit undid it":                {LineChange{SHA: "c1c1c1c1", Result: ResultPassed}, true, true, StateLanded, "（revert: 5e5e5e5）"},
		"somebody withdrew it after it failed":   {LineChange{SHA: "c1", Result: ResultFailed, Withdrawn: true}, false, true, StateWithdrawn, "取り下げた"},
		"somebody deleted its branch":            {LineChange{SHA: "c1", Result: ResultPassed}, false, false, StateWithdrawn, "取り下げられた"},
		"its commit may be older than the clone": {LineChange{SHA: "c1", Result: ResultPassed}, false, true, StateUnknown, "git fetch --unshallow"},
		"its author did not submit it again":     {LineChange{Reason: ReasonConflictTrunk}, false, true, StateReturned, "取り下げられたか、30 日たったので"},
		"its commit never got into the queue":    {LineChange{}, false, true, StateWithdrawn, "queue に出ないまま、列から外れた。入れるなら、もう一度 tbd land を実行する"},
	} {
		if got := NewLine().Ended(tc.last, nil, tc.onTrunk, tc.shallow, undone); got.State != tc.want || !strings.Contains(got.Says, tc.says) {
			t.Errorf("%s: %+v, want %s that says %q", name, got, tc.want, tc.says)
		}
	}
}

func TestOnlyAReturnedChangeLeavesTheLineWithAReason(t *testing.T) {
	t.Parallel()
	for _, onTrunk := range []bool{true, false} {
		for _, result := range []Result{"", ResultPassed, ResultFailed} {
			if got := NewLine().Ended(LineChange{SHA: "c1", Result: result, Reason: ReasonBelowChanged}, nil, onTrunk, false, nil); got.Reason != "" {
				t.Errorf("a job restacked it, and then it left with %q on the trunk %v: %+v", result, onTrunk, got)
			}
		}
	}
	if got := NewLine().Ended(LineChange{Reason: ReasonConflictTrunk}, nil, false, false, nil); got.Reason != ReasonConflictTrunk {
		t.Errorf("returned: %+v", got)
	}
}

func TestStatusNamesTheNumberUnderWhichAReturnedChangeCameBack(t *testing.T) {
	t.Parallel()
	submit := func(line Line, patch string, now int64) (waiting, queued Line) {
		waiting, c, _ := line.Join(patch, "w", nil, now)
		return waiting, waiting.Stack(c.Number, Submission{SHA: "commit of " + patch, Base: "trunk", Wording: "w"})
	}
	const cameBack, left = "変更 2 として出し直した", "取り下げられたか、30 日たったので、列から外れた"
	returned, two := returnedAll("a@7"), returnedAll("a@7", "b@7")
	waiting, again := submit(returned, "b@7", start)
	_, third := submit(two, "c@7", start)
	_, monthLater := submit(returned, "b@8", start+forgetAfter)
	unsure := marked(marked(third, 2), 3)
	waitingAgain, fourth := submit(unsure, "c@7", start)
	for name, tc := range map[string]struct {
		now  Line
		past []Line
		says string
	}{
		"it is in the queue":                         {again, []Line{again, waiting, returned}, cameBack},
		"it is in the queue, and nobody saw it wait": {again, []Line{again, returned}, cameBack},
		"it landed":           {Line{Next: again.Next}, []Line{again, waiting, returned}, cameBack},
		"somebody gave it up": {Line{Next: returned.Next}, []Line{returned}, left},
		"somebody gave it up before the next one came":                   {marked(waiting, 1), []Line{waiting, returned}, left},
		"somebody gave it up after one like it came":                     {marked(third, 1), []Line{third, two}, left},
		"another change came when its time was over":                     {monthLater, []Line{returned}, left},
		"the same commit had another number, and the queue still has it": {fourth, []Line{waitingAgain, unsure, third, two}, "変更 4 として出し直した"},
	} {
		if got := tc.now.Ended(returned.Changes[0], tc.past, false, false, nil); got.State != StateReturned || !strings.Contains(got.Says, "trunk と衝突する") || !strings.HasSuffix(got.Says, "後、"+tc.says) {
			t.Errorf("%s: %+v, want it to say %q", name, got, tc.says)
		}
	}
}

func TestStatusNamesTheRevertOfAChange(t *testing.T) {
	t.Parallel()
	undone := ReadReverts("5e5e5e5e5e\nrevert: it\n\nThis reverts commit c1c1c1c.\n")
	for sha, want := range map[string]string{"c1c1c1c1": "5e5e5e5e5e", "c2c2c2c2": ""} {
		if got := NewLine().Ended(LineChange{SHA: sha, Result: ResultPassed}, nil, true, false, undone); got.RevertedBy != want || got.State != StateLanded {
			t.Errorf("%s: %+v, want it reverted by %q", sha, got, want)
		}
	}
	if got := NewLine().Ended(LineChange{SHA: "c1c1c1c1", Result: ResultFailed}, nil, false, false, undone); got.RevertedBy != "" {
		t.Errorf("it never landed: %+v", got)
	}
}

func TestReverts(t *testing.T) {
	t.Parallel()
	const a, b = "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa", "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb"
	undoing := func(shas ...string) string {
		return "This reverts commit " + strings.Join(shas, ".\nThis reverts commit ") + "."
	}
	for name, tc := range map[string]struct {
		log  []string // the newest first
		a, b string
	}{
		"nothing":                       {nil, "", ""},
		"git revert":                    {[]string{"r1\nRevert \"x\"\n\n" + undoing(a)}, "r1", ""},
		"of two commits":                {[]string{"r1\nRevert aaaaaaa: x\n\n- aaaaaaa x\n\n" + undoing(a, b)}, "r1", "r1"},
		"with a subject of the project": {[]string{"r1\nrevert: x\n\n" + undoing(a)}, "r1", ""},
		"by a short SHA":                {[]string{"r1\nRevert \"x\"\n\n" + undoing(a[:7])}, "r1", ""},
		"undone itself":                 {[]string{"d2d2d2d2\nReapply \"x\"\n\n" + undoing("d1d1d1d1"), "d1d1d1d1\nRevert \"x\"\n\n" + undoing(a, b)}, "", ""},
		"undone itself, and done again": {[]string{
			"d3d3d3d3\nRevert \"x\"\n\n" + undoing("d2d2d2d2"), "d2d2d2d2\nReapply \"x\"\n\n" + undoing("d1d1d1d1"),
			"d1d1d1d1\nRevert \"x\"\n\n" + undoing(a),
		}, "d1d1d1d1", ""},
		"quoted by a later commit":   {[]string{"f1\nfix: x\n\n" + undoing(a), "r1\nRevert \"x\"\n\n" + undoing(a)}, "r1", ""},
		"a message that talks of it": {[]string{"r1\nfix: x\n\nIt does more than \"" + undoing(a) + "\""}, "", ""},
	} {
		reverts := ReadReverts(strings.Join(tc.log, "\x00"))
		if gotA, gotB := reverts.By(a), reverts.By(b); gotA != tc.a || gotB != tc.b {
			t.Errorf("%s: %q and %q, want %q and %q", name, gotA, gotB, tc.a, tc.b)
		}
	}
	if got := ReadReverts("r1\n" + undoing(a)).By(""); got != "" {
		t.Errorf("a change without a commit: %q", got)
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

func TestTheSHAOfAChangeStandsBeforeTheText(t *testing.T) {
	for want, status := range map[string]ChangeStatus{
		"変更 3（abc）: 検査中": {Number: 3, SHA: "abc", Says: "検査中"},
		"変更 3: 順番を待つ":    {Number: 3, Says: "順番を待つ"},
	} {
		if got := status.String(); got != want {
			t.Errorf("got %q, want %q", got, want)
		}
	}
}
