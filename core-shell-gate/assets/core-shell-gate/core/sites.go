package core

import (
	"bytes"
	"cmp"
	"go/ast"
	"go/printer"
	"go/token"
	"go/types"
	"slices"
	"strings"
)

// Site is one decision: its key and where it is.
type Site struct {
	Key
	Pos token.Position // Filename is the module-relative File.Name
}

// Boundary is what a shell call is judged against. Core holds the import
// paths of the core packages; an object belongs to the core when its package
// path is one of them. AllowImports are the -allow-import paths, and Standard
// the import paths of the standard packages.
type Boundary struct {
	Core         map[string]bool
	AllowImports []string
	Standard     map[string]bool
}

// ShellDecisions finds the decisions the shell packages make (kinds branch,
// switch, nesting) in source order (file, line, column).
func ShellDecisions(fset *token.FileSet, shellPkgs []Package, b Boundary) []Site {
	matcher := NewSQLMatcher()
	var out []Site
	shell := map[string]bool{}
	for _, p := range shellPkgs {
		shell[p.Path] = true
	}
	finders := make([]*finder, len(shellPkgs))
	for i, p := range shellPkgs {
		finders[i] = shellFinder(p, b)
		finders[i].shell = shell
	}
	markShellIO(shellPkgs, finders)
	for i, p := range shellPkgs {
		f := finders[i]
		for _, file := range p.Files {
			for _, d := range declarations(file.Syntax) {
				f.found = f.found[:0]
				f.decisions(d.node)
				f.nest(d.node, 0)
				f.pingpong(d.node)
				f.sqlLiterals(d.node, matcher)
				for _, s := range f.found {
					pos := fset.Position(s.pos)
					pos.Filename = file.Name
					out = append(out, Site{Key: NewKey(file.Name, d.name, s.expr, s.kind), Pos: pos})
				}
			}
		}
	}
	slices.SortStableFunc(out, func(a, b Site) int {
		return cmp.Or(
			cmp.Compare(a.Pos.Filename, b.Pos.Filename),
			cmp.Compare(a.Pos.Line, b.Pos.Line),
			cmp.Compare(a.Pos.Column, b.Pos.Column),
			cmp.Compare(a.Kind, b.Kind),
		)
	})
	return out
}

// CoreDecisionCount counts the core packages' decisions with no exemptions:
// binary operators of the set, Before/After calls on time.Time, bare if and
// tagless-case conditions without a site, and tagged switches.
func CoreDecisionCount(corePkgs []Package) int {
	n := 0
	for _, p := range corePkgs {
		f := &finder{info: p.Info}
		for _, file := range p.Files {
			f.decisions(file.Syntax)
		}
		n += len(f.found)
	}
	return n
}

// ShellCallsCore reports whether any shell package calls a function or method
// declared in a core package. Conversions do not count.
func ShellCallsCore(shellPkgs []Package, b Boundary) bool {
	for _, p := range shellPkgs {
		f := &finder{info: p.Info, boundary: b}
		for _, file := range p.Files {
			calls := false
			ast.Inspect(file.Syntax, func(n ast.Node) bool {
				if call, ok := n.(*ast.CallExpr); ok && f.coreCall(call) {
					calls = true
				}
				return !calls
			})
			if calls {
				return true
			}
		}
	}
	return false
}

// found is one decision before it has a file and a declaration.
type found struct {
	pos  token.Pos
	expr string
	kind string
}

// finder finds the decisions of one package. In the core it makes no
// exemptions; in the shell it exempts plumbing and dispatch on core results,
// and derived and comma hold the locals whose every assignment is a core
// result, or the ok of a comma-ok form.
type finder struct {
	info          *types.Info
	boundary      Boundary
	shell         map[string]bool
	ioFuncs       map[string]bool
	exempting     bool
	derived       map[*types.Var]bool
	ioParams      map[*types.Var]bool
	paramArgs     map[*types.Var][]ast.Expr
	rejectedFlags map[ast.Expr]bool
	comma         map[*types.Var]bool
	found         []found
}

func (f *finder) add(pos token.Pos, expr, kind string) {
	f.found = append(f.found, found{pos: pos, expr: expr, kind: kind})
}

