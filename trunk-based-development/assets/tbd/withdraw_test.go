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
		code  int
		says  string
		marks bool
	}{
		{"a submission", []string{"1"}, core.ExitOK, "変更 1 を取り下げた", true},
		{"a number that nobody has", []string{"3"}, core.ExitViolation, "変更 3 は queue に無い", false},
		{"not a number", []string{"queue/1"}, core.ExitConfigError, "usage", false},
		{"no number", nil, core.ExitConfigError, "usage", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			r := newSubmittedRepo(t, gh, "1-%s")
			code, out, errOut := r.tbd(t, append([]string{"withdraw"}, tc.args...)...)
			if code != tc.code || !strings.Contains(out+errOut, tc.says) {
				t.Fatalf("exit %d, want %d and %q in\n%s%s", code, tc.code, tc.says, out, errOut)
			}
			_, line := r.readLine(t)
			if marked := slices.ContainsFunc(line.Changes, func(c core.LineChange) bool { return c.Number == 1 && c.Withdrawn }); marked != tc.marks {
				t.Errorf("the line says %+v, want the mark: %v", line.Changes, tc.marks)
			}
			if got := r.remoteRef(t, "refs/heads/"+r.branch); got == "" {
				t.Error("a terminal deleted the branch")
			}
		})
	}
}
