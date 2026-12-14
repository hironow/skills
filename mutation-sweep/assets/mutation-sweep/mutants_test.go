package main

import (
	"bytes"
	"fmt"
	"go/ast"
	"go/parser"
	"go/printer"
	"go/token"
	"slices"
	"strings"
	"testing"

	"github.com/hironow/skills/mutation-sweep/assets/mutation-sweep/sweepcore"
)

// fixture holds every operator the sweep flips, a method on a pointer and on a
// generic receiver, a package-level var, the same expression twice in one
// function, and an expression spread over two lines with a comment inside.
const fixture = `package p

type T struct{ n int }

type List[E any] struct{ items []E }

func (t *T) Big() bool { return t.n > 10 }

func (l *List[E]) Empty() bool { return len(l.items) <= 0 }

var ready = func() bool { return 1 >= 0 }()

func Same(a, b int) int {
	if a == b {
		return 1
	}
	if a == b {
		return 2
	}
	return 0
}

func Mixed(a, b int) bool {
	return a != b && (a < b || b < a)
}

func Spread(a, b int) bool {
	return a == 1 || // first
		b == 2
}
`

func TestMutantsFindsEveryOperatorAndNamesItsDeclaration(t *testing.T) {
	// given one file holding every kind of site
	files := []SourceFile{{Name: "p.go", Src: []byte(fixture)}}

	// when the mutants are listed
	got, err := Mutants(files)
	if err != nil {
		t.Fatalf("Mutants: %v", err)
	}

	// then each site is one mutant, in source order, with the declaration it
	// sits in and the expression printed on one line
	want := []struct {
		key  Key
		line int
	}{
		{key("p.go", "T.Big", "t.n > 10", "> -> >="), 7},
		{key("p.go", "List.Empty", "len(l.items) <= 0", "<= -> <"), 9},
		{key("p.go", "ready", "1 >= 0", ">= -> >"), 11},
		{key("p.go", "Same", "a == b", "== -> !="), 14},
		{key("p.go", "Same", "a == b", "== -> !="), 17},
		{key("p.go", "Mixed", "a != b && (a < b || b < a)", "&& -> ||"), 24},
		{key("p.go", "Mixed", "a != b", "!= -> =="), 24},
		{key("p.go", "Mixed", "a < b || b < a", "|| -> &&"), 24},
		{key("p.go", "Mixed", "a < b", "< -> <="), 24},
		{key("p.go", "Mixed", "b < a", "< -> <="), 24},
		{key("p.go", "Spread", "a == 1 || b == 2", "|| -> &&"), 28},
		{key("p.go", "Spread", "a == 1", "== -> !="), 28},
		{key("p.go", "Spread", "b == 2", "== -> !="), 29},
	}
	if len(got) != len(want) {
		for _, m := range got {
			t.Logf("got %d %+v", m.Line, m.Key)
		}
		t.Fatalf("got %d mutants, want %d", len(got), len(want))
	}
	for i, w := range want {
		if got[i].Key != w.key || got[i].Line != w.line {
			t.Errorf("mutant %d is %d %+v, want %d %+v", i, got[i].Line, got[i].Key, w.line, w.key)
		}
	}
}

func TestMutantsSpliceOnlyTheOperator(t *testing.T) {
	// given a file whose operators sit at known offsets
	src := []byte(fixture)
	files := []SourceFile{{Name: "p.go", Src: src}}

	// when the mutants are listed
	got, err := Mutants(files)
	if err != nil {
		t.Fatalf("Mutants: %v", err)
	}

	// then each mutated file is the original with the one operator replaced:
	// the bytes before it and after it are the original's
	for _, m := range got {
		from, to := operatorsOf(t, m.Operator)
		at := m.Offset
		if !bytes.Equal(src[at:at+len(from)], []byte(from)) {
			t.Fatalf("%+v: offset %d holds %q, not %q", m.Key, at, src[at:at+len(from)], from)
		}
		wantFile := slices.Concat(src[:at], []byte(to), src[at+len(from):])
		if !bytes.Equal(m.Mutated(), wantFile) {
			t.Errorf("%+v: the mutated file differs from the original elsewhere than at the operator", m.Key)
		}
	}
}

func TestMutantsKeepTheFlippedNodesGrouping(t *testing.T) {
	// A mutant flips one node of the syntax tree. && binds tighter than ||, so
	// writing the new operator in place can regroup the expression around it
	// (a || b || c with the outer || flipped would read a || (b && c)); the
	// splice adds the parentheses that keep the node as it was, as go/printer
	// does, and nothing else.
	tests := []struct {
		expr string
		at   int // which flippable node, in source order
		want string
	}{
		{"a || b || c", 0, "(a || b) && c"},
		{"a || b || c", 1, "a && b || c"},
		{"a && b && c", 0, "a && b || c"},
		{"a && b && c", 1, "(a || b) && c"},
		{"z || x && y", 0, "z && (x && y)"},
		{"z || x && y", 1, "z || (x || y)"},
		{"x && y || z", 1, "x || y || z"},
		{"a == 1 || b == 2", 1, "a != 1 || b == 2"},
	}
	for _, tt := range tests {
		t.Run(tt.expr+" #"+string(rune('0'+tt.at)), func(t *testing.T) {
			// given a function returning the expression
			src := "package p\n\nfunc F(a, b, c, x, y, z bool) bool { return " + tt.expr + " }\n"

			// when its mutants are listed
			got, err := Mutants([]SourceFile{{Name: "p.go", Src: []byte(src)}})
			if err != nil {
				t.Fatalf("Mutants: %v", err)
			}

			// then that mutant's file holds the flipped node, grouped as before
			wantFile := "package p\n\nfunc F(a, b, c, x, y, z bool) bool { return " + tt.want + " }\n"
			if string(got[tt.at].Mutated()) != wantFile {
				t.Errorf("mutant %d of %q:\n got %q\nwant %q", tt.at, tt.expr, got[tt.at].Mutated(), wantFile)
			}
		})
	}
}

