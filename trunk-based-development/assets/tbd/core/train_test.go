package core

import (
	"reflect"
	"slices"
	"strconv"
	"strings"
	"testing"
)

// trainOf submits changes 1, 2, ... on top of each other: change 1 as commit "c1" on "trunk".
func trainOf(results ...Result) Line {
	line := NewLine()
	for i, r := range results {
		n := i + 1
		line, _, _ = line.Join("p"+strconv.Itoa(n), "w", nil, start)
		sha := "c" + strconv.Itoa(n)
		line = line.Stack(n, Submission{SHA: sha, Base: line.Tail("trunk"), Wording: "w"}).Report(n, sha, r)
	}
	return line
}

func alone(line Line, base string, result Result) Line {
	n := line.Next
	line, _, _ = line.Join("alone", "", nil, start)
	return line.Stack(n, Submission{SHA: "alone", Base: base, Alone: true}).Report(n, "alone", result)
}

func frozen(line Line, designated ...string) Line {
	line.Freeze = &Freeze{Issue: 9, Designated: designated}
	return line
}

func marked(line Line, number int) Line {
	line, _ = line.Withdraw(number)
	return line
}

// restacked gives change 1 the commit "n1" on "trunk".
func restacked(line Line) Line {
	return line.Restack(Move{Change: line.Changes[0], Onto: "trunk"}, "n1", ReasonTrunkMoved, true, nil).Line
}

func withNewOne(line Line) Line {
	line, c, _ := line.Join("new", "w", queuedSubmissions(line), start)
	return line.Stack(c.Number, Submission{SHA: "c" + strconv.Itoa(c.Number), Base: line.Tail("trunk")})
}

// aloneBefore has change 1, which is alone and passed, before change 2.
func aloneBefore(result Result) Line {
	line, _, _ := alone(NewLine(), "trunk", ResultPassed).Join("p2", "w", []string{"1-alone"}, start)
	return line.Stack(2, Submission{SHA: "c2", Base: "trunk"}).Report(2, "c2", result)
}

func urgent(line Line) Line {
	line.Changes = slices.Clone(line.Changes)
	line.Changes[len(line.Changes)-1].Urgent = true
	return line
}

// placesOf writes a submission as its SHA, with a star when it is alone and a minus when it is withdrawn, and a change without one
// as its number.
func placesOf(line Line) string {
	var places []string
	for _, c := range line.Changes {
		place := c.SHA
		if c.SHA == "" {
			place = strconv.Itoa(c.Number)
		}
		if c.Alone {
			place += "*"
		}
		if c.Withdrawn {
			place += "-"
		}
		places = append(places, place)
	}
	return strings.Join(places, " ")
}

