package main

import (
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/goccy/go-json"

	"github.com/hironow/skills/trunk-based-development/assets/tbd/core"
)

func TestStatus(t *testing.T) {
	t.Parallel()
	r := newTrainRepo(t, newSubmissionGH(t), core.ResultPassed, core.ResultFailed, "")
	if err := r.settle(); err != nil {
		t.Fatal(err)
	}
	restacked := r.state(t).line.Changes[0].SHA
	shallow := filepath.Join(t.TempDir(), "shallow")
	runGitOut(t, r.dir, "clone", "--quiet", "--depth=1", "file://"+filepath.ToSlash(r.bare), shallow)
	writeFile(t, r.calls, "", 0o600)
	for _, tc := range []struct {
		name, dir string
		args      []string
		code      int
		// want is what the command prints, without the SHAs.
		want string
	}{
		{name: "all", want: "3: 検査中（積み直した: 下に積んだ変更が変わった）|2: 検査に落ちた。trunk には入っていない。run は、コミットへのコメントか、Actions の tbd-queue で見る。直して、もう一度 tbd land を実行する|1: trunk に入った|"},
		{name: "a number", args: []string{"1"}, want: "1: trunk に入った|"},
		{name: "the commit before it got a new base", args: []string{r.shas[2]}, want: "3: 検査中（積み直した: 下に積んだ変更が変わった）|"},
		{name: "a short SHA", args: []string{restacked[:7]}, want: "3: 検査中（積み直した: 下に積んだ変更が変わった）|"},
		{name: "a change that nobody made", args: []string{"4"}, code: core.ExitViolation},
		{name: "two changes", args: []string{"1", "2"}, code: core.ExitConfigError},
		{name: "a clone with only the newest commit of the trunk", dir: shallow, args: []string{"1"}, want: "1: trunk に入った|"},
	} {
		dir := core.FirstNonEmpty(tc.dir, r.dir)
		code, out, errOut := process{dir: dir, env: r.env}.tbd(t, append([]string{"status"}, tc.args...)...)
		if got := withoutSHAs(out); code != tc.code || got != tc.want {
			t.Errorf("%s: exit %d, want %d; %q, want %q\n%s", tc.name, code, tc.code, got, tc.want, errOut)
		}
	}
	if raw := r.callsTo(t, "/"); raw != 0 {
		t.Errorf("asked GitHub %d times", raw)
	}
}

func TestStatusOfAChangeThatWasUndone(t *testing.T) {
	t.Parallel()
	r := newTrainRepo(t, newSubmissionGH(t), core.ResultPassed)
	if err := r.settle(); err != nil {
		t.Fatal(err)
	}
	trunk := r.shas[0]
	// The clone stays behind the trunk.
	reverted := func() string {
		runGitOut(t, r.dir, "checkout", "--quiet", "--detach", trunk)
		runGitOut(t, r.dir, "revert", "--no-edit", "HEAD")
		trunk = headOf(t, r.dir)
		runGitOut(t, r.dir, "push", "--quiet", "origin", "HEAD:refs/heads/main")
		runGitOut(t, r.dir, "checkout", "--quiet", "--detach", r.shas[0])
		return trunk
	}
	says := func() (text string, status core.ChangeStatus) {
		_, text, _ = r.tbd(t, "status", "1")
		_, raw, errOut := r.tbd(t, "status", "--json", "1")
		var all []core.ChangeStatus
		if err := json.Unmarshal([]byte(raw), &all); err != nil || len(all) != 1 {
			t.Fatalf("%v: %s%s", err, raw, errOut)
		}
		return text, all[0]
	}
	revert := reverted()
	if text, status := says(); status.State != core.StateLanded || status.RevertedBy != revert || !strings.Contains(text, "（revert: "+revert[:7]+"）") {
		t.Errorf("undone by %s: %+v\n%s", revert, status, text)
	}
	reverted()
	if text, status := says(); status.State != core.StateLanded || status.RevertedBy != "" || strings.Contains(text, "revert") {
		t.Errorf("on the trunk again: %+v\n%s", status, text)
	}
}