func TestEveryMutantParsesAsTheTreeWithOneOperatorFlipped(t *testing.T) {
	// given files whose expressions mix the operators, with and without spaces
	sources := []string{
		fixture,
		"package p\n\nfunc F(a, b, c, d bool, x int) bool {\n\treturn a||b||c&&d || !(x < 1 && x >= 2) && (a == b) != c\n}\n",
		"package p\n\nimport \"time\"\n\nfunc F(a, b time.Time, ok bool) bool {\n\treturn !a.Before(b) && (b.After(a) || a.Add(time.Hour).Before(b) == ok)\n}\n",
		"package p\n\nimport \"time\"\n\nfunc F(a, b time.Time, ok bool) bool {\n\treturn a.Equal(b) || !b.Equal(a) && (a.Add(time.Hour).Equal(b) == ok)\n}\n",
		"package p\n\nfunc F(a, b, c int) bool {\n\treturn min(a, max(b, c)) > 0 && (max)(a, b) <= c\n}\n",
		"package p\n\nimport \"time\"\n\nfunc F(ok bool, a, b time.Time, n int) int {\n\tif ok {\n\t\treturn 1\n\t}\n\tif (n > 0) {\n\t\treturn 2\n\t}\n\tfor i := 0; ok && a.Before(b); i++ {\n\t}\n\tswitch {\n\tcase ok, a.Equal(b):\n\t\treturn 3\n\tcase (ok):\n\t\treturn 4\n\t}\n\tif !ok {\n\t\treturn 5\n\t}\n\tfor ok {\n\t}\n\treturn 0\n}\n",
	}
	for _, src := range sources {
		got, err := Mutants([]SourceFile{{Name: "p.go", Src: []byte(src)}})
		if err != nil {
			t.Fatalf("Mutants: %v", err)
		}
		for i, m := range got {
			// when the mutated file is parsed, and the original is parsed with
			// the i-th operator flipped in its tree
			want := printFile(t, []byte(src), i)
			have := printFile(t, m.Mutated(), -1)

			// then both print the same: only that operator changed
			if have != want {
				t.Errorf("mutant %d (%+v):\n got %s\nwant %s", i, m.Key, have, want)
			}
		}
	}
}

// printFile parses src, flips its flip-th flippable operator (none when
// flip < 0) and prints the file with a fresh FileSet, so parentheses the
// source wrote and parentheses the printer needs both print alike.
func printFile(t *testing.T, src []byte, flip int) string {
	t.Helper()
	file, err := parser.ParseFile(token.NewFileSet(), "p.go", src, 0)
	if err != nil {
		t.Fatalf("parse: %v\n%s", err, src)
	}
	n := 0
	replace := map[ast.Expr]ast.Expr{}
	ast.PreorderStack(file, nil, func(node ast.Node, stack []ast.Node) bool {
		n = countNegation(node, stack, n, flip, replace)
		switch e := node.(type) {
		case *ast.BinaryExpr:
			if to, ok := flips[e.Op]; ok {
				if n == flip {
					e.Op = to
				}
				n++
			}
		case *ast.UnaryExpr:
			if e.Op == token.NOT && !insideNot(stack) {
				if n == flip {
					replace[e] = e.X
				}
				n++
			}
		case *ast.CallExpr:
			if id, ok := minMaxCall(e); ok {
				if n == flip {
					id.Name = map[string]string{"min": "max", "max": "min"}[id.Name]
				}
				n++
			}
			if sel, ok := e.Fun.(*ast.SelectorExpr); ok && sel.Sel.Name == "Equal" && !insideNot(stack) {
				if n == flip {
					replace[e] = &ast.UnaryExpr{Op: token.NOT, X: e}
				}
				n++
			}
			if sel, ok := e.Fun.(*ast.SelectorExpr); ok && len(e.Args) == 1 && !e.Ellipsis.IsValid() {
				if id, ok := sel.X.(*ast.Ident); ok && id.Name == "time" {
					break
				}
				if sel.Sel.Name == "Before" || sel.Sel.Name == "After" {
					if n == flip {
						if sel.Sel.Name == "Before" {
							sel.Sel.Name = "After"
						} else {
							sel.Sel.Name = "Before"
						}
						replace[e] = &ast.UnaryExpr{Op: token.NOT, X: e}
					}
					n++
				}
			}
		}
		return true
	})
	rewriteExprs(file, replace)
	ast.Inspect(file, func(node ast.Node) bool {
		// Drop the parentheses the source wrote; the printer adds back
		// exactly the ones the tree needs.
		if e, ok := node.(*ast.BinaryExpr); ok {
			e.X, e.Y = unparen(e.X), unparen(e.Y)
		}
		if r, ok := node.(*ast.ReturnStmt); ok {
			for i := range r.Results {
				r.Results[i] = unparen(r.Results[i])
			}
		}
		return true
	})
	var out bytes.Buffer
	if err := printer.Fprint(&out, token.NewFileSet(), file); err != nil {
		t.Fatal(err)
	}
	return out.String()
}

// countNegation returns n plus one when the tool negates node, and then, if
// node is the flip-th mutant, records its negation in replace.
func countNegation(node ast.Node, stack []ast.Node, n, flip int, replace map[ast.Expr]ast.Expr) int {
	cond, ok := node.(ast.Expr)
	if !ok || !oracleNegates(cond, stack) {
		return n
	}
	if n == flip {
		if _, paren := cond.(*ast.ParenExpr); paren {
			replace[cond] = &ast.UnaryExpr{Op: token.NOT, X: cond}
		} else {
			replace[cond] = &ast.UnaryExpr{Op: token.NOT, X: &ast.ParenExpr{X: cond}}
		}
	}
	return n + 1
}