func TestSettle(t *testing.T) {
	const passed, failed, none, asked = ResultPassed, ResultFailed, ResultNone, ResultAsked
	for _, tc := range []struct {
		name       string
		line       Line
		trunk      string
		withdrawn  []string
		want       MoveKind
		wantChange int
		// wantLine has the commit of a MoveRestack as "new", and wantOnto is what it goes on top of.
		wantLine, wantOnto string
	}{
		{name: "nobody is in the line", line: NewLine(), wantLine: ""},
		{name: "the first is being checked", line: trainOf("", passed), wantLine: "c1 c2"},
		{name: "the first passed", line: trainOf(passed, ""), want: MoveLand, wantChange: 1, wantLine: "c2"},
		{name: "the one below landed", line: trainOf(passed, passed).Settle("trunk", []string{"1-c1", "2-c2"}).Line, trunk: "c1", want: MoveLand, wantChange: 2, wantLine: ""},
		{name: "the first failed", line: trainOf(failed, passed, ""), want: MoveReject, wantChange: 1, wantLine: "c2 c3"},
		{name: "the second failed, the first may still fail", line: trainOf("", failed), wantLine: "c1 c2"},
		{name: "the first has no result", line: trainOf(none, passed), want: MoveSetAside, wantChange: 1, wantLine: "c1* c2"},
		{name: "a person has to approve the first", line: trainOf(asked, passed), want: MoveSetAside, wantChange: 1, wantLine: "c1* c2"},
		{name: "the trunk moved during the check", line: trainOf("", passed), trunk: "other", want: MoveRestack, wantChange: 1, wantLine: "new c2", wantOnto: "other"},
		{name: "the trunk moved, and the first failed", line: trainOf(failed), trunk: "other", want: MoveRestack, wantChange: 1, wantLine: "new", wantOnto: "other"},
		{name: "the one below has a new commit", line: restacked(trainOf("", passed, "")), want: MoveRestack, wantChange: 2, wantLine: "n1 new c3", wantOnto: "n1"},
		{name: "the one below has a new commit, and it passed", line: restacked(trainOf("", passed)).Report(1, "n1", passed), want: MoveLand, wantChange: 1, wantLine: "c2"},
		{name: "a new one came on the trunk while a withdrawn one was the first", line: withNewOne(marked(trainOf("", ""), 1)), withdrawn: []string{"c1"}, want: MoveWithdraw, wantChange: 1, wantLine: "c2 c3"},
		{name: "after that", line: withNewOne(marked(trainOf("", ""), 1)).Settle("trunk", nil).Line, want: MoveRestack, wantChange: 2, wantLine: "new c3", wantOnto: "trunk"},
		{name: "the first is withdrawn", line: trainOf(passed, passed), withdrawn: []string{"c1"}, want: MoveWithdraw, wantChange: 1, wantLine: "c2"},
		{name: "the second is withdrawn", line: trainOf(passed, "", ""), withdrawn: []string{"c2"}, want: MoveWithdraw, wantChange: 2, wantLine: "c1 c3"},
		{name: "alone, passed", line: alone(NewLine(), "trunk", passed), want: MoveLand, wantChange: 1, wantLine: ""},
		{name: "alone, passed, and others are on their way", line: alone(trainOf(""), "trunk", passed), want: MoveRestack, wantChange: 2, wantLine: "c1 new", wantOnto: "c1"},
		{name: "alone, passed, and behind it another one is on its way", line: aloneBefore(""), want: MoveRestack, wantChange: 1, wantLine: "c2 new", wantOnto: "c2"},
		{name: "alone, passed, and the train needs a new base first", line: alone(trainOf(""), "trunk", passed), trunk: "other", want: MoveRestack, wantChange: 1, wantLine: "new alone*", wantOnto: "other"},
		{name: "alone, passed, and the trunk moved", line: alone(NewLine(), "old", passed), want: MoveRestack, wantChange: 1, wantLine: "new", wantOnto: "trunk"},
		{name: "alone, failed, and the trunk moved", line: alone(NewLine(), "old", failed), want: MoveRestack, wantChange: 1, wantLine: "new", wantOnto: "trunk"},
		{name: "alone, waits for a person", line: alone(NewLine(), "old", asked), wantLine: "alone*"},
		{name: "alone, being checked", line: alone(NewLine(), "old", ""), wantLine: "alone*"},
		{name: "alone, failed", line: alone(trainOf(""), "trunk", failed), want: MoveReject, wantChange: 2, wantLine: "c1"},
		{name: "the first is marked as withdrawn", line: marked(trainOf(passed, passed), 1), want: MoveWithdraw, wantChange: 1, wantLine: "c2"},
		{name: "frozen, the first is marked as withdrawn", line: marked(frozen(trainOf(passed), "c1"), 1), want: MoveWithdraw, wantChange: 1, wantLine: ""},
		{name: "alone, marked as withdrawn while a person is asked", line: marked(alone(trainOf(""), "trunk", asked), 2), want: MoveWithdraw, wantChange: 2, wantLine: "c1"},
		{name: "alone, withdrawn", line: alone(trainOf(""), "trunk", passed), withdrawn: []string{"alone"}, want: MoveWithdraw, wantChange: 2, wantLine: "c1"},
		{name: "frozen", line: frozen(alone(trainOf(passed), "trunk", passed)), wantLine: "c1 alone*"},
		{name: "frozen, the first is designated", line: frozen(trainOf(passed, passed), "c1"), want: MoveLand, wantChange: 1, wantLine: "c2"},
		{name: "frozen, the second is designated", line: frozen(trainOf(passed, passed, passed), "c2"), want: MoveRestack, wantChange: 2, wantLine: "c1 new* c3", wantOnto: "trunk"},
		{name: "frozen, the second is urgent", line: urgent(frozen(trainOf("", ""))), want: MoveRestack, wantChange: 2, wantLine: "c1 new*", wantOnto: "trunk"},
		{name: "frozen, the trunk moved, and the second is urgent", line: urgent(frozen(trainOf(passed, ""))), trunk: "other", want: MoveRestack, wantChange: 2, wantLine: "c1 new*", wantOnto: "other"},
		{name: "frozen, the alone one is designated", line: frozen(alone(trainOf(passed), "trunk", passed), "alone"), want: MoveLand, wantChange: 2, wantLine: "c1"},
		{name: "frozen, the first failed", line: frozen(trainOf(failed, "")), want: MoveReject, wantChange: 1, wantLine: "c2"},
		{name: "frozen, and the trunk moved", line: frozen(alone(trainOf(passed, ""), "trunk", passed)), trunk: "other", wantLine: "c1 c2 alone*"},
		{name: "frozen, the trunk moved, and the first is designated", line: frozen(trainOf(passed, ""), "c1"), trunk: "other", want: MoveRestack, wantChange: 1, wantLine: "new* c2", wantOnto: "other"},
		{name: "frozen, the trunk moved, and the alone one is urgent", line: urgent(frozen(alone(trainOf(passed), "trunk", passed))), trunk: "other", want: MoveRestack, wantChange: 2, wantLine: "c1 new*", wantOnto: "other"},
		{name: "frozen, the trunk moved below an urgent one, and a designated one passed", line: frozen(alone(urgent(trainOf(passed)), "other", passed), "alone"), trunk: "other", want: MoveLand, wantChange: 2, wantLine: "c1"},
		{name: "frozen, the urgent one passed", line: urgent(frozen(alone(trainOf(passed), "trunk", passed))), wantLine: "c1 alone*"},
	} {
		if tc.trunk == "" {
			tc.trunk = "trunk"
		}
		queued := slices.DeleteFunc(queuedSubmissions(tc.line), func(name string) bool {
			return slices.ContainsFunc(tc.withdrawn, func(sha string) bool { return strings.HasSuffix(name, "-"+sha) })
		})
		before := placesOf(tc.line)
		m := tc.line.Settle(tc.trunk, queued)
		if m.Kind == "" {
			m.Line = tc.line
		}
		if m.Onto != tc.wantOnto {
			t.Errorf("%s: goes on top of %q, want %q", tc.name, m.Onto, tc.wantOnto)
		}
		if m.Kind == MoveRestack {
			m = tc.line.Restack(m, "new", ReasonTrunkMoved, true, queued)
		}
		if got := placesOf(m.Line); m.Kind != tc.want || m.Change.Number != tc.wantChange || got != tc.wantLine {
			t.Errorf("%s: got %q of change %d and the line %q, want %q of %d and %q", tc.name, m.Kind, m.Change.Number, got, tc.want, tc.wantChange, tc.wantLine)
		}
		if after := placesOf(tc.line); after != before {
			t.Errorf("%s: Settle changed its input from %q to %q", tc.name, before, after)
		}
		for _, name := range queued {
			if kept := slices.Contains(queuedSubmissions(m.Line), name); kept == slices.Contains(m.Branches, name) {
				t.Errorf("%s: the branch of %s goes away: %v, but the line keeps it: %v", tc.name, name, !kept, kept)
			}
		}
	}
}

