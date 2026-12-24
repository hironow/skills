package core

import (
	"reflect"
	"slices"
	"strings"
	"testing"
)

const (
	minute = int64(60)
	start  = 1000 * minute
)

func queuedSubmissions(line Line) []string {
	var names []string
	for _, c := range line.Changes {
		if c.SHA != "" {
			names = append(names, SubmissionName(c.Number, c.SHA))
		}
	}
	return names
}

func join(line Line, patch string, now int64) (Line, int) {
	line, number, _ := line.Join(patch, "head of "+patch, now, nil)
	return line, number
}

func joined(patches ...string) Line {
	line := NewLine()
	for _, p := range patches {
		line, _ = join(line, p, start)
	}
	return line
}

func TestJoinGivesNumbersInOrderAndNeverTwice(t *testing.T) {
	line := joined("a", "b")
	line, again := join(line, "a", start+6*minute)
	if again != 1 || len(line.Changes) != 2 {
		t.Fatalf("a came back: number %d, line %+v", again, line)
	}
	line = line.Submit(1, "s", start).Leave(1, "s")
	if _, n := join(line, "a", start); n != 3 {
		t.Fatalf("a left and came again: got %d, want 3", n)
	}
}

func TestJoinWithAnExistingSubmission(t *testing.T) {
	const sha = "0123456789abcdef"
	checking := joined("a").Submit(1, sha, start)
	queued := queuedSubmissions(checking)
	tests := []struct {
		name   string
		line   Line
		head   string
		now    int64
		queued []string
		want   JoinOutcome
	}{
		{"the same commit is being checked", checking, sha, start, queued, JoinFoundRun},
		{"another commit of the change is being checked", checking, "other", start, queued, JoinTaken},
		{"a terminal died before it pushed", checking, sha, start, nil, JoinWaiting},
		{"another commit, and the run was lost", checking, "other", start + 60*minute, queued, JoinWaiting},
		{"no result", checking.Release(1, sha, start), sha, start, queued, JoinFoundRun},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, number, outcome := tt.line.Join("a", tt.head, tt.now, tt.queued)
			if outcome != tt.want || number != 1 {
				t.Fatalf("got outcome %v, number %d", outcome, number)
			}
			waiting := got.Changes[0].SHA == "" && got.Changes[0].Until == tt.now+10*minute
			if waiting != (tt.want == JoinWaiting) {
				t.Errorf("got %+v", got.Changes[0])
			}
		})
	}
}

func TestJoinRenewsOnlyWhenTheTimeRunsOut(t *testing.T) {
	line := joined("a")
	if got, _ := join(line, "a", start+4*minute); !slices.Equal(got.Changes, line.Changes) {
		t.Errorf("4 minutes: got %+v", got.Changes)
	}
	if got, _ := join(line, "a", start+6*minute); got.Changes[0].Until != start+16*minute {
		t.Errorf("6 minutes: got %+v", got.Changes)
	}
}

func TestJoinForgetsChangesNobodyCameBackFor(t *testing.T) {
	const month = 31 * 24 * 60 * minute
	line := joined("a", "b").Submit(2, "0123456789ab", start)
	got, _, _ := line.Join("c", "head", start+month, queuedSubmissions(line))
	if len(got.Changes) != 2 || got.Changes[0].Patch != "b" {
		t.Fatalf("want b, which is still in the queue, and c: got %+v", got.Changes)
	}
}

func TestAheadNamesOnlyEarlierChangesThatHoldTheLine(t *testing.T) {
	const sha = "0123456789abcdef"
	submitted := joined("a", "b").Submit(1, sha, start)
	tests := []struct {
		name  string
		line  Line
		after int64
		want  []int
	}{
		{"waiting for its turn", joined("a", "b"), 9 * minute, []int{1}},
		{"its terminal died", joined("a", "b"), 10 * minute, nil},
		{"being checked", submitted, 59 * minute, []int{1}},
		{"a run that was lost", submitted, 60 * minute, nil},
		{"no result", submitted.Release(1, sha, start), 0, nil},
		{"approved, and overtaken", submitted.Ask(1, sha, start).Answered(1, sha, start).Overtaken(1, sha, start), 0, nil},
		{"overtaken, and its terminal comes back", submitted.Overtaken(1, sha, start), 9 * minute, []int{1}},
		{"left the line", submitted.Leave(1, sha), 0, nil},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			now, queued := start+tt.after, queuedSubmissions(tt.line)
			if got := tt.line.Ahead(2, now, queued); !slices.Equal(got, tt.want) {
				t.Errorf("ahead of 2: got %v, want %v", got, tt.want)
			}
			if got := tt.line.Ahead(1, now, queued); got != nil {
				t.Errorf("ahead of 1: got %v", got)
			}
		})
	}
}