// oracleNegates is the test's own account of which conditions the tool
// negates: the condition of an if, of a for, or of a case in a switch with no
// tag, unless its root, parentheses aside, is a comparison or logical
// operator, a !, or a Before, After or Equal method call. stack holds the
// ancestors of e.
func oracleNegates(e ast.Expr, stack []ast.Node) bool {
	if len(stack) == 0 {
		return false
	}
	isCond := false
	switch p := stack[len(stack)-1].(type) {
	case *ast.IfStmt:
		isCond = p.Cond == e
	case *ast.ForStmt:
		isCond = p.Cond == e
	case *ast.CaseClause:
		sw, ok := stack[len(stack)-3].(*ast.SwitchStmt)
		isCond = ok && sw.Tag == nil && slices.Contains(p.List, e)
	}
	if !isCond {
		return false
	}
	switch r := unparen(e).(type) {
	case *ast.BinaryExpr:
		_, ok := flips[r.Op]
		return !ok
	case *ast.UnaryExpr:
		return r.Op != token.NOT
	case *ast.CallExpr:
		sel, ok := r.Fun.(*ast.SelectorExpr)
		return !ok || !slices.Contains([]string{"Before", "After", "Equal"}, sel.Sel.Name)
	}
	return true
}

// minMaxCall returns the name of a call of min or max with two or more
// arguments, parentheses around the name aside.
func minMaxCall(e *ast.CallExpr) (*ast.Ident, bool) {
	id, ok := unparen(e.Fun).(*ast.Ident)
	return id, ok && (id.Name == "min" || id.Name == "max") && len(e.Args) >= 2
}

// insideNot reports whether the node whose ancestors are stack is the operand
// of a ! once parentheses are set aside.
func insideNot(stack []ast.Node) bool {
	for _, n := range slices.Backward(stack) {
		switch p := n.(type) {
		case *ast.ParenExpr:
			continue
		case *ast.UnaryExpr:
			return p.Op == token.NOT
		}
		return false
	}
	return false
}

func rewriteExprs(file *ast.File, replace map[ast.Expr]ast.Expr) {
	swap := func(e ast.Expr) ast.Expr {
		if to, ok := replace[e]; ok {
			delete(replace, e)
			return to
		}
		return e
	}
	ast.Inspect(file, func(node ast.Node) bool {
		switch n := node.(type) {
		case *ast.UnaryExpr:
			n.X = swap(n.X)
		case *ast.BinaryExpr:
			n.X, n.Y = swap(n.X), swap(n.Y)
		case *ast.ParenExpr:
			n.X = swap(n.X)
		case *ast.ReturnStmt:
			for i := range n.Results {
				n.Results[i] = swap(n.Results[i])
			}
		case *ast.IfStmt:
			n.Cond = swap(n.Cond)
		case *ast.ForStmt:
			if n.Cond != nil {
				n.Cond = swap(n.Cond)
			}
		case *ast.CaseClause:
			for i := range n.List {
				n.List[i] = swap(n.List[i])
			}
		}
		return true
	})
}

func unparen(e ast.Expr) ast.Expr {
	for {
		p, ok := e.(*ast.ParenExpr)
		if !ok {
			return e
		}
		e = p.X
	}
}

func TestMutantsNameEachVarOfAGroupBySpec(t *testing.T) {
	// given two vars in one var (...) block
	src := "package p\n\nvar (\n\tsmall = 1 < 2\n\tbig   = 3 > 2\n)\n"

	// when the mutants are listed
	got, err := Mutants([]SourceFile{{Name: "p.go", Src: []byte(src)}})
	if err != nil {
		t.Fatalf("Mutants: %v", err)
	}

	// then each names its own var, not the block
	var decls []string
	for _, m := range got {
		decls = append(decls, m.Decl)
	}
	if !slices.Equal(decls, []string{"small", "big"}) {
		t.Errorf("declarations %q, want [small big]", decls)
	}
}

func TestMutantsOfAFileWithNoOperatorsIsEmpty(t *testing.T) {
	files := []SourceFile{{Name: "p.go", Src: []byte("package p\n\nfunc F() int { return 1 + 2 }\n")}}

	got, err := Mutants(files)
	if err != nil {
		t.Fatalf("Mutants: %v", err)
	}
	if len(got) != 0 {
		t.Errorf("got %v, want none: + is not an operator the sweep flips", got)
	}
}

func TestMutantsRefusesAFileThatDoesNotParse(t *testing.T) {
	files := []SourceFile{{Name: "p.go", Src: []byte("package p\n\nfunc F( {\n")}}

	if _, err := Mutants(files); err == nil {
		t.Error("a file that does not parse gave no error")
	}
}

