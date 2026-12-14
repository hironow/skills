package sourcegate

import (
	"maps"
	"slices"
	"strings"

	"github.com/hironow/skills/core-shell-gate/assets/core-shell-gate/core"
)

// Canonical module names for the standard layout of a single crate.
func rustModule(file string) string {
	file = strings.TrimPrefix(file, "src/")
	stem := strings.TrimSuffix(file, ".rs")
	switch stem {
	case "lib", "main", "mod":
		return "crate"
	}
	stem = strings.TrimSuffix(stem, "/mod")
	return "crate::" + strings.ReplaceAll(stem, "/", "::")
}

func (a inspection) rustPath(name string) string {
	name = strings.TrimPrefix(name, "::")
	head, tail, more := strings.Cut(name, "::")
	switch head {
	case "self", "super":
		base := rustModule(a.file)
		if head == "super" {
			if i := strings.LastIndex(base, "::"); i >= 0 {
				base = base[:i]
			}
		}
		for strings.HasPrefix(tail, "super::") {
			i := strings.LastIndex(base, "::")
			if i < 0 {
				return ""
			}
			base = base[:i]
			tail = strings.TrimPrefix(tail, "super::")
		}
		return base + "::" + tail
	case "crate":
		return name
	}
	if binding, ok := a.bindings[head]; ok {
		if !more {
			return binding
		}
		return binding + "::" + tail
	}
	return name
}

func (a inspection) rustCoreModule(name string) bool {
	for f := range a.pure {
		if rustModule(f) == name {
			return true
		}
	}
	return false
}

func (a inspection) rustCall(n syntax) bool {
	if n.kind() != "call_expression" {
		return false
	}
	name := a.rustPath(n.field("function").text())
	i := strings.LastIndex(name, "::")
	return i >= 0 && a.rustCoreModule(name[:i])
}

func rustEffect(name string) bool {
	for _, p := range []string{"std::fs", "std::io", "std::net", "std::env", "std::process", "std::thread", "std::sync", "rand", "tokio"} {
		if name == p || strings.HasPrefix(name, p+"::") {
			return true
		}
	}
	return name == "std::time::SystemTime::now" || name == "std::time::Instant::now"
}

// rustImpureMacro reports whether n invokes a macro core may not use.
func rustImpureMacro(n syntax) bool {
	parts := strings.Split(n.field("macro").text(), "::")
	return slices.Contains([]string{"print", "println", "eprint", "eprintln", "dbg", "env", "option_env", "include", "include_str", "include_bytes", "thread_local"}, parts[len(parts)-1])
}

func (a inspection) rustUse(n syntax, prefix string) {
	switch n.kind() {
	case "scoped_use_list":
		a.rustUse(n.field("list"), prefix+n.field("path").text()+"::")
	case "use_list":
		for i := 0; i < n.NamedChildCount(); i++ {
			a.rustUse(n.child(i), prefix)
		}
	case "line_comment", "block_comment":
		return
	default:
		item := n.text()
		alias := ""
		if n.kind() == "use_as_clause" {
			item = n.field("path").text()
			alias = n.field("alias").text()
		}
		full := prefix + item
		if item == "self" && prefix != "" {
			full = strings.TrimSuffix(prefix, "::")
		}
		if alias == "" {
			parts := strings.Split(full, "::")
			alias = parts[len(parts)-1]
		}
		resolved := a.rustPath(full)
		a.bindings[alias] = resolved
		if a.pure[a.file] && !a.rustAllowed(resolved) {
			a.violation(n, "import", resolved)
		}
	}
}

func (a inspection) rustAllowed(name string) bool {
	for _, allowed := range a.allow {
		if name == allowed || strings.HasPrefix(name, allowed+"::") {
			return true
		}
	}
	if a.rustCoreModule(name) {
		return true
	}
	if i := strings.LastIndex(name, "::"); i >= 0 && a.rustCoreModule(name[:i]) {
		return true
	}
	for _, p := range []string{"core::", "alloc::", "std::cmp::", "std::collections::", "std::option::", "std::result::", "std::time::Duration::", "std::string::", "std::vec::"} {
		if name == strings.TrimSuffix(p, "::") || strings.HasPrefix(name, p) {
			return true
		}
	}
	return false
}

func rustTestAttr(n syntax) bool {
	if n.kind() != "attribute_item" {
		return false
	}
	attr := strings.Join(strings.Fields(n.text()), "")
	return attr == "#[test]" || attr == "#[cfg(test)]"
}

