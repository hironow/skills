package core

import (
	"go/token"
	"slices"
	"testing"
)

// rules checks one core file, body after its package clause, and returns the
// rule of each violation in source order.
func rules(t *testing.T, body string, allowImports ...string) []string {
	t.Helper()
	fset, pkgs := loaded(t, src{corePath, map[string]string{"core/c.go": "package core\n\n" + body}})
	var out []string
	for _, v := range PurityViolations(fset, pkgs, allowImports) {
		out = append(out, v.Rule)
	}
	return out
}

type purityCase struct {
	name, body string
	want       []string
}

func checkCases(t *testing.T, cases []purityCase, allowImports ...string) {
	t.Helper()
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			// when the core file is checked
			got := rules(t, c.body, allowImports...)

			// then exactly the wanted rules are broken
			if !slices.Equal(got, c.want) {
				t.Errorf("rules = %q, want %q", got, c.want)
			}
		})
	}
}

func TestPurityAllowsOnlyPureStandardLibraryImports(t *testing.T) {
	// given core files that import one package each
	cases := []purityCase{
		{"strings", `import "strings"` + "\n\nfunc F() string { return strings.ToUpper(\"x\") }\n", nil},
		{"time", `import "time"` + "\n\nconst D = time.Second\n", nil},
		{"unique", `import _ "unique"` + "\n", nil},
	}
	for _, path := range []string{"os", "io", "context", "log", "sync", "reflect", "math/rand", "hash/maphash", "go/ast"} {
		cases = append(cases, purityCase{path, "import _ \"" + path + "\"\n", []string{RuleImport}})
	}
	checkCases(t, cases)
}

func TestPurityNamesTheRefusedImport(t *testing.T) {
	// given a core file that imports os
	fset, pkgs := loaded(t, src{corePath, map[string]string{"core/c.go": "package core\n\nimport _ \"os\"\n"}})

	// when it is checked
	got := PurityViolations(fset, pkgs, nil)

	// then the one violation names the import and where it is
	want := []Violation{{
		Pos:    token.Position{Filename: "core/c.go", Offset: 23, Line: 3, Column: 10},
		Rule:   RuleImport,
		Detail: `"os" is not pure standard library, a core package, or an -allow-import path`,
	}}
	if !slices.Equal(got, want) {
		t.Errorf("got %+v\nwant %+v", got, want)
	}
}

func TestPurityAllowsAnImportOfAnotherCorePackage(t *testing.T) {
	// given two core packages, the second importing the first
	fset, pkgs := loaded(t,
		src{"example.com/m/rules", map[string]string{"rules/r.go": "package rules\n\nconst Max = 3\n"}},
		src{corePath, map[string]string{"core/c.go": "package core\n\nimport \"example.com/m/rules\"\n\nconst M = rules.Max\n"}},
	)

	// when both are checked as core
	got := PurityViolations(fset, pkgs, nil)

	// then the import between them is allowed
	if len(got) != 0 {
		t.Errorf("got %+v, want none", got)
	}
}

func TestPurityLetsAnAllowImportPathThrough(t *testing.T) {
	// given a core package importing a package that is not core
	fset, pkgs := loaded(t,
		src{"example.com/pure", map[string]string{"pure/p.go": "package pure\n\nconst N = 1\n"}},
		src{corePath, map[string]string{"core/c.go": "package core\n\nimport \"example.com/pure\"\n\nconst M = pure.N\n"}},
	)
	core := pkgs[1:]

	// when it is checked with and without -allow-import of that path
	allowed := PurityViolations(fset, core, []string{"example.com/pure"})
	refused := PurityViolations(fset, core, []string{"example.com/other"})

	// then only the allowed check lets it through
	if len(allowed) != 0 {
		t.Errorf("allowed: got %+v, want none", allowed)
	}
	if len(refused) != 1 || refused[0].Rule != RuleImport {
		t.Errorf("refused: got %+v, want one import violation", refused)
	}
}

