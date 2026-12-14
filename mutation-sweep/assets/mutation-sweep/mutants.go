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

	"github.com/hironow/skills/mutation-sweep/assets/mutation-sweep/sweepcore"
)

// flips is the Go binary operator set: each comparison and logical operator
// and the one operator it becomes.
var flips = map[token.Token]token.Token{
	token.EQL:  token.NEQ,
	token.NEQ:  token.EQL,
	token.LSS:  token.LEQ,
	token.LEQ:  token.LSS,
	token.GTR:  token.GEQ,
	token.GEQ:  token.GTR,
	token.LAND: token.LOR,
	token.LOR:  token.LAND,
}

var timeFlips = map[string]string{
	"Before": "After",
	"After":  "Before",
}

var minMaxSwaps = map[string]string{
	"min": "max",
	"max": "min",
}

// Mutants lists every mutant of files, file by file in the order given and in
// source order inside each file. It reads nothing but its argument. It stops
// before the keys' expressions pass sweepcore.MaxKeyText together.
func Mutants(files []SourceFile) ([]Mutant, error) {
	return mutantsWithin(files, sweepcore.NewKeyBudget(sweepcore.MaxKeyText))
}

// mutantsWithin is Mutants within budget.
func mutantsWithin(files []SourceFile, budget *sweepcore.KeyBudget) ([]Mutant, error) {
	// Two passes, so only one file's syntax tree is alive at a time: the
	// first collects the package block's names, the second lists mutants.
	pkgNames := map[string]bool{}
	builtinMinMax := true
	for _, f := range files {
		parsed, err := parseSource(token.NewFileSet(), f)
		if err != nil {
			return nil, err
		}
		addPackageNames(pkgNames, parsed)
		builtinMinMax = builtinMinMax && !namesMinOrMax(parsed)
	}
	var out []Mutant
	for _, f := range files {
		fset := token.NewFileSet()
		parsed, err := parseSource(fset, f)
		if err != nil {
			return nil, err
		}
		local := localNames(parsed)
		cgo := importsC(parsed)
		for _, unit := range declarations(parsed) {
			var walkErr error
			ast.PreorderStack(unit.node, nil, func(n ast.Node, stack []ast.Node) bool {
				if walkErr != nil {
					return false
				}
				var parent ast.Node
				if len(stack) > 0 {
					parent = stack[len(stack)-1]
				}
				if cond, isExpr := n.(ast.Expr); isExpr {
					m, ok, err := mutateCondition(f, fset, budget, cond, stack, pkgNames, local, cgo, unit.name)
					if err != nil {
						walkErr = err
						return false
					}
					if ok {
						out = append(out, m)
					}
				}
				var (
					m   Mutant
					ok  bool
					err error
				)
				switch node := n.(type) {
				case *ast.BinaryExpr:
					m, ok, err = mutateBinary(f, fset, budget, node, parent, unit.name)
				case *ast.UnaryExpr:
					m, ok, err = mutateNot(f, fset, budget, node, stack, unit.name)
				case *ast.CallExpr:
					m, ok, err = mutateTimeCall(f, fset, budget, node, stack, pkgNames, local, cgo, unit.name)
					if !ok && err == nil {
						m, ok, err = mutateEqualCall(f, fset, budget, node, stack, unit.name)
					}
					if !ok && err == nil && builtinMinMax {
						m, ok, err = mutateMinMax(f, fset, budget, node, unit.name)
					}
				}
				if err != nil {
					walkErr = err
					return false
				}
				if ok {
					out = append(out, m)
				}
				return true
			})
			if walkErr != nil {
				return nil, walkErr
			}
		}
	}
	return out, nil
}