func TestNobodyWatchesWhatWaitsForAPerson(t *testing.T) {
	first := func(l Line) LineChange { return l.Changes[0] }
	inTrain := trainOf(ResultNone)
	for _, tc := range []struct {
		name string
		c    LineChange
		want bool
	}{
		{"the run goes on", first(alone(NewLine(), "trunk", "")), false},
		{"passed", first(alone(NewLine(), "trunk", ResultPassed)), false},
		{"no result", first(alone(NewLine(), "trunk", ResultNone)), true},
		{"asked", first(alone(NewLine(), "trunk", ResultAsked)), true},
		{"approved after that", first(alone(NewLine(), "trunk", ResultAsked).Report(1, "alone", "")), true},
		{"no result, on the train", first(inTrain), false},
		{"no result, set aside", first(inTrain.Settle("trunk", queuedSubmissions(inTrain)).Line), true},
	} {
		if tc.c.Unwatched != tc.want {
			t.Errorf("%s: unwatched = %v, want %v", tc.name, tc.c.Unwatched, tc.want)
		}
	}
}

func TestJoin(t *testing.T) {
	line := trainOf("")
	asks := alone(NewLine(), "trunk", ResultAsked)
	for _, tc := range []struct {
		name           string
		line           Line
		patch, wording string
		branchGone     bool
		want           JoinOutcome
		wantNumber     int
		wantLine       string
	}{
		{"the same commit", line, "p1", "w", false, JoinFoundRun, 1, "c1"},
		{"other words while it is being checked", line, "p1", "another message", false, JoinTaken, 1, "c1"},
		{"another change", line, "p2", "w", false, JoinWaiting, 2, "c1 2"},
		{"other words while a person is asked", asks, "alone", "another message", false, JoinWaiting, 2, "alone*- 2"},
		{"the same words while a person is asked", asks, "alone", "", false, JoinFoundRun, 1, "alone*"},
		{"somebody deleted its branch", line, "p1", "w", true, JoinWaiting, 2, "c1- 2"},
		{"it is marked as withdrawn", marked(line, 1), "p1", "w", false, JoinWaiting, 2, "c1- 2"},
	} {
		queued := queuedSubmissions(tc.line)
		if tc.branchGone {
			queued = nil
		}
		after, c, got := tc.line.Join(tc.patch, tc.wording, queued, start)
		if places := placesOf(after); got != tc.want || c.Number != tc.wantNumber || places != tc.wantLine {
			t.Errorf("%s: got outcome %d of change %d and %q, want %d of %d and %q", tc.name, got, c.Number, places, tc.want, tc.wantNumber, tc.wantLine)
		}
	}
	returned := line.Return(line.Changes[0], ReasonConflictTrunk, "", nil, start).Line
	if _, c, got := returned.Join("p1", "w", nil, start); got != JoinWaiting || c.Number != 1 {
		t.Errorf("after the return: got outcome %d of change %d", got, c.Number)
	}
	for after, want := range map[int64]string{forgetAfter - 1: "1 2", forgetAfter: "2"} {
		if later, _, _ := returned.Join("p2", "w", nil, start+after); placesOf(later) != want {
			t.Errorf("%d seconds later the line is %q, want %q", after, placesOf(later), want)
		}
	}
	if month, _, _ := line.Join("p2", "w", nil, start+forgetAfter); placesOf(month) != "c1 2" {
		t.Errorf("a month later a submission is forgotten: %q", placesOf(month))
	}
}

// returnedAll submits a change for each patch, with the messages "w", and gives all of them back to their authors.
func returnedAll(patches ...string) Line {
	line := NewLine()
	for i, patch := range patches {
		line, _, _ = line.Join(patch, "w", nil, start)
		line = line.Stack(i+1, Submission{SHA: "c" + strconv.Itoa(i+1), Base: "trunk", Wording: "w"})
	}
	for _, c := range line.Changes {
		line = line.Return(c, ReasonConflictTrunk, "", nil, start).Line
	}
	return untitled(line)
}

