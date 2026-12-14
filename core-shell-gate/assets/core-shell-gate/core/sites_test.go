package core

import (
	"go/token"
	"slices"
	"testing"
)

const coreFixture = `package core

import "time"

type Kind int

const (
	Keep Kind = iota
	Drop
	Send
)

var Fallback = Keep

type Decision struct {
	Kind  Kind
	Retry bool
	Items []Decision
	At    time.Time
	Tags  map[string]bool
}

func Decide(n int) Decision { return Decision{Kind: Kind(n)} }

func DecideErr(n int) (Decision, error) { return Decide(n), nil }

func Plan(n int) []Decision { return make([]Decision, n) }

func Latest() *Decision { return &Decision{} }

func Expired(n int) bool { return n > 0 }

func (d Decision) Final() bool { return d.Retry }

func First[T any](xs []T) T { return xs[0] }

type Step struct {
	Kind Kind
	Skip bool
}

type Schedule struct{ Steps []Step }

func Arrange(n int) Schedule { return Schedule{} }

type Result struct{ Decision Decision }

func Resolve(n int) Result { return Result{} }
`

const shellHeader = `package app

import (
	"errors"
	"os"
	"strings"
	"time"

	"example.com/m/core"
)

var (
	_ = errors.Is
	_ = os.IsNotExist
	_ = strings.HasPrefix
	_ time.Time
	_ = core.Keep
)

`

// shellPackage loads the core fixture and a shell file app/app.go
// (shellHeader and body) that imports it, and returns the shell package.
func shellPackage(t *testing.T, body string) (*token.FileSet, []Package) {
	t.Helper()
	fset, pkgs := loaded(t,
		src{corePath, map[string]string{"core/core.go": coreFixture}},
		src{"example.com/m/app", map[string]string{"app/app.go": shellHeader + body}},
	)
	return fset, pkgs[1:]
}

// coreBoundary puts the core fixture, and only it, in the core, with the
// standard packages read so far. Call it after the packages are loaded.
func coreBoundary() Boundary {
	return Boundary{Core: map[string]bool{corePath: true}, Standard: standardPackages()}
}

func shellSites(t *testing.T, body string) []Site {
	t.Helper()
	fset, shell := shellPackage(t, body)
	return ShellDecisions(fset, shell, coreBoundary())
}

func keysOf(sites []Site) []Key {
	out := make([]Key, 0, len(sites))
	for _, s := range sites {
		out = append(out, s.Key)
	}
	return out
}

func branch(decl, expr string) Key { return NewKey("app/app.go", decl, expr, KindBranch) }

func switchKey(decl, expr string) Key { return NewKey("app/app.go", decl, expr, KindSwitch) }

type siteCase struct {
	name string
	body string
	want []Key
}

func runSiteCases(t *testing.T, cases []siteCase) {
	t.Helper()
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			// when the shell's decisions are found
			got := keysOf(shellSites(t, c.body))

			// then they are exactly the wanted keys, in source order
			if !slices.Equal(got, c.want) {
				t.Errorf("got  %q\nwant %q", got, c.want)
			}
		})
	}
}

func TestShellDecisionsCountsEachComparisonAndLogicalOperator(t *testing.T) {
	runSiteCases(t, []siteCase{
		{
			"every operator of the set, in source order",
			"func Run(a, b int) (bool, bool, bool) { return a <= b, a > b && a >= b, a != b || a == b }\n",
			[]Key{
				branch("Run", "a <= b"),
				branch("Run", "a > b"),
				branch("Run", "a > b && a >= b"),
				branch("Run", "a >= b"),
				branch("Run", "a != b"),
				branch("Run", "a != b || a == b"),
				branch("Run", "a == b"),
			},
		},
		{
			"arithmetic is no decision",
			"func Run(a, b int) int { return a + b*2 - a/b }\n",
			nil,
		},
		{
			"a for condition counts its operators only",
			"func Run(n int, next func() bool) {\n\tfor next() {\n\t}\n\tfor i := 0; i < n; i++ {\n\t}\n}\n",
			[]Key{branch("Run", "i < n")},
		},
	})
}

func TestShellDecisionsCountsBeforeAndAfterOnTimeOnly(t *testing.T) {
	runSiteCases(t, []siteCase{
		{
			"Before in an if condition counts once",
			"func Run(a, b time.Time) bool {\n\tif a.Before(b) {\n\t\treturn true\n\t}\n\treturn a.Equal(b)\n}\n",
			[]Key{branch("Run", "a.Before(b)")},
		},
		{
			"After in a tagless case counts once",
			"func Run(a time.Time, d core.Decision) bool {\n\tswitch {\n\tcase d.At.After(a):\n\t\treturn true\n\t}\n\treturn false\n}\n",
			[]Key{branch("Run", "d.At.After(a)")},
		},
		{
			"After outside a condition counts",
			"func Run(a, b time.Time) bool { return a.After(b) }\n",
			[]Key{branch("Run", "a.After(b)")},
		},
		{
			"a Before method on another type is no decision",
			"type clock struct{}\n\nfunc (clock) Before(clock) bool { return false }\n\nfunc Run(c clock) bool { return c.Before(c) }\n",
			nil,
		},
	})
}