func mutateBinary(f SourceFile, fset *token.FileSet, budget *sweepcore.KeyBudget, expr *ast.BinaryExpr, parent ast.Node, decl string) (Mutant, bool, error) {
	to, ok := flips[expr.Op]
	if !ok {
		return Mutant{}, false, nil
	}
	var extra []sweepcore.Edit
	wrap := func(n ast.Node) {
		extra = append(extra,
			sweepcore.Edit{At: fset.Position(n.Pos()).Offset, Text: "("},
			sweepcore.Edit{At: fset.Position(n.End()).Offset, Text: ")"})
	}
	p := to.Precedence()
	if x, ok := expr.X.(*ast.BinaryExpr); ok && x.Op.Precedence() < p {
		wrap(x)
	}
	if y, ok := expr.Y.(*ast.BinaryExpr); ok && y.Op.Precedence() <= p {
		wrap(y)
	}
	if outer, ok := parent.(*ast.BinaryExpr); ok {
		q := outer.Op.Precedence()
		if (outer.X == expr && p < q) || (outer.Y == expr && p <= q) {
			wrap(expr)
		}
	}
	from := expr.Op.String()
	m, err := mutate(f, fset, budget, expr, expr.OpPos, from, to.String(), from+" -> "+to.String(), extra, decl)
	return m, true, err
}

// mutateNot drops the ! of !x. The inner ! of !!x is left alone: dropping it
// makes the same file as dropping the outer one.
func mutateNot(f SourceFile, fset *token.FileSet, budget *sweepcore.KeyBudget, expr *ast.UnaryExpr, stack []ast.Node, decl string) (Mutant, bool, error) {
	if expr.Op != token.NOT || operandOfNot(stack) {
		return Mutant{}, false, nil
	}
	m, err := mutate(f, fset, budget, expr, expr.OpPos, "!", "", "drop !", nil, decl)
	return m, true, err
}

// operandOfNot reports whether the node whose ancestors are stack is the
// operand of a !, parentheses aside.
func operandOfNot(stack []ast.Node) bool {
	for _, n := range slices.Backward(stack) {
		if _, ok := n.(*ast.ParenExpr); ok {
			continue
		}
		u, ok := n.(*ast.UnaryExpr)
		return ok && u.Op == token.NOT
	}
	return false
}

// equalFlip reports whether call is an Equal call to negate: a selector call
// (x.Equal(y), bytes.Equal(a, b)) that is one boolean value of its own. A
// negated one is left to mutateNot, whose mutant behaves the same. Like the
// Before/After flips it reads no types, and it spends no key budget.
func equalFlip(call *ast.CallExpr, stack []ast.Node) (*ast.SelectorExpr, bool) {
	sel, ok := call.Fun.(*ast.SelectorExpr)
	if !ok || sel.Sel.Name != "Equal" || len(call.Args) == 0 || call.Ellipsis.IsValid() {
		return nil, false
	}
	if nonBoolCallContext(call, stack) || operandOfNot(stack) {
		return nil, false
	}
	return sel, true
}

func mutateEqualCall(f SourceFile, fset *token.FileSet, budget *sweepcore.KeyBudget, call *ast.CallExpr, stack []ast.Node, decl string) (Mutant, bool, error) {
	sel, ok := equalFlip(call, stack)
	if !ok {
		return Mutant{}, false, nil
	}
	extra := []sweepcore.Edit{{At: fset.Position(call.Pos()).Offset, Text: "!"}}
	m, err := mutate(f, fset, budget, call, sel.Sel.Pos(), "Equal", "Equal", "Equal -> !Equal", extra, decl)
	return m, true, err
}

// mutateMinMax swaps a call of the builtin min for max and back. The caller
// has checked that no swept file of the package can hide the builtins.
func mutateMinMax(f SourceFile, fset *token.FileSet, budget *sweepcore.KeyBudget, call *ast.CallExpr, decl string) (Mutant, bool, error) {
	id, ok := ast.Unparen(call.Fun).(*ast.Ident)
	if !ok || len(call.Args) < 2 {
		return Mutant{}, false, nil
	}
	to, ok := minMaxSwaps[id.Name]
	if !ok {
		return Mutant{}, false, nil
	}
	m, err := mutate(f, fset, budget, call, id.Pos(), id.Name, to, id.Name+" -> "+to, nil, decl)
	return m, true, err
}

