package core

import (
	"go/ast"
	"go/token"
	"go/types"
	"strconv"
)

// Paths is the set of states the paths reaching a point can be in. A state
// sums up one path: s0 nothing yet, s1 I/O seen, s2 a core call after I/O,
// s3 I/O after s2. Merging paths takes the union, so two paths never combine
// into a state neither of them is in.
type Paths uint8

const (
	s0 Paths = 1 << iota
	s1
	s2
	s3
)

// Entry is the paths at the start of a function body.
const Entry = s0

// Pingpong reports whether a core call reached by p closes a round trip.
func (p Paths) Pingpong() bool { return p&s3 != 0 }

// AfterIO is the paths after an I/O call.
func (p Paths) AfterIO() Paths {
	var out Paths
	if p&(s0|s1) != 0 {
		out |= s1
	}
	if p&(s2|s3) != 0 {
		out |= s3
	}
	return out
}

// AfterCore is the paths after a core call.
func (p Paths) AfterCore() Paths {
	var out Paths
	if p&s0 != 0 {
		out |= s0
	}
	if p&(s1|s2|s3) != 0 {
		out |= s2
	}
	return out
}

// jump collects the paths that leave a loop, switch, or select by break, or
// go back to a loop's head by continue.
type jump struct {
	label       string
	loop        bool
	brk, resume Paths
}

type pathWalk struct {
	f       *finder
	flagged map[*ast.CallExpr]bool
	jumps   []*jump
	label   string
	through Paths
}

func (f *finder) pingpong(n ast.Node) {
	w := &pathWalk{f: f, flagged: map[*ast.CallExpr]bool{}}
	ast.Inspect(n, func(n ast.Node) bool {
		switch fn := n.(type) {
		case *ast.FuncDecl:
			if fn.Body != nil {
				w.list(fn.Body.List, Entry)
			}
		case *ast.FuncLit:
			w.list(fn.Body.List, Entry)
		}
		return true
	})
}

func (w *pathWalk) calls(n ast.Node, in Paths) Paths {
	if n == nil {
		return in
	}
	w.f.syncCalls(n, func(call *ast.CallExpr) {
		switch {
		case w.f.ioCall(call):
			in = in.AfterIO()
		case w.f.coreCall(call):
			if in.Pingpong() && !w.flagged[call] {
				w.flagged[call] = true
				w.f.add(call.Pos(), exprText(call), KindPingpong)
			}
			in = in.AfterCore()
		}
	})
	return in
}

func (w *pathWalk) list(stmts []ast.Stmt, in Paths) Paths {
	for _, s := range stmts {
		in = w.stmt(s, in)
	}
	return in
}

func (w *pathWalk) stmt(s ast.Stmt, in Paths) Paths {
	if label, ok := s.(*ast.LabeledStmt); ok {
		// A goto may arrive from a path this walk does not follow.
		w.label = label.Label.Name
		return w.stmt(label.Stmt, in|Entry)
	}
	label := w.label
	w.label = ""
	if in == 0 {
		return 0
	}
	switch s := s.(type) {
	case *ast.ExprStmt:
		in = w.calls(s.X, in)
		if w.panics(s.X) {
			return 0
		}
		return in
	case *ast.AssignStmt, *ast.DeclStmt, *ast.IncDecStmt, *ast.SendStmt:
		return w.calls(s, in)
	case *ast.GoStmt:
		return w.deferred(s.Call, in)
	case *ast.DeferStmt:
		return w.deferred(s.Call, in)
	case *ast.ReturnStmt:
		w.calls(s, in)
		return 0
	case *ast.BranchStmt:
		w.branch(s, in)
		return 0
	case *ast.BlockStmt:
		return w.list(s.List, in)
	case *ast.IfStmt:
		return w.ifStmt(s, in)
	case *ast.ForStmt:
		return w.forStmt(s, label, in)
	case *ast.RangeStmt:
		return w.rangeStmt(s, label, in)
	case *ast.SwitchStmt:
		return w.switchStmt(label, s.Init, s.Tag, s.Body.List, in)
	case *ast.TypeSwitchStmt:
		// The case types hold no calls, so the switch rules apply as they are.
		return w.switchStmt(label, s.Init, s.Assign, s.Body.List, in)
	case *ast.SelectStmt:
		return w.selectStmt(s, label, in)
	}
	return in
}