func TestPurityRefusesABannedSymbolEvenFromAnAllowedPackage(t *testing.T) {
	// given core files that use one symbol each
	checkCases(t, []purityCase{
		{"time.Now", "import \"time\"\n\nfunc F() time.Time { return time.Now() }\n", []string{RuleSymbol}},
		{"time.Now through an alias", "import clock \"time\"\n\nfunc F() clock.Time { return clock.Now() }\n", []string{RuleSymbol}},
		{"time.Now through a dot import", "import . \"time\"\n\nfunc F() Time { return Now() }\n", []string{RuleSymbol}},
		{"time.Now as a value", "import \"time\"\n\nfunc F() func() time.Time { return time.Now }\n", []string{RuleSymbol}},
		{"time.Local", "import \"time\"\n\nfunc F(t time.Time) time.Time { return t.In(time.Local) }\n", []string{RuleSymbol}},
		{"Time.Local", "import \"time\"\n\nfunc F(t time.Time) time.Time { return t.Local() }\n", []string{RuleSymbol}},
		{"Timer.Reset", "import \"time\"\n\nfunc F(t *time.Timer) { t.Reset(time.Second) }\n", []string{RuleSymbol}},
		{"Ticker.Stop", "import \"time\"\n\nfunc F(t *time.Ticker) { t.Stop() }\n", []string{RuleSymbol}},
		{"Timer.Stop as a method value", "import \"time\"\n\nfunc F(t *time.Timer) { f := t.Stop; _ = f }\n", []string{RuleSymbol}},
		{"fmt.Println", "import \"fmt\"\n\nfunc F() { fmt.Println(1) }\n", []string{RuleSymbol}},
		{"builtin println", "func F() { println(1) }\n", []string{RuleSymbol}},
		{"builtin print", "func F() { print(1) }\n", []string{RuleSymbol}},
		{"a local func named println", "func println(int) {}\n\nfunc F() { println(1) }\n", nil},
		{"pure time and fmt", "import (\n\t\"fmt\"\n\t\"time\"\n)\n\nfunc F(t time.Time) string { return fmt.Sprintf(\"%v\", t.Add(time.Second).UTC()) }\n", nil},
	})
}

func TestPurityRefusesEveryPackageLevelNameOfAStatefulPackage(t *testing.T) {
	// given core files that import a stateful package by -allow-import and use it
	checkCases(t, []purityCase{
		{"os", "import \"os\"\n\nfunc F() string { return os.Getenv(\"X\") }\n", []string{RuleSymbol}},
		{"sync", "import \"sync\"\n\ntype T struct{ mu sync.Mutex }\n", []string{RuleSymbol}},
		{"sync/atomic", "import \"sync/atomic\"\n\ntype T struct{ n atomic.Int64 }\n", []string{RuleSymbol}},
		{"unsafe", "import \"unsafe\"\n\nconst N = unsafe.Sizeof(0)\n", []string{RuleSymbol}},
		{"math/rand func", "import \"math/rand\"\n\nfunc F() int { return rand.Int() }\n", []string{RuleSymbol}},
		{"math/rand/v2 func", "import \"math/rand/v2\"\n\nfunc F() int { return rand.Int() }\n", []string{RuleSymbol}},
		{"math/rand New and a seeded source", "import \"math/rand/v2\"\n\nfunc F(seed uint64) int { return rand.New(rand.NewPCG(seed, seed)).Int() }\n", nil},
	}, "os", "sync", "sync/atomic", "unsafe", "math/rand", "math/rand/v2")
}

