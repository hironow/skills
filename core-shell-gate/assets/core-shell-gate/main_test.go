package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/hironow/skills/core-shell-gate/assets/core-shell-gate/fake"
	"github.com/hironow/skills/core-shell-gate/assets/core-shell-gate/internal/memwatch"
)

// TestMain stops this package's tests past memwatch.TestLimit.
func TestMain(m *testing.M) {
	memwatch.Start(memwatch.TestLimit)
	os.Exit(m.Run())
}

// gateArgs are the flags of a run over the contract module, with the list at
// shell-decisions.txt.
var gateArgs = []string{"-go", "go", "-module", ".", "-core", "./core", "-shell", "./app", "-decisions", "shell-decisions.txt"}

func runGate(t *testing.T, args []string, loader PackageLoader, lists fake.DecisionLists) (code int, stdout, stderr string) {
	t.Helper()
	var out, errOut bytes.Buffer
	code = realMain(args, &out, &errOut, loader, lists)
	return code, out.String(), errOut.String()
}

func TestMainWantsEveryRequiredFlag(t *testing.T) {
	for i := 0; i < len(gateArgs); i += 2 {
		flagName := gateArgs[i]
		t.Run(flagName, func(t *testing.T) {
			// given every required flag but one
			args := append(append([]string{}, gateArgs[:i]...), gateArgs[i+2:]...)

			// when the gate runs
			code, _, stderr := runGate(t, args, fake.Loader{Sources: module()}, fake.DecisionLists{"shell-decisions.txt": ""})

			// then it stops as a tool error naming the flag
			if code != exitToolError || !strings.Contains(stderr, flagName+" is required") {
				t.Errorf("code %d, stderr %q, want %d naming %s", code, stderr, exitToolError, flagName)
			}
		})
	}
}

func TestMainPassesAThinShellAndPrintsTheSummary(t *testing.T) {
	// when the gate runs over a core with a decision and a shell that only calls it
	code, stdout, _ := runGate(t, gateArgs, fake.Loader{Sources: module()}, fake.DecisionLists{"shell-decisions.txt": "# none\n"})

	// then it passes with a clean summary
	if code != exitOK || stdout != "core-violations 0, shell-decisions 0 (listed 0), problems 0\n" {
		t.Errorf("code %d, stdout %q", code, stdout)
	}
}

func TestMainFailsOnAProblemAndSaysWhatToDo(t *testing.T) {
	// given a shell decision nobody listed
	sources := module()
	sources[1].Files["app/app.go"] = "package app\n\nimport \"example.com/m/core\"\n\nfunc Run(n int) bool { return n > 9 && core.Ok(n) }\n"

	// when the gate runs
	code, stdout, _ := runGate(t, gateArgs, fake.Loader{Sources: sources}, fake.DecisionLists{"shell-decisions.txt": ""})

	// then it fails, printing the problem, the summary, and the way out
	want := "PROBLEM: app/app.go\tRun\tn > 9\tbranch is a shell decision and is not listed [app/app.go:5]\n" +
		"PROBLEM: app/app.go\tRun\tn > 9 && core.Ok(n)\tbranch is a shell decision and is not listed [app/app.go:5]\n" +
		"core-violations 0, shell-decisions 2 (listed 0), problems 2\n" +
		"core-shell-gate: FAILED: move each decision into the core or list it with a reason, and make the core pure\n"
	if code != exitProblems || stdout != want {
		t.Errorf("code %d, stdout\n%s\nwant %d and\n%s", code, stdout, exitProblems, want)
	}
}

