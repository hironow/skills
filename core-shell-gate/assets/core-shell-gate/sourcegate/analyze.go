package sourcegate

import (
	"fmt"
	"go/token"
	"path"
	"slices"
	"strings"

	"github.com/hironow/skills/core-shell-gate/assets/core-shell-gate/core"
	ts "github.com/odvcencio/gotreesitter"
)

func (r *findings) inspect(file string, src []byte, pure map[string]bool, allow []string) error {
	lang := grammar(file)
	tree, err := ts.NewParser(lang).Parse(src)
	if err != nil {
		return fmt.Errorf("%s: %w", file, err)
	}
	defer tree.Release()
	root := syntax{tree.RootNode(), lang, src}
	if root.Node == nil || root.HasErrorOrMissing() || int(root.EndByte()) != len(src) {
		return fmt.Errorf("%s: incomplete or invalid syntax", file)
	}
	a := inspection{r, file, pure, allow, map[string]string{}, nil, map[string]bool{}}
	if path.Ext(file) == ".rs" {
		a.rustBlock(root, "<module>", 0)
		return nil
	}
	if !pure[file] {
		a.ioBuiltins()
	}
	for i := 0; i < root.NamedChildCount(); i++ {
		if !pure[file] {
			stmt := root.child(i)
			a.readImport(stmt)
			a.commonJS(stmt)
		}
	}
	a.invalidateBindings(root)
	if !pure[file] {
		a.fileEffects(root)
	}
	a.visit(root, "<module>", 0)
	return nil
}

func (a inspection) site(n syntax, decl, kind string) {
	a.sites = append(a.sites, core.Site{Key: core.NewKey(a.file, decl, n.text(), kind), Pos: token.Position{Filename: a.file, Line: n.line()}})
}

func (a inspection) visit(n syntax, decl string, depth int) {
	k := n.kind()
	if k == "class_declaration" || k == "class_definition" || k == "class" {
		a.methods = methodsOf(n.field("name").text(), n.field("body"))
	}
	switch k {
	case "function_declaration", "function_definition", "method_definition", "generator_function_declaration", "class_declaration", "class_definition":
		decl = n.field("name").text()
		a = a.localBindings(n)
		depth = 0
	case "arrow_function", "lambda", "function_expression", "generator_function":
		a = a.localBindings(n)
		depth = 0
		if decl == "<module>" && !a.pure[a.file] {
			if name := callbackName(n); name != "" {
				decl = name
			}
		}
	case "catch_clause":
		a = a.localBindings(n)
	case "variable_declarator":
		if n.field("value").kind() == "arrow_function" {
			decl = n.field("name").text()
			depth = 0
		}
	}
	if !a.pure[a.file] && decl != "<module>" && walksPaths(k) {
		a.walkPaths(n.field("body"), decl)
	}
	if a.pure[a.file] {
		a.purity(n, decl)
	} else {
		a.sqlLiteral(n, decl)
		if a.coreCall(n) {
			a.calls = true
		}
	}
	expr, kind := decision(n)
	if expr.Node != nil {
		if a.pure[a.file] {
			a.decides = true
		} else if !a.actsOnCore(n, expr) {
			a.site(expr, decl, kind)
		}
	}
	if isControl(k) {
		condition := unwrap(n.field("condition"))
		if condition.Node == nil {
			condition = expr
		}
		if depth > 0 && !a.pure[a.file] && condition.Node != nil && !a.actsOnCore(n, condition) {
			a.site(condition, decl, core.KindNesting)
		}
		depth++
	}
	for i := 0; i < n.NamedChildCount(); i++ {
		a.visit(n.child(i), decl, depth)
	}
}

// An adjacent assignment in the same block supplies an unmodified core answer.
func (a inspection) actsOnCore(control, expr syntax) bool {
	expr = unwrap(expr)
	if a.coreCall(expr) {
		return true
	}
	if control.kind() == "do_statement" || expr.kind() != "identifier" || !isControl(control.kind()) {
		return false
	}
	before := control.PrevSibling()
	if before == nil {
		return false
	}
	stmt := syntax{before, expr.lang, expr.src}
	if stmt.kind() == "assignment" {
		return stmt.field("left").text() == expr.text() && a.coreCall(stmt.field("right"))
	}
	if stmt.NamedChildCount() != 1 {
		return false
	}
	assignment := stmt.child(0)
	switch assignment.kind() {
	case "variable_declarator":
		return assignment.field("name").text() == expr.text() && a.coreCall(assignment.field("value"))
	case "assignment":
		return assignment.field("left").text() == expr.text() && a.coreCall(assignment.field("right"))
	}
	return false
}

func unwrap(n syntax) syntax {
	for n.kind() == "parenthesized_expression" {
		n = n.child(0)
	}
	return n
}

func isControl(k string) bool {
	return slices.Contains([]string{"if_statement", "elif_clause", "while_statement", "do_statement", "for_statement", "switch_statement", "match_statement"}, k)
}