// namesMinOrMax reports whether file has an identifier min or max that may
// stand for something other than the builtin. Only a call's function, a
// selector's name, a struct field, an interface method and a method's name
// cannot hide the builtin; anywhere else counts, keys of a composite literal
// included, because a struct field key and a map key variable look the same.
func namesMinOrMax(file *ast.File) bool {
	found := false
	ast.PreorderStack(file, nil, func(n ast.Node, stack []ast.Node) bool {
		if id, ok := n.(*ast.Ident); ok && minMaxSwaps[id.Name] != "" && !cannotHideBuiltin(id, stack) {
			found = true
		}
		return !found
	})
	return found
}

func cannotHideBuiltin(id *ast.Ident, stack []ast.Node) bool {
	switch p := stack[len(stack)-1].(type) {
	case *ast.SelectorExpr:
		return p.Sel == id
	case *ast.FuncDecl:
		return p.Recv != nil
	case *ast.Field:
		switch stack[len(stack)-3].(type) {
		case *ast.StructType, *ast.InterfaceType:
			return slices.Contains(p.Names, id)
		}
		return false
	}
	for _, n := range slices.Backward(stack) {
		if _, ok := n.(*ast.ParenExpr); ok {
			continue
		}
		call, ok := n.(*ast.CallExpr)
		return ok && ast.Unparen(call.Fun) == id
	}
	return false
}

// importsC reports whether file imports cgo's pseudo-package "C". cgo removes
// that import before the compiler runs, so the package may declare C too.
func importsC(file *ast.File) bool {
	return slices.ContainsFunc(file.Imports, func(s *ast.ImportSpec) bool { return s.Path.Value == `"C"` })
}

// timeFlip reports whether call is a Before or After call to flip, and the
// method it becomes. It spends no key budget.
func timeFlip(call *ast.CallExpr, stack []ast.Node, pkgNames map[string]bool, local map[*ast.Ident]bool, cgo bool) (*ast.SelectorExpr, string, bool) {
	if len(call.Args) != 1 || call.Ellipsis.IsValid() || nonBoolCallContext(call, stack) {
		return nil, "", false
	}
	sel, ok := call.Fun.(*ast.SelectorExpr)
	if !ok {
		return nil, "", false
	}
	to, ok := timeFlips[sel.Sel.Name]
	if !ok {
		return nil, "", false
	}
	// A bare name is flipped only when the package declares it: an import's
	// name (dot imports and cgo's C included) names a package, whose Before or
	// After is a function, not a time.Time method.
	if id, ok := sel.X.(*ast.Ident); ok && !local[id] && (!pkgNames[id.Name] || cgo && id.Name == "C") {
		return nil, "", false
	}
	return sel, to, true
}

func mutateTimeCall(f SourceFile, fset *token.FileSet, budget *sweepcore.KeyBudget, call *ast.CallExpr, stack []ast.Node, pkgNames map[string]bool, local map[*ast.Ident]bool, cgo bool, decl string) (Mutant, bool, error) {
	sel, to, ok := timeFlip(call, stack, pkgNames, local, cgo)
	if !ok {
		return Mutant{}, false, nil
	}
	extra := []sweepcore.Edit{{At: fset.Position(call.Pos()).Offset, Text: "!"}}
	from := sel.Sel.Name
	m, err := mutate(f, fset, budget, call, sel.Sel.Pos(), from, to, from+" -> !"+to, extra, decl)
	return m, true, err
}

