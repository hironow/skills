package core

import (
	"fmt"
	"strings"
)

// Result is the gate's verdict: the PROBLEM lines in report order (core
// violations, then the structure, then the decision list) and the counts the
// summary line gives.
type Result struct {
	Problems       []string
	CoreViolations int
	ShellDecisions int
	Listed         int
}

// Passed reports whether the gate passes: it found no problem.
func (r Result) Passed() bool { return len(r.Problems) == 0 }

// Summary is the line that closes every report.
func (r Result) Summary() string {
	return fmt.Sprintf("core-violations %d, shell-decisions %d (listed %d), problems %d",
		r.CoreViolations, r.ShellDecisions, r.Listed, len(r.Problems))
}

// Check runs every rule over the input and returns the verdict. A core with no
// decision and a shell that never calls the core are problems too, so a gate
// pointed at the wrong packages does not pass.
func Check(in Input) Result {
	b := Boundary{Core: map[string]bool{}, AllowImports: in.AllowImports, Standard: in.Standard}
	for _, p := range in.Core {
		b.Core[p.Path] = true
	}
	var violations []string
	for _, v := range PurityViolations(in.Fset, in.Core, in.AllowImports) {
		violations = append(violations, fmt.Sprintf("PROBLEM: %s:%d: core %s: %s", v.Pos.Filename, v.Pos.Line, v.Rule, v.Detail))
	}
	return BoundaryResult(violations, CoreDecisionCount(in.Core) != 0, ShellCallsCore(in.Shell, b), append(ShellDecisions(in.Fset, in.Shell, b), in.AnchorSites...), in.Listed)
}

// BoundaryResult compares the findings for one target with its accepted decisions.
func BoundaryResult(violations []string, decides, calls bool, sites []Site, listed []Listed) Result {
	r := Result{Problems: violations, CoreViolations: len(violations)}
	if !decides {
		r.Problems = append(r.Problems, "PROBLEM: the core makes no decision: it has no comparison, logical operator, Before or After call, condition, or tagged switch")
	}
	if !calls {
		r.Problems = append(r.Problems, "PROBLEM: no shell package calls a function or method of the core")
	}

	r.ShellDecisions, r.Listed = len(sites), len(listed)
	keys := make([]Key, 0, len(sites))
	where := map[Key][]string{}
	for _, s := range sites {
		keys = append(keys, s.Key)
		where[s.Key] = append(where[s.Key], fmt.Sprintf("%s:%d", s.Pos.Filename, s.Pos.Line))
	}
	for _, p := range Compare(keys, listed) {
		line := "PROBLEM: " + p.Key.String() + " " + p.Kind.String()
		if p.Kind == CountMismatch {
			line += fmt.Sprintf(" (listed %d, found %d)", p.Listed, p.Found)
		}
		if at := where[p.Key]; len(at) > 0 {
			line += " [" + strings.Join(at, ", ") + "]"
		}
		r.Problems = append(r.Problems, line)
	}
	return r
}