// deferred evaluates the function value and the arguments now; the call
// itself runs later.
func (w *pathWalk) deferred(call *ast.CallExpr, in Paths) Paths {
	return w.exprs(call.Args, w.calls(call.Fun, in))
}

func (w *pathWalk) panics(e ast.Expr) bool {
	call, ok := ast.Unparen(e).(*ast.CallExpr)
	if !ok {
		return false
	}
	b, ok := w.f.info.ObjectOf(identOf(call.Fun)).(*types.Builtin)
	return ok && b.Name() == "panic"
}

func (w *pathWalk) branch(s *ast.BranchStmt, in Paths) {
	switch s.Tok {
	case token.FALLTHROUGH:
		w.through |= in
	case token.BREAK, token.CONTINUE:
		for i := len(w.jumps) - 1; i >= 0; i-- {
			j := w.jumps[i]
			if s.Label != nil && s.Label.Name != j.label || s.Tok == token.CONTINUE && !j.loop {
				continue
			}
			if s.Tok == token.BREAK {
				j.brk |= in
			} else {
				j.resume |= in
			}
			return
		}
	}
}

func (w *pathWalk) push(label string, loop bool) *jump {
	j := &jump{label: label, loop: loop}
	w.jumps = append(w.jumps, j)
	return j
}

func (w *pathWalk) pop() { w.jumps = w.jumps[:len(w.jumps)-1] }

// truth is the value of a constant condition, and whether it is one. A
// condition is boolean, so its constant value is true or false.
func (w *pathWalk) truth(cond ast.Expr) (value, known bool) {
	v := w.f.info.Types[cond].Value
	if v == nil {
		return false, false
	}
	return v.ExactString() == "true", true
}

func (w *pathWalk) ifStmt(s *ast.IfStmt, in Paths) Paths {
	in = w.calls(s.Cond, w.stmt(s.Init, in))
	value, known := w.truth(s.Cond)
	var out Paths
	if !known || value {
		out |= w.list(s.Body.List, in)
	}
	if !known || !value {
		if s.Else != nil {
			out |= w.stmt(s.Else, in)
		} else {
			out |= in
		}
	}
	return out
}

// exprs evaluates es in order; an absent one is skipped.
func (w *pathWalk) exprs(es []ast.Expr, in Paths) Paths {
	for _, e := range es {
		in = w.calls(e, in)
	}
	return in
}

// loop runs body from the head until the head stops changing, so a round
// trip that takes two iterations is found. The head only gains states, and
// there are four, so the fifth round finds it settled. enter is evaluated
// before each iteration, and ends collects the paths at the end of each.
func (w *pathWalk) loop(j *jump, in Paths, enter []ast.Expr, post ast.Stmt, body *ast.BlockStmt) (head, ends Paths) {
	head = in
	for range 5 {
		next := w.exprs(enter, head)
		end := w.stmt(post, w.list(body.List, next)|j.resume)
		ends |= end
		if head|end == head {
			break
		}
		head |= end
	}
	return head, ends
}

func (w *pathWalk) forStmt(s *ast.ForStmt, label string, in Paths) Paths {
	in = w.stmt(s.Init, in)
	value, known := w.truth(s.Cond)
	if known && !value {
		return w.calls(s.Cond, in)
	}
	j := w.push(label, true)
	defer w.pop()
	head, _ := w.loop(j, in, []ast.Expr{s.Cond}, s.Post, s.Body)
	if s.Cond == nil || known {
		return j.brk
	}
	return w.calls(s.Cond, head) | j.brk
}

func (w *pathWalk) rangeStmt(s *ast.RangeStmt, label string, in Paths) Paths {
	in = w.calls(s.X, in)
	vars := []ast.Expr{s.Key, s.Value}
	j := w.push(label, true)
	defer w.pop()
	if n, known := w.iterations(s.X); known {
		switch {
		case n <= 0:
			return in
		case n == 1:
			return w.list(s.Body.List, w.exprs(vars, in)) | j.resume | j.brk
		default:
			_, ends := w.loop(j, in, vars, nil, s.Body)
			return ends | j.brk
		}
	}
	head, _ := w.loop(j, in, vars, nil, s.Body)
	return head | j.brk
}

