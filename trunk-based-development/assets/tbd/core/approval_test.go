package core

import (
	"slices"
	"strings"
	"testing"
	"time"
)

func TestApprovals(t *testing.T) {
	const sha, written = "abcdef1234567890abcdef1234567890abcdef12", "2026-12-18T11:00:00Z"
	now, err := time.Parse(time.RFC3339, written)
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name      string
		age       time.Duration
		change    func(*IssueComment)
		wantNone  bool
		wantInWhy string
	}{
		{name: "a person", change: func(*IssueComment) {}},
		{name: "in the second that counts from", change: func(c *IssueComment) { c.CreatedAt, c.UpdatedAt = "2026-12-18T10:30:00Z", "2026-12-18T10:30:00Z" }},
		{name: "a day old", age: 24 * time.Hour, change: func(*IssueComment) {}},
		{name: "more than a day old", age: 24*time.Hour + time.Second, change: func(*IssueComment) {}, wantInWhy: "24 時間"},
		{name: "too early", change: func(c *IssueComment) { c.CreatedAt, c.UpdatedAt = "2026-12-18T10:29:59Z", "2026-12-18T10:29:59Z" }, wantNone: true},
		{name: "a bot", change: func(c *IssueComment) { c.UserType = "Bot" }, wantNone: true},
		{name: "only words", change: func(c *IssueComment) { c.Body = "looks good" }, wantNone: true},
		{name: "only the beginning of the SHA", change: func(c *IssueComment) { c.Body = "/tbd approve " + sha[:39] }, wantInWhy: "40 桁"},
		{name: "six digits", change: func(c *IssueComment) { c.Body = "/tbd approve " + sha[:6] }, wantInWhy: "40 桁"},
		{name: "in capitals", change: func(c *IssueComment) { c.Body = "/tbd approve " + strings.ToUpper(sha) }},
		{name: "rewritten", change: func(c *IssueComment) { c.UpdatedAt = "2026-12-18T12:00:00Z" }, wantInWhy: "書き直され"},
		{name: "an agent, spelled in another way", change: func(c *IssueComment) { c.UserLogin = "Agent" }, wantInWhy: "agent"},
		{name: "through a GitHub App", change: func(c *IssueComment) { c.App = &struct{}{} }, wantInWhy: "GitHub App"},
	} {
		c := IssueComment{UserLogin: "alice", UserType: "User", CreatedAt: written, UpdatedAt: written, Body: "/tbd approve " + sha}
		tc.change(&c)
		got := Approvals([]IssueComment{c}, "2026-12-18T10:30:00Z", now.Add(tc.age), []string{"aGENT"})
		if tc.wantNone {
			if len(got) != 0 {
				t.Errorf("%s: got %+v, want none", tc.name, got)
			}
			continue
		}
		if len(got) != 1 || got[0].By != c.UserLogin || got[0].SHA != ApprovalSHA(c.Body) || !strings.Contains(got[0].Why, tc.wantInWhy) || (got[0].Why == "") != (tc.wantInWhy == "") {
			t.Errorf("%s: got %+v, want a reason with %q", tc.name, got, tc.wantInWhy)
		}
	}
}

func TestTheRequestOffersALineThatApproves(t *testing.T) {
	plan := ApprovalPlan{SHA: "abcdef1234567890abcdef1234567890abcdef12", Short: "abcdef1"}
	const asked = "2026-12-18T11:00:00Z"
	now := time.Date(2026, 12, 19, 11, 0, 0, 0, time.UTC)
	request := IssueComment{UserType: "Bot", App: &struct{}{}, CreatedAt: asked, UpdatedAt: asked, Body: plan.Request("https://github.com/o/r/commit/x", "queue/x", "run")}
	lines := strings.Split(request.Body, "\n")
	i := slices.IndexFunc(lines, func(l string) bool { return ApprovalSHA(l) != "" })
	if i < 0 || ApprovalSHA(lines[i]) != plan.SHA {
		t.Fatalf("got %q", request.Body)
	}
	if !plan.Requested([]IssueComment{{UserType: "Bot"}, request}, now) {
		t.Error("the request is not found again")
	}
	for name, change := range map[string]func(*IssueComment){
		"a copy by a person":                 func(c *IssueComment) { c.UserType = "User" },
		"a request of more than a day ago":   func(c *IssueComment) { c.CreatedAt, c.UpdatedAt = "2026-12-18T10:59:59Z", "2026-12-18T10:59:59Z" },
		"a rewritten request":                func(c *IssueComment) { c.UpdatedAt = "2026-12-18T12:00:00Z" },
		"another bot that quotes the line":   func(c *IssueComment) { c.Body = "see\n" + c.Body },
		"a request with a longer line":       func(c *IssueComment) { c.Body = strings.ReplaceAll(c.Body, plan.SHA, plan.SHA+"0") },
		"a request that offers fewer digits": func(c *IssueComment) { c.Body = strings.ReplaceAll(c.Body, plan.SHA, plan.Short) },
	} {
		other := request
		change(&other)
		if plan.Requested([]IssueComment{other}, now) {
			t.Errorf("%s stops the bot", name)
		}
	}
}