// decisions finds the branch and switch decisions under n.
func (f *finder) decisions(n ast.Node) {
	ast.Inspect(n, func(n ast.Node) bool {
		switch x := n.(type) {
		case *ast.BinaryExpr:
			if f.branchSite(x) {
				f.add(x.OpPos, exprText(x), KindBranch)
			}
		case *ast.CallExpr:
			if f.timeOrder(x) {
				f.add(x.Pos(), exprText(x), KindBranch)
			}
		case *ast.IfStmt:
			f.bareCondition(x.Cond)
		case *ast.SwitchStmt:
			f.switchDecisions(x)
		}
		return true
	})
}

func (f *finder) switchDecisions(s *ast.SwitchStmt) {
	if s.Tag != nil {
		if !f.dispatch(s) {
			f.add(s.Pos(), "switch "+exprText(s.Tag), KindSwitch)
		}
		return
	}
	for _, stmt := range s.Body.List {
		clause, ok := stmt.(*ast.CaseClause)
		if !ok {
			continue
		}
		for _, e := range clause.List {
			f.bareCondition(e)
		}
	}
}

// branchOperator reports whether op is a comparison or logical operator that
// counts as a branch.
func branchOperator(op token.Token) bool {
	switch op {
	case token.EQL, token.NEQ, token.LSS, token.LEQ, token.GTR, token.GEQ, token.LAND, token.LOR:
		return true
	}
	return false
}

// timeOrder reports whether call is a call of the Before or After method of
// time.Time.
func (f *finder) timeOrder(call *ast.CallExpr) bool {
	fn := f.callee(call)
	if fn == nil {
		return false
	}
	switch fn.FullName() {
	case "(time.Time).Before", "(time.Time).After":
		return true
	}
	return false
}

// bareCondition counts a condition that holds no branch site as one branch.
func (f *finder) bareCondition(cond ast.Expr) {
	if cond == nil || f.holdsSite(cond) || f.exempt(cond) {
		return
	}
	f.add(cond.Pos(), exprText(cond), KindBranch)
}

// holdsSite reports whether e holds a branch site outside func literals.
func (f *finder) holdsSite(e ast.Expr) bool {
	held := false
	ast.Inspect(e, func(n ast.Node) bool {
		switch x := n.(type) {
		case *ast.FuncLit:
			return false
		case *ast.BinaryExpr:
			held = held || f.branchSite(x)
		case *ast.CallExpr:
			held = held || f.timeOrder(x)
		}
		return !held
	})
	return held
}

// callee is the function or method call calls, or nil for a conversion, a
// builtin, or a call of a func value.
func (f *finder) callee(call *ast.CallExpr) *types.Func {
	fun := ast.Unparen(call.Fun)
	switch x := fun.(type) {
	case *ast.IndexExpr:
		fun = x.X
	case *ast.IndexListExpr:
		fun = x.X
	}
	fn, _ := f.info.ObjectOf(identOf(fun)).(*types.Func)
	return fn
}

// exprText is e as gofmt prints it, func literal bodies and composite literal
// elements included, so two different expressions get two different keys.
// NewKey escapes the line breaks and TABs of a multi-line literal.
func exprText(e ast.Expr) string {
	var text bytes.Buffer
	if err := printer.Fprint(&text, token.NewFileSet(), e); err != nil {
		return types.ExprString(e)
	}
	return text.String()
}

// identOf is the name e refers to: e itself or the name a selector selects,
// or nil.
func identOf(e ast.Expr) *ast.Ident {
	switch x := ast.Unparen(e).(type) {
	case *ast.Ident:
		return x
	case *ast.SelectorExpr:
		return x.Sel
	}
	return nil
}

// nest finds the nesting sites under n, which sits depth levels deep in its
// function: each counted if, switch, for, or range at the second level or
// deeper. A func literal starts again at level 0.
func (f *finder) nest(n ast.Node, depth int) {
	ast.Inspect(n, func(n ast.Node) bool {
		switch s := n.(type) {
		case *ast.FuncLit:
			f.nest(s.Body, 0)
		case *ast.IfStmt:
			f.nestIf(s, depth)
		case *ast.SwitchStmt:
			expr := "switch"
			if s.Tag != nil {
				expr += " " + exprText(s.Tag)
			}
			f.nestParts(depth, s.Init, s.Tag)
			f.nest(s.Body, f.level(s, depth, f.switchCounts(s), expr))
		case *ast.ForStmt:
			expr := "for"
			if s.Cond != nil {
				expr += " " + exprText(s.Cond)
			}
			f.nestParts(depth, s.Init, s.Cond, s.Post)
			f.nest(s.Body, f.level(s, depth, true, expr))
		case *ast.RangeStmt:
			f.nestParts(depth, s.Key, s.Value, s.X)
			f.nest(s.Body, f.level(s, depth, true, "range "+exprText(s.X)))
		default:
			return true
		}
		return false
	})
}