var printedSHA = regexp.MustCompile(`(?m)^(変更 \d+)（[0-9a-f]{40}）: `)

func withoutSHAs(out string) string {
	return strings.NewReplacer("変更 ", "", "\n", "|").Replace(printedSHA.ReplaceAllString(out, "$1: "))
}

func TestStatusOfAFailedChangeAfterTheTrunkMoved(t *testing.T) {
	t.Parallel()
	r := newTrainRepo(t, newSubmissionGH(t), "")
	r.updateLine(t, func(l core.Line) core.Line {
		return freezeLine(l).Report(1, r.shas[0], core.ResultFailed, "tbd-verify")
	})
	for _, tc := range []struct {
		name        string
		arrange     func()
		says, state string
		checks      int
	}{
		{"it failed on the trunk", func() {}, "検査に落ちた（tbd-verify）。次を待つ: trunk は凍結中（issue #9）", "failed", 1},
		{"the trunk moved during the freeze", func() { r.moveMain(t) }, "検査に落ちた（tbd-verify）が、土台（trunk か、下に積んだ変更）が変わったので、積み直して検査し直す。次を待つ: trunk は凍結中（issue #9）", "waiting", 1},
		{"the freeze ended", func() {
			r.updateLine(t, func(l core.Line) core.Line { l.Freeze = nil; return l })
		}, "検査に落ちた（tbd-verify）が、土台（trunk か、下に積んだ変更）が変わったので、積み直して検査し直す。次を待つ: CI の job", "waiting", 1},
		{"a job put it on the trunk", func() {
			if err := r.settle(); err != nil {
				t.Fatal(err)
			}
		}, "検査中（積み直した: trunk が先に進んだ）", "checking", 0},
	} {
		tc.arrange()
		code, out, errOut := r.tbd(t, "status", "--json")
		var got []core.ChangeStatus
		if err := json.Unmarshal([]byte(out), &got); err != nil || code != core.ExitOK || len(got) != 1 {
			t.Fatalf("%s: exit %d, %v\n%s%s", tc.name, code, err, out, errOut)
		}
		if c := got[0]; string(c.State) != tc.state || c.Says != tc.says || len(c.FailedChecks) != tc.checks {
			t.Errorf("%s: %+v, want %s with %d failed checks", tc.name, c, tc.state, tc.checks)
		}
	}
}

func TestStatusAsJSON(t *testing.T) {
	t.Parallel()
	r := newTrainRepo(t, newSubmissionGH(t), core.ResultPassed)
	r.updateLine(t, func(l core.Line) core.Line { return l.Report(1, r.shas[0], core.ResultFailed, "build") })
	code, out, errOut := r.tbd(t, "status", "--json")
	var got []map[string]any
	if err := json.Unmarshal([]byte(out), &got); err != nil || code != core.ExitOK || len(got) != 1 {
		t.Fatalf("exit %d, %v\n%s%s", code, err, out, errOut)
	}
	r.updateLine(t, func(l core.Line) core.Line { return l.Report(1, r.shas[0], core.ResultFailed, "\x1b[2Jbuild\x07") })
	if _, out, _ := r.tbd(t, "status"); !strings.Contains(out, "（build）") || strings.ContainsAny(out, "\x1b\x07") {
		t.Errorf("the line controls the terminal: %q", out)
	}
	if checks, _ := got[0]["failedChecks"].([]any); got[0]["number"] != 1.0 || got[0]["state"] != "failed" || got[0]["sha"] != r.shas[0] || len(checks) != 1 || checks[0] != "build" {
		t.Errorf("got %v", got[0])
	}
	if code, out, errOut := newTrainRepo(t, newSubmissionGH(t)).tbd(t, "status", "--json"); code != core.ExitOK || out != "[]\n" {
		t.Errorf("nobody used the queue yet: exit %d, %q\n%s", code, out, errOut)
	}
}
