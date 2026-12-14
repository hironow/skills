package sourcegate

import (
	"fmt"
	"maps"
	"path"
	"slices"
	"strings"

	"github.com/hironow/skills/core-shell-gate/assets/core-shell-gate/core"
	ts "github.com/odvcencio/gotreesitter"
)

type findings struct {
	sql            core.SQLMatcher
	violations     []string
	sites          []core.Site
	decides, calls bool
}

type syntax struct {
	*ts.Node
	lang *ts.Language
	src  []byte
}

func (n syntax) field(name string) syntax {
	return syntax{n.ChildByFieldName(name, n.lang), n.lang, n.src}
}
func (n syntax) child(i int) syntax { return syntax{n.NamedChild(i), n.lang, n.src} }
func (n syntax) kind() string {
	if n.Node == nil {
		return ""
	}
	return n.Type(n.lang)
}

func (n syntax) text() string {
	if n.Node == nil {
		return ""
	}
	return n.Text(n.src)
}
func (n syntax) line() int { return int(n.StartPoint().Row) + 1 }

type inspection struct {
	*findings
	file  string
	pure  map[string]bool
	allow []string
	// bindings maps a name to the core member it names ("*" for a core
	// namespace), to "io:*" for an I/O name and everything under it, to "io:"
	// for an I/O name alone, or to "fn:" and the name for a function of the
	// file.
	bindings  map[string]string
	methods   map[string]string // each method of the class being visited, to Class.method
	effectful map[string]bool   // the functions and methods of the file that do I/O
}

func (a inspection) violation(n syntax, rule, detail string) {
	a.violations = append(a.violations, fmt.Sprintf("PROBLEM: %s:%d: core %s: %s", a.file, n.line(), rule, detail))
}

func (a inspection) importedCore(spec string) bool {
	var base string
	if path.Ext(a.file) == ".py" {
		dots := len(spec) - len(strings.TrimLeft(spec, "."))
		base = strings.ReplaceAll(spec[dots:], ".", "/")
		if dots > 0 {
			base = path.Join(path.Dir(a.file), strings.Repeat("../", dots-1), base)
		}
		return a.pure[base+".py"] || a.pure[path.Join(base, "__init__.py")]
	}
	if !strings.HasPrefix(spec, ".") {
		return false
	}
	base = path.Join(path.Dir(a.file), spec)
	if a.pure[base] {
		return true
	}
	for _, ext := range []string{".ts", ".tsx", ".js", ".jsx", ".mts", ".mjs", ".cts", ".cjs"} {
		if a.pure[base+ext] || a.pure[path.Join(base, "index"+ext)] {
			return true
		}
	}
	// NodeNext TypeScript uses the emitted JS filename in source imports.
	for js, typed := range map[string]string{".js": ".ts", ".mjs": ".mts", ".cjs": ".cts"} {
		if strings.HasSuffix(base, js) && a.pure[strings.TrimSuffix(base, js)+typed] {
			return true
		}
	}
	return false
}

// importable reports whether core may import spec: a core file, a module the
// allow list names, or a pure module of Python's standard library.
func (a inspection) importable(spec string) bool {
	pureStandard := path.Ext(a.file) == ".py" && slices.Contains([]string{"math", "typing", "__future__", "enum", "dataclasses", "decimal", "fractions", "operator"}, spec)
	return a.importedCore(spec) || slices.Contains(a.allow, spec) || pureStandard
}

func (a inspection) importAllowed(n syntax, spec string) bool {
	if a.pure[a.file] && !a.importable(spec) {
		a.violation(n, "import", spec)
	}
	return a.importedCore(spec)
}

func (a inspection) readImport(n syntax) {
	switch n.kind() {
	case "import_statement":
		if src := n.field("source"); src.Node != nil {
			spec := strings.Trim(src.text(), "'\x22")
			if a.importAllowed(n, spec) {
				a.jsBindings(n)
			} else if !a.importable(spec) {
				a.ioImport(n, true)
			}
		} else {
			a.pyBindings(n, "")
		}
	case "import_from_statement":
		a.pyBindings(n, n.field("module_name").text())
	}
}

func (a inspection) jsBindings(n syntax) {
	switch n.kind() {
	case "import_specifier":
		name := n.field("name").text()
		alias := n.field("alias").text()
		if alias == "" {
			alias = name
		}
		a.bindings[alias] = name
		return
	case "namespace_import":
		a.bindings[n.child(0).text()] = "*"
		return
	case "import_clause":
		if n.child(0).kind() == "identifier" {
			a.bindings[n.child(0).text()] = "default"
		}
	}
	for i := 0; i < n.NamedChildCount(); i++ {
		a.jsBindings(n.child(i))
	}
}

func (a inspection) commonJS(stmt syntax) {
	if stmt.kind() != "lexical_declaration" && stmt.kind() != "variable_declaration" {
		return
	}
	for i := 0; i < stmt.NamedChildCount(); i++ {
		d := stmt.child(i)
		spec, ok := requireSpec(d.field("value"))
		if !ok {
			continue
		}
		if a.importedCore(spec) {
			a.requireNames(d.field("name"))
		} else if !a.importable(spec) {
			a.ioImport(d.field("name"), false)
		}
	}
}

// requireSpec reads the module that a require call names with a string.
func requireSpec(call syntax) (string, bool) {
	if call.kind() != "call_expression" || call.field("function").text() != "require" {
		return "", false
	}
	arg := call.field("arguments").child(0)
	return strings.Trim(arg.text(), "'\x22"), arg.kind() == "string"
}