func TestTheOldNumberGoesWhenAReturnedChangeComesBackWithANewOne(t *testing.T) {
	t.Parallel()
	joined := func(line Line, patch string) Line {
		line, _, _ = line.Join(patch, "w", nil, start)
		return untitled(line)
	}
	unknown := returnedAll("a@7")
	unknown.Changes[0].Wording = ""
	for name, tc := range map[string]struct {
		line           Line
		patch, wording string
		want           string
		title          string
	}{
		"its author solved a conflict":                                {returnedAll("a@7"), "b@7", "w", "new", "変更 1: 変更 2 として出し直した。変更 2: queue に出した"},
		"only one of the returned ones can be it":                     {returnedAll("a@7", "b@8"), "c@8", "w", "1 new", "変更 2: 変更 3 として出し直した。変更 3: queue に出した"},
		"two of them can be it":                                       {returnedAll("a@7", "b@7"), "c@7", "w", "1 2 new", "変更 3: queue に出した"},
		"its messages changed too":                                    {returnedAll("a@7"), "b@7", "v", "1 new", "変更 2: queue に出した"},
		"its author wrote it at another time":                         {returnedAll("a@7"), "b@17", "w", "1 new", "変更 2: queue に出した"},
		"its author did not change it":                                {returnedAll("a@7", "b@7"), "a@7", "w", "2 new", "変更 1: queue に出した"},
		"an older tbd returned it":                                    {unknown, "b@7", "w", "1 new", "変更 2: queue に出した"},
		"the other one is in the queue":                               {withPatch(trainOf(""), "a@7"), "b@7", "w", "c1 new", "変更 2: queue に出した"},
		"the other one is in the queue with a new base":               {withPatch(restacked(trainOf("")), "a@7"), "b@7", "w", "n1 new", "変更 2: queue に出した"},
		"the other one is about to be submitted":                      {untitled(joined(NewLine(), "a@7").Lend(1, start)), "b@7", "w", "1 new", "変更 2: queue に出した"},
		"another terminal died before it submitted it":                {joined(returnedAll("a@7"), "b@7"), "b@7", "w", "new", "変更 1: 変更 2 として出し直した。変更 2: queue に出した"},
		"another terminal died, and now its messages changed as well": {joined(returnedAll("a@7"), "b@7"), "b@7", "v", "1 new", "変更 2: queue に出した"},
	} {
		waiting, c, _ := tc.line.Join(tc.patch, tc.wording, queuedSubmissions(tc.line), start)
		if before, places := placesOf(tc.line), placesOf(waiting); !strings.HasPrefix(places, before) {
			t.Errorf("%s: the line %q becomes %q before the change is in the queue", name, before, places)
		}
		after := waiting.Stack(c.Number, Submission{SHA: "new", Base: "trunk", Wording: tc.wording})
		if places := placesOf(after); places != tc.want || after.Title != tc.title {
			t.Errorf("%s: the line %q and the title %q, want %q and %q", name, places, after.Title, tc.want, tc.title)
		}
	}
}

// withPatch gives the first change of the line this patch.
func withPatch(line Line, patch string) Line {
	line = untitled(line)
	line.Changes[0].Patch = patch
	return line
}

func TestAChangeThatNeverGotIntoTheQueueGoesWhenTheNextOneComes(t *testing.T) {
	t.Parallel()
	waiting, _, _ := trainOf("").Join("p2", "w", nil, start)
	lent := waiting.Lend(2, start)
	for name, tc := range map[string]struct {
		line Line
		at   int64
		want string
	}{
		"its terminal has the lease":                 {lent, start + leaseTime - 1, "c1 2 3"},
		"its lease is over":                          {lent, start + leaseTime, "c1 3"},
		"the lease is that of another change":        {lent.Lend(1, start), start, "c1 3"},
		"nobody has the lease":                       {waiting, start, "c1 3"},
		"a job returned it before it came once more": {returnedAll("p1").Lend(1, start), start + leaseTime, "1 2"},
	} {
		if after, _, _ := tc.line.Join("p3", "w", nil, tc.at); placesOf(after) != tc.want {
			t.Errorf("%s: the line is %q, want %q", name, placesOf(after), tc.want)
		}
	}
}

func TestTakeBack(t *testing.T) {
	t.Parallel()
	waiting, _, _ := trainOf("").Join("p2", "w", nil, start)
	for name, tc := range map[string]struct {
		line   Line
		number int
		want   string
		leased bool
	}{
		"the remote refused its commit":          {waiting.Lend(2, start), 2, "c1", false},
		"a job returned it before":               {returnedAll("p1").Lend(1, start), 1, "1", false},
		"another terminal brought its commit":    {trainOf("").Lend(2, start), 1, "c1", true},
		"somebody else took the lease meanwhile": {waiting.Lend(3, start), 2, "c1", true},
	} {
		before := slices.Clone(tc.line.Changes)
		after := tc.line.TakeBack(tc.number)
		if leased := after.Lease != nil; placesOf(after) != tc.want || leased != tc.leased {
			t.Errorf("%s: the line is %q, leased %v, want %q, %v", name, placesOf(after), leased, tc.want, tc.leased)
		}
		if !reflect.DeepEqual(before, tc.line.Changes) {
			t.Errorf("%s: it changed its input to %+v", name, tc.line.Changes)
		}
	}
}

func TestRenumbered(t *testing.T) {
	for before, want := range map[int]bool{0: false, 2: false, 1: true} {
		if got := (LineChange{Number: 2}).Renumbered(before); got != want {
			t.Errorf("before %d: got %v, want %v", before, got, want)
		}
	}
}