func TestShellDecisionsCountsABareConditionWithoutASite(t *testing.T) {
	runSiteCases(t, []siteCase{
		{
			"an if on a field, its negation, and a predicate call",
			"type invoice struct{ Overdue bool }\n\nfunc Run(inv invoice, line string) {\n\tif inv.Overdue {\n\t}\n\tif !inv.Overdue {\n\t}\n\tif strings.HasPrefix(line, \"#\") {\n\t}\n}\n",
			[]Key{branch("Run", "inv.Overdue"), branch("Run", "!inv.Overdue"), branch("Run", `strings.HasPrefix(line, "#")`)},
		},
		{
			"each expression of a tagless case",
			"func Run(a, b bool) {\n\tswitch {\n\tcase a, b:\n\t}\n}\n",
			[]Key{branch("Run", "a"), branch("Run", "b")},
		},
		{
			"a condition that holds an operator counts the operator only",
			"func Run(a, b int) {\n\tif !(a > b) {\n\t}\n}\n",
			[]Key{branch("Run", "a > b")},
		},
		{
			"an operator inside a func literal is not part of the condition",
			"func anyOf(xs []int, f func(int) bool) bool { return len(xs) > 0 }\n\nfunc Run(xs []int) {\n\tif anyOf(xs, func(x int) bool { return x > 0 }) {\n\t}\n}\n",
			[]Key{
				branch("anyOf", "len(xs) > 0"),
				branch("Run", "anyOf(xs, func(x int) bool {\n\treturn x > 0\n})"),
				branch("Run", "x > 0"),
			},
		},
	})
}

func TestShellDecisionsCountsATaggedSwitchOnce(t *testing.T) {
	runSiteCases(t, []siteCase{
		{
			"a tagged switch is one site and its case values are none",
			"func Run(n int) {\n\tswitch n {\n\tcase 1, 2:\n\tdefault:\n\t}\n}\n",
			[]Key{switchKey("Run", "switch n")},
		},
		{
			"a type switch and a select are no decisions",
			"func Run(x any, ch chan int) {\n\tswitch v := x.(type) {\n\tcase int:\n\t\t_ = v\n\t}\n\tselect {\n\tcase <-ch:\n\tdefault:\n\t}\n}\n",
			nil,
		},
	})
}

func TestShellDecisionsNamesTheDeclarationLikeMutationSweep(t *testing.T) {
	runSiteCases(t, []siteCase{
		{
			"methods, generic receivers, and package variables",
			"type Server struct{ n int }\n\nfunc (s *Server) Run() bool { return s.n > 0 }\n\n" +
				"type List[T any] struct{ n int }\n\nfunc (l *List[T]) Empty() bool { return l.n == 0 }\n\n" +
				"var big, small = 2 > 1, 1 < 2\n",
			[]Key{
				branch("Server.Run", "s.n > 0"),
				branch("List.Empty", "l.n == 0"),
				branch("big, small", "2 > 1"),
				branch("big, small", "1 < 2"),
			},
		},
		{
			"composite literals print in full, so different values give different keys",
			"type Point struct{ X, Y int }\n\nfunc Run(p Point) bool {\n\tfor range 3 {\n\t\tif p == (Point{1, 2}) {\n\t\t}\n\t}\n\treturn p == (Point{3, 4})\n}\n",
			[]Key{
				nesting("Run", "if p == (Point{1, 2})"),
				branch("Run", "p == (Point{1, 2})"),
				branch("Run", "p == (Point{3, 4})"),
			},
		},
		{
			"a raw TAB in an expression is escaped in the key",
			"func Run(s string) bool { return s == `a\tb` }\n",
			[]Key{{File: "app/app.go", Decl: "Run", Expr: "s == `a\\tb`", Kind: KindBranch}},
		},
	})
}

func TestShellDecisionsComeInFileLineAndColumnOrder(t *testing.T) {
	// given a shell package whose files hold one comparison each, and a
	// second package
	fset, pkgs := loaded(t,
		src{corePath, map[string]string{"core/core.go": coreFixture}},
		src{"example.com/m/b", map[string]string{"b/b.go": "package b\n\nfunc B(n int) bool { return n > 1 }\n"}},
		src{"example.com/m/a", map[string]string{
			"a/z.go": "package a\n\nfunc Z(n int) bool {\n\treturn n > 1\n}\n",
			"a/y.go": "package a\n\nfunc Y(n int) bool { return n < 1 || n > 9 }\n",
		}},
	)

	// when the decisions of both shell packages are found
	got := ShellDecisions(fset, pkgs[1:], coreBoundary())

	// then they are sorted by file, line, and column, each with its position
	want := []struct {
		file, expr string
		line, col  int
	}{
		{"a/y.go", "n < 1", 3, 31},
		{"a/y.go", "n < 1 || n > 9", 3, 35},
		{"a/y.go", "n > 9", 3, 40},
		{"a/z.go", "n > 1", 4, 11},
		{"b/b.go", "n > 1", 3, 31},
	}
	if len(got) != len(want) {
		t.Fatalf("got %d sites %q, want %d", len(got), keysOf(got), len(want))
	}
	for i, w := range want {
		g := got[i]
		if g.File != w.file || g.Expr != w.expr || g.Pos.Filename != w.file || g.Pos.Line != w.line || g.Pos.Column != w.col {
			t.Errorf("site %d = %s at %s, want %s %q at %s:%d:%d", i, g.Key, g.Pos, w.file, w.expr, w.file, w.line, w.col)
		}
	}
}

