package main

import (
	"path/filepath"
	"testing"

	"github.com/hironow/skills/trunk-based-development/assets/tbd/core"
)

func TestLastGreenOnlyGoesForward(t *testing.T) {
	t.Parallel()
	gh := newSubmissionGH(t)
	set := func(t *testing.T, r *trainRepo, sha string) {
		runGitOut(t, r.bare, "update-ref", core.LastGreenRef, sha)
	}
	overtakenBy := func(t *testing.T, r *trainRepo, sha string) {
		r.duringThePush(t, "[ -e won ] || git update-ref "+core.LastGreenRef+" "+sha+"\n: > won")
	}
	for _, tc := range []struct {
		name string
		// green is the number of the commit whose checks passed, and want of the one that last-green names after that.
		green, want int
		arrange     func(*testing.T, *trainRepo)
		code        int
	}{
		{name: "nobody was green before", green: 1, want: 1},
		{name: "an older one was green", green: 2, want: 2, arrange: func(t *testing.T, r *trainRepo) { set(t, r, r.shas[0]) }},
		{name: "a newer one was green", green: 1, want: 2, arrange: func(t *testing.T, r *trainRepo) { set(t, r, r.shas[1]) }},
		{name: "a newer one gets green during the push", green: 1, want: 2, arrange: func(t *testing.T, r *trainRepo) { overtakenBy(t, r, r.shas[1]) }},
		{name: "a newer one gets green before the push begins", green: 1, want: 2, arrange: func(t *testing.T, r *trainRepo) {
			script := filepath.ToSlash(filepath.Join(filepath.Dir(r.calls), "receive"))
			writeFile(t, script, "[ -e '"+script+".won' ] || git --git-dir=\"$1\" update-ref "+core.LastGreenRef+" "+r.shas[1]+"\n: > '"+script+".won'\nexec git-receive-pack \"$@\"\n", 0o755)
			runGitOut(t, r.dir, "config", "remote.origin.receivepack", "sh '"+script+"'")
		}},
		{name: "an older one gets green during the push", green: 2, want: 2, arrange: func(t *testing.T, r *trainRepo) { overtakenBy(t, r, r.shas[0]) }},
		{name: "the trunk got another history", green: 1, want: 1, arrange: func(t *testing.T, r *trainRepo) { set(t, r, r.other) }},
		{name: "the remote refuses the push", green: 1, arrange: func(t *testing.T, r *trainRepo) {
			writeFile(t, filepath.Join(r.bare, "hooks/update"), "#!/bin/sh\nexit 1\n", 0o755)
		}, code: core.ExitViolation},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			r := newTrainRepo(t, gh, "", "")
			if tc.arrange != nil {
				tc.arrange(t, r)
			}
			r.env["GITHUB_SHA"] = r.shas[tc.green-1]
			code, out, errOut := r.tbd(t, "on-green")
			if code != tc.code {
				t.Fatalf("exit = %d, want %d\nout=%s\nerr=%s", code, tc.code, out, errOut)
			}
			want := ""
			if tc.want > 0 {
				want = r.shas[tc.want-1]
			}
			if got := r.remoteRef(t, core.LastGreenRef); got != want {
				t.Errorf("last-green is %s, want %s\nout=%s\nerr=%s", got, want, out, errOut)
			}
		})
	}
}