// nestIf nests an if chain: every body of the if, its else ifs, and its else
// sits one level deeper when any condition in the chain counts. Each if whose
// own condition counts is one site at the second level or deeper.
func (f *finder) nestIf(s *ast.IfStmt, depth int) {
	level := depth
	if f.chainCounts(s) {
		level++
	}
	for s != nil {
		if !f.exempt(s.Cond) && level >= 2 {
			f.add(s.Pos(), "if "+exprText(s.Cond), KindNesting)
		}
		f.nestParts(depth, s.Init, s.Cond)
		f.nest(s.Body, level)
		if block, ok := s.Else.(*ast.BlockStmt); ok {
			f.nest(block, level)
		}
		s, _ = s.Else.(*ast.IfStmt)
	}
}

// chainCounts reports whether any condition of an if chain counts.
func (f *finder) chainCounts(s *ast.IfStmt) bool {
	for ; s != nil; s, _ = s.Else.(*ast.IfStmt) {
		if !f.exempt(s.Cond) {
			return true
		}
	}
	return false
}

// switchCounts reports whether a switch is a level: a tagged switch that is
// no dispatch, or a tagless switch with a case condition that counts.
func (f *finder) switchCounts(s *ast.SwitchStmt) bool {
	if s.Tag != nil {
		return !f.dispatch(s)
	}
	for _, stmt := range s.Body.List {
		clause, ok := stmt.(*ast.CaseClause)
		if ok && slices.ContainsFunc(clause.List, func(e ast.Expr) bool { return !f.exempt(e) }) {
			return true
		}
	}
	return false
}

// nestParts nests the parts of a statement other than its body, which hold
// func literals at most.
func (f *finder) nestParts(depth int, parts ...ast.Node) {
	for _, p := range parts {
		if p != nil {
			f.nest(p, depth)
		}
	}
}

// level is the level of the body of stmt, which sits depth levels deep: one
// deeper when stmt counts. A counted stmt at the second level or deeper is a
// nesting site.
func (f *finder) level(stmt ast.Stmt, depth int, counts bool, expr string) int {
	if !counts {
		return depth
	}
	level := depth + 1
	if level >= 2 {
		f.add(stmt.Pos(), expr, KindNesting)
	}
	return level
}

// branchSite reports whether e is a branch site: a comparison or logical
// operator no exemption covers.
func (f *finder) branchSite(e *ast.BinaryExpr) bool {
	return branchOperator(e.Op) && !f.exemptOperator(e)
}

// exemptOperator reports whether the shell may make the comparison e: an
// error compared with nil (E1), a core result compared with a core choice
// (E2), or a logical operator on two exempt sides (E7).
func (f *finder) exemptOperator(e *ast.BinaryExpr) bool {
	if !f.exempting {
		return false
	}
	if f.rejectedFlags[e] {
		return true
	}
	switch e.Op {
	case token.LAND, token.LOR:
		return f.exempt(e.X) && f.exempt(e.Y)
	case token.EQL, token.NEQ:
		return f.errorNil(e.X, e.Y) || f.errorNil(e.Y, e.X) ||
			(f.coreChoice(e.X) && f.derives(e.Y)) || (f.coreChoice(e.Y) && f.derives(e.X))
	}
	return false
}

// exempt reports whether the shell may branch on cond (E1 to E7), looking
// through parentheses and !. cond is a bool, so a cond that derives from a
// core result is a bool core result (E4).
func (f *finder) exempt(cond ast.Expr) bool {
	if !f.exempting {
		return false
	}
	cond = stripNot(cond)
	switch x := cond.(type) {
	case *ast.BinaryExpr:
		return f.exemptOperator(x)
	case *ast.CallExpr:
		if fn := f.callee(x); fn != nil && (f.inCore(fn.Pkg()) || errorClassifier(fn.FullName())) {
			return true
		}
	case *ast.Ident:
		if v, ok := f.info.ObjectOf(x).(*types.Var); ok && f.comma[v] {
			return true
		}
	}
	return f.derives(cond)
}