func TestOnlyTheCurrentSubmissionCanWrite(t *testing.T) {
	line := joined("a").Submit(1, "new", start)
	for name, got := range map[string]Line{
		"overtaken": line.Overtaken(1, "old", start),
		"leave":     line.Leave(1, "old"),
		"release":   line.Release(1, "old", start),
		"renew":     line.Renew(1, "old", start+59*minute, []string{SubmissionName(1, "old")}),
	} {
		if !slices.Equal(got.Changes, line.Changes) {
			t.Errorf("%s by an old run: got %+v", name, got.Changes)
		}
	}
	if line.Submitted(1, "old") || line.Submitted(2, "new") || !line.Submitted(1, "new") {
		t.Error("only new is the submission of change 1")
	}
}

func TestTakenOverIsASubmissionOfAnotherTerminal(t *testing.T) {
	const mine, other = "0123456789abcdef", "fedcba9876543210"
	line := joined("a", "b").Submit(1, other, start)
	for name, tc := range map[string]struct {
		line   Line
		number int
		now    int64
		own    []string
		want   bool
	}{
		"another terminal submitted":       {line, 1, start, []string{"", mine}, true},
		"it is the commit of this one":     {line, 1, start, []string{"", other}, false},
		"nobody submitted":                 {joined("a", "b"), 1, start, []string{"", mine}, false},
		"the other terminal is long gone":  {line, 1, start + 60*minute, []string{"", mine}, false},
		"a change that is not in the line": {line, 0, start, []string{"", mine}, false},
	} {
		if got := tc.line.TakenOver(tc.number, tc.now, tc.own...); got != tc.want {
			t.Errorf("%s: got %v", name, got)
		}
	}
}

func TestRenewKeepsOnlyARunThatStillHoldsTheLine(t *testing.T) {
	checking := joined("a").Submit(1, "s", start)
	queued := []string{SubmissionName(1, "s")}
	late := start + 58*minute
	for name, tt := range map[string]struct {
		line   Line
		now    int64
		queued []string
		want   int64
	}{
		"early":     {checking, start + 50*minute, queued, start + 60*minute},
		"late":      {checking, late, queued, late + 10*minute},
		"expired":   {checking, start + 61*minute, queued, start + 60*minute},
		"no result": {checking.Release(1, "s", late), late, queued, late},
		"withdrawn": {checking, late, nil, start + 60*minute},
	} {
		if got := tt.line.Renew(1, "s", tt.now, tt.queued).Changes[0].Until; got != tt.want {
			t.Errorf("%s: got %d, want %d", name, got, tt.want)
		}
	}
}

