package sourcegate

import (
	"maps"
	"slices"
	"strings"

	"github.com/hironow/skills/core-shell-gate/assets/core-shell-gate/core"
	ts "github.com/odvcencio/gotreesitter"
)

// jump collects the paths that leave a loop, a switch or a labeled
// statement by break, or go back to a loop's head by continue. plain marks a
// target of an unlabeled break.
type jump struct {
	label       string
	loop, plain bool
	brk, resume core.Paths
}

// tryFrame collects the paths that may leave a try body by an exception
// (raised), and by return, break or continue (left).
type tryFrame struct{ raised, left core.Paths }

type pathWalk struct {
	a       inspection
	decl    string
	flagged map[*ts.Node]bool
	jumps   []*jump
	tries   []*tryFrame
	label   string
	io      bool // whether some path makes an I/O call or waits on I/O
}

// afterIO is the paths after an I/O call or a wait on I/O.
func (w *pathWalk) afterIO(in core.Paths) core.Paths {
	w.io = true
	return in.AfterIO()
}

// walkPaths follows each path through one function body. A nested function
// is walked on its own, when visit reaches it.
func (a inspection) walkPaths(body syntax, decl string) {
	w := &pathWalk{a: a, decl: decl, flagged: map[*ts.Node]bool{}}
	w.node(body, core.Entry)
}

func walksPaths(kind string) bool {
	return slices.Contains([]string{"function_declaration", "generator_function_declaration", "method_definition", "arrow_function", "function_expression", "generator_function", "function_definition", "lambda"}, kind)
}

func (w *pathWalk) node(n syntax, in core.Paths) core.Paths {
	if n.Node == nil || in == 0 {
		return in
	}
	label := w.label
	w.label = ""
	switch k := n.kind(); k {
	case "comment", "function_declaration", "generator_function_declaration", "function_expression", "generator_function", "arrow_function", "class_declaration", "class", "method_definition",
		"function_definition", "class_definition", "decorated_definition", "lambda", "function_item", "closure_expression":
		return in
	case "block":
		if strings.HasSuffix(w.a.file, ".rs") {
			return w.rustBlock(n, in)
		}
	case "macro_invocation":
		if diverges(n) {
			w.raise(in)
			return 0
		}
		if rustImpureMacro(n) {
			return w.afterIO(in)
		}
	case "let_declaration":
		out := w.node(n.field("value"), in)
		w.node(n.field("alternative"), out) // A let-else block never completes.
		return out
	case "if_statement", "if_expression":
		return w.ifNode(n, in)
	case "for_statement":
		if n.field("right").Node != nil { // Python's for is over a collection.
			return w.iterate(n, label, in)
		}
		return w.forNode(n, label, in)
	case "for_in_statement", "for_expression":
		return w.iterate(n, labelOf(n, label), in)
	case "while_statement", "while_expression":
		return w.whileNode(n, labelOf(n, label), in)
	case "loop_expression":
		j := w.push(labelOf(n, label), true, true)
		defer w.pop()
		w.loop(j, in, syntax{}, syntax{}, n.field("body"))
		return j.brk
	case "do_statement":
		return w.doNode(n, label, in)
	case "switch_statement":
		return w.switchNode(n, label, in)
	case "try_statement":
		return w.tryNode(n, in)
	case "match_statement", "match_expression":
		return w.matchNode(n, in)
	case "labeled_statement":
		body := n.field("body")
		if slices.Contains([]string{"for_statement", "for_in_statement", "while_statement", "do_statement", "switch_statement"}, body.kind()) {
			w.label = n.field("label").text()
			return w.node(body, in)
		}
		j := w.push(n.field("label").text(), false, false)
		defer w.pop()
		return w.node(body, in) | j.brk
	case "return_statement", "return_expression", "throw_statement", "raise_statement":
		out := w.children(n, in)
		if k == "throw_statement" || k == "raise_statement" {
			w.raise(out)
		} else {
			w.leave(out)
		}
		return 0
	case "break_statement", "continue_statement", "break_expression", "continue_expression":
		w.branch(n, w.children(n, in))
		return 0
	case "ternary_expression", "conditional_expression", "boolean_operator", "binary_expression":
		return w.lazy(n, in)
	case "call_expression", "call":
		return w.call(n, in)
	case "await_expression", "await":
		before := w.children(n, in)
		out := before
		if !w.a.quietAwait(n) {
			out = w.afterIO(before)
		}
		w.raise(before | out)
		return out
	}
	return w.children(n, in)
}

