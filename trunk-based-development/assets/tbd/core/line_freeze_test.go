package core

import (
	"strings"
	"testing"
)

const (
	urgentSHA = "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
	otherSHA  = "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaab"
)

func TestObey(t *testing.T) {
	freeze, unfreeze := FreezeCommand{ID: 1, Issue: 9, Verb: VerbFreeze}, FreezeCommand{ID: 3, Issue: 9, Verb: VerbUnfreeze}
	designate := FreezeCommand{ID: 2, Issue: 9, Verb: VerbDesignate, SHA: urgentSHA}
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
		{name: "designated by the beginning of the SHA", first: []FreezeCommand{freeze, {ID: 2, Issue: 9, Verb: VerbDesignate, SHA: urgentSHA[:39]}}, wantFrozen: true, wantIssue: 9},
		{name: "in any order", first: []FreezeCommand{designate, freeze}, wantFrozen: true, wantIssue: 9, wantUrgentLands: true},
		{name: "ended", first: []FreezeCommand{freeze, designate, unfreeze}},
		{name: "a late reader changes nothing", first: []FreezeCommand{freeze, designate, unfreeze}, second: []FreezeCommand{freeze, designate}},
		{name: "a designation ends with its freeze", first: []FreezeCommand{freeze, designate, unfreeze, again}, wantFrozen: true, wantIssue: 10},
		{name: "a designation before the freeze", first: []FreezeCommand{{ID: 1, Verb: VerbDesignate, SHA: urgentSHA}, {ID: 2, Issue: 9, Verb: VerbFreeze}}, wantFrozen: true, wantIssue: 9},
		{name: "a second freeze keeps the first", first: []FreezeCommand{freeze, designate, again}, wantFrozen: true, wantIssue: 9, wantUrgentLands: true},
	} {
		line := NewLine().Obey(tc.first).Obey(tc.second)
		if frozen := line.WhyFrozen(otherSHA) != ""; frozen != tc.wantFrozen || frozen && line.Freeze.Issue != tc.wantIssue {
			t.Errorf("%s: %+v, want frozen %v by %d", tc.name, line.Freeze, tc.wantFrozen, tc.wantIssue)
		}
		if tc.wantFrozen && (line.WhyFrozen(urgentSHA) == "") != tc.wantUrgentLands {
			t.Errorf("%s: %+v, want that the urgent commit lands: %v", tc.name, line.Freeze, tc.wantUrgentLands)
		}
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
		{"designate by one digit", comment(func(c *IssueComment) { c.Body = "/tbd designate a" }), FreezeCommand{ID: 5, Issue: 9, Verb: VerbDesignate, SHA: "a"}},
		{"designate by too many digits", comment(func(c *IssueComment) { c.Body = "/tbd designate " + urgentSHA + "a" }), FreezeCommand{}},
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
		{"through a GitHub App", comment(func(c *IssueComment) { c.App = &struct{}{} }), FreezeCommand{}},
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
	if got := line.Obey(freeze(5)); got.Freeze != nil {
		t.Errorf("the last command froze the trunk again: %+v", got.Freeze)
	}
	if got := line.Obey(freeze(6)); got.Freeze == nil {
		t.Error("the next command does not count")
	}
}

func TestWhatPeopleReadAboutAFreeze(t *testing.T) {
	frozen, designated := NewLine(), NewLine()
	frozen.Freeze, designated.Freeze = &Freeze{Issue: 9}, &Freeze{Issue: 9, Designated: []string{urgentSHA, otherSHA}}
	for _, tc := range []struct {
		line Line
		want string
	}{
		{NewLine(), "凍結していない。待っていた変更は、自動で進む。入る順番は、出した順と変わることがある"},
		{frozen, "issue #9）。まだ何も指定していない"},
		{designated, urgentSHA + ", " + otherSHA + " だけ"},
	} {
		if got := tc.line.FreezeStatus(); !strings.Contains(got, tc.want) {
			t.Errorf("got %q, want %q in it", got, tc.want)
		}
	}
	if got := RefusalNotice(urgentSHA, "fix: x", "queue/1-aaaaaaaaaaaa"); !strings.HasSuffix(got, "\n/tbd designate "+urgentSHA) {
		t.Errorf("the notice does not end with the command to copy: %q", got)
	}
	for url, want := range map[string]int{"https://api.github.com/repos/o/r/issues/12": 12, "https://api.github.com/repos/o/r/issues/": 0, "": 0} {
		if got := IssueOfURL(url); got != want {
			t.Errorf("%q: got %d, want %d", url, got, want)
		}
	}
}

func TestADesignationNamesOneCommit(t *testing.T) {
	line := NewLine()
	line.Freeze = &Freeze{Issue: 9, Designated: []string{urgentSHA[:7], urgentSHA[:39], ""}}
	if line.WhyFrozen(urgentSHA) == "" {
		t.Error("the beginning of a SHA in the line lets the commit pass")
	}
}

func TestTheAnswerToACommand(t *testing.T) {
	line := NewLine().Obey([]FreezeCommand{{ID: 1, Issue: 9, Verb: VerbFreeze}})
	for _, tc := range []struct {
		command     FreezeCommand
		wantRefused bool
	}{
		{FreezeCommand{Verb: VerbFreeze}, false},
		{FreezeCommand{Verb: VerbUnfreeze}, false},
		{FreezeCommand{Verb: VerbDesignate, SHA: urgentSHA}, false},
		{FreezeCommand{Verb: VerbDesignate, SHA: urgentSHA[:39]}, true},
	} {
		got := line.AnswerTo(tc.command)
		if strings.Contains(got, "先頭だけでは指定できない") != tc.wantRefused || !strings.HasSuffix(got, line.FreezeStatus()) {
			t.Errorf("%+v: got %q, want refused %v and the status", tc.command, got, tc.wantRefused)
		}
	}
}