func TestTransitionsLeaveTheirInputAlone(t *testing.T) {
	line := joined("a", "b")
	before := slices.Clone(line.Changes)
	line.Submit(1, "s", start+1)
	line.Leave(1, "")
	line.Release(2, "", start+1)
	if !slices.Equal(before, line.Changes) {
		t.Fatalf("got %+v, want %+v", line.Changes, before)
	}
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

func TestWhyNotLand(t *testing.T) {
	const sha = "0123456789abcdef"
	line := joined("a", "b", "c").Submit(3, sha, start)
	for name, tt := range map[string]struct {
		line Line
		sha  string
		want string
	}{
		"earlier changes are in the line": {line, sha, "先に入った変更 1, 2 が列にいる"},
		"its turn":                        {line.Release(1, "", start).Release(2, "", start), sha, ""},
		"a newer commit was submitted":    {line, "older", "別のコミット"},
	} {
		got := tt.line.WhyNotLand(3, tt.sha, start, queuedSubmissions(tt.line))
		if !strings.Contains(got, tt.want) || (got == "") != (tt.want == "") {
			t.Errorf("%s: got %q, want %q", name, got, tt.want)
		}
	}
}

func TestEnterSubmitsOnlyInTurn(t *testing.T) {
	const sha = "0123456789abcdef"
	first := NewLine().Enter("a", sha, start, nil, false)
	if first.Outcome != JoinTurn || first.Number != 1 || !first.Line.Submitted(1, sha) {
		t.Fatalf("an empty line: got %+v", first)
	}
	queued := queuedSubmissions(first.Line)
	second := first.Line.Enter("b", "head", start, queued, false)
	if second.Outcome != JoinWaiting || !strings.Contains(second.Why, "変更 1 ") || second.Line.Submitted(2, "head") {
		t.Fatalf("behind another change: got %+v", second)
	}
	if again := second.Line.Enter("a", sha, start, queued, false); again.Outcome != JoinFoundRun || again.Why != "" {
		t.Errorf("the same commit again: got %+v", again)
	}
	if next := second.Line.Leave(1, sha).Enter("b", "head", start, nil, false); next.Outcome != JoinTurn || next.Number != 2 {
		t.Errorf("the first one landed: got %+v", next)
	}
}

func TestAbandonSparesACommitThatAnotherTerminalPushed(t *testing.T) {
	const sha = "0123456789abcdef"
	line := joined("a", "b").Submit(1, sha, start)
	if got := line.Abandon(1, sha, start, nil).Ahead(2, start, nil); got != nil {
		t.Errorf("the push failed: still ahead %v", got)
	}
	queued := queuedSubmissions(line)
	if got := line.Abandon(1, sha, start, queued).Ahead(2, start, queued); got == nil {
		t.Error("another terminal pushed the same commit, and its run goes on")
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

func TestTheLimitsOfTimeInTheLine(t *testing.T) {
	line := joined("a")
	atRenewal := line.Changes[0].Until - renewBelow
	if got, _ := join(line, "a", atRenewal); got.Changes[0].Until != line.Changes[0].Until {
		t.Errorf("a terminal came back with %d seconds left: got %+v", renewBelow, got.Changes)
	}
	if got, _ := join(line, "a", atRenewal+1); got.Changes[0].Until != atRenewal+1+terminalLease {
		t.Errorf("a terminal came back with less: got %+v", got.Changes)
	}
	running := line.Submit(1, "0123456789ab", start)
	atRenewal = running.Changes[0].Until - renewBelow
	if got := running.Renew(1, "0123456789ab", atRenewal, []string{SubmissionName(1, "0123456789ab")}); got.Changes[0].Until != running.Changes[0].Until {
		t.Errorf("a run with %d seconds left: got %+v", renewBelow, got.Changes)
	}
	if got := running.Renew(1, "0123456789ab", atRenewal+1, []string{SubmissionName(1, "0123456789ab")}); got.Changes[0].Until != atRenewal+1+terminalLease {
		t.Errorf("a run with less: got %+v", got.Changes)
	}
	forgetAt := line.Changes[0].Until + forgetAfter
	for now, want := range map[int64]int{forgetAt - 1: 2, forgetAt: 1} {
		if got, _ := join(line, "b", now); len(got.Changes) != want {
			t.Errorf("%d seconds after the last sign of life: got %+v", now-line.Changes[0].Until, got.Changes)
		}
	}
}

func TestAChangeThatWaitsForAnApprovalDoesNotHoldTheLine(t *testing.T) {
	const sha = "0123456789abcdef"
	asked := joined("a", "b").Submit(1, sha, start).Ask(1, sha, start)
	queued := queuedSubmissions(asked)
	if got := asked.Ahead(2, start, queued); got != nil {
		t.Errorf("not answered yet: ahead %v", got)
	}
	if got := asked.Renew(1, sha, start, queued); !slices.Equal(got.Changes, asked.Changes) {
		t.Errorf("its terminal brought it back: %+v", got.Changes)
	}
	answered := asked.Answered(1, sha, start)
	if answered.Ahead(2, start+59*minute, queued) == nil || answered.Ahead(2, start+60*minute, queued) != nil {
		t.Errorf("want an approved change to hold the line for the time of a run: %+v", answered.Changes[0])
	}
	if got := answered.Ahead(2, start, nil); got != nil {
		t.Errorf("approved and withdrawn: still ahead %v", got)
	}
	if _, _, got := asked.Join("a", sha, start, queued); got != JoinFoundRun {
		t.Errorf("the same commit again: got outcome %v", got)
	}
	if got, _, outcome := asked.Join("a", "rebased", start, queued); outcome != JoinWaiting || got.Changes[0].Asked {
		t.Errorf("rebased: got outcome %v, %+v", outcome, got.Changes[0])
	}
	if _, _, outcome := answered.Join("a", "rebased", start, queued); outcome != JoinTaken {
		t.Errorf("another commit while the approved one is about to land: got outcome %v", outcome)
	}
	if old := asked.Ask(1, "old", start+1).Answered(1, "old", start+1); !slices.Equal(old.Changes, asked.Changes) {
		t.Errorf("an old run changed it: %+v", old.Changes)
	}
}