// lazy walks an expression whose operands may not all run: the arms of ?:
// and of Python's conditional expression, and the right side of &&, ||, ??,
// and and or. Any other binary expression runs both sides.
func (w *pathWalk) lazy(n syntax, in core.Paths) core.Paths {
	switch n.kind() {
	case "ternary_expression":
		in = w.node(n.field("condition"), in)
		return w.node(n.field("consequence"), in) | w.node(n.field("alternative"), in)
	case "conditional_expression": // Python: a if condition else b
		in = w.node(n.child(1), in)
		return w.node(n.child(0), in) | w.node(n.child(2), in)
	case "binary_expression":
		if !slices.Contains([]string{"&&", "||", "??"}, n.field("operator").text()) {
			return w.children(n, in)
		}
	}
	in = w.node(n.field("left"), in)
	return in | w.node(n.field("right"), in)
}

func (w *pathWalk) children(n syntax, in core.Paths) core.Paths {
	if n.Node == nil {
		return in
	}
	for i := 0; i < n.NamedChildCount(); i++ {
		in = w.node(n.child(i), in)
	}
	return in
}

// call evaluates the callee and the arguments, then the call. Any call may
// throw, before or after it acts.
func (w *pathWalk) call(n syntax, in core.Paths) core.Paths {
	before := w.children(n, in)
	out := before
	switch {
	case w.a.ioCall(n):
		out = w.afterIO(before)
	case w.a.sequenceCoreCall(n):
		if before.Pingpong() && !w.flagged[n.Node] {
			w.flagged[n.Node] = true
			w.a.site(n, w.decl, core.KindPingpong)
		}
		out = before.AfterCore()
	}
	w.raise(before | out)
	return out
}

// fields lists the children under one field name, which may repeat.
func fields(n syntax, name string) []syntax {
	var out []syntax
	for i := 0; i < n.ChildCount(); i++ {
		if n.FieldNameForChild(i, n.lang) == name {
			out = append(out, syntax{n.Child(i), n.lang, n.src})
		}
	}
	return out
}

// ifNode tries each condition in order, through Python's elif clauses; the
// paths that fail all of them go to the else clause, or past the statement.
func (w *pathWalk) ifNode(n syntax, in core.Paths) core.Paths {
	in = w.node(n.field("condition"), in)
	out := w.node(n.field("consequence"), in)
	for _, alt := range fields(n, "alternative") {
		if alt.kind() == "elif_clause" {
			in = w.node(alt.field("condition"), in)
			out |= w.node(alt.field("consequence"), in)
			continue
		}
		return out | w.children(alt, in)
	}
	return out | in
}

// endless reports a loop condition that never ends the loop: an absent one or
// the constant true.
func endless(cond syntax) bool {
	switch c := unwrap(cond); c.kind() {
	case "empty_statement", "true":
		return true
	case "boolean_literal":
		return c.text() == "true"
	}
	return false
}

// diverges reports a Rust macro that never returns.
func diverges(n syntax) bool {
	parts := strings.Split(n.field("macro").text(), "::")
	return slices.Contains([]string{"panic", "unreachable", "todo", "unimplemented"}, parts[len(parts)-1])
}

func (w *pathWalk) push(label string, loop, plain bool) *jump {
	j := &jump{label: label, loop: loop, plain: plain}
	w.jumps = append(w.jumps, j)
	return j
}

func (w *pathWalk) pop() { w.jumps = w.jumps[:len(w.jumps)-1] }

// labelOf is a statement's own label, which TS/JS keep in a field and Rust
// in a child, or else the label given to it.
func labelOf(n syntax, given string) string {
	if l := n.field("label"); l.Node != nil {
		return l.text()
	}
	for i := 0; i < n.NamedChildCount(); i++ {
		if c := n.child(i); c.kind() == "label" {
			return c.text()
		}
	}
	return given
}