func TestShellDecisionsExemptsPlumbingAndCoreResults(t *testing.T) {
	runSiteCases(t, []siteCase{
		{
			"E1 an error compared with nil, on either side, but not another pointer",
			"func Run(err error, p *int) bool {\n\tif err != nil {\n\t\treturn true\n\t}\n\treturn nil == err || p != nil\n}\n",
			[]Key{branch("Run", "nil == err || p != nil"), branch("Run", "p != nil")},
		},
		{
			"E2 a core result compared with a core const or var, through fields, indexes, and *",
			"func Run(n int) bool {\n\td := core.Decide(n)\n\tif d.Kind == core.Drop {\n\t\treturn true\n\t}\n" +
				"\tif (*core.Latest()).Kind != core.Keep {\n\t\treturn true\n\t}\n\treturn core.Fallback == d.Items[0].Kind\n}\n",
			nil,
		},
		{
			"E2 not for a value decoded from input",
			"func Run(req core.Decision) bool { return req.Kind == core.Drop }\n",
			[]Key{branch("Run", "req.Kind == core.Drop")},
		},
		{
			"E2 not for a literal or two core results",
			"func Run(n int) bool {\n\ta, b := core.Decide(1), core.Decide(2)\n\treturn n == 10000 || a.Kind == b.Kind\n}\n",
			[]Key{branch("Run", "n == 10000"), branch("Run", "n == 10000 || a.Kind == b.Kind"), branch("Run", "a.Kind == b.Kind")},
		},
		{
			"E3 a core function or method call, even on a value from input",
			"func Run(n int, req core.Decision) {\n\tif core.Expired(n) {\n\t}\n\tif req.Final() {\n\t}\n}\n",
			nil,
		},
		{
			"E4 a bool field of a core result, negated or in parentheses",
			"func Run(n int) {\n\td := core.Decide(n)\n\tif d.Retry {\n\t}\n\tif !d.Items[0].Retry {\n\t}\n\tif (d.Retry) {\n\t}\n}\n",
			nil,
		},
		{
			"E5 comma-ok from a type assertion and a receive, even when assigned again by comma-ok",
			"func Run(x any, ch chan int) {\n\tif _, ok := x.(int); !ok {\n\t}\n" +
				"\t_, ok := <-ch\n\tif ok {\n\t}\n\t_, again := <-ch\n\t_, again = x.(string)\n\tif again {\n\t}\n}\n",
			nil,
		},
		{
			"E5 for a map only when the map derives from a core result",
			"var blocked = map[string]bool{}\n\nfunc Run(n int, allowed map[string]bool, c string) {\n\td := core.Decide(n)\n\tif _, ok := d.Tags[c]; ok {\n\t}\n" +
				"\ttags := d.Tags\n\tif _, ok := tags[c]; !ok {\n\t}\n\tif _, ok := blocked[c]; ok {\n\t}\n\tif _, ok := allowed[c]; ok {\n\t}\n}\n",
			[]Key{branch("Run", "ok"), branch("Run", "ok")},
		},
		{
			"E5 not for an ok assigned anything else",
			"func Run(ch chan int) {\n\t_, found := <-ch\n\tfound = len(ch) > 1\n\tif found {\n\t}\n}\n",
			[]Key{branch("Run", "len(ch) > 1"), branch("Run", "found")},
		},
		{
			"E5 not for the second result of a call",
			"func next() (int, bool) { return 0, false }\n\nfunc Run() {\n\t_, more := next()\n\tif more {\n\t}\n}\n",
			[]Key{branch("Run", "more")},
		},
		{
			"E6 the error classifiers of errors and os, but no other predicate on an error",
			"func IsNotExist(error) bool { return false }\n\nfunc shouldRefund(error) bool { return false }\n\n" +
				"func Run(err error) {\n\tvar pe *os.PathError\n\tif errors.Is(err, os.ErrNotExist) || errors.As(err, &pe) {\n\t}\n" +
				"\tif os.IsNotExist(err) || os.IsExist(err) || os.IsPermission(err) || os.IsTimeout(err) {\n\t}\n" +
				"\tif shouldRefund(err) {\n\t}\n\tif IsNotExist(err) {\n\t}\n}\n",
			[]Key{branch("Run", "shouldRefund(err)"), branch("Run", "IsNotExist(err)")},
		},
		{
			"E7 a logical operator only when both sides are exempt",
			"func Run(err error, n int) {\n\tif err != nil && core.Expired(n) {\n\t}\n\tif err != nil && n > 3 {\n\t}\n}\n",
			[]Key{branch("Run", "err != nil && n > 3"), branch("Run", "n > 3")},
		},
	})
}

