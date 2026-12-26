package main

import (
	"fmt"
	"path/filepath"
	"strings"
	"testing"

	"github.com/hironow/skills/trunk-based-development/assets/tbd/core"
)

func TestFreezeCommands(t *testing.T) {
	t.Parallel()
	gh := newSubmissionGH(t)
	passed := func(t *testing.T, r submittedRepo) {
		r.updateLine(t, func(l core.Line) core.Line { return freezeLine(l).Report(1, r.verified, core.ResultPassed) })
	}
	another := strings.Repeat("1", 40)
	for _, tc := range []struct {
		name       string
		branch     string
		commands   []string // the last one is the event
		run        string   // the conclusion of the run, or empty while it goes on
		verified   string   // the conclusion of tbd-verify, or empty while it goes on
		arrange    func(*testing.T, submittedRepo)
		wantFrozen bool
		wantLanded bool
		wantAnswer string
		wantCode   int
	}{
		{name: "freeze", commands: []string{"freeze"}, wantFrozen: true, wantAnswer: "凍結中（issue #9）"},
		{name: "designate the commit that waits", commands: []string{"freeze", "designate WHOLE"}, arrange: passed, wantFrozen: true, wantLanded: true, wantAnswer: "指定した WHOLE"},
		{name: "designate another commit", commands: []string{"freeze", "designate " + another}, arrange: passed, wantFrozen: true, wantAnswer: "指定した " + another},
		{name: "designate by the beginning of the SHA", commands: []string{"freeze", "designate SHORT"}, arrange: passed, wantFrozen: true, wantAnswer: "SHA の先頭だけでは指定できない"},
		{name: "designate by the beginning of the SHA, no number", branch: "%s", run: "success", verified: "success", commands: []string{"freeze", "designate SHORT"}, wantFrozen: true, wantAnswer: "SHA の先頭だけでは指定できない"},
		{name: "unfreeze", commands: []string{"freeze", "unfreeze"}, arrange: passed, wantLanded: true, wantAnswer: "凍結していない"},
		{name: "unfreeze, and the run goes on", commands: []string{"freeze", "unfreeze"}, wantAnswer: "凍結していない"},
		{name: "unfreeze, no number", branch: "%s", run: "success", verified: "success", commands: []string{"freeze", "unfreeze"}, wantLanded: true, wantAnswer: "凍結していない"},
		{name: "unfreeze, no number, and the run goes on", branch: "%s", commands: []string{"freeze", "unfreeze"}, wantAnswer: "凍結していない"},
		{name: "unfreeze, no number, and the run is about to end", branch: "%s", verified: "success", commands: []string{"freeze", "unfreeze"}, wantLanded: true, wantAnswer: "凍結していない"},
		{name: "unfreeze, no number, and the run failed", branch: "%s", run: "failure", verified: "failure", commands: []string{"freeze", "unfreeze"}, wantAnswer: "凍結していない"},
		{name: "designate another commit, no number", branch: "%s", run: "success", verified: "success", commands: []string{"freeze", "designate " + another}, wantFrozen: true, wantAnswer: "指定した " + another},
		{
			name: "unfreeze, no number, and the trunk refuses the push", branch: "%s", run: "success", verified: "success", commands: []string{"freeze", "unfreeze"},
			arrange: func(t *testing.T, r submittedRepo) {
				writeFile(t, filepath.Join(r.bare, "hooks/update"), "#!/bin/sh\n[ \"$1\" != refs/heads/main ]\n", 0o755)
			},
			wantCode: core.ExitViolation, wantAnswer: "凍結していない",
		},
		{
			name: "a comment that does not count, after one that does", commands: []string{"freeze", "unfreeze"},
			arrange: func(t *testing.T, r submittedRepo) { r.write(t, "freeze") },
		},
		{
			name: "somebody without the right", commands: []string{"freeze"},
			arrange: func(t *testing.T, r submittedRepo) { writeFile(t, r.role, `"write"`, 0o600) },
		},
		{name: "an account of the agents", commands: []string{"freeze"}, arrange: func(t *testing.T, r submittedRepo) { r.agentsUseOwner(t) }},
		{name: "through a GitHub App", commands: []string{"freeze"}, arrange: func(t *testing.T, r submittedRepo) { throughAnApp(t, r.comments) }},
		{
			name: "GitHub does not say the role", commands: []string{"freeze"},
			arrange:  func(t *testing.T, r submittedRepo) { writeFile(t, r.role, `""`, 0o600) },
			wantCode: core.ExitViolation, wantAnswer: "凍結の状態を書けなかった",
		},
		{
			name: "a trunk that takes direct pushes", commands: []string{"freeze"},
			arrange: func(t *testing.T, r submittedRepo) {
				writeFile(t, filepath.Join(r.dir, ".tbd/config.yaml"), "schema_version: 1\nmode: direct\n", 0o644)
			},
			wantAnswer: "凍結できない",
		},
		{
			name: "the line cannot be written", commands: []string{"freeze"}, arrange: func(t *testing.T, r submittedRepo) {
				writeFile(t, filepath.Join(r.bare, "hooks/update"), "#!/bin/sh\nexit 1\n", 0o755)
			},
			wantCode: core.ExitViolation, wantAnswer: "凍結の状態を書けなかった",
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			r := newSubmittedRepo(t, gh, core.FirstNonEmpty(tc.branch, "1-%s"))
			r.setRun(t, map[bool]string{true: "in_progress", false: "completed"}[tc.run == ""], tc.run)
			writeFile(t, r.checkRuns, fmt.Sprintf(`{"check_runs":[{"id":5,"status":%q,"conclusion":%q,"app":{"id":%d}}]}`,
				map[bool]string{true: "in_progress", false: "completed"}[tc.verified == ""], tc.verified, core.GitHubActionsAppID), 0o600)
			commands := make([]string, len(tc.commands))
			for i, c := range tc.commands {
				commands[i] = strings.NewReplacer("WHOLE", r.verified, "SHORT", r.verified[:39]).Replace(c)
			}
			r.write(t, commands...)
			if tc.arrange != nil {
				tc.arrange(t, r)
			}
			r.setEvent(t, "issue_comment", fmt.Sprintf(`{"issue":{"number":9},"comment":{"id":%d,"body":%q}}`, len(commands), "/tbd "+commands[len(commands)-1]))
			code, out, errOut := r.tbd(t, "approve-requeue")
			if code != tc.wantCode {
				t.Fatalf("exit = %d, want %d\nout=%s\nerr=%s", code, tc.wantCode, out, errOut)
			}
			state, err := readLine(r.dir, "queue/")
			if err != nil {
				t.Fatal(err)
			}
			if got := state.line.Freeze != nil; got != tc.wantFrozen {
				t.Errorf("frozen = %v, want %v", got, tc.wantFrozen)
			}
			if got := r.remoteRef(t, "refs/heads/main") == r.verified; got != tc.wantLanded {
				t.Errorf("landed = %v, want %v\n%s%s", got, tc.wantLanded, out, errOut)
			}
			if r.called(t, "/rerun") {
				t.Error("a run started again only to land")
			}
			if want := strings.ReplaceAll(tc.wantAnswer, "WHOLE", r.verified); r.called(t, "/issues/9/comments") != (want != "") || !strings.Contains(out, want) {
				t.Errorf("answered %q, want %q", out, want)
			}
		})
	}
}

func TestUnfreezeLandsNothingBeforeWhatIsBelow(t *testing.T) {
	t.Parallel()
	r := newTrainRepo(t, newSubmissionGH(t), "", core.ResultPassed)
	r.verified, r.branch = r.shas[1], r.queueBranch(2)
	r.setRun(t, "completed", "success")
	r.write(t, "freeze", "unfreeze")
	r.setEvent(t, "issue_comment", `{"issue":{"number":9},"comment":{"id":2,"body":"/tbd unfreeze"}}`)
	if code, out, errOut := r.tbd(t, "approve-requeue"); code != core.ExitOK {
		t.Fatalf("exit = %d\nout=%s\nerr=%s", code, out, errOut)
	}
	if got := r.remoteRef(t, "refs/heads/main"); got != r.base {
		t.Errorf("main is %s: a change landed before the one below it had a result", got)
	}
}
