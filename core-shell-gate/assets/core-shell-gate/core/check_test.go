package core

import (
	"slices"
	"testing"
)

// leasePkgs is a core that decides whether a lease expired and a shell that
// asks it, then acts on its answer: the shape the gate wants.
func leasePkgs(t *testing.T, shell string) Packages {
	t.Helper()
	fset, pkgs := loaded(t,
		src{"example.com/m/lease", map[string]string{"lease/lease.go": `package lease

import "time"

// Expired reports whether the lease ran out at now.
func Expired(deadline, now time.Time) bool { return !now.Before(deadline) }
`}},
		src{"example.com/m/app", map[string]string{"app/app.go": shell}},
	)
	return Packages{Fset: fset, Core: pkgs[:1], Shell: pkgs[1:]}
}

const thinShell = `package app

import (
	"time"

	"example.com/m/lease"
)

func Sweep(deadlines []time.Time, now time.Time) (expired int, err error) {
	for _, d := range deadlines {
		if lease.Expired(d, now) {
			expired++
		}
	}
	return expired, nil
}
`

func TestCheckPassesAThinShellOverAPureCore(t *testing.T) {
	// when a shell that only acts on the core's answers is checked
	got := Check(Input{Packages: leasePkgs(t, thinShell)})

	// then there is no problem, the gate passes, and the summary says so
	if len(got.Problems) != 0 || !got.Passed() {
		t.Errorf("problems %q, passed %t, want none and passed", got.Problems, got.Passed())
	}
	if want := "core-violations 0, shell-decisions 0 (listed 0), problems 0"; got.Summary() != want {
		t.Errorf("Summary = %q, want %q", got.Summary(), want)
	}
}

func TestCheckReportsAShellDecisionUntilItIsListed(t *testing.T) {
	// given a shell that decides the grace period itself
	shell := `package app

import (
	"time"

	"example.com/m/lease"
)

func Sweep(deadline, now time.Time, grace time.Duration) bool {
	if now.Sub(deadline) > grace {
		return true
	}
	return lease.Expired(deadline, now)
}
`
	pkgs := leasePkgs(t, shell)

	// when it is checked with no list, and then with the decision listed
	unlisted := Check(Input{Packages: pkgs})
	listed := Check(Input{Packages: pkgs, Listed: []Listed{{
		Key: NewKey("app/app.go", "Sweep", "now.Sub(deadline) > grace", KindBranch), Reason: "grace is an operator setting",
	}}})

	// then the unlisted decision is one problem with its place and fails the
	// gate, and listing it clears it
	want := []string{"PROBLEM: app/app.go\tSweep\tnow.Sub(deadline) > grace\tbranch is a shell decision and is not listed [app/app.go:10]"}
	if !slices.Equal(unlisted.Problems, want) || unlisted.Passed() {
		t.Errorf("problems %q, passed %t\nwant %q and failed", unlisted.Problems, unlisted.Passed(), want)
	}
	if len(listed.Problems) != 0 || !listed.Passed() || listed.Summary() != "core-violations 0, shell-decisions 1 (listed 1), problems 0" {
		t.Errorf("listed: problems %q, passed %t, summary %q", listed.Problems, listed.Passed(), listed.Summary())
	}
}

func TestCheckReportsAMiscountedDecisionWithEachPlace(t *testing.T) {
	// given a shell that makes the same decision twice, listed once
	shell := `package app

import (
	"time"

	"example.com/m/lease"
)

func Twice(a, b time.Duration, d, now time.Time) bool {
	x := a > b
	y := a > b
	return x && y && lease.Expired(d, now)
}
`
	pkgs := leasePkgs(t, shell)
	list := []Listed{
		{Key: NewKey("app/app.go", "Twice", "a > b", KindBranch), Reason: "r"},
		{Key: NewKey("app/app.go", "Twice", "x && y", KindBranch), Reason: "r"},
		{Key: NewKey("app/app.go", "Twice", "x && y && lease.Expired(d, now)", KindBranch), Reason: "r"},
	}

	// when it is checked
	got := Check(Input{Packages: pkgs, Listed: list})

	// then the count mismatch names both places
	want := []string{"PROBLEM: app/app.go\tTwice\ta > b\tbranch appears a different number of times than it is listed (listed 1, found 2) [app/app.go:10, app/app.go:11]"}
	if !slices.Equal(got.Problems, want) {
		t.Errorf("problems %q\nwant %q", got.Problems, want)
	}
}