func TestShellDecisionsTracesALocalToCoreResults(t *testing.T) {
	runSiteCases(t, []siteCase{
		{
			"a local from a tuple, a range, or a copy derives",
			"func Run(n int) error {\n\td, err := core.DecideErr(n)\n\tif err != nil {\n\t\treturn err\n\t}\n\tif d.Kind == core.Drop {\n\t\treturn nil\n\t}\n" +
				"\tfor _, item := range core.Plan(n) {\n\t\tif item.Retry {\n\t\t\treturn nil\n\t\t}\n\t}\n\te := d\n\tif e.Retry {\n\t\treturn nil\n\t}\n\treturn nil\n}\n",
			nil,
		},
		{
			"a range over a field of a core result derives, so its switch is dispatch and its bool exempt",
			"func Run(n int) {\n\tplan := core.Arrange(n)\n\tfor _, s := range plan.Steps {\n\t\tswitch s.Kind {\n\t\tcase core.Send:\n\t\t\tif n > 0 {\n\t\t\t}\n\t\t}\n" +
				"\t\tif s.Skip {\n\t\t}\n\t}\n}\n",
			[]Key{nesting("Run", "if n > 0"), branch("Run", "n > 0")},
		},
		{
			"a local copied from a field of a core result derives",
			"func Run(n int) {\n\tres := core.Resolve(n)\n\td := res.Decision\n\tif d.Retry {\n\t}\n}\n",
			nil,
		},
		{
			"a local assigned once from a parameter does not derive",
			"func Run(p core.Decision) {\n\td := p\n\tif d.Retry {\n\t}\n}\n",
			[]Key{branch("Run", "d.Retry")},
		},
		{
			"locals that only pass core results around derive",
			"func Run(n int) bool {\n\ta := core.Decide(n)\n\tb := a\n\ta = b\n\treturn a.Kind == core.Drop\n}\n",
			nil,
		},
		{
			"a local assigned anything else once does not derive",
			"func Run(n int) bool {\n\td := core.Decide(n)\n\td = core.Decision{}\n\treturn d.Kind == core.Drop\n}\n",
			[]Key{branch("Run", "d.Kind == core.Drop")},
		},
		{
			"a local declared without a value or updated in place does not derive",
			"func Run(n int) {\n\tvar d core.Decision\n\td = core.Decide(n)\n\tif d.Retry {\n\t}\n\tk := core.Decide(n).Kind\n\tk++\n\tif k == core.Drop {\n\t}\n}\n",
			[]Key{branch("Run", "d.Retry"), branch("Run", "k == core.Drop")},
		},
		{
			"a parameter or a package variable never derives, even assigned a core result",
			"var current = core.Decide(1)\n\nfunc apply(d core.Decision) {\n\td = core.Decide(2)\n\tcurrent = core.Decide(3)\n\tif d.Retry {\n\t}\n\tif current.Retry {\n\t}\n}\n",
			[]Key{branch("apply", "d.Retry"), branch("apply", "current.Retry")},
		},
		{
			"a local whose field, element, or pointee the shell overwrites does not derive",
			"func Run(n int, force bool, x core.Decision) {\n\ta := core.Decide(n)\n\ta.Retry = force\n\tif a.Retry {\n\t}\n" +
				"\tb := core.Decide(n)\n\tb.Items[0].Retry = force\n\tif b.Retry {\n\t}\n" +
				"\tc := core.Decide(n)\n\tc.Items[1] = x\n\tif c.Retry {\n\t}\n" +
				"\td := core.Decide(n)\n\td.Kind++\n\tif d.Retry {\n\t}\n" +
				"\te := core.Latest()\n\t*e = x\n\tif e.Retry {\n\t}\n}\n",
			[]Key{branch("Run", "a.Retry"), branch("Run", "b.Retry"), branch("Run", "c.Retry"), branch("Run", "d.Retry"), branch("Run", "e.Retry")},
		},
		{
			"a local whose field the shell sets to a core result still derives",
			"func Run(n int) {\n\td := core.Decide(n)\n\td.Items[0] = core.Decide(1)\n\td.Kind = core.Decide(2).Kind\n\tif d.Retry {\n\t}\n}\n",
			nil,
		},
		{
			"a local whose address the shell takes does not derive",
			"func Run(n int, force bool) {\n\td := core.Decide(n)\n\tp := &d\n\tp.Retry = force\n\tif d.Retry {\n\t}\n" +
				"\te := core.Decide(n)\n\tq := &e.Retry\n\t*q = force\n\tif e.Retry {\n\t}\n}\n",
			[]Key{branch("Run", "d.Retry"), branch("Run", "e.Retry")},
		},
		{
			"a type switch's variable does not derive, even when the shell writes a core result into it",
			"func Run(x any, n int) {\n\tswitch v := x.(type) {\n\tcase core.Decision:\n\t\tv.Kind = core.Decide(n).Kind\n\t\tif v.Retry {\n\t\t}\n" +
				"\tcase []core.Decision:\n\t\tv[0] = core.Decide(n)\n\t\tif v[0].Retry {\n\t\t}\n\t}\n}\n",
			[]Key{branch("Run", "v.Retry"), branch("Run", "v[0].Retry")},
		},
	})
}

func TestShellDecisionsSkipsADispatchSwitch(t *testing.T) {
	runSiteCases(t, []siteCase{
		{
			"a core result switched over core choices is dispatch",
			"func Run(n int) {\n\td := core.Decide(n)\n\tswitch d.Kind {\n\tcase core.Keep, core.Fallback:\n\tcase core.Drop:\n\tdefault:\n\t}\n}\n",
			nil,
		},
		{
			"one case value that is not a core choice makes it a decision",
			"func Run(n int) {\n\td := core.Decide(n)\n\tswitch d.Kind {\n\tcase core.Keep:\n\tcase 2:\n\t}\n}\n",
			[]Key{switchKey("Run", "switch d.Kind")},
		},
		{
			"a tag from input makes it a decision",
			"func Route(req core.Decision) {\n\tswitch req.Kind {\n\tcase core.Keep:\n\t}\n}\n",
			[]Key{switchKey("Route", "switch req.Kind")},
		},
	})
}

func nesting(decl, expr string) Key { return NewKey("app/app.go", decl, expr, KindNesting) }

