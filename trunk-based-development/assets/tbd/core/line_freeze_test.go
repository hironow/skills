package core

import (
	"slices"
	"strings"
	"testing"
)

const (
	urgentSHA = "aaaaaaaaaaaaaaaa"
	otherSHA  = "bbbbbbbbbbbbbbbb"
)

func TestObey(t *testing.T) {
	freeze, unfreeze := FreezeCommand{ID: 1, Issue: 9, Verb: VerbFreeze}, FreezeCommand{ID: 3, Issue: 9, Verb: VerbUnfreeze}
	designate := FreezeCommand{ID: 2, Issue: 9, Verb: VerbDesignate, SHA: urgentSHA[:7]}
	again := FreezeCommand{ID: 4, Issue: 10, Verb: VerbFreeze}
	for _, tc := range []struct {
		name            string
		first, second   []FreezeCommand
		wantFrozen      bool
		wantIssue       int
		wantUrgentLands bool
	}{
		{name: "nothing"},
		{name: "frozen", first: []FreezeCommand{freeze}, wantFrozen: true, wantIssue: 9},
		{name: "designated", first: []FreezeCommand{freeze}, second: []FreezeCommand{freeze, designate}, wantFrozen: true, wantIssue: 9, wantUrgentLands: true},
		{name: "in any order", first: []FreezeCommand{designate, freeze}, wantFrozen: true, wantIssue: 9, wantUrgentLands: true},
		{name: "ended", first: []FreezeCommand{freeze, designate, unfreeze}},
		{name: "a late reader changes nothing", first: []FreezeCommand{freeze, designate, unfreeze}, second: []FreezeCommand{freeze, designate}},
		{name: "a designation ends with its freeze", first: []FreezeCommand{freeze, designate, unfreeze, again}, wantFrozen: true, wantIssue: 10},
		{name: "a designation before the freeze", first: []FreezeCommand{{ID: 1, Verb: VerbDesignate, SHA: urgentSHA}, {ID: 2, Issue: 9, Verb: VerbFreeze}}, wantFrozen: true, wantIssue: 9},
		{name: "a second freeze keeps the first", first: []FreezeCommand{freeze, designate, again}, wantFrozen: true, wantIssue: 9, wantUrgentLands: true},
	} {
		line := NewLine().Obey(tc.first, start, nil).Obey(tc.second, start, nil)
		if frozen := line.WhyFrozen(otherSHA) != ""; frozen != tc.wantFrozen || frozen && line.Freeze.Issue != tc.wantIssue {
			t.Errorf("%s: %+v, want frozen %v by %d", tc.name, line.Freeze, tc.wantFrozen, tc.wantIssue)
		}
		if tc.wantFrozen && (line.WhyFrozen(urgentSHA) == "") != tc.wantUrgentLands {
			t.Errorf("%s: %+v, want that the urgent commit lands: %v", tc.name, line.Freeze, tc.wantUrgentLands)
		}
	}
}

func TestAFrozenLineLetsOnlyDesignatedCommitsPass(t *testing.T) {
	line := joined("a", "b").Submit(1, otherSHA, start).Submit(2, urgentSHA, start)
	queued := queuedSubmissions(line)
	frozen := line.Obey([]FreezeCommand{{ID: 1, Verb: VerbFreeze}, {ID: 2, Verb: VerbDesignate, SHA: urgentSHA}}, start, queued)
	for _, tc := range []struct {
		name   string
		line   Line
		number int
		sha    string
		want   bool
	}{
		{"the designated one passes the change ahead", frozen, 2, urgentSHA, true},
		{"the change ahead", frozen, 1, otherSHA, false},
		{"a designated commit that is not the submission any more", frozen, 1, urgentSHA, false},
		{"no number", frozen, 0, otherSHA, false},
		{"no number, designated", frozen, 0, urgentSHA, true},
		{"no freeze, no number", line, 0, otherSHA, true},
		{"no freeze, in its turn", line, 1, otherSHA, true},
		{"no freeze, not in its turn", line, 2, urgentSHA, false},
	} {
		if why := tc.line.WhyNotLand(tc.number, tc.sha, start, queued); (why == "") != tc.want {
			t.Errorf("%s: %q, want that it lands: %v", tc.name, why, tc.want)
		}
	}
}

func TestEnterDuringAFreeze(t *testing.T) {
	line := joined("a", "b")
	frozen := line.Obey([]FreezeCommand{{ID: 1, Verb: VerbFreeze}, {ID: 2, Verb: VerbDesignate, SHA: urgentSHA}}, start, nil)
	for _, tc := range []struct {
		name   string
		line   Line
		patch  string
		head   string
		urgent bool
		want   JoinOutcome
	}{
		{"frozen", frozen, "a", otherSHA, false, JoinWaiting},
		{"frozen, designated", frozen, "b", urgentSHA, false, JoinTurn},
		{"frozen, urgent", frozen, "b", otherSHA, true, JoinTurn},
		{"no freeze, urgent", line, "b", otherSHA, true, JoinWaiting},
	} {
		e := tc.line.Enter(tc.patch, tc.head, start, nil, tc.urgent)
		if e.Outcome != tc.want || (e.Why != "") != (tc.want == JoinWaiting) {
			t.Errorf("%s: %+v, want %v", tc.name, e, tc.want)
		}
	}
}

