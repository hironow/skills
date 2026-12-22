package sourcegate

import (
	"maps"
	"strings"

	"github.com/hironow/skills/core-shell-gate/assets/core-shell-gate/core"
	ts "github.com/odvcencio/gotreesitter"
)

// ioBuiltins binds the names core may not call as I/O. A local name that
// shadows one removes it, as it removes an import.
func (a inspection) ioBuiltins() {
	for _, name := range impureNames {
		a.bindings[name] = "io:"
	}
	for _, prefix := range impurePrefixes {
		a.bindings[strings.TrimSuffix(prefix, ".")] = "io:*"
	}
}

// ioImport binds each name an import or a require brings from a module core
// may not import as I/O.
func (a inspection) ioImport(n syntax, esm bool) {
	imports := a
	// It starts empty on purpose: jsBindings or requireNames fills it next.
	// nosemgrep: trailofbits.go.iterate-over-empty-map.iterate-over-empty-map
	imports.bindings = map[string]string{}
	if esm {
		imports.jsBindings(n)
	} else {
		imports.requireNames(n)
	}
	for id := range imports.bindings {
		a.bindings[id] = "io:*"
	}
}

// ioCall reports whether a call is I/O: a call of a function of the file
// that does I/O, of a name core may not call or import, or of a method
// reached through a field of this or self.
func (a inspection) ioCall(n syntax) bool {
	callee := n.field("function").text()
	if key, ok := a.localFunction(callee); ok {
		return a.effectful[key]
	}
	if a.fieldCall(callee) {
		return true
	}
	if strings.HasSuffix(a.file, ".rs") {
		return a.rustIOCall(callee)
	}
	for name := callee; ; {
		if bound, ok := a.bindings[name]; ok {
			return bound == "io:*" || bound == "io:" && name == callee
		}
		i := strings.LastIndexByte(name, '.')
		if i < 0 {
			return false
		}
		name = name[:i]
	}
}

// quietAwait reports whether an await adds no I/O to the call it waits on: a
// call of a function of the file, which is I/O itself when the function does
// I/O, a core call, or Promise.resolve or Promise.reject.
func (a inspection) quietAwait(n syntax) bool {
	call := unwrap(n.child(0))
	if call.kind() != "call_expression" && call.kind() != "call" {
		return false
	}
	callee := call.field("function").text()
	_, local := a.localFunction(callee)
	return local || callee == "Promise.resolve" || callee == "Promise.reject" || a.sequenceCoreCall(call)
}

// fieldCall reports whether callee goes through a field of this or self
// rather than a method of the class: a method of an object the field holds,
// or a function the field holds.
func (a inspection) fieldCall(callee string) bool {
	this, rest, _ := strings.Cut(callee, ".")
	_, method := a.methods[rest]
	return (this == "this" || this == "self") && rest != "" && !method
}

// localFunction names the function or the method of the file that callee
// calls, if it calls one.
func (a inspection) localFunction(callee string) (string, bool) {
	if bound := a.bindings[callee]; strings.HasPrefix(bound, "fn:") {
		return strings.TrimPrefix(bound, "fn:"), true
	}
	this, rest, _ := strings.Cut(callee, ".")
	key, ok := a.methods[rest]
	return key, ok && (this == "this" || this == "self")
}

// rustIOCall reports whether a Rust call is I/O: a path core may not call, or
// a path through a name that a use core may not make binds.
func (a inspection) rustIOCall(callee string) bool {
	if rustEffect(a.rustPath(callee)) {
		return true
	}
	head, _, _ := strings.Cut(strings.TrimPrefix(callee, "::"), "::")
	bound, ok := a.bindings[head]
	return ok && !a.rustAllowed(bound)
}

// fileFunction is a function or a method that a file defines at its top
// level.
type fileFunction struct {
	key     string // the function's name, or Class.method
	node    syntax
	methods map[string]string // the methods of the class, for a method
}

// fileFunctions lists the functions, exported or not, and the methods of the
// classes and impl blocks that a file defines at its top level.
func fileFunctions(root syntax) []fileFunction {
	var out []fileFunction
	for i := 0; i < root.NamedChildCount(); i++ {
		n := root.child(i)
		if n.kind() == "export_statement" {
			n = n.field("declaration")
		}
		if n.kind() == "decorated_definition" {
			n = n.field("definition")
		}
		switch n.kind() {
		case "function_declaration", "function_definition", "function_item":
			out = append(out, fileFunction{n.field("name").text(), n, nil})
		case "lexical_declaration", "variable_declaration":
			for j := 0; j < n.NamedChildCount(); j++ {
				d := n.child(j)
				if v := d.field("value"); v.kind() == "arrow_function" || v.kind() == "function_expression" {
					out = append(out, fileFunction{d.field("name").text(), v, nil})
				}
			}
		case "class_declaration", "class_definition", "impl_item":
			class := n.field("name").text()
			if n.kind() == "impl_item" {
				class = n.field("type").text()
			}
			methods := methodsOf(class, n.field("body"))
			for _, m := range methodNodes(n.field("body")) {
				out = append(out, fileFunction{methods[m.field("name").text()], m, methods})
			}
		}
	}
	return out
}

// fileEffects binds the name of each function of the file, and finds the
// functions and methods that do I/O, through other functions of the file
// too.
func (a inspection) fileEffects(root syntax) {
	funcs := fileFunctions(root)
	for _, f := range funcs {
		if f.methods == nil {
			a.bindings[f.key] = "fn:" + f.key
		}
	}
	for changed := true; changed; {
		changed = false
		for _, f := range funcs {
			if !a.effectful[f.key] && f.doesIO(a) {
				a.effectful[f.key] = true
				changed = true
			}
		}
	}
}

// doesIO reports whether some path through the function makes an I/O call
// or waits on I/O.
func (f fileFunction) doesIO(a inspection) bool {
	a.findings = &findings{}
	a.methods = f.methods
	if strings.HasSuffix(a.file, ".rs") {
		a.bindings = maps.Clone(a.bindings)
		a.removeNames(f.node.field("parameters"))
	} else {
		a = a.localBindings(f.node)
	}
	w := &pathWalk{a: a, flagged: map[*ts.Node]bool{}}
	w.node(f.node.field("body"), core.Entry)
	return w.io
}

// methodNodes lists the methods a class body or an impl block defines.
func methodNodes(body syntax) []syntax {
	var out []syntax
	for i := 0; i < body.NamedChildCount(); i++ {
		m := body.child(i)
		if m.kind() == "decorated_definition" {
			m = m.field("definition")
		}
		switch m.kind() {
		case "method_definition", "function_definition", "function_item":
			out = append(out, m)
		}
	}
	return out
}

// methodsOf maps the name of each method a class body or an impl block
// defines to class.name.
func methodsOf(class string, body syntax) map[string]string {
	names := map[string]string{}
	for _, m := range methodNodes(body) {
		names[m.field("name").text()] = class + "." + m.field("name").text()
	}
	return names
}

func (a inspection) sequenceCoreCall(n syntax) bool {
	if strings.HasSuffix(a.file, ".rs") {
		return a.rustCall(n)
	}
	return a.coreCall(n)
}