func TestShellDecisionsCountsEachStatementFromTheSecondLevel(t *testing.T) {
	runSiteCases(t, []siteCase{
		{
			"an if at the first level is no nesting, inside a loop it is",
			"func Run(n int, xs []int) {\n\tif n > 0 {\n\t}\n\tfor _, x := range xs {\n\t\tif x > 0 {\n\t\t}\n\t}\n}\n",
			[]Key{branch("Run", "n > 0"), nesting("Run", "if x > 0"), branch("Run", "x > 0")},
		},
		{
			"an else if stays at its parent's level, an else block nests",
			"func Run(n int) {\n\tif n > 0 {\n\t} else if n > 1 {\n\t}\n\tfor range 3 {\n\t\tif n > 2 {\n\t\t} else if n > 3 {\n\t\t} else {\n\t\t\tif n > 4 {\n\t\t\t}\n\t\t}\n\t}\n}\n",
			[]Key{
				branch("Run", "n > 0"), branch("Run", "n > 1"),
				nesting("Run", "if n > 2"), branch("Run", "n > 2"),
				nesting("Run", "if n > 3"), branch("Run", "n > 3"),
				nesting("Run", "if n > 4"), branch("Run", "n > 4"),
			},
		},
		{
			"an if with an exempt condition is no level",
			"func Run(n int, xs []int) {\n\tif core.Expired(n) {\n\t\tfor range xs {\n\t\t}\n\t}\n\tfor range xs {\n\t\tif core.Expired(n) {\n\t\t}\n\t}\n}\n",
			nil,
		},
		{
			"a dispatch switch is no level, a counted or tagless switch is",
			"func Run(n int) {\n\td := core.Decide(n)\n\tswitch d.Kind {\n\tcase core.Keep:\n\t\tif n > 0 {\n\t\t}\n\t}\n" +
				"\tswitch n {\n\tcase 1:\n\t\tif n > 1 {\n\t\t}\n\t}\n\tfor range 3 {\n\t\tswitch {\n\t\tcase n > 2:\n\t\t}\n\t}\n}\n",
			[]Key{
				branch("Run", "n > 0"),
				switchKey("Run", "switch n"), nesting("Run", "if n > 1"), branch("Run", "n > 1"),
				nesting("Run", "switch"), branch("Run", "n > 2"),
			},
		},
		{
			"a select and a type switch are no levels",
			"func Run(x any, ch chan int) {\n\tselect {\n\tcase <-ch:\n\t\tif x == nil {\n\t\t}\n\t}\n\tswitch v := x.(type) {\n\tcase int:\n\t\tif v > 0 {\n\t\t}\n\t}\n}\n",
			[]Key{branch("Run", "x == nil"), branch("Run", "v > 0")},
		},
		{
			"loops are levels and a func literal starts again at level 0",
			"func Run(n int, xs []int) {\n\tfor range xs {\n\t\tfor {\n\t\t\tfor i := 0; i < n; i++ {\n\t\t\t\tgo func() {\n\t\t\t\t\tif n > 0 {\n\t\t\t\t\t}\n\t\t\t\t}()\n\t\t\t}\n\t\t}\n\t}\n}\n",
			[]Key{nesting("Run", "for"), nesting("Run", "for i < n"), branch("Run", "i < n"), branch("Run", "n > 0")},
		},
		{
			"a range at the second level and a func literal in a package variable",
			"var handler = func(xs []int) {\n\tfor range xs {\n\t\tfor range xs {\n\t\t}\n\t}\n}\n",
			[]Key{nesting("handler", "range xs")},
		},
	})
}

func TestCoreDecisionCountCountsWithoutExemptions(t *testing.T) {
	for _, c := range []struct {
		name  string
		files map[string]string
		want  int
	}{
		{
			"a core whose only decision is a switch over a status",
			map[string]string{"core/a.go": "package core\n\ntype Status int\n\nconst (\n\tPending Status = iota\n\tDone\n)\n\n" +
				"type Action int\n\nconst (\n\tRetry Action = iota\n\tDrop\n)\n\n" +
				"func Next(status Status) Action {\n\tswitch status {\n\tcase Pending:\n\t\treturn Retry\n\tdefault:\n\t\treturn Drop\n\t}\n}\n"},
			1,
		},
		{
			"a core with no decision",
			map[string]string{"core/a.go": "package core\n\nfunc Add(a, b int) int { return a + b }\n"},
			0,
		},
		{
			"every kind of site in two files, plumbing included, nesting excluded",
			map[string]string{
				"core/a.go": "package core\n\nimport \"time\"\n\n" +
					"func F(err error, ok bool, a, b time.Time, xs []int) int {\n\tn := 0\n\tif err != nil {\n\t\tn++\n\t}\n\tif ok {\n\t\tn++\n\t}\n" +
					"\tif a.Before(b) || a.After(b) {\n\t\tn++\n\t}\n\tfor _, x := range xs {\n\t\tif x > 0 {\n\t\t\tn++\n\t\t}\n\t}\n" +
					"\tswitch {\n\tcase ok:\n\t\tn++\n\t}\n\treturn n\n}\n",
				"core/b.go": "package core\n\nfunc G(m map[string]int) bool {\n\tif _, found := m[\"a\"]; found {\n\t\treturn true\n\t}\n\treturn false\n}\n",
			},
			8,
		},
	} {
		t.Run(c.name, func(t *testing.T) {
			// given a core package
			_, pkgs := loaded(t, src{corePath, c.files})

			// when its decisions are counted
			got := CoreDecisionCount(pkgs)

			// then every site counts
			if got != c.want {
				t.Errorf("CoreDecisionCount = %d, want %d", got, c.want)
			}
		})
	}
}

func TestCoreDecisionCountSumsThePackages(t *testing.T) {
	// given two core packages with one comparison each
	_, pkgs := loaded(t,
		src{"example.com/m/a", map[string]string{"a/a.go": "package a\n\nfunc A(n int) bool { return n > 0 }\n"}},
		src{"example.com/m/b", map[string]string{"b/b.go": "package b\n\nfunc B(n int) bool { return n < 0 }\n"}},
	)

	// when their decisions are counted
	got := CoreDecisionCount(pkgs)

	// then both count
	if got != 2 {
		t.Errorf("CoreDecisionCount = %d, want 2", got)
	}
}