func TestMutantsFlipsTimeBeforeAndAfterToTheOppositeBoundary(t *testing.T) {
	// given Before and After calls: plain, negated, and chained across lines
	const src = `package p

import "time"

func Earlier(a, b time.Time) bool { return a.Before(b) }

func Later(a, b time.Time) bool { return a.After(b) }

func Expired(now, deadline time.Time) bool { return !now.Before(deadline) }

func Chained(now, deadline time.Time, d time.Duration) bool {
	return now. // start
		Add(d).
		Before(deadline)
}

func InValueContexts(a, b time.Time, lut map[bool]int, fn func(bool) bool) bool {
	ok := a.Before(b)
	var spec = (a.After(b))
	return ok && spec && lut[a.Before(b)] == 1 && fn(a.After(b))
}
`
	// when the mutants are listed
	got, err := Mutants([]SourceFile{{Name: "p.go", Src: []byte(src)}})
	if err != nil {
		t.Fatalf("Mutants: %v", err)
	}

	// then each site flips to the negated opposite method, keeping its lines
	want := []struct {
		key     Key
		line    int
		snippet string
	}{
		{key("p.go", "Earlier", "a.Before(b)", "Before -> !After"), 5, "return !a.After(b)"},
		{key("p.go", "Later", "a.After(b)", "After -> !Before"), 7, "return !a.Before(b)"},
		{key("p.go", "Expired", "!now.Before(deadline)", "drop !"), 9, "return now.Before(deadline)"},
		{key("p.go", "Expired", "now.Before(deadline)", "Before -> !After"), 9, "return !!now.After(deadline)"},
		{key("p.go", "Chained", "now.Add(d).Before(deadline)", "Before -> !After"), 14, "return !now. // start\n\t\tAdd(d).\n\t\tAfter(deadline)"},
		{key("p.go", "InValueContexts", "a.Before(b)", "Before -> !After"), 18, "ok := !a.After(b)"},
		{key("p.go", "InValueContexts", "a.After(b)", "After -> !Before"), 19, "var spec = (!a.Before(b))"},
		{key("p.go", "InValueContexts", "ok && spec && lut[a.Before(b)] == 1 && fn(a.After(b))", "&& -> ||"), 20, "|| fn(a.After(b))"},
		{key("p.go", "InValueContexts", "ok && spec && lut[a.Before(b)] == 1", "&& -> ||"), 20, "|| lut[a.Before(b)] == 1"},
		{key("p.go", "InValueContexts", "ok && spec", "&& -> ||"), 20, "ok || spec"},
		{key("p.go", "InValueContexts", "lut[a.Before(b)] == 1", "== -> !="), 20, "!= 1"},
		{key("p.go", "InValueContexts", "a.Before(b)", "Before -> !After"), 20, "lut[!a.After(b)]"},
		{key("p.go", "InValueContexts", "a.After(b)", "After -> !Before"), 20, "fn(!a.Before(b))"},
	}
	if len(got) != len(want) {
		for _, m := range got {
			t.Logf("got %d %+v", m.Line, m.Key)
		}
		t.Fatalf("got %d mutants, want %d", len(got), len(want))
	}
	for i, w := range want {
		if got[i].Key != w.key || got[i].Line != w.line {
			t.Errorf("mutant %d is %d %+v, want %d %+v", i, got[i].Line, got[i].Key, w.line, w.key)
		}
		if !bytes.Contains(got[i].Mutated(), []byte(w.snippet)) {
			t.Errorf("mutant %d lacks %q:\n%s", i, w.snippet, got[i].Mutated())
		}
	}
}

func TestMutantsSkipsBeforeAndAfterCallsThatAreNotOneArgValueDecisions(t *testing.T) {
	tests := []struct {
		name string
		src  string
	}{
		{
			name: "time.After package function",
			src:  "package p\n\nimport \"time\"\n\nfunc F(d time.Duration) <-chan time.Time { return time.After(d) }\n",
		},
		{
			name: "aliased package function",
			src:  "package p\n\nimport tm \"time\"\n\nfunc F(d tm.Duration) <-chan tm.Time { return tm.After(d) }\n",
		},
		{
			name: "multi-segment imported package function",
			src:  "package p\n\nimport \"example.com/pkg/clock\"\n\nfunc F(x int) bool { return clock.Before(x) }\n",
		},
		{
			name: "zero arguments",
			src:  "package p\n\nfunc F(x T) bool { return x.Before() }\n",
		},
		{
			name: "two arguments or method expression",
			src:  "package p\n\nimport \"time\"\n\nfunc F(a, b time.Time) bool { return time.Time.Before(a, b) }\n",
		},
		{
			name: "variadic argument",
			src:  "package p\n\nfunc F(x T, ys []int) bool { return x.Before(ys...) }\n",
		},
		{
			name: "standalone, defer, and go statements",
			src:  "package p\n\nfunc F(x, y T) { x.Before(y); (x.After(y)); defer x.After(y); go x.Before(y) }\n",
		},
		{
			name: "postfix chained call and multi-value assignment",
			src:  "package p\n\nfunc F(q Q, x int) { _ = q.After(x).Limit(1); _ = q.Before(x)[0]; _ = q.Before(x)[0:1]; _ = q.Before(x)[int, string]; _ = q.After(x).(bool); _ = q.Before(x)(1); v, err := q.Before(x); var v2, err2 = q.After(x); _, _, _, _ = v, err, v2, err2 }\n",
		},
		{
			name: "method value without call",
			src:  "package p\n\nimport \"time\"\n\nfunc F(a time.Time) any { return a.Before }\n",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			// when the mutants are listed
			got, err := Mutants([]SourceFile{{Name: "p.go", Src: []byte(tt.src)}})
			if err != nil {
				t.Fatalf("Mutants: %v", err)
			}

			// then none of these non-target sites is mutated
			if len(got) != 0 {
				t.Errorf("got %+v, want no mutants", got)
			}
		})
	}
}