// mutateCondition negates the condition of an if, of a for, or of a case in a
// switch with no tag: cond becomes !(cond), and (cond) becomes !(cond). A
// condition whose root already has a mutant of its own is left to that
// mutant, so each condition costs one test run at its root.
func mutateCondition(f SourceFile, fset *token.FileSet, budget *sweepcore.KeyBudget, cond ast.Expr, stack []ast.Node, pkgNames map[string]bool, local map[*ast.Ident]bool, cgo bool, decl string) (Mutant, bool, error) {
	if !isCondition(cond, stack) || rootHasMutant(cond, stack, pkgNames, local, cgo) {
		return Mutant{}, false, nil
	}
	if _, paren := cond.(*ast.ParenExpr); paren {
		m, err := mutate(f, fset, budget, cond, cond.Pos(), "", "!", "negate", nil, decl)
		return m, true, err
	}
	extra := []sweepcore.Edit{{At: fset.Position(cond.End()).Offset, Text: ")"}}
	m, err := mutate(f, fset, budget, cond, cond.Pos(), "", "!(", "negate", extra, decl)
	return m, true, err
}

// isCondition reports whether e is the condition of an if, of a for, or of a
// case in a switch with no tag; stack holds its ancestors. A tagged switch
// compares values, and a type switch lists types.
func isCondition(e ast.Expr, stack []ast.Node) bool {
	if len(stack) == 0 {
		return false
	}
	switch p := stack[len(stack)-1].(type) {
	case *ast.IfStmt:
		return p.Cond == e
	case *ast.ForStmt:
		return p.Cond == e
	case *ast.CaseClause:
		sw, ok := stack[len(stack)-3].(*ast.SwitchStmt)
		return ok && sw.Tag == nil && slices.Contains(p.List, e)
	}
	return false
}

// rootHasMutant reports whether the root of cond, parentheses aside, has a
// mutant of its own: a comparison or logical operator, a !, a Before or After
// call to flip, or an Equal call to negate. It spends no key budget.
func rootHasMutant(cond ast.Expr, stack []ast.Node, pkgNames map[string]bool, local map[*ast.Ident]bool, cgo bool) bool {
	ancestors := slices.Clip(stack)
	root := cond
	for p, ok := root.(*ast.ParenExpr); ok; p, ok = root.(*ast.ParenExpr) {
		ancestors = append(ancestors, p)
		root = p.X
	}
	switch r := root.(type) {
	case *ast.BinaryExpr:
		_, ok := flips[r.Op]
		return ok
	case *ast.UnaryExpr:
		return r.Op == token.NOT
	case *ast.CallExpr:
		if _, _, ok := timeFlip(r, ancestors, pkgNames, local, cgo); ok {
			return true
		}
		_, ok := equalFlip(r, ancestors)
		return ok
	}
	return false
}

func parseSource(fset *token.FileSet, f SourceFile) (*ast.File, error) {
	parsed, err := parser.ParseFile(fset, f.Name, f.Src, parser.SkipObjectResolution)
	if err != nil {
		return nil, fmt.Errorf("parse %s: %w", f.Name, err)
	}
	return parsed, nil
}

// addPackageNames adds the names file puts in the package block to names:
// each top-level var, const, type and function, but no method. Go lets no
// import share one of these names.
func addPackageNames(names map[string]bool, file *ast.File) {
	for _, decl := range file.Decls {
		switch decl := decl.(type) {
		case *ast.FuncDecl:
			if decl.Recv == nil {
				names[decl.Name.Name] = true
			}
		case *ast.GenDecl:
			for _, spec := range decl.Specs {
				switch spec := spec.(type) {
				case *ast.ValueSpec:
					for _, id := range spec.Names {
						names[id.Name] = true
					}
				case *ast.TypeSpec:
					names[spec.Name.Name] = true
				}
			}
		}
	}
}