func TestPurityRefusesConcurrency(t *testing.T) {
	// given core files with one concurrency construct each
	checkCases(t, []purityCase{
		{"go statement", "func F() { go func() {}() }\n", []string{RuleConcurrency}},
		{"select statement", "func F() { select {} }\n", []string{RuleConcurrency}},
		{"channel type", "type C chan int\n", []string{RuleConcurrency}},
		{"send", "type C chan int\n\nfunc F(c C) { c <- 1 }\n", []string{RuleConcurrency, RuleConcurrency}},
		{"receive", "type C chan int\n\nfunc F(c C) int { return <-c }\n", []string{RuleConcurrency, RuleConcurrency}},
		{"range over a channel", "type C chan int\n\nfunc F(c C) {\n\tfor range c {\n\t}\n}\n", []string{RuleConcurrency, RuleConcurrency}},
		{"range over a slice", "func F(xs []int) {\n\tfor range xs {\n\t}\n}\n", nil},
	})
}

func TestPurityRefusesAPackageLevelVarThatHoldsState(t *testing.T) {
	// given core files with one package-level var each
	checkCases(t, []purityCase{
		{"a counter", "var count int\n", []string{RulePackageVar}},
		{"a table", "var table = map[string]int{\"a\": 1}\n", []string{RulePackageVar}},
		{"two names, each refused", "var a, b int\n", []string{RulePackageVar, RulePackageVar}},
		{"a var inside a func", "func F() int { var n int; return n }\n", nil},
		{"a blank var with a call", "func register() int { return 1 }\n\nvar _ = register()\n", []string{RulePackageVar}},
		{"a blank var with a builtin call", "var _ = len(\"x\")\n", []string{RulePackageVar}},
		{"a blank var with a call inside", "func register() int { return 1 }\n\nvar _ = 1 + register()\n", []string{RulePackageVar}},
		{"a blank interface check by conversion", "import \"fmt\"\n\ntype T struct{}\n\nfunc (*T) String() string { return \"\" }\n\nvar _ fmt.Stringer = (*T)(nil)\n", nil},
		{"a blank var with no value", "var _ int\n", nil},
		{"a sentinel from errors.New", "import \"errors\"\n\nvar ErrBase = errors.New(\"base\")\n", nil},
		{"a sentinel from fmt.Errorf wrapping another", "import (\n\t\"errors\"\n\t\"fmt\"\n)\n\nvar (\n\tErrBase = errors.New(\"base\")\n\tErrX    = fmt.Errorf(\"x: %w\", ErrBase)\n)\n", nil},
		{"a sentinel with a conversion in its argument", "import \"errors\"\n\nvar ErrBase = errors.New(string(\"base\"))\n", nil},
		{"a sentinel whose argument calls", "import \"errors\"\n\nfunc register() string { return \"\" }\n\nvar ErrBase = errors.New(register())\n", []string{RulePackageVar}},
		{"an error var from another call", "func mk() error { return nil }\n\nvar ErrBase = mk()\n", []string{RulePackageVar}},
		{"an error var with no value", "var ErrBase error\n", []string{RulePackageVar}},
		{"a var of another type set by errors.New", "import \"errors\"\n\nvar ErrBase any = errors.New(\"base\")\n", []string{RulePackageVar}},
		{"two error vars from one call", "func pair() (error, error) { return nil, nil }\n\nvar ErrA, ErrB = pair()\n", []string{RulePackageVar, RulePackageVar}},
		{"an error var set by a conversion", "var ErrBase error = error(nil)\n", []string{RulePackageVar}},
	})
}

func TestPurityRefusesInit(t *testing.T) {
	// given core files with an init func, or a method named init
	checkCases(t, []purityCase{
		{"init", "func init() {}\n", []string{RuleInit}},
		{"a method named init", "type T struct{}\n\nfunc (T) init() {}\n", nil},
	})
}