// dispatch reports whether s switches over a core result with core choices
// as every case value.
func (f *finder) dispatch(s *ast.SwitchStmt) bool {
	if !f.exempting || !f.derives(s.Tag) {
		return false
	}
	for _, stmt := range s.Body.List {
		clause, ok := stmt.(*ast.CaseClause)
		if !ok {
			continue
		}
		for _, e := range clause.List {
			if !f.coreChoice(e) {
				return false
			}
		}
	}
	return true
}

func stripNot(e ast.Expr) ast.Expr {
	for {
		e = ast.Unparen(e)
		not, ok := e.(*ast.UnaryExpr)
		if !ok || not.Op != token.NOT {
			return e
		}
		e = not.X
	}
}

func (f *finder) errorNil(maybeNil, other ast.Expr) bool {
	return f.info.Types[maybeNil].IsNil() && types.Identical(f.info.TypeOf(other), types.Universe.Lookup("error").Type())
}

// coreChoice reports whether e names a package-level const or var the core
// declares.
func (f *finder) coreChoice(e ast.Expr) bool {
	obj := f.info.ObjectOf(identOf(e))
	switch obj.(type) {
	case *types.Const, *types.Var:
		return f.inCore(obj.Pkg()) && obj.Pkg().Scope().Lookup(obj.Name()) == obj
	}
	return false
}

func (f *finder) inCore(pkg *types.Package) bool {
	return pkg != nil && f.boundary.Core[pkg.Path()]
}

// coreCall reports whether call calls a function or method the core declares.
func (f *finder) coreCall(call *ast.CallExpr) bool {
	fn := f.callee(call)
	return fn != nil && f.inCore(fn.Pkg())
}

// errorClassifier reports whether the function of that full name is one of
// the standard library's error classifiers.
func errorClassifier(fullName string) bool {
	switch fullName {
	case "errors.Is", "errors.As", "os.IsNotExist", "os.IsExist", "os.IsPermission", "os.IsTimeout":
		return true
	}
	return false
}

// derives reports whether e derives from a core result: a core call, a field,
// element, or pointee of one, or a local whose every assignment derives.
func (f *finder) derives(e ast.Expr) bool {
	switch x := ast.Unparen(e).(type) {
	case *ast.CallExpr:
		return f.coreCall(x)
	case *ast.SelectorExpr:
		sel, ok := f.info.Selections[x]
		return ok && sel.Kind() == types.FieldVal && f.derives(x.X)
	case *ast.IndexExpr:
		return f.derives(x.X)
	case *ast.StarExpr:
		return f.derives(x.X)
	case *ast.Ident:
		v, ok := f.info.ObjectOf(x).(*types.Var)
		return ok && f.derived[v]
	}
	return false
}

// origin is one assignment to a local: the value assigned, nil when it is
// unknown (a parameter, a zero value, an update in place), or the ok of a
// comma-ok form. A write to a field, element, or pointee of the local is an
// origin too, but it never defines the local.
type origin struct {
	value ast.Expr
	comma bool
	write bool
}

// shellFinder makes the finder for a shell package, with its locals traced
// to their assignments.
func shellFinder(p Package, b Boundary) *finder {
	f := &finder{info: p.Info, boundary: b, exempting: true, ioParams: map[*types.Var]bool{}, paramArgs: map[*types.Var][]ast.Expr{}, rejectedFlags: map[ast.Expr]bool{}}
	origins := map[*types.Var][]origin{}
	for _, file := range p.Files {
		ast.Inspect(file.Syntax, func(n ast.Node) bool {
			f.collect(n, origins)
			if call, ok := n.(*ast.CallExpr); ok {
				f.recordParamArgs(call, p.Types)
			}
			return true
		})
	}
	for param := range f.paramArgs {
		if len(origins[param]) != 1 {
			delete(f.paramArgs, param)
		}
	}
	f.trace(origins)
	return f
}