func TestMissingApproval(t *testing.T) {
	approved, asked := CommitApproval{SHA: "a", Requested: true, By: "alice"}, CommitApproval{SHA: "b", Requested: true}
	for name, tc := range map[string]struct {
		commits []CommitApproval
		want    string
	}{
		"no commit":                         {nil, ""},
		"all are approved":                  {[]CommitApproval{approved}, ""},
		"one is not":                        {[]CommitApproval{approved, asked, {SHA: "c", Requested: true}}, "b"},
		"nobody was asked, or it expired":   {[]CommitApproval{{SHA: "b"}}, ""},
		"a comment that nobody could read":  {[]CommitApproval{{SHA: "b", Requested: true, Unread: true}}, ""},
		"after one that nobody could read":  {[]CommitApproval{{SHA: "c", Requested: true, Unread: true}, asked}, "b"},
		"approved, and not everything read": {[]CommitApproval{{SHA: "b", Requested: true, By: "alice", Unread: true}}, ""},
	} {
		if got := MissingApproval(tc.commits); got != tc.want {
			t.Errorf("%s: got %q, want %q", name, got, tc.want)
		}
	}
}

func TestNoteApprovals(t *testing.T) {
	const asked = ResultAsked
	c := LineChange{Number: 1, SHA: "c1"}
	missing := func(sha string) CommitApproval { return CommitApproval{SHA: sha, Requested: true} }
	approved := func(sha string) CommitApproval { return CommitApproval{SHA: sha, Requested: true, By: "alice"} }
	unread := func(a CommitApproval) CommitApproval { a.Unread = true; return a }
	for name, tc := range map[string]struct {
		result  Result
		listed  []string
		commits []CommitApproval
		want    []string
	}{
		"one of two is approved":                       {asked, []string{"a", "b"}, []CommitApproval{approved("a"), missing("b")}, []string{"b"}},
		"nothing changed":                              {asked, []string{"a", "b"}, []CommitApproval{missing("b"), missing("a")}, []string{"a", "b"}},
		"an approval does not count any more":          {asked, []string{"b"}, []CommitApproval{missing("a"), missing("b")}, []string{"a", "b"}},
		"all are approved":                             {asked, []string{"a"}, []CommitApproval{approved("a")}, nil},
		"an older tbd wrote the line":                  {asked, nil, []CommitApproval{approved("a"), missing("b")}, []string{"b"}},
		"one needs no approval":                        {asked, []string{"b"}, []CommitApproval{{SHA: "a"}, missing("b")}, []string{"b"}},
		"the request of one has expired":               {asked, []string{"a", "b"}, []CommitApproval{{SHA: "a"}, missing("b")}, []string{"a", "b"}},
		"nobody can read the approval of one":          {asked, []string{"a", "b"}, []CommitApproval{unread(missing("a")), missing("b")}, []string{"a", "b"}},
		"nobody can read an approval that was there":   {asked, []string{"b"}, []CommitApproval{unread(missing("a")), missing("b")}, []string{"b"}},
		"approved on one issue, and another is unread": {asked, []string{"a", "b"}, []CommitApproval{unread(approved("a")), missing("b")}, []string{"b"}},
		"its run started again meanwhile":              {"", nil, []CommitApproval{missing("a")}, nil},
		"its run has no result":                        {ResultNone, nil, []CommitApproval{missing("a")}, nil},
	} {
		line := trainOf("", tc.result)
		line.Changes[0].Result, line.Changes[0].AwaitingApproval = tc.result, tc.listed
		got := line.NoteApprovals(c, tc.commits)
		if first := got.Changes[0]; !slices.Equal(first.AwaitingApproval, tc.want) || first.Result != tc.result || got.Changes[1].AwaitingApproval != nil {
			t.Errorf("%s: got %+v, want that %q wait", name, got.Changes, tc.want)
		}
		if !slices.Equal(line.Changes[0].AwaitingApproval, tc.listed) {
			t.Errorf("%s: NoteApprovals changed its input: %q", name, line.Changes[0].AwaitingApproval)
		}
		if late := line.NoteApprovals(LineChange{Number: 1, SHA: "old"}, tc.commits); !slices.Equal(late.Changes[0].AwaitingApproval, tc.listed) {
			t.Errorf("%s: the approvals of an old commit wrote %q", name, late.Changes[0].AwaitingApproval)
		}
	}
}

func TestTheRequestStandsNowhere(t *testing.T) {
	for _, tc := range []struct {
		issues []int
		failed int
		want   bool
	}{
		{nil, 0, false},
		{[]int{1}, 0, false},
		{[]int{1}, 1, true},
		{[]int{1, 2}, 1, false},
		{[]int{1, 2}, 2, true},
	} {
		if got := (ApprovalPlan{Issues: tc.issues}).RequestedNowhere(tc.failed); got != tc.want {
			t.Errorf("%d of %v failed: %v, want %v", tc.failed, tc.issues, got, tc.want)
		}
	}
}
