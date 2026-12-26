package main

import (
	"slices"
	"strings"
	"testing"

	"github.com/hironow/skills/trunk-based-development/assets/tbd/core"
)

func TestWithdraw(t *testing.T) {
	t.Parallel()
	gh := newSubmissionGH(t)
	for _, tc := range []struct {
		name  string
		args  []string
		noGH  bool
		code  int
		says  string
		left  []int
		marks bool
	}{
		{name: "a submission", args: []string{"1"}, says: "変更 1 を取り下げた", left: []int{2}},
		{name: "a submission, and GitHub does not answer", args: []string{"1"}, noGH: true, says: "次に動く job が片付ける", left: []int{1, 2}, marks: true},
		{name: "a number that nobody has", args: []string{"3"}, code: core.ExitViolation, says: "変更 3 は queue に無い", left: []int{1, 2}},
		{name: "not a number", args: []string{"queue/1"}, code: core.ExitConfigError, says: "usage", left: []int{1, 2}},
		{name: "no number", code: core.ExitConfigError, says: "usage", left: []int{1, 2}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			r := newTrainRepo(t, gh, "", "")
			if tc.noGH {
				writeFile(t, r.comments, "not json", 0o600)
			}
			code, out, errOut := r.tbd(t, append([]string{"withdraw"}, tc.args...)...)
			if code != tc.code || !strings.Contains(out+errOut, tc.says) {
				t.Fatalf("exit %d, want %d and %q in\n%s%s", code, tc.code, tc.says, out, errOut)
			}
			if tc.code == core.ExitOK && strings.Contains(out+errOut, "✗") {
				t.Errorf("a withdrawal that worked looks like a failure:\n%s%s", out, errOut)
			}
			state := r.state(t)
			var left []int
			for _, c := range state.line.Changes {
				left = append(left, c.Number)
			}
			if marked := slices.ContainsFunc(state.line.Changes, func(c core.LineChange) bool { return c.Number == 1 && c.Withdrawn }); marked != tc.marks || !slices.Equal(left, tc.left) {
				t.Errorf("the line says %+v, want the changes %v and the mark: %v", state.line.Changes, tc.left, tc.marks)
			}
			if last := state.line.Changes[len(state.line.Changes)-1]; (last.Base == r.base) != !slices.Contains(left, 1) || state.Heads["queue/"+core.SubmissionName(2, last.SHA)] != last.SHA {
				t.Errorf("change 2 is %+v, want it on the trunk when change 1 is gone", last)
			}
			if got := r.remoteRef(t, "refs/heads/"+r.queueBranch(1)); got == "" {
				t.Error("a terminal deleted the branch")
			}
		})
	}
}
