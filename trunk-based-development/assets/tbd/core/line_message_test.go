package core

import (
	"strings"
	"testing"
)

func TestTheTitleTellsWhatHappened(t *testing.T) {
	t.Parallel()
	settle := func(l Line, trunk string) Line { return l.Settle(trunk, queuedSubmissions(l)).Line }
	obey := func(l Line, verb, sha string) Line {
		return l.Obey([]FreezeCommand{{ID: 7, Issue: 9, Verb: verb, SHA: sha}})
	}
	checked := func(r Result) Line { return untitled(trainOf("")).Report(1, "c1", r) }
	waiting, _, _ := NewLine().Join("p1", "w", nil, start)
	unwatched, _ := untitled(trainOf("")).Unwatch(LineChange{Number: 1, SHA: "c1"})
	whole := strings.Repeat("a", 40)
	for name, tc := range map[string]struct {
		line Line
		want string
	}{
		"nothing happened":         {NewLine(), ""},
		"about to be submitted":    {waiting.Lend(1, start), "変更 1: これから queue に出す"},
		"refused by the remote":    {waiting.TakeBack(1), "変更 1: queue に出せなかった"},
		"submitted":                {waiting.Stack(1, Submission{SHA: "c1", Base: "trunk"}), "変更 1: queue に出した"},
		"passed":                   {checked(ResultPassed), "変更 1: 検査に通った"},
		"failed":                   {checked(ResultFailed), "変更 1: 検査に落ちた"},
		"no result":                {checked(ResultNone), "変更 1: 検査が結果を出さずに止まった"},
		"stopped":                  {untitled(trainOf("")).Stop(LineChange{Number: 1, SHA: "c1"}, RunAttempt{Run: 7, Attempt: 1}), "変更 1: 検査が結果を出さずに止まった"},
		"asked":                    {untitled(trainOf("")).Ask(LineChange{Number: 1, SHA: "c1"}, []ApprovalPlan{{SHA: "c1"}}), "変更 1: 人の承認を待つ"},
		"approved in part":         {untitled(trainOf(ResultAsked)).NoteApprovals(LineChange{Number: 1, SHA: "c1"}, []CommitApproval{{SHA: "c1", Requested: true}}), "変更 1: 承認を待つコミットが変わった"},
		"checked again":            {untitled(trainOf(ResultNone)).Report(1, "c1", ""), "変更 1: 検査をやり直す"},
		"a late run":               {untitled(trainOf("")).Report(1, "old", ResultPassed), ""},
		"unwatched":                {unwatched, "変更 1: 端末は待っていない"},
		"landed":                   {settle(untitled(trainOf(ResultPassed)), "trunk"), "変更 1: trunk に入った"},
		"rejected":                 {settle(untitled(trainOf(ResultFailed)), "trunk"), "変更 1: 不合格なので queue から外した"},
		"marked as withdrawn":      {marked(untitled(trainOf("")), 1), "変更 1: 取り下げる"},
		"withdrawn before it went": {marked(waiting, 1), "変更 1: 取り下げる"},
		"withdrawn":                {untitled(trainOf("")).Settle("trunk", nil).Line, "変更 1: 取り下げられた"},
		"restacked":                {restacked(untitled(trainOf(""))), "変更 1: 積み直した（trunk が先に進んだ）"},
		"returned":                 {untitled(trainOf("")).Return(LineChange{Number: 1, SHA: "c1"}, ReasonTrunkRed, "", nil, start).Line, "変更 1: 出した人に差し戻した（trunk が赤い）"},
		"set aside":                {settle(untitled(trainOf(ResultNone)), "trunk"), "変更 1: 人を待つ。ほかの変更は先に進む"},
		"frozen":                   {obey(NewLine(), VerbFreeze, ""), "凍結した（issue #9）"},
		"designated":               {obey(frozen(NewLine()), VerbDesignate, whole), "指定した（" + whole + "）"},
		"unfrozen":                 {obey(frozen(NewLine()), VerbUnfreeze, ""), "凍結を解いた"},
		"two things in one commit": {obey(checked(ResultPassed), VerbFreeze, ""), "変更 1: 検査に通った。凍結した（issue #9）"},
	} {
		if tc.line.Title != tc.want {
			t.Errorf("%s: got %q, want %q", name, tc.line.Title, tc.want)
		}
	}
}

func untitled(l Line) Line {
	l.Title = ""
	return l
}

func TestTheMessageKeepsTheLine(t *testing.T) {
	t.Parallel()
	const state = "{\n  \"version\": 2\n}"
	for title, want := range map[string]string{"": state, "変更 1: queue に出した": "変更 1: queue に出した\n\n" + state} {
		line := NewLine()
		line.Title = title
		got := line.Message(state)
		if got != want {
			t.Errorf("%q: got %q, want %q", title, got, want)
		}
		if back := StateOf(got + "\n"); strings.TrimSpace(back) != state {
			t.Errorf("%q: read back %q", title, back)
		}
	}
	if got := StateOf("no state"); got != "" {
		t.Errorf("got %q from a message without a state", got)
	}
}