// Item imports apply to the entire block. Let bindings shadow them in order.
func (a inspection) rustBlock(n syntax, decl string, depth int) {
	a.bindings = maps.Clone(a.bindings)
	children := make([]syntax, 0, n.NamedChildCount())
	skip := false
	for i := 0; i < n.NamedChildCount(); i++ {
		child := n.child(i)
		switch child.kind() {
		case "attribute_item":
			skip = skip || rustTestAttr(child)
			continue
		case "line_comment", "block_comment":
			continue
		}
		if !skip {
			children = append(children, child)
			if child.kind() == "use_declaration" {
				a.rustUse(child.field("argument"), "")
			}
		}
		skip = false
	}
	if n.kind() == "source_file" && !a.pure[a.file] {
		a.fileEffects(n)
	}
	var answer string
	for _, child := range children {
		a.rustVisit(child, decl, depth, answer)
		answer = ""
		if child.kind() == "let_declaration" {
			pattern := child.field("pattern")
			if pattern.kind() == "identifier" && a.rustCall(child.field("value")) {
				answer = pattern.text()
			}
			a.removeNames(pattern)
		}
	}
}

func (a inspection) rustPurity(n syntax) {
	var name string
	switch n.kind() {
	case "call_expression":
		name = a.rustPath(n.field("function").text())
		if !rustEffect(name) {
			return
		}
	case "macro_invocation":
		name = n.field("macro").text()
		if !rustImpureMacro(n) {
			return
		}
	case "static_item":
		a.violation(n, "static", n.field("name").text())
		return
	case "await_expression":
		a.violation(n, "concurrency", "await")
		return
	case "function_type":
		a.violation(n, "input", n.text())
		return
	default:
		return
	}
	a.violation(n, "symbol", name)
}

func rustCaseValue(n syntax) bool {
	for p := n.Parent(); p != nil; p = p.Parent() {
		switch p.Type(n.lang) {
		case "match_pattern":
			return true
		case "or_pattern", "tuple_struct_pattern", "tuple_pattern", "negative_literal":
			continue
		default:
			return false
		}
	}
	return false
}

func rustDecision(n syntax) (syntax, string) {
	switch n.kind() {
	case "match_expression":
		return n.field("value"), core.KindSwitch
	case "match_pattern":
		return n.field("condition"), core.KindBranch
	case "range_pattern", "integer_literal", "float_literal", "char_literal", "string_literal":
		if rustCaseValue(n) {
			return n, core.KindBranch
		}
	case "if_expression", "while_expression":
		return n.field("condition"), core.KindBranch
	case "binary_expression":
		if operatorDecision(n) {
			return n, core.KindBranch
		}
	case "unary_expression":
		if strings.HasPrefix(n.text(), "!") {
			return n, core.KindBranch
		}
	}
	return syntax{}, ""
}

func (a inspection) rustVisit(n syntax, decl string, depth int, answer string) {
	switch n.kind() {
	case "use_declaration":
		return
	case "impl_item":
		a.methods = methodsOf(n.field("type").text(), n.field("body"))
	case "function_item":
		decl = n.field("name").text()
		depth = 0
		a.bindings = maps.Clone(a.bindings)
		a.removeNames(n.field("parameters"))
		if !a.pure[a.file] {
			a.walkPaths(n.field("body"), decl)
		}
	case "closure_expression":
		a.bindings = maps.Clone(a.bindings)
		a.removeNames(n.field("parameters"))
		if !a.pure[a.file] && decl != "<module>" {
			a.walkPaths(n.field("body"), decl)
		}
	case "block", "declaration_list":
		a.rustBlock(n, decl, depth)
		return
	case "expression_statement":
		for i := 0; i < n.NamedChildCount(); i++ {
			a.rustVisit(n.child(i), decl, depth, answer)
		}
		return
	}
	if a.pure[a.file] {
		a.rustPurity(n)
	} else {
		a.sqlLiteral(n, decl)
		if a.rustCall(n) {
			a.calls = true
		}
	}
	expr, kind := rustDecision(n)
	if expr.Node != nil {
		cond := unwrap(expr)
		switch {
		case a.pure[a.file]:
			a.decides = true
		case a.rustCall(cond), cond.kind() == "identifier" && cond.text() == answer:
		default:
			if expr.Node == n.Node || !operatorDecision(cond) {
				a.site(expr, decl, kind)
			}
			if depth > 0 && expr.Node != n.Node {
				a.site(expr, decl, core.KindNesting)
			}
		}
		if expr.Node != n.Node {
			depth++
		}
	}
	for i := 0; i < n.NamedChildCount(); i++ {
		a.rustVisit(n.child(i), decl, depth, "")
	}
}