// localNames returns the identifiers that denote a local declaration: a
// receiver, parameter or result, or a variable, constant or type declared in
// a function. It follows Go's scope rules, so a name that also names an
// import denotes the local where the local is in scope.
func localNames(file *ast.File) map[*ast.Ident]bool {
	local := map[*ast.Ident]bool{}
	scopes := []map[string]bool{{}}
	var nodes []ast.Node
	declare := func(ids ...*ast.Ident) {
		for _, id := range ids {
			scopes[len(scopes)-1][id.Name] = true
		}
	}
	ast.Inspect(file, func(n ast.Node) bool {
		if n == nil {
			left := nodes[len(nodes)-1]
			nodes = nodes[:len(nodes)-1]
			switch left := left.(type) {
			case *ast.AssignStmt:
				if left.Tok == token.DEFINE && !isTypeSwitchGuard(left, nodes) {
					declare(identsOf(left.Lhs)...)
				}
			case *ast.ValueSpec:
				declare(left.Names...)
			}
			if opensScope(left) {
				scopes = scopes[:len(scopes)-1]
			}
			return true
		}
		var parent ast.Node
		if len(nodes) > 0 {
			parent = nodes[len(nodes)-1]
		}
		if _, ok := parent.(*ast.CaseClause); ok {
			// a type switch variable is in scope in the clause body, not in
			// the case types: declare it on reaching a body statement
			if _, isStmt := n.(ast.Stmt); isStmt {
				declare(typeSwitchGuard(nodes[len(nodes)-3])...)
			}
		}
		nodes = append(nodes, n)
		if opensScope(n) {
			scopes = append(scopes, map[string]bool{})
		}
		switch n := n.(type) {
		case *ast.BlockStmt:
			declare(bodyNames(parent)...)
		case *ast.TypeSpec:
			declare(n.Name)
		case *ast.Ident:
			// scopes[0] is the file's: a top-level name is not a local
			if slices.ContainsFunc(scopes[1:], func(s map[string]bool) bool { return s[n.Name] }) {
				local[n] = true
			}
		}
		return true
	})
	return local
}

func opensScope(n ast.Node) bool {
	switch n.(type) {
	case *ast.BlockStmt, *ast.IfStmt, *ast.ForStmt, *ast.SwitchStmt, *ast.TypeSwitchStmt, *ast.CaseClause, *ast.CommClause:
		return true
	}
	return false
}

// bodyNames lists what a block declares before its first statement, given the
// block's parent: the type parameters, receiver, parameters and results of the
// function it is the body of, or the variables of the range loop it is the
// body of. A function or a range loop has no other block child.
func bodyNames(parent ast.Node) []*ast.Ident {
	switch p := parent.(type) {
	case *ast.FuncDecl:
		names := fieldNames(p.Type.TypeParams, p.Recv, p.Type.Params, p.Type.Results)
		return append(names, receiverTypeParams(p.Recv)...)
	case *ast.FuncLit:
		return fieldNames(p.Type.Params, p.Type.Results)
	case *ast.RangeStmt:
		if p.Tok == token.DEFINE {
			return identsOf([]ast.Expr{p.Key, p.Value})
		}
	}
	return nil
}

// receiverTypeParams returns the type parameters a method's receiver declares:
// K and V in func (m *Map[K, V]) Get().
func receiverTypeParams(recv *ast.FieldList) []*ast.Ident {
	if recv == nil || len(recv.List) != 1 {
		return nil
	}
	typ := recv.List[0].Type
	if star, ok := typ.(*ast.StarExpr); ok {
		typ = star.X
	}
	switch typ := typ.(type) {
	case *ast.IndexExpr:
		return identsOf([]ast.Expr{typ.Index})
	case *ast.IndexListExpr:
		return identsOf(typ.Indices)
	}
	return nil
}

func fieldNames(lists ...*ast.FieldList) []*ast.Ident {
	var out []*ast.Ident
	for _, list := range lists {
		if list == nil {
			continue
		}
		for _, field := range list.List {
			out = append(out, field.Names...)
		}
	}
	return out
}

func identsOf(exprs []ast.Expr) []*ast.Ident {
	var out []*ast.Ident
	for _, e := range exprs {
		if id, ok := e.(*ast.Ident); ok {
			out = append(out, id)
		}
	}
	return out
}