func TestWithdraw(t *testing.T) {
	waiting, _, _ := trainOf("").Join("p2", "w", nil, start)
	for _, tc := range []struct {
		number int
		want   string
		found  bool
	}{{1, "c1- 2", true}, {2, "c1", true}, {3, "c1 2", false}} {
		if got, found := waiting.Withdraw(tc.number); placesOf(got) != tc.want || found != tc.found {
			t.Errorf("change %d: got %q, found %v, want %q, %v", tc.number, placesOf(got), found, tc.want, tc.found)
		}
	}
	if _, found := marked(waiting, 1).Withdraw(1); found {
		t.Error("withdrawn twice")
	}
}

func TestStepsLeaveTheirInputAlone(t *testing.T) {
	line, _, _ := trainOf("", "", "").Join("p4", "w", nil, start)
	before := slices.Clone(line.Changes)
	line.Join("p5", "w", nil, start+forgetAfter)
	line.Stack(4, Submission{SHA: "c4", Base: "c3"})
	line.Withdraw(1)
	line.Report(1, "c1", ResultFailed).Settle("trunk", queuedSubmissions(line))
	if !reflect.DeepEqual(before, line.Changes) {
		t.Fatalf("got %+v, want %+v", line.Changes, before)
	}
}

func TestOnlyTheRunOfTheSubmissionReports(t *testing.T) {
	line := trainOf("")
	if got := line.Report(1, "older", ResultPassed); !reflect.DeepEqual(got.Changes, line.Changes) {
		t.Errorf("an old run wrote its result: %+v", got.Changes)
	}
}

func TestAReturnedChangeGoesToTheEnd(t *testing.T) {
	line := trainOf("", "")
	line = line.Return(line.Changes[0], ReasonConflictTrunk, "", nil, start).Line
	line = line.Stack(1, Submission{SHA: "d1", Base: line.Tail("other")})
	if got := placesOf(line); got != "c2 d1" || line.Tail("other") != "d1" || line.Changes[1].Base != "c2" || line.Changes[1].Reason != "" {
		t.Errorf("got %q: %+v", got, line)
	}
}

func TestFate(t *testing.T) {
	line := marked(alone(trainOf("", ResultNone, "", ""), "trunk", ResultAsked), 3)
	line = line.Return(line.Changes[3], ReasonConflictBelow, "変更 3", nil, start).Line
	for _, tc := range []struct {
		number int
		sha    string
		want   Fate
		// now is the commit that the line knows.
		now    string
		result Result
		queues bool
	}{
		{1, "c1", FateWaits, "c1", "", true},
		{2, "c2", FateWaits, "c2", ResultNone, true},
		{3, "c3", FateWithdrawn, "c3", "", false},
		{4, "c4", FateReturned, "", "", false},
		{5, "alone", FateNeedsPerson, "alone", ResultAsked, true},
		{1, "old", FateRestacked, "c1", "", false},
		{6, "c6", FateGone, "c6", "before", false},
		{0, "revert", FateGone, "revert", "before", true},
	} {
		s := LineChange{Number: tc.number, SHA: tc.sha, Result: "before"}
		got, fate := line.Fate(s)
		if fate != tc.want || got.SHA != tc.now || got.Result != tc.result || line.Queues(s) != tc.queues {
			t.Errorf("%d %s: got %d with %+v, want %d with %q", tc.number, tc.sha, fate, got, tc.want, tc.result)
		}
	}
}

func TestWhoseResultIsMissing(t *testing.T) {
	const passed = ResultPassed
	waiting, _, _ := trainOf("").Join("waits", "w", nil, 0)
	for _, tc := range []struct {
		name string
		line Line
		own  int
		want string
	}{
		{"the first one's, while its own is not submitted", waiting, 2, "c1"},
		{"its own", trainOf("", ""), 1, "c1"},
		{"its own and the first one's", trainOf("", "", ""), 3, "c3 c1"},
		{"the first one's", trainOf("", "", passed), 3, "c1"},
		{"its own", trainOf(passed, "", ""), 3, "c3"},
		{"nobody's", trainOf(passed, "", passed), 3, ""},
		{"the one that goes alone and the first one's", alone(trainOf(""), "trunk", ""), 2, "alone c1"},
		{"nobody else is there", alone(NewLine(), "trunk", ""), 1, "alone"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			i := slices.IndexFunc(tc.line.Changes, func(c LineChange) bool { return c.Number == tc.own })
			var got []string
			for _, c := range tc.line.Unreported(tc.line.Changes[i]) {
				got = append(got, c.SHA)
			}
			if strings.Join(got, " ") != tc.want {
				t.Errorf("got %q, want %q", got, tc.want)
			}
		})
	}
}