func TestPurityRefusesAFuncOrInterfaceSmuggledIntoTheCore(t *testing.T) {
	// given core files that take one kind of input each
	checkCases(t, []purityCase{
		{"func param", "func Run(f func()) { f() }\n", []string{RuleInput}},
		{"named func type param", "type Op func()\n\nfunc Run(o Op) { o() }\n", []string{RuleInput}},
		{"func type receiver", "type Op func()\n\nfunc (o Op) Run() { o() }\n", []string{RuleInput}},
		{"variadic func param", "func Run(fs ...func()) {}\n", []string{RuleInput}},
		{"variadic int param", "func Sum(ns ...int) int { return len(ns) }\n", nil},
		{"interface param", "type Clock interface{ Now() int }\n\nfunc Run(c Clock) int { return c.Now() }\n", []string{RuleInput}},
		{"error and fmt.Stringer params", "import \"fmt\"\n\nfunc Run(err error, s fmt.Stringer) string { return err.Error() + s.String() }\n", nil},
		{"any param", "func Run(x any) {}\n", nil},
		{"one method shaped like String but named otherwise", "type Namer interface{ Name() string }\n\nfunc Run(n Namer) {}\n", []string{RuleInput}},
		{"String that takes a parameter", "type Labeler interface{ String(int) string }\n\nfunc Run(l Labeler) {}\n", []string{RuleInput}},
		{"sealed interface param", "type Event interface{ isEvent() }\n\nfunc Run(e Event) {}\n", nil},
		{"interface with an exported and an unexported method", "type Event interface {\n\tisEvent()\n\tName() string\n}\n\nfunc Run(e Event) {}\n", []string{RuleInput}},
		{"unexported func with a func param", "func run(f func()) { f() }\n", nil},
		{"exported method with a func param", "type T struct{}\n\nfunc (T) Run(f func()) { f() }\n", []string{RuleInput}},
		{"type param ~func", "func Run[F ~func()](f F) { f() }\n", []string{RuleInput}},
		{"type param through a named constraint", "type Thunk interface{ ~func() | ~func() int }\n\nfunc Run[F Thunk](f F) {}\n", []string{RuleInput}},
		{"type param through a nested named constraint", "type Thunk interface{ ~func() }\n\ntype Either interface{ Thunk | int }\n\nfunc Run[F Either](f F) {}\n", []string{RuleInput}},
		{"type param with a method constraint", "type Doer interface{ Do() }\n\nfunc Run[D Doer](d D) { d.Do() }\n", []string{RuleInput}},
		{"type param with an allowed constraint", "import \"fmt\"\n\nfunc Run[T fmt.Stringer, N ~int | ~int64, K comparable](t T, n N, k K) {}\n", nil},
		{"receiver type param of a generic type", "type Box[F ~func()] struct{ f F }\n\nfunc (b Box[F]) Run() { b.f() }\n", []string{RuleInput}},
		{"exported func field", "type Opts struct{ OnDone func() }\n", []string{RuleInput}},
		{"exported interface field", "type Clock interface{ Now() int }\n\ntype Opts struct{ Clock Clock }\n", []string{RuleInput}},
		{"exported embedded interface field", "type Clock interface{ Now() int }\n\ntype Opts struct{ Clock }\n", []string{RuleInput}},
		{"exported field of a func type parameter", "type Box[F ~func()] struct{ Fn F }\n", []string{RuleInput}},
		{"exported error field and unexported func field", "type Opts struct {\n\tErr error\n\tdone func()\n}\n", nil},
		{"type assertion to a func", "func Run(x any) { x.(func())() }\n", []string{RuleInput}},
		{"type assertion to an interface", "type Clock interface{ Now() int }\n\nfunc run(x any) int { return x.(Clock).Now() }\n", []string{RuleInput}},
		{"type assertion to a concrete type", "func Run(x any) int { return x.(int) }\n", nil},
		{"type switch case", "type Clock interface{ Now() int }\n\nfunc run(x any) int {\n\tswitch x := x.(type) {\n\tcase nil, int:\n\t\treturn 0\n\tcase func() int:\n\t\treturn x()\n\tcase Clock:\n\t\treturn x.Now()\n\t}\n\treturn 0\n}\n", []string{RuleInput, RuleInput}},
	})
}