func (w *pathWalk) branch(n syntax, in core.Paths) {
	label := labelOf(n, "")
	resume := strings.HasPrefix(n.kind(), "continue")
	w.leave(in)
	for i := len(w.jumps) - 1; i >= 0; i-- {
		j := w.jumps[i]
		if label != "" && label != j.label || label == "" && !j.plain || resume && !j.loop {
			continue
		}
		if resume {
			j.resume |= in
		} else {
			j.brk |= in
		}
		return
	}
}

// loop runs body from the head until the head stops changing, so a round
// trip that takes two iterations is found. The head only gains states, and
// there are four, so the fifth round finds it settled. cond is evaluated
// before each iteration and step after it; ends collects the paths at the end
// of each.
func (w *pathWalk) loop(j *jump, in core.Paths, cond, step, body syntax) (head, ends core.Paths) {
	head = in
	for range 5 {
		end := w.node(step, w.node(body, w.node(cond, head))|j.resume)
		ends |= end
		if head|end == head {
			break
		}
		head |= end
	}
	return head, ends
}

func (w *pathWalk) forNode(n syntax, label string, in core.Paths) core.Paths {
	in = w.node(n.field("initializer"), in)
	cond := n.field("condition")
	j := w.push(label, true, true)
	defer w.pop()
	head, _ := w.loop(j, in, cond, n.field("increment"), n.field("body"))
	if endless(cond) {
		return j.brk
	}
	return w.node(cond, head) | j.brk
}

// iterate walks a loop over a collection, which is evaluated once. Python's
// else clause runs when the loop ends without break.
func (w *pathWalk) iterate(n syntax, label string, in core.Paths) core.Paths {
	collection := n.field("right")
	if collection.Node == nil {
		collection = n.field("value")
	}
	in = w.node(collection, in)
	j := w.push(label, true, true)
	defer w.pop()
	head, _ := w.loop(j, in, syntax{}, syntax{}, n.field("body"))
	return w.node(n.field("alternative"), head) | j.brk
}

func (w *pathWalk) whileNode(n syntax, label string, in core.Paths) core.Paths {
	cond := n.field("condition")
	j := w.push(label, true, true)
	defer w.pop()
	head, _ := w.loop(j, in, cond, syntax{}, n.field("body"))
	if endless(cond) {
		return j.brk
	}
	return w.node(n.field("alternative"), w.node(cond, head)) | j.brk
}

// doNode runs the body before the condition, so a do loop runs it at least
// once.
func (w *pathWalk) doNode(n syntax, label string, in core.Paths) core.Paths {
	cond := n.field("condition")
	j := w.push(label, true, true)
	defer w.pop()
	_, ends := w.loop(j, in, syntax{}, cond, n.field("body"))
	if endless(cond) {
		return j.brk
	}
	return ends | j.brk
}

// switchNode tries each case value in order. A case is entered after its own
// value, and a body without break falls into the next one; default is
// entered when every value has failed.
func (w *pathWalk) switchNode(n syntax, label string, in core.Paths) core.Paths {
	running := w.node(n.field("value"), in)
	j := w.push(label, false, true)
	defer w.pop()
	cases := n.field("body")
	starts := make([]core.Paths, cases.NamedChildCount())
	hasDefault := false
	for i := range starts {
		switch c := cases.child(i); c.kind() {
		case "switch_case":
			running = w.node(c.field("value"), running)
			starts[i] = running
		case "switch_default":
			hasDefault = true
		}
	}
	var through core.Paths
	for i := range starts {
		c := cases.child(i)
		switch c.kind() {
		case "switch_case":
			through |= starts[i]
		case "switch_default":
			through |= running
		default:
			continue
		}
		for _, s := range fields(c, "body") {
			through = w.node(s, through)
		}
	}
	out := through | j.brk
	if !hasDefault {
		out |= running
	}
	return out
}

func (w *pathWalk) raise(p core.Paths) {
	if len(w.tries) > 0 {
		w.tries[len(w.tries)-1].raised |= p
	}
}

func (w *pathWalk) leave(p core.Paths) {
	for _, t := range w.tries {
		t.left |= p
	}
}