func TestShellCallsCoreSeesFunctionAndMethodCallsOnly(t *testing.T) {
	for _, c := range []struct {
		name, body string
		want       bool
	}{
		{"a core function", "func Run() { _ = core.Decide(1) }\n", true},
		{"a core method on a value from input", "func Run(d core.Decision) bool { return d.Final() }\n", true},
		{"a generic core function", "func Run() { _ = core.First[int]([]int{1}) }\n", true},
		{
			"a conversion, consts, a var, and the standard library",
			"func Run(n int) core.Kind {\n\tif core.Kind(n) == core.Drop {\n\t\treturn core.Keep\n\t}\n\t_ = strings.ToUpper(\"a\")\n\treturn core.Fallback\n}\n",
			false,
		},
	} {
		t.Run(c.name, func(t *testing.T) {
			// given a shell package
			_, shell := shellPackage(t, c.body)

			// when it is checked for calls into the core
			got := ShellCallsCore(shell, coreBoundary())

			// then only a function or method call counts
			if got != c.want {
				t.Errorf("ShellCallsCore = %v, want %v", got, c.want)
			}
		})
	}
}

func TestShellDecisionsCountsAChainOrTaglessSwitchAsALevelWhenOneConditionCounts(t *testing.T) {
	runSiteCases(t, []siteCase{
		{
			"an if chain with one counted condition is a level for every body in it",
			"type item struct{ N, M int }\n\nfunc Run(err error, x item) {\n\tif err != nil {\n\t} else if x.N > 5 {\n\t\tif x.M > 3 {\n\t\t}\n\t}\n" +
				"\tif err != nil {\n\t\tif x.M > 4 {\n\t\t}\n\t} else if x.N > 6 {\n\t}\n}\n",
			[]Key{
				branch("Run", "x.N > 5"), nesting("Run", "if x.M > 3"), branch("Run", "x.M > 3"),
				nesting("Run", "if x.M > 4"), branch("Run", "x.M > 4"), branch("Run", "x.N > 6"),
			},
		},
		{
			"an if chain whose conditions are all exempt is no level",
			"func Run(err error, n int) {\n\tif err != nil {\n\t\tif n > 3 {\n\t\t}\n\t} else if core.Expired(n) {\n\t}\n}\n",
			[]Key{branch("Run", "n > 3")},
		},
		{
			"in a counted chain only an if whose own condition counts is a site",
			"func Run(err error, n int) {\n\tfor range 3 {\n\t\tif err != nil {\n\t\t} else if n > 5 {\n\t\t}\n\t}\n}\n",
			[]Key{nesting("Run", "if n > 5"), branch("Run", "n > 5")},
		},
		{
			"a tagless switch whose cases are all exempt is no level",
			"func Run(err error, n int) {\n\tfor range 3 {\n\t\tswitch {\n\t\tcase errors.Is(err, os.ErrNotExist), core.Expired(n):\n\t\t\tif n > 0 {\n\t\t\t}\n\t\t}\n\t}\n}\n",
			[]Key{nesting("Run", "if n > 0"), branch("Run", "n > 0")},
		},
	})
}

func TestFileIOPingpong(t *testing.T) {
	const body = `
func run(flag bool) {
	os.ReadFile("a")
	core.Plan(1)
	os.WriteFile("b", nil, 0)
	core.Decide(2)
	core.Decide(3)
}
func split(flag bool) {
	if flag { os.ReadFile("a"); core.Plan(1) } else { os.ReadFile("b"); core.Decide(2) }
}
func delayed() {
	os.ReadFile("a")
	defer core.Plan(1)
	os.ReadFile("b")
	core.Decide(2)
}
func pure() {
	os.ReadFile("a")
	core.Plan(1)
	os.IsNotExist(nil)
	core.Decide(2)
}
`
	want := NewKey("app/app.go", "run", "core.Decide(2)", "pingpong")
	var got []Key
	for _, s := range shellSites(t, body) {
		if s.Kind == "pingpong" {
			got = append(got, s.Key)
		}
	}
	if !slices.Equal(got, []Key{want}) {
		t.Fatalf("pingpong sites = %v, want %v", got, want)
	}
	if _, err := ParseDecisions([]byte(want.String() + "\tsecond read depends on first result")); err != nil {
		t.Fatal(err)
	}
}

func TestPingpongSkipsUnevaluatedCalls(t *testing.T) {
	fset, pkgs := loaded(t,
		src{corePath, map[string]string{"core/core.go": coreFixture}},
		src{"example.com/m/app", map[string]string{"app/app.go": `package app
import ("unsafe"; "os"; "example.com/m/core")
func run() {
	os.ReadFile("a")
	_ = unsafe.Sizeof(core.Decide(1))
	os.ReadFile("b")
	core.Decide(2)
}`}})
	for _, site := range ShellDecisions(fset, pkgs[1:], coreBoundary()) {
		if site.Kind == KindPingpong {
			t.Fatal(site)
		}
	}
}

func TestPingpongCallOrder(t *testing.T) {
	for _, op := range []string{"&&", "||"} {
		body := `func guarded(flag bool) {
			os.ReadFile("a")
			_ = flag ` + op + ` core.Expired(1)
			os.ReadFile("b")
			core.Decide(2)
		}`
		for _, site := range shellSites(t, body) {
			if site.Kind == KindPingpong {
				t.Fatalf("%s: %v", op, site)
			}
		}
	}
	const body = `func size(data []byte, err error) int { return len(data) }
	func nested() {
		core.Decide(size(os.ReadFile("a")))
		core.Decide(size(os.ReadFile("b")))
	}`
	sites := shellSites(t, body)
	want := NewKey("app/app.go", "nested", `core.Decide(size(os.ReadFile("b")))`, KindPingpong)
	if !slices.Contains(keysOf(sites), want) {
		t.Fatalf("missing %v in %v", want, sites)
	}
}