func TestMutantsFlipBeforeAndAfterOnALocalThatShadowsAnImport(t *testing.T) {
	// given a file that imports time, and calls on a receiver named time
	const head = "package p\n\nimport \"time\"\n\n"
	tests := []struct {
		name string
		body string // from line 5
		want []int  // lines with a Before or After mutant
	}{
		// a local declaration of the name is in scope: the receiver is the local
		{"a parameter", "func F(time, u T) bool { return time.Before(u) }\n", []int{5}},
		{"a receiver", "func (time T) F(u T) bool { return time.Before(u) }\n", []int{5}},
		{"a named result", "func F(u T) (time T) { _ = time.After(u); return }\n", []int{5}},
		{"a short variable declaration", "func F(u T) bool {\n\ttime := u\n\treturn time.Before(u)\n}\n", []int{7}},
		{"a var declaration", "func F(u T) bool {\n\tvar time = u\n\treturn time.Before(u)\n}\n", []int{7}},
		{"a local type", "func F(u T) bool {\n\ttype time = T\n\treturn time.Before(u)\n}\n", []int{7}},
		{"an if init", "func F(u T) bool {\n\tif time := u; time.Before(u) {\n\t\treturn true\n\t}\n\treturn false\n}\n", []int{6}},
		{"a for init", "func F(u T) {\n\tfor time := u; time.Before(u); {\n\t}\n}\n", []int{6}},
		{"a switch init", "func F(u T) {\n\tswitch time := u; time.Before(u) {\n\t}\n}\n", []int{6}},
		{"a range variable", "func F(ts []T, u T) bool {\n\tfor _, time := range ts {\n\t\treturn time.After(u)\n\t}\n\treturn false\n}\n", []int{7}},
		{"a type switch binding", "func F(v any, u T) bool {\n\tswitch time := v.(type) {\n\tcase T:\n\t\treturn time.Before(u)\n\t}\n\treturn false\n}\n", []int{8}},
		{"a type switch binding, not in its case types", "func F(v any, u T) bool {\n\tswitch time := v.(type) {\n\tcase [unsafe.Sizeof(time.After(0))]byte:\n\t\treturn time.Before(u)\n\t}\n\treturn false\n}\n", []int{8}},
		{"an earlier spec of a grouped var", "func F(u T) bool {\n\tvar (\n\t\ttime = u\n\t\tok   = time.Before(u)\n\t)\n\treturn ok\n}\n", []int{8}},
		{"a select receive", "func F(ch chan T, u T) bool {\n\tselect {\n\tcase time := <-ch:\n\t\treturn time.Before(u)\n\t}\n}\n", []int{8}},
		{"a closure over a parameter", "func F(time, u T) func() bool {\n\treturn func() bool { return time.After(u) }\n}\n", []int{6}},
		{"a closure parameter", "func F(u T) func(T) bool {\n\treturn func(time T) bool { return time.After(u) }\n}\n", []int{6}},
		{"a type parameter", "func F[time B](v time) bool { return time.Before(v) }\n", []int{5}},
		{"a type parameter of a generic receiver", "func (r R[time]) F(v time) bool { return time.Before(v) }\n", []int{5}},
		{"a type parameter of a pointer receiver", "func (r *R[K, time]) F(v time) bool { return time.After(v) }\n", []int{5}},
		// no local declaration is in scope: the receiver is the package
		{"the value of the declaration that makes the local", "func F(u T) {\n\ttime := time.After(u)\n\t_ = time\n}\n", nil},
		{"the value of a var that makes the local", "func F(u T) {\n\tvar time = time.After(u)\n\t_ = time\n}\n", nil},
		{"an assignment, which declares nothing", "func F(u T) bool {\n\ttime = u\n\treturn time.Before(u)\n}\n", nil},
		{"a block that has closed", "func F(u T) bool {\n\t{\n\t\ttime := u\n\t\t_ = time\n\t}\n\treturn time.Before(u)\n}\n", nil},
		{"an if whose init has gone out of scope", "func F(u T) bool {\n\tif time := u; true {\n\t\t_ = time\n\t}\n\treturn time.Before(u)\n}\n", nil},
		{"the expression a range variable ranges over", "func F(u T) {\n\tfor time := range time.After(u) {\n\t\t_ = time\n\t}\n}\n", nil},
		{"a parameter of another function", "func G(time T) {}\n\nfunc F(u T) bool { return time.Before(u) }\n", nil},
		{"a parameter of a closure that has ended", "func F(u T) bool {\n\tf := func(time T) {}\n\t_ = f\n\treturn time.Before(u)\n}\n", nil},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			// when the mutants are listed
			got, err := Mutants([]SourceFile{{Name: "p.go", Src: []byte(head + tt.body)}})
			if err != nil {
				t.Fatalf("Mutants: %v", err)
			}

			// then exactly the calls on a local are flipped
			var lines []int
			for _, m := range got {
				if strings.HasPrefix(m.Operator, "Before") || strings.HasPrefix(m.Operator, "After") {
					lines = append(lines, m.Line)
				}
			}
			if !slices.Equal(lines, tt.want) {
				t.Errorf("Before/After mutants on lines %v, want %v", lines, tt.want)
			}
		})
	}
}