// iterations is how many times a range runs when that is fixed: the length
// of an array, the value of an integer constant, or the number of runes in a
// string constant. An integer too large for int64 is not known.
func (w *pathWalk) iterations(x ast.Expr) (n int64, known bool) {
	if array, ok := w.f.info.TypeOf(x).Underlying().(*types.Array); ok {
		return array.Len(), true
	}
	v := w.f.info.Types[x].Value
	if v == nil {
		return 0, false
	}
	if text, err := strconv.Unquote(v.ExactString()); err == nil {
		return int64(len([]rune(text))), true
	}
	n, err := strconv.ParseInt(v.ExactString(), 10, 64)
	return n, err == nil
}

// switchStmt runs the case expressions in order on one running set. A
// clause matches at the first expression equal to the tag, so it starts
// from the sets after each of its expressions, and default starts after all
// of them. Without default the switch can be skipped. Without a tag, a
// constant case keeps only its live edge, as in an if.
func (w *pathWalk) switchStmt(label string, init ast.Stmt, tag ast.Node, clauses []ast.Stmt, in Paths) Paths {
	running := w.calls(tag, w.stmt(init, in))
	starts := make([]Paths, len(clauses))
	hasDefault := false
	for i, c := range clauses {
		cc := c.(*ast.CaseClause)
		if cc.List == nil {
			hasDefault = true
			continue
		}
		for _, e := range cc.List {
			running = w.calls(e, running)
			value, known := w.truth(e)
			known = known && tag == nil
			if !known || value {
				starts[i] |= running
			}
			if known && value {
				running = 0
			}
		}
	}
	for i, c := range clauses {
		if c.(*ast.CaseClause).List == nil {
			starts[i] = running
		}
	}
	out := w.clauses(label, clauses, starts)
	if !hasDefault {
		out |= running
	}
	return out
}

// clauses walks each case body from its start, passes a fallthrough on to
// the next body, and returns the union of the paths that leave the switch.
func (w *pathWalk) clauses(label string, clauses []ast.Stmt, starts []Paths) Paths {
	j := w.push(label, false)
	defer w.pop()
	var out, carried Paths
	for i, c := range clauses {
		w.through = 0
		out |= w.list(c.(*ast.CaseClause).Body, starts[i]|carried)
		carried = w.through
	}
	return out | j.brk
}

// selectStmt evaluates every channel and sent value on entry, before a case
// is chosen. A receiving assignment happens only in the chosen case.
func (w *pathWalk) selectStmt(s *ast.SelectStmt, label string, in Paths) Paths {
	for _, c := range s.Body.List {
		switch comm := c.(*ast.CommClause).Comm.(type) {
		case *ast.AssignStmt:
			in = w.exprs(comm.Rhs, in)
		default:
			in = w.calls(comm, in)
		}
	}
	j := w.push(label, false)
	defer w.pop()
	var out Paths
	for _, c := range s.Body.List {
		cc := c.(*ast.CommClause)
		start := in
		if assign, ok := cc.Comm.(*ast.AssignStmt); ok {
			start = w.exprs(assign.Lhs, start)
		}
		out |= w.list(cc.Body, start)
	}
	return out | j.brk
}

func (f *finder) syncCalls(n ast.Node, visit func(*ast.CallExpr)) {
	ast.Inspect(n, func(n ast.Node) bool {
		switch x := n.(type) {
		case *ast.FuncLit:
			return false
		case *ast.BinaryExpr:
			if x.Op == token.LAND || x.Op == token.LOR {
				f.syncCalls(x.X, visit)
				return false
			}
		case *ast.CallExpr:
			if f.info.Types[x].Value != nil {
				return false
			}
			f.syncCalls(x.Fun, visit)
			for _, arg := range x.Args {
				f.syncCalls(arg, visit)
			}
			visit(x)
			return false
		}
		return true
	})
}

// recordParamArgs records, for each parameter of a plain function of pkg,
// what this call passes it. A method expression has an extra receiver
// argument, and variadic arguments bind to a slice, so neither is recorded; a
// call whose arguments do not line up with the parameters records nil.
func (f *finder) recordParamArgs(call *ast.CallExpr, pkg *types.Package) {
	fn := f.callee(call)
	if fn == nil || fn.Pkg() != pkg {
		return
	}
	sig := fn.Signature()
	if sig.Recv() != nil || sig.Variadic() {
		return
	}
	for i := range sig.Params().Len() {
		var arg ast.Expr
		if len(call.Args) == sig.Params().Len() {
			arg = call.Args[i]
		}
		param := sig.Params().At(i)
		f.paramArgs[param] = append(f.paramArgs[param], arg)
	}
}