func TestMainGivesTheSameVerdictWithEitherLoader(t *testing.T) {
	// given a core that imports another core's sealed sum type, and a pattern
	// written with a trailing slash
	sources := []fake.Source{
		{Dir: "event", Path: "example.com/m/event", Files: map[string]string{
			"event/event.go": "package event\n\ntype Event interface{ isEvent() }\n\ntype Paid struct{}\n\nfunc (Paid) isEvent() {}\n",
		}},
		{Dir: "order", Path: "example.com/m/order", Files: map[string]string{
			"order/order.go": "package order\n\nimport \"example.com/m/event\"\n\nfunc Apply(due int, e event.Event) int {\n\tif _, ok := e.(event.Paid); ok && due > 0 {\n\t\treturn 0\n\t}\n\treturn due\n}\n",
		}},
		{Dir: "app", Path: "example.com/m/app", Files: map[string]string{
			"app/app.go": "package app\n\nimport (\n\t\"example.com/m/event\"\n\t\"example.com/m/order\"\n)\n\nfunc Run(due int) int { return order.Apply(due, event.Paid{}) }\n",
		}},
	}
	args := []string{"-go", goBinary(t), "-core", "./event/", "-core", "./order", "-shell", "./app", "-decisions", "shell-decisions.txt"}
	for name, newLoader := range loaders(t) {
		t.Run(name, func(t *testing.T) {
			// when the gate runs through the loader
			loader, dir := newLoader(sources)
			code, stdout, stderr := runGate(t, append(args, "-module", dir), loader, fake.DecisionLists{"shell-decisions.txt": ""})

			// then the sealed interface is fine and the core is pure
			if code != exitOK {
				t.Errorf("code %d, stdout %q, stderr %q, want %d", code, stdout, stderr, exitOK)
			}
		})
	}
}

func TestMainRefusesAnArgumentThatIsNoFlag(t *testing.T) {
	// given a pattern written after the flags, where it would be dropped
	args := append(append([]string{}, gateArgs...), "./cmd")

	// when the gate runs
	code, stdout, stderr := runGate(t, args, fake.Loader{Sources: module()}, fake.DecisionLists{"shell-decisions.txt": ""})

	// then it stops as a tool error naming the argument, and judges nothing
	if code != exitToolError || !strings.Contains(stderr, `"./cmd"`) || stdout != "" {
		t.Errorf("code %d, stdout %q, stderr %q, want %d naming \"./cmd\"", code, stdout, stderr, exitToolError)
	}
}

func TestCleanPatternsWritesEachPatternAsGoListMatchesIt(t *testing.T) {
	// The go command turns \ into / only where it is the path separator; on
	// Windows that is what filepath.ToSlash does.
	windowsToSlash := func(p string) string { return strings.ReplaceAll(p, `\`, "/") }
	unixToSlash := func(p string) string { return p }
	abs := filepath.Join(t.TempDir(), "core")
	for _, c := range []struct {
		in      string
		toSlash func(string) string
		want    string
	}{
		{"./core/", unixToSlash, "./core"},
		{"internal/./lease", unixToSlash, "internal/lease"},
		{".", unixToSlash, "."},
		{"./.", unixToSlash, "."},
		{"./..", unixToSlash, "./.."},
		{"./...", unixToSlash, "./..."},
		{`.\internal\lease\`, windowsToSlash, "./internal/lease"},
		{`internal\lease`, windowsToSlash, "internal/lease"},
		{`.\core`, unixToSlash, `.\core`},
		// an absolute pattern is cleaned as a file path of this system; on
		// Windows only, slashing it first would differ
		{abs + string(filepath.Separator), filepath.ToSlash, abs},
	} {
		// when a pattern is cleaned
		got := cleanPatterns([]string{c.in}, c.toSlash)

		// then it is the form go list reports in Match
		if len(got) != 1 || got[0] != c.want {
			t.Errorf("cleanPatterns(%q) = %q, want %q", c.in, got, c.want)
		}
	}
}

func TestMainStopsOnAToolError(t *testing.T) {
	for _, c := range []struct {
		name       string
		loader     fake.Loader
		lists      fake.DecisionLists
		wantStderr string
	}{
		{"a missing list", fake.Loader{Sources: module()}, fake.DecisionLists{}, "read the decision list"},
		{"a malformed list", fake.Loader{Sources: module()}, fake.DecisionLists{"shell-decisions.txt": "a.go\tF\tx\tbranch\n"}, "shell-decisions.txt: decision list line 1"},
		{"a failed load", fake.Loader{Err: fake.ErrLoad}, fake.DecisionLists{"shell-decisions.txt": ""}, "TOOL ERROR: fake: load failed"},
	} {
		t.Run(c.name, func(t *testing.T) {
			// when the gate runs
			code, stdout, stderr := runGate(t, gateArgs, c.loader, c.lists)

			// then it stops as a tool error, says why on stderr, and gives no verdict
			if code != exitToolError || !strings.Contains(stderr, c.wantStderr) || stdout != "" {
				t.Errorf("code %d, stdout %q, stderr %q, want %d with %q", code, stdout, stderr, exitToolError, c.wantStderr)
			}
		})
	}
}
