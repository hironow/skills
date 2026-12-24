package main

import (
	"bytes"
	"fmt"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/hironow/skills/trunk-based-development/assets/tbd/core"
)

const verified = `{"id":5,"name":"` + core.VerifyCheckContext + `","conclusion":"success","steps":[]}`

func TestFreezeCommands(t *testing.T) {
	gh := newSubmissionGH(t)
	refused := func(t *testing.T, r submittedRepo) {
		r.updateLine(t, func(l core.Line) core.Line { return freezeLine(l).Refuse(1, r.verified, time.Now().Unix()) })
	}
	for _, tc := range []struct {
		name       string
		commands   []string // the last one is the event, unless ended is set
		ended      bool     // the event is the end of the run
		jobs       string
		arrange    func(*testing.T, submittedRepo)
		wantFrozen bool
		wantRerun  bool
		wantAnswer string
		wantCode   int
	}{
		{name: "freeze", commands: []string{"freeze"}, wantFrozen: true, wantAnswer: "凍結中（issue #9）"},
		{name: "designate the commit that waits", commands: []string{"freeze", "designate SHA"}, arrange: refused, wantFrozen: true, wantRerun: true, wantAnswer: "SHA"},
		{name: "designate another commit", commands: []string{"freeze", "designate 1111111"}, arrange: refused, wantFrozen: true, wantAnswer: "1111111"},
		{name: "unfreeze", commands: []string{"freeze", "unfreeze"}, arrange: refused, wantRerun: true, wantAnswer: "凍結していない"},
		{name: "unfreeze, and the run waits for an approval", commands: []string{"freeze", "unfreeze"}, jobs: landJobs(rejectAsked), arrange: refused, wantAnswer: "凍結していない"},
		{
			name: "somebody without the right", commands: []string{"freeze"},
			arrange: func(t *testing.T, r submittedRepo) { writeFile(t, r.role, `"write"`, 0o600) },
		},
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
		{name: "the run ended after the designation", commands: []string{"freeze", "designate SHA"}, ended: true, arrange: func(t *testing.T, r submittedRepo) {
			r.updateLine(t, func(l core.Line) core.Line {
				return freezeLine(l).Obey([]core.FreezeCommand{{ID: 2, Verb: core.VerbDesignate, SHA: r.verified}}, 0, nil)
			})
		}, wantFrozen: true, wantRerun: true},
		{name: "the run ended during the freeze", commands: []string{"freeze"}, ended: true, arrange: refused, wantFrozen: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := newSubmittedRepo(t, gh, "1-%s")
			writeFile(t, r.jobs, core.FirstNonEmpty(tc.jobs, landJobs(verified, landRefused)), 0o600)
			commands := make([]string, len(tc.commands))
			for i, c := range tc.commands {
				commands[i] = strings.ReplaceAll(c, "SHA", r.verified[:12])
			}
			r.write(t, commands...)
			if tc.arrange != nil {
				tc.arrange(t, r)
			}
			name, event := "issue_comment", fmt.Sprintf(`{"issue":{"number":9},"comment":{"id":%d,"body":%q}}`, len(commands), "/tbd "+commands[len(commands)-1])
			if tc.ended {
				name, event = "workflow_run", `{"workflow_run":{"id":7,"run_attempt":1}}`
			}
			setEvent(t, name, event)
			var out, errBuf bytes.Buffer
			if code := run([]string{"approve-requeue"}, nil, &out, &errBuf); code != tc.wantCode {
				t.Fatalf("exit = %d, want %d\nout=%s\nerr=%s", code, tc.wantCode, out.String(), errBuf.String())
			}
			state, err := readLine(r.dir, "queue/")
			if err != nil {
				t.Fatal(err)
			}
			if got := state.line.Freeze != nil; got != tc.wantFrozen {
				t.Errorf("frozen = %v, want %v", got, tc.wantFrozen)
			}
			// The checks run again: main can have turned red during the freeze.
			if got := r.called(t, "/actions/jobs/5/rerun"); got != tc.wantRerun {
				t.Errorf("the run started again = %v, want %v\n%s", got, tc.wantRerun, out.String())
			}
			if want := strings.ReplaceAll(tc.wantAnswer, "SHA", r.verified[:12]); r.called(t, "/issues/9/comments") != (want != "") || !strings.Contains(out.String(), want) {
				t.Errorf("answered %q, want %q", out.String(), want)
			}
		})
	}
}