// tryNode enters a handler from any point of the try body, and Python's else
// clause after the body. A Python handler names the exceptions it catches, so
// the body's may also escape it. The finally block runs after the body and
// the handlers, and also on the paths that leave them by an exception,
// return, break or continue; only the normal paths go on after it.
func (w *pathWalk) tryNode(n syntax, in core.Paths) core.Paths {
	var handlers []syntax
	var otherwise, finally syntax
	for i := 0; i < n.NamedChildCount(); i++ {
		switch c := n.child(i); c.kind() {
		case "catch_clause", "except_clause", "except_group_clause":
			handlers = append(handlers, c)
		case "else_clause":
			otherwise = c
		case "finally_clause":
			finally = c
		}
	}
	outer, body := &tryFrame{}, &tryFrame{}
	w.tries = append(w.tries, outer, body)
	out := w.node(n.field("body"), in)
	w.tries = w.tries[:len(w.tries)-1]
	out = w.children(otherwise, out)
	for _, h := range handlers {
		out |= w.handler(h, in|body.raised)
	}
	if len(handlers) == 0 || handlers[0].kind() != "catch_clause" {
		outer.raised |= body.raised
	}
	w.tries = w.tries[:len(w.tries)-1]
	escaped := outer.raised
	if finally.Node != nil {
		w.children(finally, out|escaped|outer.left)
		escaped = w.children(finally, escaped)
		out = w.children(finally, out)
	}
	w.raise(escaped)
	return out
}

// handler walks a catch clause with its parameter bound, or a Python except
// clause from its exception type.
func (w *pathWalk) handler(h syntax, in core.Paths) core.Paths {
	if h.kind() != "catch_clause" {
		return w.children(h, in)
	}
	saved := w.a
	w.a = w.a.localBindings(h)
	defer func() { w.a = saved }()
	return w.node(h.field("body"), in)
}

// matchNode tries each case in order; a case is entered when its pattern
// matches and its guard holds. Paths past the statement are those that match
// no case, unless the cases are exhaustive: a Rust match, or a Python case
// with no guard whose pattern always matches.
func (w *pathWalk) matchNode(n syntax, in core.Paths) core.Paths {
	subject := n.field("subject")
	if subject.Node == nil {
		subject = n.field("value")
	}
	running := w.node(subject, in)
	var out core.Paths
	exhaustive := n.kind() == "match_expression"
	cases := n.field("body")
	for i := 0; i < cases.NamedChildCount(); i++ {
		var guard, body syntax
		switch c := cases.child(i); c.kind() {
		case "case_clause":
			guard, body = c.field("guard"), c.field("consequence")
			exhaustive = exhaustive || guard.Node == nil && irrefutable(c)
		case "match_arm":
			guard, body = c.field("pattern").field("condition"), c.field("value")
		default:
			continue
		}
		start := w.node(guard, running)
		running |= start
		out |= w.node(body, start)
	}
	if !exhaustive {
		out |= running
	}
	return out
}

// irrefutable reports a Python case whose pattern always matches: the
// wildcard or a bare capture name.
func irrefutable(c syntax) bool {
	var patterns []syntax
	for i := 0; i < c.NamedChildCount(); i++ {
		if p := c.child(i); p.kind() == "case_pattern" {
			patterns = append(patterns, p)
		}
	}
	if len(patterns) != 1 {
		return false
	}
	p := patterns[0]
	return p.NamedChildCount() == 0 || p.NamedChildCount() == 1 && p.child(0).kind() == "dotted_name" && !strings.Contains(p.child(0).text(), ".")
}

// rustBlock walks a Rust block with its own imports, which apply to the whole
// block, and drops a name from them once a let binds it.
func (w *pathWalk) rustBlock(n syntax, in core.Paths) core.Paths {
	saved := w.a
	defer func() { w.a = saved }()
	w.a.bindings = maps.Clone(w.a.bindings)
	for i := 0; i < n.NamedChildCount(); i++ {
		if c := n.child(i); c.kind() == "use_declaration" {
			w.a.rustUse(c.field("argument"), "")
		}
	}
	for i := 0; i < n.NamedChildCount(); i++ {
		c := n.child(i)
		in = w.node(c, in)
		if c.kind() == "let_declaration" {
			w.a.removeNames(c.field("pattern"))
		}
	}
	return in
}