func TestMutantsFlipBeforeAndAfterOnlyOnANameThePackageDeclares(t *testing.T) {
	tests := []struct {
		name  string
		files []SourceFile
		want  []string // file:line of each Before or After mutant
	}{
		// an import's name need not be the last element of its path
		{"a major version path", []SourceFile{
			{Name: "p.go", Src: []byte("package p\n\nimport \"example.org/clock/v2\"\n\nfunc F(d D) bool { return clock.After(d) }\n")},
		}, nil},
		{"a path whose last element is not the package name", []SourceFile{
			{Name: "p.go", Src: []byte("package p\n\nimport \"example.org/clocks\"\n\nfunc F(d D) bool { return clock.After(d) }\n")},
		}, nil},
		{"a gopkg.in path", []SourceFile{
			{Name: "p.go", Src: []byte("package p\n\nimport \"gopkg.in/yaml.v3\"\n\nfunc F(n N) bool { return yaml.Before(n) }\n")},
		}, nil},
		// a dot import brings in names no declaration shows, so a call on one
		// is left alone
		{"a name a dot import brings in", []SourceFile{
			{Name: "p.go", Src: []byte("package p\n\nimport . \"example.org/clocks\"\n\nfunc F(u T) bool { return Deadline.Before(u) }\n")},
		}, nil},
		// cgo takes import "C" away before the compiler runs, so the package may
		// also declare C; in a file that imports "C", C is still cgo's
		{"cgo's C while the package declares C", []SourceFile{
			{Name: "a.go", Src: []byte("package p\n\nimport \"C\"\n\nfunc F(x C.int) bool { return bool(C.After(x)) }\n")},
			{Name: "b.go", Src: []byte("package p\n\nconst C = 299792458\n")},
		}, nil},
		{"cgo's C while the same file declares C", []SourceFile{
			{Name: "a.go", Src: []byte("package p\n\nimport \"C\"\n\nconst C = 299792458\n\nfunc F(x C.int) bool { return bool(C.After(x)) }\n")},
		}, nil},
		{"the package's C in a file that does not import \"C\"", []SourceFile{
			{Name: "a.go", Src: []byte("package p\n\nimport \"C\"\n\nfunc G(x C.int) C.int { return x }\n")},
			{Name: "b.go", Src: []byte("package p\n\nvar C T\n\nfunc F(u T) bool { return C.After(u) }\n")},
		}, []string{"b.go:5"}},
		// a method is not in the package block, so it may share an import's name
		{"a method named like an import", []SourceFile{
			{Name: "p.go", Src: []byte("package p\n\nimport \"time\"\n\ntype S struct{}\n\nfunc (s S) time() time.Time { return time.Now() }\n\nfunc F(d time.Duration) <-chan time.Time {\n\tc := time.After(d)\n\treturn c\n}\n")},
		}, nil},
		// what the package declares is flipped, wherever it is declared
		{"a package var declared in another file", []SourceFile{
			{Name: "a.go", Src: []byte("package p\n\nvar deadline T\n")},
			{Name: "b.go", Src: []byte("package p\n\nfunc F(u T) bool { return deadline.Before(u) }\n")},
		}, []string{"b.go:3"}},
		{"a package var declared later in the file", []SourceFile{
			{Name: "p.go", Src: []byte("package p\n\nfunc F(u T) bool { return deadline.Before(u) }\n\nvar deadline T\n")},
		}, []string{"p.go:3"}},
		{"a package const", []SourceFile{
			{Name: "p.go", Src: []byte("package p\n\nconst epoch = T(0)\n\nfunc F(u T) bool { return epoch.After(u) }\n")},
		}, []string{"p.go:5"}},
		{"a parameter", []SourceFile{
			{Name: "p.go", Src: []byte("package p\n\nfunc F(t, u T) bool { return t.Before(u) }\n")},
		}, []string{"p.go:3"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			// when the mutants are listed
			got, err := Mutants(tt.files)
			if err != nil {
				t.Fatalf("Mutants: %v", err)
			}

			// then exactly the calls on a declared name are flipped
			var sites []string
			for _, m := range got {
				if strings.HasPrefix(m.Operator, "Before") || strings.HasPrefix(m.Operator, "After") {
					sites = append(sites, fmt.Sprintf("%s:%d", m.File, m.Line))
				}
			}
			if !slices.Equal(sites, tt.want) {
				t.Errorf("Before/After mutants at %v, want %v", sites, tt.want)
			}
		})
	}
}

func TestMutantsDropEachNotOnce(t *testing.T) {
	tests := []struct {
		body string
		want []Key
		file []string // each mutant's statement
	}{
		{"return !ok", []Key{key("p.go", "F", "!ok", "drop !")}, []string{"return ok"}},
		// dropping the inner ! of a double negation makes the same file as
		// dropping the outer one, so only the outer one is a mutant
		{"return !!ok", []Key{key("p.go", "F", "!!ok", "drop !")}, []string{"return !ok"}},
		{"return !(!ok)", []Key{key("p.go", "F", "!(!ok)", "drop !")}, []string{"return (!ok)"}},
		{"return !a && !b", []Key{
			key("p.go", "F", "!a && !b", "&& -> ||"),
			key("p.go", "F", "!a", "drop !"),
			key("p.go", "F", "!b", "drop !"),
		}, []string{"return !a || !b", "return a && !b", "return !a && b"}},
		{"return -n > 0 && ^n != 0", []Key{
			key("p.go", "F", "-n > 0 && ^n != 0", "&& -> ||"),
			key("p.go", "F", "-n > 0", "> -> >="),
			key("p.go", "F", "^n != 0", "!= -> =="),
		}, []string{"return -n > 0 || ^n != 0", "return -n >= 0 && ^n != 0", "return -n > 0 && ^n == 0"}},
	}
	for _, tt := range tests {
		t.Run(tt.body, func(t *testing.T) {
			// given a function with that body
			const head = "package p\n\nfunc F(ok, a, b bool, n int) bool { "
			src := head + tt.body + " }\n"

			// when the mutants are listed
			got, err := Mutants([]SourceFile{{Name: "p.go", Src: []byte(src)}})
			if err != nil {
				t.Fatalf("Mutants: %v", err)
			}

			// then each ! is dropped once, and no other unary operator is touched
			var keys []Key
			for _, m := range got {
				keys = append(keys, m.Key)
			}
			if !slices.Equal(keys, tt.want) {
				t.Fatalf("got %+v, want %+v", keys, tt.want)
			}
			for i, m := range got {
				if want := head + tt.file[i] + " }\n"; string(m.Mutated()) != want {
					t.Errorf("mutant %d:\n got %q\nwant %q", i, m.Mutated(), want)
				}
			}
		})
	}
}