func (f *finder) collect(n ast.Node, origins map[*types.Var][]origin) {
	switch s := n.(type) {
	case *ast.IfStmt:
		if f.rejectsFlags(s) {
			f.rejectedFlags[ast.Unparen(s.Cond)] = true
		}
	case *ast.FuncDecl:
		f.recordUnknown(origins, s.Recv)
	case *ast.FuncType:
		f.recordUnknown(origins, s.Params, s.Results)
	case *ast.AssignStmt:
		f.record(origins, s.Lhs, f.assigned(s.Lhs, s.Rhs, s.Tok))
	case *ast.ValueSpec:
		names := make([]ast.Expr, 0, len(s.Names))
		for _, n := range s.Names {
			names = append(names, n)
		}
		f.record(origins, names, f.assigned(names, s.Values, token.DEFINE))
	case *ast.RangeStmt:
		f.record(origins, []ast.Expr{s.Key, s.Value}, []origin{{value: s.X}, {value: s.X}})
	case *ast.IncDecStmt:
		f.record(origins, []ast.Expr{s.X}, []origin{{}})
	case *ast.UnaryExpr:
		if s.Op == token.AND {
			f.record(origins, []ast.Expr{s.X}, []origin{{}})
		}
	}
}

// assigned is what an assignment gives each name on its left.
func (f *finder) assigned(lhs, rhs []ast.Expr, tok token.Token) []origin {
	out := make([]origin, len(lhs))
	if tok != token.ASSIGN && tok != token.DEFINE {
		return out
	}
	switch {
	case len(lhs) == len(rhs):
		for i := range out {
			out[i].value = rhs[i]
		}
	case len(rhs) == 1:
		for i := range out {
			out[i].value = rhs[0]
		}
		if len(lhs) == 2 && commaOk(rhs[0]) {
			out[1] = origin{comma: true}
		}
	}
	return out
}

// commaOk reports whether e is a type assertion or a receive, whose ok is
// plumbing. The ok of a map index is not: it is the map's value, exempt only
// when the map derives from a core result.
func commaOk(e ast.Expr) bool {
	switch x := ast.Unparen(e).(type) {
	case *ast.TypeAssertExpr:
		return true
	case *ast.UnaryExpr:
		return x.Op == token.ARROW
	}
	return false
}

func (f *finder) recordUnknown(origins map[*types.Var][]origin, lists ...*ast.FieldList) {
	for _, list := range lists {
		if list == nil {
			continue
		}
		for _, field := range list.List {
			for _, name := range field.Names {
				f.record(origins, []ast.Expr{name}, []origin{{}})
			}
		}
	}
}

// record adds each origin to the local that a write to its expression on the
// left changes. Package variables are not recorded: they never derive.
func (f *finder) record(origins map[*types.Var][]origin, lhs []ast.Expr, from []origin) {
	for i, e := range lhs {
		id := root(e)
		if id == nil {
			continue
		}
		v, ok := f.info.ObjectOf(id).(*types.Var)
		if !ok || v.Pkg() == nil || v.Pkg().Scope().Lookup(v.Name()) == v {
			continue
		}
		o := from[i]
		o.write = id != ast.Unparen(e)
		origins[v] = append(origins[v], o)
	}
}

// root is the variable a write to e changes: e itself when it names one, or
// the variable whose field, element, or pointee e is. It is nil when e reaches
// no name, such as a call or a literal.
func root(e ast.Expr) *ast.Ident {
	for {
		switch x := ast.Unparen(e).(type) {
		case *ast.Ident:
			return x
		case *ast.SelectorExpr:
			e = x.X
		case *ast.IndexExpr:
			e = x.X
		case *ast.StarExpr:
			e = x.X
		default:
			return nil
		}
	}
}

// trace finds the locals defined at least once whose every assignment derives
// from a core result, as the greatest fixed point (locals that only copy one
// another derive), and the locals whose every assignment is the ok of a
// comma-ok form. A local whose definition is not recorded, such as the
// variable of a type switch, has only writes and never derives.
func (f *finder) trace(origins map[*types.Var][]origin) {
	f.derived = map[*types.Var]bool{}
	f.comma = map[*types.Var]bool{}
	for v, os := range origins {
		defined := slices.ContainsFunc(os, func(o origin) bool { return !o.write })
		if defined && !slices.ContainsFunc(os, func(o origin) bool { return o.value == nil }) {
			f.derived[v] = true
		}
		f.comma[v] = !slices.ContainsFunc(os, func(o origin) bool { return !o.comma })
	}
	for changed := true; changed; {
		changed = false
		for v := range f.derived {
			if slices.ContainsFunc(origins[v], func(o origin) bool { return !f.derives(o.value) }) {
				delete(f.derived, v)
				changed = true
			}
		}
	}
}

// declaration is a top-level declaration and the name the decision list
// gives it: Func, Recv.Method, the names of a var or const spec joined with
// ", ", or a type name.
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
			if d.Recv != nil {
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
			return exprText(e)
		}
	}
}