func TestWhyASubmissionDidNotLand(t *testing.T) {
	reject := func(noResult, ask, wait string) FailedRun {
		return FailedRun{Jobs: []WorkflowJob{{Name: RejectJobName, Steps: []JobStep{{NoResultStepName, noResult}, {AskStepName, ask}, {WaitStepName, wait}}}}}
	}
	dropped, broken, unread := reject("skipped", "skipped", "skipped"), reject("skipped", "skipped", "skipped"), FailedRun{Unread: []string{"build: HTTP 404"}}
	broken.Jobs[0].Steps = append(broken.Jobs[0].Steps, JobStep{"Set up tbd", "failure"})
	for _, tc := range []struct {
		name string
		got  Ending
		want Ending
	}{
		{"the line said that it failed", WhyGone(LineChange{Result: ResultFailed}, true, unread, "failure"), EndRejected},
		{"the job took it out", WhyGone(LineChange{}, true, dropped, "failure"), EndRejected},
		{"the job that takes it out broke", WhyGone(LineChange{}, true, broken, "failure"), EndWithdrawn},
		{"it had no result", WhyGone(LineChange{}, true, reject("success", "skipped", "skipped"), "failure"), EndWithdrawn},
		{"it waited for the external check", WhyGone(LineChange{}, true, reject("skipped", "skipped", "success"), "failure"), EndWithdrawn},
		{"it waited for an approval", WhyGone(LineChange{}, true, reject("skipped", "success", "skipped"), "failure"), EndWithdrawn},
		{"a log is missing", WhyGone(LineChange{Result: ResultPassed}, true, unread, "failure"), EndUnread},
		{"its run was cancelled", WhyGone(LineChange{}, true, unread, "cancelled"), EndWithdrawn},
		{"it had passed", WhyGone(LineChange{Result: ResultPassed}, true, FailedRun{}, "success"), EndWithdrawn},
		{"somebody marked it as withdrawn", WhyGone(LineChange{Result: ResultFailed, Withdrawn: true}, true, dropped, "failure"), EndWithdrawn},
		{"it failed, and what was below it is not on the trunk", WhyGone(LineChange{Result: ResultFailed}, false, dropped, "failure"), EndWithdrawn},
		{"it waits for an approval", WhyStopped(ResultAsked, reject("skipped", "success", "skipped"), 7, false), EndAsked},
		{"it waits for an approval, and the build stopped", WhyStopped(ResultAsked, reject("success", "success", "skipped"), 7, false), EndAskedStopped},
		{"it waits for an approval, and GitHub does not answer", WhyStopped(ResultAsked, FailedRun{}, 0, true), EndAsked},
		{"GitHub does not answer", WhyStopped(ResultNone, FailedRun{}, 0, true), EndUnread},
		{"no run came", WhyStopped(ResultNone, FailedRun{}, 0, false), EndNoRun},
		{"the external check did not end", WhyStopped(ResultNone, reject("skipped", "skipped", "success"), 7, false), EndOverdue},
		{"the runner was lost", WhyStopped(ResultNone, reject("success", "skipped", "skipped"), 7, false), EndNoResult},
	} {
		if tc.got != tc.want {
			t.Errorf("%s: got %d, want %d", tc.name, tc.got, tc.want)
		}
	}
}

func TestPlace(t *testing.T) {
	for _, tc := range []struct {
		name                string
		line                Line
		needsPerson, urgent bool
		want                Place
	}{
		{name: "nobody is in the line", line: NewLine(), want: Place{Onto: "trunk"}},
		{name: "on top of the others", line: trainOf("", ResultPassed), want: Place{Onto: "c2"}},
		{name: "a person has to approve it", line: trainOf(""), needsPerson: true, want: Place{Onto: "trunk", Alone: true}},
		{name: "during a freeze", line: frozen(trainOf("")), want: Place{Wait: "trunk は凍結中（issue #9）。障害の直しなら tbd land --urgent で先に検査する"}},
		{name: "a repair during a freeze", line: frozen(trainOf("")), urgent: true, want: Place{Onto: "trunk", Alone: true}},
		{name: "a designated commit during a freeze", line: frozen(trainOf(""), "head"), want: Place{Onto: "trunk", Alone: true}},
		{name: "a repair without a freeze", line: trainOf(""), urgent: true, want: Place{Onto: "c1"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := tc.line.Place("head", "trunk", tc.needsPerson, tc.urgent); got != tc.want {
				t.Errorf("got %+v, want %+v", got, tc.want)
			}
		})
	}
}

func TestWhatACheckedSubmissionWaitsFor(t *testing.T) {
	const passed, none = ResultPassed, ResultNone
	for _, tc := range []struct {
		name   string
		line   Line
		number int
		want   string
	}{
		{"its run goes on", trainOf("", ""), 2, ""},
		{"nothing is before it", trainOf(passed, passed), 1, ""},
		{"others are before it", trainOf("", passed, passed), 3, "先に出した変更 1, 2 の結果"},
		{"its run gave no result", trainOf("", none), 2, "先に出した変更 1 の結果"},
		{"it goes alone", alone(trainOf(""), "trunk", passed), 2, ""},
		{"the trunk is frozen", frozen(trainOf("", passed)), 2, "trunk は凍結中（issue #9）"},
		{"the trunk is frozen for the first", frozen(trainOf(passed)), 1, "trunk は凍結中（issue #9）"},
		{"it left the line", trainOf(passed), 7, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := tc.line.WaitsFor(tc.number); got != tc.want {
				t.Errorf("got %q, want %q", got, tc.want)
			}
		})
	}
}