func TestMutantsNegateAnEqualCallThatDecides(t *testing.T) {
	const head = "package p\n\nimport (\n\t\"bytes\"\n\t\"time\"\n)\n\nfunc F(a, b, now time.Time, s S, x, y []byte) (any, error) { "
	tests := []struct {
		body string
		want []Key
		file []string // each mutant's statements
	}{
		{"return a.Equal(b), nil", []Key{key("p.go", "F", "a.Equal(b)", "Equal -> !Equal")}, []string{"return !a.Equal(b), nil"}},
		{"return bytes.Equal(x, y), nil", []Key{key("p.go", "F", "bytes.Equal(x, y)", "Equal -> !Equal")}, []string{"return !bytes.Equal(x, y), nil"}},
		{"ok := s.deadline.Equal(now); return ok, nil", []Key{key("p.go", "F", "s.deadline.Equal(now)", "Equal -> !Equal")}, []string{"ok := !s.deadline.Equal(now); return ok, nil"}},
		{"_ = (a.Equal(b)); return nil, nil", []Key{key("p.go", "F", "a.Equal(b)", "Equal -> !Equal")}, []string{"_ = (!a.Equal(b)); return nil, nil"}},
		// a negated Equal already has the mutant that drops its !
		{"return !a.Equal(b), nil", []Key{key("p.go", "F", "!a.Equal(b)", "drop !")}, []string{"return a.Equal(b), nil"}},
		{"return !(a.Equal(b)), nil", []Key{key("p.go", "F", "!(a.Equal(b))", "drop !")}, []string{"return (a.Equal(b)), nil"}},
		// no single boolean value to negate, or not a selector call
		{"a.Equal(b); defer a.Equal(b); go a.Equal(b); return nil, nil", nil, nil},
		{"return a.Equal(b).String(), nil", nil, nil},
		{"return s.Equal(x...)", nil, nil},
		{"v, err := s.Equal(x); return v, err", nil, nil},
		{"return Equal(a, b), nil", nil, nil},
		{"return a.Equal, nil", nil, nil},
	}
	for _, tt := range tests {
		t.Run(tt.body, func(t *testing.T) {
			// given a function with that body
			src := head + tt.body + " }\n"

			// when the mutants are listed
			got, err := Mutants([]SourceFile{{Name: "p.go", Src: []byte(src)}})
			if err != nil {
				t.Fatalf("Mutants: %v", err)
			}

			// then each Equal call that is a value of its own is negated once
			var keys []Key
			for _, m := range got {
				keys = append(keys, m.Key)
			}
			if !slices.Equal(keys, tt.want) {
				t.Fatalf("got %+v, want %+v", keys, tt.want)
			}
			for i, m := range got {
				if want := head + tt.file[i] + " }\n"; string(m.Mutated()) != want {
					t.Errorf("mutant %d:\n got %q\nwant %q", i, m.Mutated(), want)
				}
			}
		})
	}
}

func TestMutantsSwapTheBuiltinMinAndMax(t *testing.T) {
	const fn = "package p\n\nfunc F(a, b, c int, r R) int { "
	src := func(body string) SourceFile { return SourceFile{Name: "p.go", Src: []byte(fn + body + " }\n")} }
	tests := []struct {
		name  string
		files []SourceFile
		want  []Key
		file  []string // each mutant's body
	}{
		{"nested calls", []SourceFile{src("return min(a, max(0, b))")}, []Key{
			key("p.go", "F", "min(a, max(0, b))", "min -> max"),
			key("p.go", "F", "max(0, b)", "max -> min"),
		}, []string{"return max(a, max(0, b))", "return min(a, min(0, b))"}},
		{"a parenthesized name", []SourceFile{src("return (max)(a, b, c)")}, []Key{
			key("p.go", "F", "(max)(a, b, c)", "max -> min"),
		}, []string{"return (min)(a, b, c)"}},
		// a field, a selector or a method cannot hide the builtin
		{"a struct field and a selector", []SourceFile{
			src("return min(a, r.max)"),
			{Name: "t.go", Src: []byte("package p\n\ntype R struct{ min, max int }\n")},
		}, []Key{key("p.go", "F", "min(a, r.max)", "min -> max")}, []string{"return max(a, r.max)"}},
		{"a method named min", []SourceFile{
			src("return min(a, b)"),
			{Name: "t.go", Src: []byte("package p\n\nfunc (r R) min() int { return 0 }\n")},
		}, []Key{key("p.go", "F", "min(a, b)", "min -> max")}, []string{"return max(a, b)"}},
		// not two or more arguments, or not the bare name
		{"one argument", []SourceFile{src("return min(a)")}, nil, nil},
		{"a selector call", []SourceFile{src("return r.min(a, b)")}, nil, nil},
		// anywhere in the package the name may stand for something else, so
		// nothing is swapped in any of its files
		{"a function declared in another file", []SourceFile{
			src("return min(a, b)"),
			{Name: "m.go", Src: []byte("package p\n\nfunc min(a, b int) int { return a }\n")},
		}, nil, nil},
		{"a local variable", []SourceFile{src("max := 3; return min(a, max)")}, nil, nil},
		{"a parameter of another function", []SourceFile{
			src("return min(a, b)"),
			{Name: "g.go", Src: []byte("package p\n\nfunc G(max int) int { return max }\n")},
		}, nil, nil},
		{"a keyed literal", []SourceFile{
			src("_ = R{min: 1}; return min(a, b)"),
			{Name: "t.go", Src: []byte("package p\n\ntype R struct{ min int }\n")},
		}, nil, nil},
		{"a value", []SourceFile{src("f := max; return f(a, b) + min(a, b)")}, nil, nil},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			// when the mutants are listed
			got, err := Mutants(tt.files)
			if err != nil {
				t.Fatalf("Mutants: %v", err)
			}

			// then each builtin min or max call becomes the other one
			var keys []Key
			var files []string
			for _, m := range got {
				if strings.HasPrefix(m.Operator, "min") || strings.HasPrefix(m.Operator, "max") {
					keys = append(keys, m.Key)
					files = append(files, string(m.Mutated()))
				}
			}
			if !slices.Equal(keys, tt.want) {
				t.Fatalf("got %+v, want %+v", keys, tt.want)
			}
			for i, body := range tt.file {
				if want := fn + body + " }\n"; files[i] != want {
					t.Errorf("mutant %d:\n got %q\nwant %q", i, files[i], want)
				}
			}
		})
	}
}