func TestInjectedFileIOInCorePlannedRange(t *testing.T) {
	const body = `
type reader func(string) ([]byte, error)
func run() { scan(os.ReadFile) }
func scan(read reader) {
	data, err := read("index")
	if err != nil { return }
	for _, path := range core.Plan(len(data)) {
		if _, err := read(string(rune(path.Kind))); err == nil { _ = path }
	}
	if limit := core.Decide(2); limit.Retry { return }
}
func fake(read reader) {
	read("a"); core.Plan(1); read("b"); core.Decide(2)
}
func rebound(read reader) {
	read = os.ReadFile
	read = func(string) ([]byte, error) { return nil, nil }
	read("a"); core.Plan(1); read("b"); core.Decide(2)
}
func callRebound() { rebound(os.ReadFile) }
func mixed(read reader) {
	read("a"); core.Plan(1); read("b"); core.Decide(2)
}
func useMixed(other reader) { mixed(other); mixed(os.ReadFile) }
`
	var got []Key
	for _, site := range shellSites(t, body) {
		if site.Kind == KindPingpong {
			got = append(got, site.Key)
		}
	}
	want := NewKey("app/app.go", "scan", "core.Decide(2)", KindPingpong)
	if !slices.Equal(got, []Key{want}) {
		t.Fatalf("got %v, want %v", got, want)
	}
}

func TestPingpongStopsAtUnresolvedControlAndMethodArguments(t *testing.T) {
	const body = `
type loader struct{}
func (loader) scan(read func(string) ([]byte, error)) {
	read("a"); core.Plan(1); read("b"); core.Decide(2)
}
func run(flag bool) {
	loader{}.scan(os.ReadFile)
	os.ReadFile("a"); core.Plan(1)
	if flag { return } else { return }
	os.ReadFile("b"); core.Decide(2)
}
func constant() {
	os.ReadFile("a"); core.Plan(1)
	if true { return }
	os.ReadFile("b"); core.Decide(2)
}
`
	for _, site := range shellSites(t, body) {
		if site.Kind == KindPingpong {
			t.Fatal(site)
		}
	}
}

func TestPingpongResumesAtGotoTarget(t *testing.T) {
	const body = `func run(flag bool) {
		if flag { goto ready }
		return
	ready:
		os.ReadFile("a"); core.Plan(1); os.ReadFile("b"); core.Decide(2)
	}`
	want := NewKey("app/app.go", "run", "core.Decide(2)", KindPingpong)
	if sites := shellSites(t, body); !slices.Contains(keysOf(sites), want) {
		t.Fatalf("missing %v in %v", want, sites)
	}
}

func pingpongKeys(sites []Site) []Key {
	var out []Key
	for _, s := range sites {
		if s.Kind == KindPingpong {
			out = append(out, s.Key)
		}
	}
	return out
}