func TestWhichSubmissionCouldBeDesignated(t *testing.T) {
	const passed = ResultPassed
	for _, tc := range []struct {
		name string
		line Line
		own  int
		want bool
	}{
		{"it passed on the trunk", frozen(alone(NewLine(), "trunk", passed)), 1, true},
		{"it is the first one of the train", frozen(trainOf(passed, passed)), 1, true},
		{"it is on top of another one", frozen(trainOf(passed, passed)), 2, false},
		{"it is designated already", frozen(trainOf(passed), "c1"), 1, false},
		{"its run goes on", frozen(trainOf("")), 1, false},
		{"it failed", frozen(trainOf(ResultFailed)), 1, false},
		{"there is no freeze", trainOf(passed), 1, false},
	} {
		if got := tc.line.CanBeDesignated(tc.line.Changes[tc.own-1], "trunk"); got != tc.want {
			t.Errorf("%s: got %v, want %v", tc.name, got, tc.want)
		}
	}
}

func TestTheRunThatPassedFirstAsksForDesignation(t *testing.T) {
	t.Parallel()
	c := LineChange{Number: 1, SHA: "c1"}
	line := frozen(trainOf("").Report(1, "c1", ResultFailed, "build")).Pass(c, 7)
	if got := line.Changes[0]; got.Result != ResultPassed || got.FailedChecks != nil || !strings.HasSuffix(line.Title, "変更 1: 検査に通った") {
		t.Errorf("after a run that passed: %+v, %q", got, line.Title)
	}
	again := line.Pass(c, 8)
	for run, want := range map[int64]bool{7: true, 8: false} {
		if got := again.AsksForDesignation(run, again.Changes[0], "trunk"); got != want {
			t.Errorf("run %d asks: %v, want %v", run, got, want)
		}
	}
	erased := again
	erased.Changes = slices.Clone(again.Changes)
	erased.Changes[0].PassedIn = 0
	if !erased.AsksForDesignation(7, erased.Changes[0], "trunk") {
		t.Error("nobody asks after an older tbd wrote the line")
	}
	if claimed := erased.Pass(c, 8); !claimed.AsksForDesignation(8, claimed.Changes[0], "trunk") || claimed.AsksForDesignation(7, claimed.Changes[0], "trunk") {
		t.Errorf("after an older tbd wrote the line, run 8 does not take the request over: %+v", claimed.Changes[0])
	}
	unfrozen := again
	unfrozen.Freeze = nil
	if unfrozen.AsksForDesignation(7, unfrozen.Changes[0], "trunk") {
		t.Error("a run asks without a freeze")
	}
	if again.AsksForDesignation(7, again.Changes[0], "moved") {
		t.Error("a run asks for a commit that is not on the trunk")
	}
	if retried := again.Report(1, "c1", ResultFailed).Pass(c, 9); retried.Changes[0].Result != ResultPassed {
		t.Errorf("a run that passed after a failed attempt says nothing: %+v", retried.Changes[0])
	}

	now := again.Restack(Move{Change: again.Changes[0], Onto: "moved", Alone: true}, "n1", ReasonTrunkMoved, true, nil).Line
	if got := now.Changes[0]; got.PassedIn != 0 {
		t.Errorf("the new commit passed in run %d before it was checked", got.PassedIn)
	}
	if late := now.Pass(c, 9); late.Changes[0].Result != "" {
		t.Errorf("a run of the commit before says something about the new one: %+v", late.Changes[0])
	}
	now = now.Pass(LineChange{Number: 1, SHA: "n1"}, 8)
	if !now.AsksForDesignation(8, now.Changes[0], "moved") {
		t.Errorf("nobody asks for the new commit: %+v", now.Changes[0])
	}
}

func TestMoveUnnumbered(t *testing.T) {
	for _, tc := range []struct {
		name               string
		line               Line
		queued, onTop, red bool
		want               MoveKind
	}{
		{"before the others", trainOf(""), true, true, false, MoveLand},
		{"withdrawn", NewLine(), false, false, true, MoveWithdraw},
		{"the trunk moved", frozen(NewLine()), true, false, true, MoveReturn},
		{"the trunk is red", frozen(NewLine()), true, true, true, MoveSetAside},
		{"the trunk is frozen", frozen(NewLine()), true, true, false, ""},
		{"designated", frozen(NewLine(), "sha"), true, true, false, MoveLand},
	} {
		if got := tc.line.MoveUnnumbered("sha", tc.queued, tc.onTop, tc.red); got != tc.want {
			t.Errorf("%s: got %q, want %q", tc.name, got, tc.want)
		}
	}
}

func TestFreesUnnumbered(t *testing.T) {
	for _, tc := range []struct {
		name   string
		line   Line
		number int
		want   bool
	}{
		{"after the freeze", NewLine(), 0, true},
		{"designated", frozen(NewLine(), "sha"), 0, true},
		{"during the freeze", frozen(NewLine()), 0, false},
		{"it has a number", NewLine(), 1, false},
	} {
		if got := tc.line.FreesUnnumbered(LineChange{Number: tc.number, SHA: "sha"}); got != tc.want {
			t.Errorf("%s: got %v, want %v", tc.name, got, tc.want)
		}
	}
}

func TestALateEventKeepsTheVerdict(t *testing.T) {
	for _, tc := range []struct{ before, want Result }{
		{"", ResultNone},
		{ResultAsked, ResultNone},
		{ResultPassed, ResultPassed},
		{ResultFailed, ResultFailed},
	} {
		line := trainOf(tc.before)
		got, judged := line.Restart(line.Changes[0], ResultNone)
		if got.Changes[0].Result != tc.want || judged != (tc.want != ResultNone) {
			t.Errorf("%q becomes %q, judged %v, want %q", tc.before, got.Changes[0].Result, judged, tc.want)
		}
	}
}