func TestMutantsNegateAWholeCondition(t *testing.T) {
	const head = "package p\n\nimport \"time\"\n\nfunc F(ok, a bool, n int, now, d time.Time) int { "
	tests := []struct {
		body string
		want []Key
		file []string // each mutant's statements
	}{
		{"if ok { return 1 }; return 0", []Key{key("p.go", "F", "ok", "negate")}, []string{"if !(ok) { return 1 }; return 0"}},
		{"if (ok) { return 1 }; return 0", []Key{key("p.go", "F", "(ok)", "negate")}, []string{"if !(ok) { return 1 }; return 0"}},
		{"for ok { return 1 }; return 0", []Key{key("p.go", "F", "ok", "negate")}, []string{"for !(ok) { return 1 }; return 0"}},
		{"for i := 0; ok; i++ { return i }; return 0", []Key{key("p.go", "F", "ok", "negate")}, []string{"for i := 0; !(ok); i++ { return i }; return 0"}},
		{"switch { case ok: return 1; case a, g(n): return 2 }; return 0", []Key{
			key("p.go", "F", "ok", "negate"),
			key("p.go", "F", "a", "negate"),
			key("p.go", "F", "g(n)", "negate"),
		}, []string{
			"switch { case !(ok): return 1; case a, g(n): return 2 }; return 0",
			"switch { case ok: return 1; case !(a), g(n): return 2 }; return 0",
			"switch { case ok: return 1; case a, !(g(n)): return 2 }; return 0",
		}},
		{"if v := n > 0; v { return 1 }; return 0", []Key{
			key("p.go", "F", "n > 0", "> -> >="),
			key("p.go", "F", "v", "negate"),
		}, []string{"if v := n >= 0; v { return 1 }; return 0", "if v := n > 0; !(v) { return 1 }; return 0"}},
		// Before/After skips a function of an import, so the condition is negated
		{"if clock.After(d) { return 1 }; return 0", []Key{key("p.go", "F", "clock.After(d)", "negate")}, []string{"if !(clock.After(d)) { return 1 }; return 0"}},
		// a root that another mutant already flips keeps only that mutant
		{"if n > 0 { return 1 }; return 0", []Key{key("p.go", "F", "n > 0", "> -> >=")}, []string{"if n >= 0 { return 1 }; return 0"}},
		{"if (a && ok) { return 1 }; return 0", []Key{key("p.go", "F", "a && ok", "&& -> ||")}, []string{"if (a || ok) { return 1 }; return 0"}},
		{"if !ok { return 1 }; return 0", []Key{key("p.go", "F", "!ok", "drop !")}, []string{"if ok { return 1 }; return 0"}},
		{"if now.Before(d) { return 1 }; return 0", []Key{key("p.go", "F", "now.Before(d)", "Before -> !After")}, []string{"if !now.After(d) { return 1 }; return 0"}},
		{"if now.Equal(d) { return 1 }; return 0", []Key{key("p.go", "F", "now.Equal(d)", "Equal -> !Equal")}, []string{"if !now.Equal(d) { return 1 }; return 0"}},
		// no condition, or a switch that compares a tag
		{"for { return 1 }", nil, nil},
		{"for range n { return 1 }; return 0", nil, nil},
		{"switch n { case 1: return 1 }; return 0", nil, nil},
		{"switch any(n).(type) { case int: return 1 }; return 0", nil, nil},
	}
	for _, tt := range tests {
		t.Run(tt.body, func(t *testing.T) {
			// given a function with that body
			src := head + tt.body + " }\n"

			// when the mutants are listed
			got, err := Mutants([]SourceFile{{Name: "p.go", Src: []byte(src)}})
			if err != nil {
				t.Fatalf("Mutants: %v", err)
			}

			// then each if, for and case condition that no other mutant flips is negated whole
			var keys []Key
			for _, m := range got {
				keys = append(keys, m.Key)
			}
			if !slices.Equal(keys, tt.want) {
				t.Fatalf("got %+v, want %+v", keys, tt.want)
			}
			for i, m := range got {
				if want := head + tt.file[i] + " }\n"; string(m.Mutated()) != want {
					t.Errorf("mutant %d:\n got %q\nwant %q", i, m.Mutated(), want)
				}
			}
		})
	}
}

func TestMutantsSpendTheBudgetOnceForAConditionThatIsABeforeCall(t *testing.T) {
	// given a condition whose root a.Before(b) is 11 bytes and has its own mutant
	files := []SourceFile{{Name: "p.go", Src: []byte("package p\n\nimport \"time\"\n\nfunc f(a, b time.Time) int { if a.Before(b) { return 1 }; return 0 }\n")}}

	// when the mutants are listed within 11 bytes, then the one Before mutant is
	if ms, err := mutantsWithin(files, sweepcore.NewKeyBudget(11)); err != nil || len(ms) != 1 {
		t.Fatalf("within 11 bytes: %d mutants, %v; want 1", len(ms), err)
	}

	// and within 10 bytes, the listing stops
	if _, err := mutantsWithin(files, sweepcore.NewKeyBudget(10)); err == nil {
		t.Fatal("within 10 bytes: no error; want the budget error")
	}
}

// operatorsOf splits "a -> b" into a and b.
func operatorsOf(t *testing.T, op string) (string, string) {
	t.Helper()
	from, to, ok := bytes.Cut([]byte(op), []byte(" -> "))
	if !ok {
		t.Fatalf("operator %q is not written as \"from -> to\"", op)
	}
	return string(from), string(to)
}

func TestMutantsStopBeforeTheirKeysPassTheBudget(t *testing.T) {
	// given one expression with three operators, whose spans are 16, 11 and 6 bytes
	files := []SourceFile{{Name: "gen.go", Src: []byte("package p\n\nfunc f(a, b bool) bool { return a && b && a && b }\n")}}

	// when the mutants are listed within exactly those 33 bytes, then all three are
	if ms, err := mutantsWithin(files, sweepcore.NewKeyBudget(33)); err != nil || len(ms) != 3 {
		t.Fatalf("within 33 bytes: %d mutants, %v; want 3", len(ms), err)
	}

	// and within one byte less, the listing stops and names the file
	if _, err := mutantsWithin(files, sweepcore.NewKeyBudget(32)); err == nil || !strings.Contains(err.Error(), "gen.go gives the most") {
		t.Fatalf("within 32 bytes: %v; want the budget error naming gen.go", err)
	}
}
