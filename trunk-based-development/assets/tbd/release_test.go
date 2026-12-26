package main

import (
	"strings"
	"testing"

	"github.com/hironow/skills/trunk-based-development/assets/tbd/core"
)

// Every case ends before the command would write something.
func TestReleaseReadsItsArguments(t *testing.T) {
	t.Parallel()
	gh := newSubmissionGH(t)
	const usage = "usage: tbd release <tag|cut|pick|retire> ..."
	for _, tc := range []struct {
		args []string
		code int
		says string
	}{
		{args: nil, code: core.ExitConfigError, says: usage},
		{args: []string{"publish"}, code: core.ExitConfigError, says: usage},
		{args: []string{"tag", "v1.0.0", "nowhere"}, code: core.ExitViolation, says: "コミットが見つからない: nowhere"},
		{args: []string{"cut", "1.0", "nowhere"}, code: core.ExitViolation, says: "コミットが見つからない: nowhere"},
		{args: []string{"pick", "release/1.0"}, code: core.ExitConfigError, says: "usage: tbd release pick"},
		{args: []string{"retire", "release/1.0", "release/1.1"}, code: core.ExitConfigError, says: "usage: tbd release retire"},
	} {
		t.Run(strings.Join(tc.args, " "), func(t *testing.T) {
			t.Parallel()
			r := newSubmittedRepo(t, gh, "1-%s")
			r.env["TBD_AGENT"], r.env["CLAUDECODE"] = "", "" // a person runs it
			if code, out, errOut := r.tbd(t, append([]string{"release"}, tc.args...)...); code != tc.code || !strings.Contains(errOut, tc.says) {
				t.Errorf("exit %d, want %d and %q\nout=%s\nerr=%s", code, tc.code, tc.says, out, errOut)
			}
		})
	}
}