func TestPurityReportsViolationsSortedByFileLineAndColumn(t *testing.T) {
	// given a core package of two files, each breaking rules out of rule order
	fset, pkgs := loaded(t, src{corePath, map[string]string{
		"core/b.go": "package core\n\nfunc init() {}\n\nvar n int\n",
		"core/a.go": "package core\n\nvar m int\n\nfunc F() { go F() }\n",
	}})

	// when it is checked
	got := PurityViolations(fset, pkgs, nil)

	// then the violations come by file, then line
	var where []string
	for _, v := range got {
		where = append(where, v.Pos.String()+" "+v.Rule)
	}
	want := []string{"core/a.go:3:5 package var", "core/a.go:5:12 concurrency", "core/b.go:3:6 init", "core/b.go:5:5 package var"}
	if !slices.Equal(where, want) {
		t.Errorf("got %q\nwant %q", where, want)
	}
}

func TestPurityDescribesEachViolationInPlainWords(t *testing.T) {
	for _, c := range []struct{ name, body, want string }{
		{"symbol", "import \"time\"\n\nfunc F() time.Time { return time.Now() }\n", "time.Now is not allowed in the core"},
		{"method", "import \"time\"\n\nfunc F(t *time.Timer) { f := t.Stop; _ = f }\n", "time.Timer.Stop is not allowed in the core"},
		{"concurrency", "func F() { go F() }\n", "a go statement is not allowed in the core"},
		{"package var", "var n int\n", `package var "n" is neither a sentinel error nor a blank-name var without calls`},
		{"init", "func init() {}\n", "func init is not allowed in the core"},
		{"param", "func Run(f func()) {}\n", `parameter "f" of exported Run has func type func()`},
		{"interface field", "type Clock interface{ Now() int }\n\ntype Opts struct{ C Clock }\n", `exported field "C" has interface type Clock, which is not error, fmt.Stringer, or sealed in the core`},
		{"type param", "func Run[F ~func()](f F) {}\n", "type parameter F of exported Run has a constraint whose type set holds a func type"},
		{"assertion", "func Run(x any) { x.(func())() }\n", "type assertion to func type func()"},
	} {
		t.Run(c.name, func(t *testing.T) {
			// given a core file with one violation
			fset, pkgs := loaded(t, src{corePath, map[string]string{"core/c.go": "package core\n\n" + c.body}})

			// when it is checked
			got := PurityViolations(fset, pkgs, nil)

			// then the detail says what is wrong
			if len(got) != 1 || got[0].Detail != c.want {
				t.Errorf("got %+v, want one with detail %q", got, c.want)
			}
		})
	}
}

func TestPurityRefusesOnlyPackageLevelTimeNamesNotTimeMethodsOfTheSameName(t *testing.T) {
	// given core files that call Time.After and Time.Before, or time.After
	checkCases(t, []purityCase{
		{"Time.After and Time.Before", "import \"time\"\n\nfunc F(deadline, now, t, u time.Time) bool { return deadline.After(now) && t.Before(u) }\n", nil},
		{"time.After", "import \"time\"\n\nfunc F(d time.Duration) { _ = time.After(d) }\n", []string{RuleSymbol}},
	})
}

const (
	store = "type Store interface{ Get() int }\n\n"
	steps = "type Steps []func()\n\n"
)