func decision(n syntax) (syntax, string) {
	switch n.kind() {
	case "if_statement", "elif_clause", "while_statement", "do_statement", "for_statement", "ternary_expression":
		c := unwrap(n.field("condition"))
		// The comparison itself supplies the decision key.
		if operatorDecision(c) {
			return syntax{}, ""
		}
		return c, core.KindBranch
	case "conditional_expression":
		c := n.child(1)
		if operatorDecision(c) {
			return syntax{}, ""
		}
		return c, core.KindBranch
	case "switch_statement":
		return unwrap(n.field("value")), core.KindSwitch
	case "match_statement":
		return n.field("subject"), core.KindSwitch
	}
	if operatorDecision(n) {
		return n, core.KindBranch
	}
	return syntax{}, ""
}

func operatorDecision(n syntax) bool {
	switch n.kind() {
	case "comparison_operator", "boolean_operator", "not_operator":
		return true
	case "binary_expression", "unary_expression":
		return slices.Contains([]string{"==", "===", "!=", "!==", "<", "<=", ">", ">=", "&&", "||", "!", "??", "in", "instanceof"}, n.field("operator").text())
	}
	return false
}

func (a inspection) purity(n syntax, decl string) {
	switch n.kind() {
	case "import_statement", "import_from_statement":
		a.readImport(n)
	case "call", "call_expression", "new_expression":
		name := n.field("function").text()
		if name == "" {
			name = n.field("constructor").text()
		}
		if name == "require" && n.kind() == "call_expression" {
			args := n.field("arguments")
			if args.NamedChildCount() == 1 && args.child(0).kind() == "string" {
				a.importAllowed(n, strings.Trim(args.child(0).text(), "'\""))
				return
			}
		}
		if impureCall(name) {
			a.violation(n, "symbol", name)
		}
	case "await", "await_expression", "async", "global_statement", "nonlocal_statement":
		a.violation(n, "state or concurrency", n.kind())
	case "function_type", "callable_type":
		a.violation(n, "input", n.text())
	case "type":
		if strings.HasPrefix(n.text(), "Callable[") || strings.HasPrefix(n.text(), "typing.Callable[") {
			a.violation(n, "input", n.text())
		}
	case "assignment":
		if decl == "<module>" && (n.field("left").text() != strings.ToUpper(n.field("left").text()) || mutableLiteral(n.field("right"))) {
			a.violation(n, "module state", n.field("left").text())
		}
	case "variable_declarator":
		if decl == "<module>" && mutableLiteral(n.field("value")) {
			a.violation(n, "module state", n.field("name").text())
		}
	case "lexical_declaration", "variable_declaration":
		if decl == "<module>" && !strings.HasPrefix(n.text(), "const ") {
			a.violation(n, "module state", n.child(0).field("name").text())
		}
	}
}

func mutableLiteral(n syntax) bool {
	return slices.Contains([]string{"array", "object", "list", "dictionary", "set", "list_comprehension", "set_comprehension", "dictionary_comprehension"}, n.kind())
}

// The names core may not call: each name, and each name that starts with a
// prefix.
var (
	impureNames    = []string{"print", "open", "input", "exec", "eval", "__import__", "require", "import", "fetch", "Date", "Date.now", "performance.now", "Math.random", "setTimeout", "setInterval", "queueMicrotask"}
	impurePrefixes = []string{"os.", "sys.", "time.", "random.", "datetime.datetime.now", "datetime.now", "console.", "process.", "Bun.", "Deno.", "crypto.", "window.", "document.", "globalThis."}
)

func impureCall(name string) bool {
	if slices.Contains(impureNames, name) {
		return true
	}
	for _, prefix := range impurePrefixes {
		if strings.HasPrefix(name, prefix) {
			return true
		}
	}
	return false
}

// callbackName names a TS/JS function that has no name of its own by where it
// sits: the function or method it is passed to, followed by the first argument
// when that is a plain string (app.post("/orders", ...) is "post /orders");
// the left side it is assigned to; "default" after export default; or the
// variable it initializes. Anywhere else it returns "".
func callbackName(fn syntax) string {
	parent := syntax{fn.Parent(), fn.lang, fn.src}
	switch parent.kind() {
	case "arguments":
		// new X(...) has no function field, so its callee has no kind.
		callee := syntax{parent.Parent(), fn.lang, fn.src}.field("function")
		if callee.kind() == "member_expression" {
			callee = callee.field("property")
		} else if callee.kind() != "identifier" {
			return ""
		}
		name := callee.text()
		if first, ok := plainString(parent.child(0)); ok {
			name += " " + first
		}
		return name
	case "assignment_expression":
		return parent.field("left").text()
	case "export_statement":
		return "default"
	case "variable_declarator":
		return parent.field("name").text()
	}
	return ""
}

// plainString returns the text of a string literal or of a template literal
// with no ${} in it, without its quotes.
func plainString(n syntax) (string, bool) {
	if n.kind() != "string" && n.kind() != "template_string" {
		return "", false
	}
	for i := 0; i < n.NamedChildCount(); i++ {
		if n.child(i).kind() == "template_substitution" {
			return "", false
		}
	}
	text := n.text()
	return text[1 : len(text)-1], true
}