func (a inspection) requireNames(name syntax) {
	if name.kind() == "identifier" {
		a.bindings[name.text()] = "*"
		return
	}
	for j := 0; j < name.NamedChildCount(); j++ {
		p := name.child(j)
		switch p.kind() {
		case "shorthand_property_identifier_pattern":
			a.bindings[p.text()] = p.text()
		case "pair_pattern":
			if val := p.field("value"); val.kind() == "identifier" {
				a.bindings[val.text()] = p.field("key").text()
			}
		}
	}
}

func (a inspection) pyBindings(n syntax, module string) {
	moduleNode := n.field("module_name")
	fromCore := module != "" && a.importedCore(module)
	for i := 0; i < n.NamedChildCount(); i++ {
		name := n.child(i)
		if name.Node == moduleNode.Node || name.kind() == "comment" {
			continue
		}
		alias := name.field("alias").text()
		if name.kind() == "aliased_import" {
			name = name.field("name")
		}
		id := name.text()
		if alias == "" {
			alias = id
		}
		delete(a.bindings, alias)
		switch {
		case module == "":
			if a.importAllowed(n, id) {
				a.bindings[alias] = "*"
			} else if !a.importable(id) {
				a.bindings[alias] = "io:*"
			}
		case fromCore:
			a.bindings[alias] = id
		case a.importedCore(pythonSubmodule(module, id)):
			a.bindings[alias] = "*"
		default:
			a.importAllowed(n, module)
			if !a.importable(module) {
				a.bindings[alias] = "io:*"
			}
		}
	}
}

func pythonSubmodule(module, name string) string {
	if strings.HasSuffix(module, ".") {
		return module + name
	}
	return module + "." + name
}

func (a inspection) coreCall(n syntax) bool {
	if n.kind() != "call_expression" && n.kind() != "call" {
		return false
	}
	callee := n.field("function").text()
	if member, ok := a.bindings[callee]; ok && member != "*" && !strings.HasPrefix(member, "io:") && !strings.HasPrefix(member, "fn:") {
		return true
	}
	i := strings.LastIndexByte(callee, '.')
	return i > 0 && a.bindings[callee[:i]] == "*"
}

// A possible local write makes an imported binding unusable as evidence.
func (a inspection) invalidateBindings(n syntax) {
	switch n.kind() {
	case "function_definition", "function_declaration", "method_definition", "arrow_function", "lambda", "function_expression", "class_definition", "class_declaration":
		delete(a.bindings, n.field("name").text())
		return
	case "as_pattern":
		a.removeNames(n.field("alias"))
	case "for_statement", "for_in_statement", "assignment", "augmented_assignment", "assignment_expression", "augmented_assignment_expression":
		a.removeNames(n.field("left"))
	case "variable_declarator":
		if n.field("value").kind() == "call_expression" && n.field("value").field("function").text() == "require" && n.Parent() != nil && n.Parent().Parent() != nil && n.Parent().Parent().Type(n.lang) == "program" {
			return
		}
		a.removeNames(n.field("name"))
		if spec, ok := requireSpec(n.field("value")); ok && !a.importable(spec) {
			a.ioImport(n.field("name"), false)
		}
	}
	for i := 0; i < n.NamedChildCount(); i++ {
		a.invalidateBindings(n.child(i))
	}
}

func (a inspection) removeNames(n syntax) {
	if n.Node == nil {
		return
	}
	if n.kind() == "identifier" {
		for key := range a.bindings {
			if key == n.text() || strings.HasPrefix(key, n.text()+".") {
				delete(a.bindings, key)
			}
		}
		return
	}
	for i := 0; i < n.NamedChildCount(); i++ {
		a.removeNames(n.child(i))
	}
}

func (a inspection) localBindings(n syntax) inspection {
	a.bindings = maps.Clone(a.bindings)
	a.removeNames(n.field("parameters"))
	a.removeNames(n.field("parameter"))
	if body := n.field("body"); body.Node != nil {
		a.invalidateBindings(body)
		if strings.HasSuffix(a.file, ".py") {
			a.removeLocalImports(body)
		}
	}
	return a
}

// Imports in a function can replace a builtin or a module-level core binding,
// and bind I/O names.
func (a inspection) removeLocalImports(n syntax) {
	switch n.kind() {
	case "import_statement", "import_from_statement":
		if strings.HasSuffix(n.text(), " import *") {
			clear(a.bindings)
			return
		}
		a.removeImportNames(n)
		return
	case "function_definition", "class_definition", "lambda":
		return
	}
	for i := 0; i < n.NamedChildCount(); i++ {
		a.removeLocalImports(n.child(i))
	}
}

// removeImportNames drops the names a local import binds, and binds them as
// I/O when they come from a module core may not import.
func (a inspection) removeImportNames(n syntax) {
	module := n.field("module_name")
	for i := 0; i < n.NamedChildCount(); i++ {
		name := n.child(i)
		if name.Node == module.Node || name.kind() == "comment" {
			continue
		}
		bound := name
		if alias := name.field("alias"); alias.Node != nil {
			name, bound = name.field("name"), alias
		}
		id, _, _ := strings.Cut(bound.text(), ".")
		delete(a.bindings, id)
		spec := name.text()
		if module.Node != nil {
			spec = pythonSubmodule(module.text(), spec)
		}
		if !a.importable(spec) && (module.Node == nil || !a.importable(module.text())) {
			a.bindings[id] = "io:*"
		}
	}
}