func TestARefusedChangeIsNextWhenTheFreezeEnds(t *testing.T) {
	line := joined("a", "b").Submit(1, otherSHA, start)
	queued := queuedSubmissions(line)
	line = line.Obey([]FreezeCommand{{ID: 1, Verb: VerbFreeze}}, start, queued).Refuse(1, otherSHA, start)
	end := []FreezeCommand{{ID: 2, Verb: VerbUnfreeze}}
	late := start + 5*runLease
	if got := line.Obey(end, late, queued).Ahead(2, late, queued); !slices.Equal(got, []int{1}) {
		t.Errorf("ahead of 2: %v, want 1", got)
	}
	if got := line.Obey(end, late, nil).Ahead(2, late, nil); got != nil {
		t.Errorf("ahead of 2 after 1 was withdrawn: %v", got)
	}
	resubmitted := line.Overtaken(1, otherSHA, false, late).Release(1, "", late)
	if got := resubmitted.Obey(end, late, queued).Ahead(2, late, queued); got != nil {
		t.Errorf("ahead of 2 after 1 was overtaken and let go: %v", got)
	}
}

func TestFreezeCommandOf(t *testing.T) {
	comment := func(change func(*IssueComment)) IssueComment {
		c := IssueComment{ID: 5, Issue: 9, UserLogin: "owner", UserType: "User", CreatedAt: "2026-12-23T00:00:00Z", UpdatedAt: "2026-12-23T00:00:00Z", Body: "/tbd freeze"}
		change(&c)
		return c
	}
	for _, tc := range []struct {
		name    string
		comment IssueComment
		want    FreezeCommand
	}{
		{"freeze", comment(func(*IssueComment) {}), FreezeCommand{ID: 5, Issue: 9, Verb: VerbFreeze}},
		{"designate", comment(func(c *IssueComment) { c.Body = "/tbd designate " + urgentSHA + "\n" }), FreezeCommand{ID: 5, Issue: 9, Verb: VerbDesignate, SHA: urgentSHA}},
		{"designate nothing", comment(func(c *IssueComment) { c.Body = "/tbd designate" }), FreezeCommand{}},
		{"unfreeze", comment(func(c *IssueComment) { c.Body = "/tbd unfreeze" }), FreezeCommand{ID: 5, Issue: 9, Verb: VerbUnfreeze}},
		{"spaces around the command", comment(func(c *IssueComment) { c.Body = "  /tbd  unfreeze \r\n" }), FreezeCommand{ID: 5, Issue: 9, Verb: VerbUnfreeze}},
		{"on two lines, which the guard does not see in JSON", comment(func(c *IssueComment) { c.Body = "/tbd\nfreeze" }), FreezeCommand{}},
		{"the commit on the next line", comment(func(c *IssueComment) { c.Body = "/tbd designate\n" + urgentSHA }), FreezeCommand{}},
		{"a space that is not ASCII", comment(func(c *IssueComment) { c.Body = "/tbd\u3000freeze" }), FreezeCommand{}},
		{"another word", comment(func(c *IssueComment) { c.Body = "/tbd freezer" }), FreezeCommand{}},
		{"in a sentence", comment(func(c *IssueComment) { c.Body = "write /tbd freeze to stop" }), FreezeCommand{}},
		{"edited", comment(func(c *IssueComment) { c.UpdatedAt = "2026-12-23T00:01:00Z" }), FreezeCommand{}},
		{"a bot", comment(func(c *IssueComment) { c.UserType = "Bot" }), FreezeCommand{}},
		{"an agent", comment(func(c *IssueComment) { c.UserLogin = "agent" }), FreezeCommand{}},
	} {
		if got, ok := FreezeCommandOf(tc.comment, []string{"agent"}); got != tc.want || ok != (tc.want != FreezeCommand{}) {
			t.Errorf("%s: %+v (%v), want %+v", tc.name, got, ok, tc.want)
		}
	}
}

func TestACommandCountsOnce(t *testing.T) {
	line := NewLine()
	line.LastCommand = 5
	freeze := func(id int64) []FreezeCommand { return []FreezeCommand{{ID: id, Issue: 9, Verb: VerbFreeze}} }
	if got := line.Obey(freeze(5), start, nil); got.Freeze != nil {
		t.Errorf("the last command froze the trunk again: %+v", got.Freeze)
	}
	if got := line.Obey(freeze(6), start, nil); got.Freeze == nil {
		t.Error("the next command does not count")
	}
}

func TestWhatPeopleReadAboutAFreeze(t *testing.T) {
	frozen, designated := NewLine(), NewLine()
	frozen.Freeze, designated.Freeze = &Freeze{Issue: 9}, &Freeze{Issue: 9, Designated: []string{urgentSHA[:7], otherSHA[:7]}}
	for _, tc := range []struct {
		line Line
		want string
	}{
		{NewLine(), "凍結していない"},
		{frozen, "issue #9）。まだ何も指定していない"},
		{designated, "aaaaaaa, bbbbbbb だけ"},
	} {
		if got := tc.line.FreezeStatus(); !strings.Contains(got, tc.want) {
			t.Errorf("got %q, want %q in it", got, tc.want)
		}
	}
	if got := RefusalNotice(urgentSHA, "fix: x", "queue/1-aaaaaaaaaaaa"); !strings.HasSuffix(got, "\n/tbd designate "+urgentSHA[:12]) {
		t.Errorf("the notice does not end with the command to copy: %q", got)
	}
	for url, want := range map[string]int{"https://api.github.com/repos/o/r/issues/12": 12, "https://api.github.com/repos/o/r/issues/": 0, "": 0} {
		if got := IssueOfURL(url); got != want {
			t.Errorf("%q: got %d, want %d", url, got, want)
		}
	}
}