func TestCheckReportsAListedDecisionThatIsGoneWithoutAPlace(t *testing.T) {
	// given a thin shell and a list that still names a decision it moved to the core
	list := []Listed{{Key: NewKey("app/app.go", "Sweep", "now.After(d)", KindBranch), Reason: "moved to lease"}}

	// when it is checked
	got := Check(Input{Packages: leasePkgs(t, thinShell), Listed: list})

	// then the stale entry is one problem, with no place, since none exists
	want := []string{"PROBLEM: app/app.go\tSweep\tnow.After(d)\tbranch is listed but no such decision exists"}
	if !slices.Equal(got.Problems, want) {
		t.Errorf("problems %q\nwant %q", got.Problems, want)
	}
}

func TestCheckJudgesShellCallsAgainstTheStandardAndAllowedPackages(t *testing.T) {
	// given a shell that reads, asks the core, calls a standard function and
	// an -allow-import package, and asks the core again
	fset, pkgs := loaded(t,
		src{"example.com/m/lease", map[string]string{"lease/lease.go": "package lease\n\nimport \"time\"\n\nfunc Expired(deadline, now time.Time) bool { return !now.Before(deadline) }\n"}},
		src{"example.com/m/units", map[string]string{"units/units.go": "package units\n\nfunc Seconds(n int) int { return n }\n"}},
		src{"example.com/m/app", map[string]string{"app/app.go": `package app

import (
	"os"
	"strings"
	"time"

	"example.com/m/lease"
	"example.com/m/units"
)

func Sweep(d, now time.Time) {
	os.ReadFile("a")
	lease.Expired(d, now)
	_ = strings.TrimSpace("x")
	_ = units.Seconds(1)
	lease.Expired(d, now)
}
`}},
	)
	in := Input{
		Packages:     Packages{Fset: fset, Core: pkgs[:1], Shell: pkgs[2:], Standard: standardPackages()},
		AllowImports: []string{"example.com/m/units"},
	}

	// when it is checked
	got := Check(in)

	// then neither call counts as I/O, so there is no pingpong
	if len(got.Problems) != 0 {
		t.Errorf("problems %q, want none", got.Problems)
	}
}

func TestCheckReportsCoreViolationsFirstThenTheStructure(t *testing.T) {
	// given a core that reads the clock and makes no decision, and a shell that never calls it
	fset, pkgs := loaded(t,
		src{"example.com/m/clock", map[string]string{"clock/clock.go": "package clock\n\nimport \"time\"\n\nfunc Now() time.Time { return time.Now() }\n"}},
		src{"example.com/m/app", map[string]string{"app/app.go": "package app\n\nfunc Run() {}\n"}},
	)

	// when they are checked
	got := Check(Input{Packages: Packages{Fset: fset, Core: pkgs[:1], Shell: pkgs[1:]}})

	// then the violation comes first, then both structure problems
	if len(got.Problems) != 3 || got.CoreViolations != 1 {
		t.Fatalf("problems %q (core violations %d), want 3 with 1 core violation", got.Problems, got.CoreViolations)
	}
	want := []string{
		"PROBLEM: the core makes no decision: it has no comparison, logical operator, Before or After call, condition, or tagged switch",
		"PROBLEM: no shell package calls a function or method of the core",
	}
	if !slices.Equal(got.Problems[1:], want) {
		t.Errorf("structure problems %q\nwant %q", got.Problems[1:], want)
	}
	if prefix := "PROBLEM: clock/clock.go:5: core symbol: "; len(got.Problems[0]) < len(prefix) || got.Problems[0][:len(prefix)] != prefix {
		t.Errorf("core violation %q, want it to start with %q", got.Problems[0], prefix)
	}
}