// typeSwitchGuard returns the variable a type switch declares in each of its
// clauses (time in switch time := x.(type)), or nothing for any other node.
func typeSwitchGuard(n ast.Node) []*ast.Ident {
	ts, ok := n.(*ast.TypeSwitchStmt)
	if !ok {
		return nil
	}
	if assign, ok := ts.Assign.(*ast.AssignStmt); ok {
		return identsOf(assign.Lhs)
	}
	return nil
}

// isTypeSwitchGuard reports whether assign is the guard of the type switch
// that encloses it; nodes are its ancestors.
func isTypeSwitchGuard(assign *ast.AssignStmt, nodes []ast.Node) bool {
	ts, ok := nodes[len(nodes)-1].(*ast.TypeSwitchStmt)
	return ok && ts.Assign == assign
}

// nonBoolCallContext reports whether call sits in a statement, goroutine/defer,
// postfix chain (`q.After(x).Limit(1)`), or multi-value assignment where
// prepending `!` cannot be a single boolean decision value.
func nonBoolCallContext(call *ast.CallExpr, stack []ast.Node) bool {
	child := ast.Node(call)
	for _, n := range slices.Backward(stack) {
		switch p := n.(type) {
		case *ast.ParenExpr:
			child = p
			continue
		case *ast.ExprStmt, *ast.DeferStmt, *ast.GoStmt,
			*ast.SelectorExpr, *ast.TypeAssertExpr, *ast.IndexListExpr, *ast.SliceExpr:
			return true
		case *ast.IndexExpr:
			return p.X == child
		case *ast.CallExpr:
			return p.Fun == child
		case *ast.AssignStmt:
			return len(p.Lhs) > len(p.Rhs)
		case *ast.ValueSpec:
			return len(p.Names) > len(p.Values)
		default:
			return false
		}
	}
	return false
}

func mutate(f SourceFile, fset *token.FileSet, budget *sweepcore.KeyBudget, expr ast.Expr, opPos token.Pos, from, to, label string, extra []sweepcore.Edit, decl string) (Mutant, error) {
	pos := fset.Position(opPos)
	if err := budget.Spend(f.Name, fset.Position(expr.End()).Offset-fset.Position(expr.Pos()).Offset); err != nil {
		return Mutant{}, err
	}
	var text bytes.Buffer
	if err := printer.Fprint(&text, token.NewFileSet(), expr); err != nil {
		return Mutant{}, fmt.Errorf("%s:%d: print the expression: %w", f.Name, pos.Line, err)
	}
	return sweepcore.SpliceMutant(f, pos.Line, pos.Offset, from, to, decl, text.String(), label, extra)
}

type declaration struct {
	node ast.Node
	name string
}

func declarations(file *ast.File) []declaration {
	var out []declaration
	for _, decl := range file.Decls {
		switch d := decl.(type) {
		case *ast.FuncDecl:
			name := d.Name.Name
			if d.Recv != nil && len(d.Recv.List) > 0 {
				name = receiverType(d.Recv.List[0].Type) + "." + name
			}
			out = append(out, declaration{d, name})
		case *ast.GenDecl:
			for _, spec := range d.Specs {
				switch s := spec.(type) {
				case *ast.ValueSpec:
					names := make([]string, 0, len(s.Names))
					for _, n := range s.Names {
						names = append(names, n.Name)
					}
					out = append(out, declaration{s, strings.Join(names, ", ")})
				case *ast.TypeSpec:
					out = append(out, declaration{s, s.Name.Name})
				}
			}
		}
	}
	return out
}

func receiverType(e ast.Expr) string {
	for {
		switch t := e.(type) {
		case *ast.StarExpr:
			e = t.X
		case *ast.IndexExpr:
			e = t.X
		case *ast.IndexListExpr:
			e = t.X
		case *ast.ParenExpr:
			e = t.X
		case *ast.Ident:
			return t.Name
		default:
			return fmt.Sprintf("%T", e)
		}
	}
}