func TestPingpongFollowsEachPathThroughNestedStatements(t *testing.T) {
	const body = `func mayStart(flag bool) bool {
	data, _ := os.ReadFile("a")
	if ok := core.Expired(len(data)); !ok {
		return false
	}
	if flag {
		rec, _ := os.ReadFile("b")
		if ok := core.Expired(len(rec)); !ok {
			return false
		}
	}
	return true
}
func through(flag bool) {
	os.ReadFile("a")
	core.Decide(1)
	if flag {
		os.ReadFile("b")
	}
	core.Decide(2)
}
func mix(flag bool) {
	if flag {
		os.ReadFile("a")
		core.Decide(12)
	} else {
		os.ReadFile("b")
	}
	core.Decide(13)
}
func early(flag bool) {
	os.ReadFile("a")
	core.Decide(14)
	if flag {
		os.ReadFile("b")
		return
	}
	core.Decide(15)
}
func panics(flag bool) {
	os.ReadFile("a")
	core.Decide(19)
	if flag {
		os.ReadFile("b")
		panic("stop")
	}
	core.Decide(20)
}
func first() {
	core.Plan(21)
	os.ReadFile("a")
	core.Decide(22)
	os.ReadFile("b")
	core.Decide(23)
}
func never() {
	os.ReadFile("a")
	core.Decide(24)
	if false {
		return
	}
	os.ReadFile("b")
	core.Decide(25)
}
func size(data []byte, err error) int { return len(data) }
func cgroup() int {
	self, _ := os.ReadFile("self")
	files := map[int][]byte{}
	for _, d := range core.Plan(len(self)) {
		if b, err := os.ReadFile("x"); err == nil {
			files[int(d.Kind)] = b
		}
	}
	return int(core.Decide(len(files)).Kind)
}
func breakLoop() {
	os.ReadFile("a")
	core.Decide(3)
	for {
		os.ReadFile("b")
		break
	}
	core.Decide(4)
}
func twice() {
	os.ReadFile("a")
	for range 2 {
		os.ReadFile("b")
		core.Decide(5)
	}
}
func cond() {
	os.ReadFile("a")
	core.Decide(6)
	for size(os.ReadFile("p")) > 0 {
	}
	core.Decide(7)
}
func caseExpr() {
	os.ReadFile("a")
	core.Decide(8)
	switch {
	case size(os.ReadFile("p")) > 0:
		core.Decide(9)
	}
}
func labeled() {
	os.ReadFile("a")
	core.Decide(10)
outer:
	for {
		for {
			os.ReadFile("b")
			break outer
		}
	}
	core.Decide(11)
}
func once() {
	os.ReadFile("a")
	for range 1 {
		os.ReadFile("b")
		core.Decide(16)
	}
}
func waits(ch chan int) {
	os.ReadFile("a")
	core.Decide(17)
	select {
	case <-ch:
		return
	}
	os.ReadFile("b")
	core.Decide(18)
}
func resume(flag bool) {
	os.ReadFile("a")
	for flag {
		core.Decide(26)
		if flag {
			os.ReadFile("b")
			continue
		}
		return
	}
}
func retry() {
	os.ReadFile("a")
	core.Decide(27)
	os.ReadFile("b")
	for {
		if core.Expired(28) {
			break
		}
	}
	core.Decide(29)
}
func zero() {
	os.ReadFile("a")
	core.Decide(30)
	for range 0 {
		os.ReadFile("b")
	}
	core.Decide(31)
}
func inSwitch(n int) {
	os.ReadFile("a")
	core.Decide(32)
	for {
		switch n {
		case 1:
			os.ReadFile("b")
			break
		}
		return
	}
	core.Decide(33)
}
func fallback(n int) {
	os.ReadFile("a")
	core.Decide(34)
	switch n {
	case 1:
		return
	default:
		os.ReadFile("b")
		core.Decide(35)
	}
}
func kinds(v any) {
	os.ReadFile("a")
	core.Decide(36)
	switch v.(type) {
	case int:
		return
	}
	os.ReadFile("b")
	core.Decide(37)
}
func selected(ch chan bool) {
	os.ReadFile("a")
	core.Decide(38)
	select {
	case ch <- os.WriteFile("b", nil, 0o600) == nil:
	default:
		core.Decide(39)
	}
}
func anyCase(flag bool) {
	os.ReadFile("a")
	core.Decide(40)
	os.ReadFile("b")
	switch {
	case flag, core.Expired(41):
		core.Decide(42)
	}
}
func rangeOnce() {
	var a [1]int
	os.ReadFile("a")
	core.Decide(43)
	os.ReadFile("b")
	for a[core.Decide(44).Kind] = range 1 {
	}
}
func rangeEach(n int) {
	var a [1]int
	os.ReadFile("a")
	core.Decide(45)
	os.ReadFile("b")
	for a[core.Decide(46).Kind] = range n {
	}
}
func received(ch chan bool, m map[core.Kind]bool) {
	os.ReadFile("a")
	core.Decide(47)
	os.ReadFile("b")
	select {
	case m[core.Decide(48).Kind] = <-ch:
	}
}
func constCase() {
	os.ReadFile("a")
	core.Decide(49)
	os.ReadFile("b")
	switch {
	case true, core.Expired(50):
	}
}
func neverCase() {
	os.ReadFile("a")
	core.Decide(51)
	switch {
	case false:
		os.ReadFile("b")
	}
	core.Decide(52)
	os.ReadFile("c")
	switch {
	case false:
	}
	core.Decide(53)
}
func alwaysCase() {
	os.ReadFile("a")
	core.Decide(54)
	switch {
	case true:
	default:
		os.ReadFile("b")
	}
	core.Decide(55)
}
func tagged(flag bool) {
	os.ReadFile("a")
	core.Decide(56)
	switch flag {
	case false:
		os.ReadFile("b")
	}
	core.Decide(57)
}
func oneRune() {
	os.ReadFile("a")
	core.Decide(60)
	for range "é" {
		core.Decide(61)
		os.ReadFile("b")
	}
}
func deferIndex(actions map[core.Kind]func()) {
	os.ReadFile("a")
	core.Decide(62)
	os.ReadFile("b")
	defer actions[core.Decide(63).Kind]()
}
func array() {
	var a [1]int
	os.ReadFile("a")
	core.Decide(64)
	for range a {
		core.Decide(65)
		os.ReadFile("b")
	}
}
func noArray() {
	var a [0]int
	os.ReadFile("a")
	core.Decide(66)
	for range a {
		os.ReadFile("b")
	}
	core.Decide(67)
}
func forTrue() {
	os.ReadFile("a")
	core.Decide(68)
	for true {
		os.ReadFile("b")
		break
	}
	core.Decide(69)
}
`
	pp := func(decl, expr string) Key { return NewKey("app/app.go", decl, expr, KindPingpong) }
	want := []Key{
		pp("mayStart", "core.Expired(len(rec))"),
		pp("through", "core.Decide(2)"),
		pp("first", "core.Decide(23)"),
		pp("never", "core.Decide(25)"),
		pp("cgroup", "core.Decide(len(files))"),
		pp("breakLoop", "core.Decide(4)"),
		pp("twice", "core.Decide(5)"),
		pp("cond", "core.Decide(7)"),
		pp("caseExpr", "core.Decide(9)"),
		pp("labeled", "core.Decide(11)"),
		pp("resume", "core.Decide(26)"),
		pp("retry", "core.Expired(28)"),
		pp("fallback", "core.Decide(35)"),
		pp("kinds", "core.Decide(37)"),
		pp("selected", "core.Decide(39)"),
		pp("anyCase", "core.Expired(41)"),
		pp("anyCase", "core.Decide(42)"),
		pp("rangeOnce", "core.Decide(44)"),
		pp("rangeEach", "core.Decide(46)"),
		pp("received", "core.Decide(48)"),
		pp("neverCase", "core.Decide(53)"),
		pp("tagged", "core.Decide(57)"),
		pp("deferIndex", "core.Decide(63)"),
		pp("forTrue", "core.Decide(69)"),
	}
	if got := pingpongKeys(shellSites(t, body)); !slices.Equal(got, want) {
		t.Fatalf("pingpong sites:\n got %v\nwant %v", got, want)
	}
}