func TestOnlyALineThatSaysNoResultNamesTheAttempt(t *testing.T) {
	in := RunAttempt{Run: 7, Attempt: 2}
	stopped := trainOf("", "").Stop(LineChange{Number: 1, SHA: "c1"}, in)
	c := stopped.Changes[0]
	if c.Result != ResultNone || c.StoppedIn == nil || *c.StoppedIn != in || stopped.Changes[1].StoppedIn != nil {
		t.Fatalf("got %+v, want that change 1 stopped in %+v", stopped.Changes, in)
	}
	for name, line := range map[string]Line{
		"it starts again":          stopped.Report(1, "c1", ""),
		"nobody told the author":   stopped.Report(1, "c1", ResultNone),
		"it passed":                stopped.Pass(c, 7),
		"it has another commit":    stopped.Restack(Move{Change: c, Onto: "n"}, "n1", ReasonTrunkMoved, true, nil).Line,
		"the run of an old commit": trainOf("").Stop(LineChange{Number: 1, SHA: "old"}, in),
	} {
		if got := line.Changes[0]; got.StoppedIn != nil {
			t.Errorf("%s: %+v names the attempt %+v", name, got, *got.StoppedIn)
		}
	}
}

func TestOnlyAChangeThatWaitsForPeopleListsCommits(t *testing.T) {
	plans := []ApprovalPlan{{SHA: "b"}, {SHA: "a"}}
	asked := trainOf("", "").Ask(LineChange{Number: 1, SHA: "c1"}, plans)
	c, both := asked.Changes[0], []string{"a", "b"}
	if c.Result != ResultAsked || !slices.Equal(c.AwaitingApproval, both) || asked.Changes[1].AwaitingApproval != nil {
		t.Fatalf("got %+v, want that change 1 waits for the approval of %q", asked.Changes, both)
	}
	aside := asked.Settle("trunk", queuedSubmissions(asked)).Line
	if got := aside.Changes[0]; !got.WaitsForPerson() || !slices.Equal(got.AwaitingApproval, both) {
		t.Errorf("set aside: %+v, want that it still waits for the approval of %q", got, both)
	}
	for name, line := range map[string]Line{
		"it starts again":           asked.Report(1, "c1", ""),
		"it stopped after that":     asked.Report(1, "c1", ResultNone),
		"somebody started it again": asked.Pass(c, 7),
		"it has another commit":     asked.Restack(Move{Change: c, Onto: "n"}, "n1", ReasonTrunkMoved, true, nil).Line,
		"its author got it back":    asked.Return(c, ReasonTrunkRed, "", nil, start).Line,
		"the run of an old commit":  trainOf("").Ask(LineChange{Number: 1, SHA: "old"}, plans),
	} {
		if got := line.Changes[0]; got.AwaitingApproval != nil {
			t.Errorf("%s: %+v waits for the approval of %q", name, got, got.AwaitingApproval)
		}
	}
}

func TestUnwatch(t *testing.T) {
	line := trainOf("", "")
	got, fate := line.Unwatch(line.Changes[1])
	if fate != FateWaits || got.Changes[0].Unwatched || !got.Changes[1].Unwatched {
		t.Errorf("fate %d, changes %+v, want only the second one without a terminal", fate, got.Changes)
	}
	if got, fate := line.Unwatch(LineChange{Number: 2, SHA: "old"}); fate != FateRestacked || got.Changes[1].Unwatched {
		t.Errorf("fate %d, changes %+v, want that a newer submission stays watched", fate, got.Changes)
	}
}

func TestADesignatedChangeGoesOnDuringTheFreeze(t *testing.T) {
	line := frozen(trainOf(ResultPassed, ResultPassed), "c2")
	for _, trunk := range []string{"trunk", "later"} {
		m := line.Settle(trunk, queuedSubmissions(line))
		if m.Kind != MoveRestack || m.Change.Number != 2 || m.Onto != trunk || !m.Alone {
			t.Fatalf("on %s: got %+v, want that change 2 goes alone on the trunk", trunk, m)
		}
		sha := "on-" + trunk
		line = line.Restack(m, sha, ReasonTrunkMoved, true, nil).Line.Report(2, sha, ResultPassed)
		if c := line.Changes[1]; !line.CanBeDesignated(c, trunk) {
			t.Errorf("on %s nobody can designate %+v", trunk, c)
		}
	}
}

func TestTheLineNamesTheFailedChecksOfTheLastRun(t *testing.T) {
	failed := trainOf("", "").Report(2, "c2", ResultFailed, "build")
	again, _ := failed.Restart(LineChange{Number: 2, SHA: "other"}, "")
	restacked := failed.Restack(Move{Change: failed.Changes[1], Onto: "n1"}, "n2", ReasonBelowChanged, true, nil).Line
	for name, tc := range map[string]struct {
		line Line
		want []string
	}{
		"it failed":                        {failed, []string{"build"}},
		"the run of an old commit starts":  {again, []string{"build"}},
		"the run starts again":             {failed.Report(2, "c2", ""), nil},
		"it has another commit, unchecked": {restacked, nil},
	} {
		if got := tc.line.Changes[1].FailedChecks; !slices.Equal(got, tc.want) {
			t.Errorf("%s: %q, want %q", name, got, tc.want)
		}
	}
}