func TestPurityFindsAFuncOrInterfaceInsideAContainerType(t *testing.T) {
	// given core files whose exported inputs hold a func or interface inside another type
	checkCases(t, []purityCase{
		{"slice of interface", "type Pricer interface{ Price() int }\n\nfunc Total(items []Pricer) int { return len(items) }\n", []string{RuleInput}},
		{"slice of func, not variadic", "func Run(fs []func()) {}\n", []string{RuleInput}},
		{"array of func", "func Run(fs [2]func()) {}\n", []string{RuleInput}},
		{"map element func", "func Run(m map[string]func()) {}\n", []string{RuleInput}},
		{"map key interface", store + "func Run(m map[Store]int) {}\n", []string{RuleInput}},
		{"pointer to interface", store + "func Run(s *Store) {}\n", []string{RuleInput}},
		{"chan element func", "func Run(c chan func()) {}\n", []string{RuleInput, RuleConcurrency}},
		{"named slice of func receiver", steps + "func (s Steps) Run() {}\n", []string{RuleInput}},
		{"named slice of func param", steps + "func Run(s Steps) {}\n", []string{RuleInput}},
		{"exported field slice of interface", store + "type Opts struct{ Stores []Store }\n", []string{RuleInput}},
		{"exported field slice of func type parameter", "type Box[F ~func()] struct{ Fns []F }\n", []string{RuleInput}},
		{"type assertion to a slice of func", "func Run(x any) { _ = x.([]func()) }\n", []string{RuleInput}},
		{"named struct with a func field stops the walk", "type Opts struct{ done func() }\n\nfunc Run(o *Opts, os []Opts) {}\n", nil},
		{"slices and maps of plain values", "func Run(a []int, m map[string][]byte, p *int) {}\n", nil},
		{"a type that holds itself", "type List []List\n\nfunc Run(l List) {}\n", nil},
	})
}

func TestPurityRefusesAResultThroughWhichTheShellHandsTheCoreAnInterface(t *testing.T) {
	// given core files whose exported functions return funcs or interfaces
	checkCases(t, []purityCase{
		{"returned func taking an interface", store + "func Handle(o int) func(Store) error { return nil }\n", []string{RuleInput}},
		{"returned func returning a func taking an interface", store + "func Make() func() func(Store) { return nil }\n", []string{RuleInput}},
		{"returned interface the core implements", store + "func New() Store { return nil }\n", nil},
		{"returned slice of interfaces", store + "func Rules() []Store { return nil }\n", nil},
		{"method returning a func taking an interface", store + "type T struct{}\n\nfunc (T) Handle() func([]Store) { return nil }\n", []string{RuleInput}},
		{"interface seen out, then taken by a returned func", store + "func Make() map[Store]func(Store) { return nil }\n", []string{RuleInput}},
		{"interface returned beside a func that takes it", store + "func Make() func() (Store, func(Store)) { return nil }\n", []string{RuleInput}},
		{"named func type seen as a param, then returned", store + "type H func(Store)\n\nfunc F() func(H) H { return nil }\n", []string{RuleInput}},
		{"iter.Seq", "import \"iter\"\n\nfunc All() iter.Seq[int] { return nil }\n", nil},
		{"push iterator func", "func All() func(yield func(int) bool) { return nil }\n", nil},
		{"error and a func of plain values", "func Parse() (func(int) string, error) { return nil, nil }\n", nil},
		{"unexported func returning a func taking an interface", store + "func handle() func(Store) { return nil }\n", nil},
	})
}

func TestPurityNamesTheContainerAndTheTypeInsideIt(t *testing.T) {
	for _, c := range []struct{ name, body, want string }{
		{"param", "type Pricer interface{ Price() int }\n\nfunc Total(items []Pricer) {}\n", `parameter "items" of exported Total has type []Pricer, which holds interface type Pricer, which is not error, fmt.Stringer, or sealed in the core`},
		{"result", store + "func Handle() func(Store) error { return nil }\n", `result 1 of exported Handle has type func(Store) error, which holds interface type Store, which is not error, fmt.Stringer, or sealed in the core`},
		{"receiver", steps + "func (s Steps) Run() {}\n", "receiver of exported Run has type Steps, which holds func type func()"},
	} {
		t.Run(c.name, func(t *testing.T) {
			// given a core file with one violation inside a container
			fset, pkgs := loaded(t, src{corePath, map[string]string{"core/c.go": "package core\n\n" + c.body}})

			// when it is checked
			got := PurityViolations(fset, pkgs, nil)

			// then the detail names both the outer type and the type inside
			if len(got) != 1 || got[0].Detail != c.want {
				t.Errorf("got %+v, want one with detail %q", got, c.want)
			}
		})
	}
}
