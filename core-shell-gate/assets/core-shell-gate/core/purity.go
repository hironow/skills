package core

import (
	"cmp"
	"fmt"
	"go/ast"
	"go/token"
	"go/types"
	"slices"
	"strconv"
	"strings"
)

// Violation is one place where a core package breaks a purity rule. Pos.Filename
// is the module-relative File.Name.
type Violation struct {
	Pos    token.Position
	Rule   string
	Detail string
}

// The purity rules a core package must keep.
const (
	RuleImport      = "import"
	RuleSymbol      = "symbol"
	RuleConcurrency = "concurrency"
	RulePackageVar  = "package var"
	RuleInit        = "init"
	RuleInput       = "input"
)

// PurityViolations checks every file of the core packages and returns the
// violations sorted by file, line, and column. A core package is known by its
// import path, so an import of another core package is allowed.
func PurityViolations(fset *token.FileSet, corePkgs []Package, allowImports []string) []Violation {
	core := map[string]bool{}
	for _, p := range corePkgs {
		core[p.Path] = true
	}
	var out []Violation
	for _, p := range corePkgs {
		for _, f := range p.Files {
			c := purityCheck{fset: fset, file: f.Name, pkg: p, core: core, allowImports: allowImports}
			c.checkFile(f.Syntax)
			out = append(out, c.out...)
		}
	}
	slices.SortStableFunc(out, func(a, b Violation) int {
		return cmp.Or(
			cmp.Compare(a.Pos.Filename, b.Pos.Filename),
			cmp.Compare(a.Pos.Line, b.Pos.Line),
			cmp.Compare(a.Pos.Column, b.Pos.Column),
		)
	})
	return out
}

// purityCheck checks one file of a core package.
type purityCheck struct {
	fset         *token.FileSet
	file         string
	pkg          Package
	core         map[string]bool
	allowImports []string
	out          []Violation
}

func (c *purityCheck) report(pos token.Pos, rule, detail string) {
	at := c.fset.Position(pos)
	at.Filename = c.file
	c.out = append(c.out, Violation{Pos: at, Rule: rule, Detail: detail})
}

func (c *purityCheck) checkFile(f *ast.File) {
	for _, spec := range f.Imports {
		c.checkImport(spec)
	}
	for _, decl := range f.Decls {
		switch decl := decl.(type) {
		case *ast.GenDecl:
			if decl.Tok != token.VAR {
				continue
			}
			for _, spec := range decl.Specs {
				if vs, ok := spec.(*ast.ValueSpec); ok {
					c.checkPackageVar(vs)
				}
			}
		case *ast.FuncDecl:
			c.checkFuncDecl(decl)
		}
	}
	ast.Inspect(f, func(n ast.Node) bool {
		switch n := n.(type) {
		case *ast.Ident:
			c.checkSymbol(n)
		case *ast.StructType:
			c.checkFields(n)
		case *ast.TypeAssertExpr:
			if n.Type != nil {
				c.checkAssertion(n.Type, "type assertion to ")
			}
		case *ast.TypeSwitchStmt:
			for _, stmt := range n.Body.List {
				if clause, ok := stmt.(*ast.CaseClause); ok {
					for _, e := range clause.List {
						c.checkAssertion(e, "type switch case ")
					}
				}
			}
		case *ast.GoStmt:
			c.report(n.Pos(), RuleConcurrency, "a go statement is not allowed in the core")
		case *ast.SelectStmt:
			c.report(n.Pos(), RuleConcurrency, "a select statement is not allowed in the core")
		case *ast.ChanType:
			c.report(n.Pos(), RuleConcurrency, "a channel type is not allowed in the core")
		case *ast.SendStmt:
			c.report(n.Pos(), RuleConcurrency, "a channel send is not allowed in the core")
		case *ast.UnaryExpr:
			if n.Op == token.ARROW {
				c.report(n.Pos(), RuleConcurrency, "a channel receive is not allowed in the core")
			}
		case *ast.RangeStmt:
			if isChan(c.pkg.Info.TypeOf(n.X)) {
				c.report(n.Pos(), RuleConcurrency, "a range over a channel is not allowed in the core")
			}
		}
		return true
	})
}

func (c *purityCheck) checkImport(spec *ast.ImportSpec) {
	path, err := strconv.Unquote(spec.Path.Value)
	if err != nil || pureStandardLibrary(path) || c.core[path] || slices.Contains(c.allowImports, path) {
		return
	}
	c.report(spec.Path.Pos(), RuleImport, fmt.Sprintf("%q is not pure standard library, a core package, or an -allow-import path", path))
}

// checkPackageVar refuses a package-level var unless every name is blank and
// no value calls anything (a compile-time interface check), or the name is a
// sentinel error.
func (c *purityCheck) checkPackageVar(vs *ast.ValueSpec) {
	blank := !slices.ContainsFunc(vs.Names, func(id *ast.Ident) bool { return id.Name != "_" })
	if blank && !slices.ContainsFunc(vs.Values, c.containsCall) {
		return
	}
	for i, id := range vs.Names {
		if !c.isSentinelError(vs, i) {
			c.report(id.Pos(), RulePackageVar, fmt.Sprintf("package var %q is neither a sentinel error nor a blank-name var without calls", id.Name))
		}
	}
}

// isSentinelError reports whether the i-th name of vs has type error and is
// set by errors.New or fmt.Errorf with arguments that call nothing.
func (c *purityCheck) isSentinelError(vs *ast.ValueSpec, i int) bool {
	obj := c.pkg.Info.Defs[vs.Names[i]]
	if !types.Identical(obj.Type(), types.Universe.Lookup("error").Type()) || len(vs.Values) != len(vs.Names) {
		return false
	}
	call, ok := ast.Unparen(vs.Values[i]).(*ast.CallExpr)
	if !ok {
		return false
	}
	fn, ok := c.callee(call.Fun).(*types.Func)
	if !ok {
		return false
	}
	switch fn.FullName() {
	case "errors.New", "fmt.Errorf":
		return !slices.ContainsFunc(call.Args, c.containsCall)
	}
	return false
}

// callee is the object a call's function expression names, or nil.
func (c *purityCheck) callee(fun ast.Expr) types.Object {
	switch fun := ast.Unparen(fun).(type) {
	case *ast.Ident:
		return c.pkg.Info.Uses[fun]
	case *ast.SelectorExpr:
		return c.pkg.Info.Uses[fun.Sel]
	}
	return nil
}

// containsCall reports whether e calls a function or a builtin anywhere. A
// conversion such as (*T)(nil) is not a call.
func (c *purityCheck) containsCall(e ast.Expr) bool {
	found := false
	ast.Inspect(e, func(n ast.Node) bool {
		if call, ok := n.(*ast.CallExpr); ok && !c.pkg.Info.Types[call.Fun].IsType() {
			found = true
		}
		return !found
	})
	return found
}

// checkFuncDecl refuses func init, and on an exported function or method a
// receiver, parameter, or type parameter through which the shell could hand
// the core a function to run.
func (c *purityCheck) checkFuncDecl(fd *ast.FuncDecl) {
	if fd.Recv == nil && fd.Name.Name == "init" {
		c.report(fd.Name.Pos(), RuleInit, "func init is not allowed in the core")
		return
	}
	if !fd.Name.IsExported() {
		return
	}
	fn, ok := c.pkg.Info.Defs[fd.Name].(*types.Func)
	if !ok {
		return
	}
	of := " of exported " + fd.Name.Name + " "
	sig := fn.Signature()
	if recv := sig.Recv(); recv != nil {
		c.checkType(recv.Pos(), recv.Type(), "receiver"+of+"has ", flowIn, false)
	}
	params := sig.Params()
	for i := range params.Len() {
		p := params.At(i)
		c.checkType(p.Pos(), p.Type(), fmt.Sprintf("parameter %q%shas ", p.Name(), of), flowIn, false)
	}
	results := sig.Results()
	for i := range results.Len() {
		r := results.At(i)
		c.checkType(r.Pos(), r.Type(), fmt.Sprintf("result %d%shas ", i+1, of), flowOut, false)
	}
	for _, tps := range []*types.TypeParamList{sig.RecvTypeParams(), sig.TypeParams()} {
		for i := range tps.Len() {
			tp := tps.At(i)
			if why := c.constraintSmuggles(tp.Constraint()); why != "" {
				c.report(tp.Obj().Pos(), RuleInput, "type parameter "+tp.Obj().Name()+of+why)
			}
		}
	}
}

// checkFields refuses an exported field that holds a func or non-allowed
// interface type, or a type parameter whose constraint allows one.
func (c *purityCheck) checkFields(st *ast.StructType) {
	s, ok := c.pkg.Info.TypeOf(st).(*types.Struct)
	if !ok {
		return
	}
	for i := range s.NumFields() {
		if f := s.Field(i); f.Exported() {
			c.checkType(f.Pos(), f.Type(), fmt.Sprintf("exported field %q has ", f.Name()), flowIn, true)
		}
	}
}

// checkAssertion refuses a type assertion or type switch case to a type that
// holds a func or non-allowed interface, the way a function comes in through
// any.
func (c *purityCheck) checkAssertion(e ast.Expr, what string) {
	if tv := c.pkg.Info.Types[e]; tv.IsType() {
		c.checkType(e.Pos(), tv.Type, what, flowIn, false)
	}
}

// flow says which way a value of a walked type moves between shell and core.
type flow int

const (
	// flowIn: the shell hands the value to the core. A func or a non-allowed
	// interface in it is refused.
	flowIn flow = iota
	// flowOut: the core hands the value to the shell. A func or an interface
	// in it is allowed, but what the shell passes that func flows in.
	flowOut
	// flowOutParam: the shell passes the value to a func the core handed
	// out. A func in it is allowed and not walked, so a push iterator's yield
	// passes.
	flowOutParam
)

// checkType reports the first func or non-allowed interface found in t.
// judgeTypeParams says a type parameter found in t is judged by its
// constraint here, because no declaration of it is checked elsewhere.
func (c *purityCheck) checkType(pos token.Pos, t types.Type, what string, f flow, judgeTypeParams bool) {
	w := typeWalk{c: c, judgeTypeParams: judgeTypeParams, seen: map[walked]bool{}}
	found, why := w.find(t, f)
	switch {
	case found == nil:
		return
	case found == types.Unalias(t):
		c.report(pos, RuleInput, what+why)
	default:
		c.report(pos, RuleInput, what+"type "+c.typeString(t)+", which holds "+why)
	}
}

func (c *purityCheck) typeString(t types.Type) string {
	return types.TypeString(t, types.RelativeTo(c.pkg.Types))
}

// typeWalk looks through pointers, slices, arrays, maps, channels, and named
// types for a func or an interface. It stops at a struct: a func inside one
// is out of the gate's sight.
type typeWalk struct {
	c               *purityCheck
	judgeTypeParams bool
	seen            map[walked]bool
}

// walked is a named type the walk entered, and which way it flowed there. The
// same type flowing another way is judged again: an interface the core hands
// out is fine, the same interface taken by a func the core hands out is not.
type walked struct {
	named *types.Named
	flow  flow
}

func (w *typeWalk) find(t types.Type, f flow) (types.Type, string) {
	switch t := types.Unalias(t).(type) {
	case *types.TypeParam:
		if w.judgeTypeParams {
			if why := w.c.constraintSmuggles(t.Constraint()); why != "" {
				return t, "type parameter " + t.Obj().Name() + ", which " + why
			}
		}
	case *types.Named:
		if w.seen[walked{t, f}] {
			return nil, ""
		}
		w.seen[walked{t, f}] = true
		switch u := t.Underlying().(type) {
		case *types.Struct:
			return nil, ""
		case *types.Interface:
			return w.judgeInterface(t, u, f)
		case *types.Signature:
			return w.judgeFunc(t, u, f)
		default:
			return w.find(u, f)
		}
	case *types.Interface:
		return w.judgeInterface(t, t, f)
	case *types.Signature:
		return w.judgeFunc(t, t, f)
	case *types.Pointer:
		return w.find(t.Elem(), f)
	case *types.Slice:
		return w.find(t.Elem(), f)
	case *types.Array:
		return w.find(t.Elem(), f)
	case *types.Chan:
		return w.find(t.Elem(), f)
	case *types.Map:
		if found, why := w.find(t.Key(), f); found != nil {
			return found, why
		}
		return w.find(t.Elem(), f)
	}
	return nil, ""
}

// judgeInterface refuses an interface the shell could implement, where the
// shell hands it to the core. One the core hands out holds a value the core
// made, so it brings no behaviour in.
func (w *typeWalk) judgeInterface(t types.Type, iface *types.Interface, f flow) (types.Type, string) {
	if f == flowOut || allowedInterface(iface, w.c.core) {
		return nil, ""
	}
	return t, "interface type " + w.c.typeString(t) + ", which is not error, fmt.Stringer, or sealed in the core"
}

func (w *typeWalk) judgeFunc(t types.Type, sig *types.Signature, f flow) (types.Type, string) {
	switch f {
	case flowIn:
		return t, "func type " + w.c.typeString(t)
	case flowOut:
		for i := range sig.Params().Len() {
			if found, why := w.find(sig.Params().At(i).Type(), flowOutParam); found != nil {
				return found, why
			}
		}
		for i := range sig.Results().Len() {
			if found, why := w.find(sig.Results().At(i).Type(), flowOut); found != nil {
				return found, why
			}
		}
	}
	return nil, ""
}

// constraintSmuggles describes how a type parameter's constraint lets a
// function in: through its methods, or through a func type in its type set.
func (c *purityCheck) constraintSmuggles(constraint types.Type) string {
	iface, ok := constraint.Underlying().(*types.Interface)
	switch {
	case !ok:
		return ""
	case !allowedInterface(iface, c.core):
		return "has a constraint whose methods are not error, fmt.Stringer, or sealed in the core"
	case typeSetHasFunc(iface):
		return "has a constraint whose type set holds a func type"
	}
	return ""
}

// typeSetHasFunc reports whether a term of the interface's type set, through
// unions and embedded (named) constraints, has an underlying func type.
func typeSetHasFunc(iface *types.Interface) bool {
	for i := range iface.NumEmbeddeds() {
		if termHasFunc(iface.EmbeddedType(i)) {
			return true
		}
	}
	return false
}

func termHasFunc(t types.Type) bool {
	if union, ok := t.(*types.Union); ok {
		for i := range union.Len() {
			if termHasFunc(union.Term(i).Type()) {
				return true
			}
		}
		return false
	}
	switch u := t.Underlying().(type) {
	case *types.Signature:
		return true
	case *types.Interface:
		return typeSetHasFunc(u)
	}
	return false
}

// allowedInterface reports whether the shell can hand the core a value of
// this interface type without handing it behavior to run: it has no methods,
// it is error or fmt.Stringer, or all its methods are unexported methods of a
// core package, so only the core can implement it (a sealed sum type). core
// holds the import paths of the core packages.
func allowedInterface(iface *types.Interface, core map[string]bool) bool {
	n := iface.NumMethods()
	if n == 0 {
		return true
	}
	if m := iface.Method(0); n == 1 && (m.Name() == "Error" || m.Name() == "String") && returnsOnlyString(m.Signature()) {
		return true
	}
	for i := range n {
		m := iface.Method(i)
		if m.Exported() || m.Pkg() == nil || !core[m.Pkg().Path()] {
			return false
		}
	}
	return true
}

func returnsOnlyString(sig *types.Signature) bool {
	return sig.Params().Len() == 0 && sig.Results().Len() == 1 &&
		types.Identical(sig.Results().At(0).Type(), types.Typ[types.String])
}

// checkSymbol refuses an identifier that resolves to a banned symbol, however
// the package is imported (renamed, dot-imported, or allowed by -allow-import)
// and whether it is called or only taken as a value.
func (c *purityCheck) checkSymbol(id *ast.Ident) {
	obj := c.pkg.Info.Uses[id]
	if obj == nil {
		return
	}
	name := ""
	switch obj := obj.(type) {
	case *types.PkgName:
		return
	case *types.Builtin:
		if obj.Pkg() == nil {
			if obj.Name() == "print" || obj.Name() == "println" {
				name = obj.Name()
			}
		} else if bannedPackageLevel(obj.Pkg().Path(), obj.Name(), false) {
			name = obj.Pkg().Path() + "." + obj.Name()
		}
	case *types.Func:
		if owner := receiverName(obj); owner != "" {
			if bannedMethod(obj.Pkg().Path(), owner, obj.Name()) {
				name = obj.Pkg().Path() + "." + owner + "." + obj.Name()
			}
		} else if packageLevel(obj) && bannedPackageLevel(obj.Pkg().Path(), obj.Name(), true) {
			name = obj.Pkg().Path() + "." + obj.Name()
		}
	case *types.Var:
		if packageLevel(obj) && bannedPackageLevel(obj.Pkg().Path(), obj.Name(), true) {
			name = obj.Pkg().Path() + "." + obj.Name()
		}
	default:
		if packageLevel(obj) && bannedPackageLevel(obj.Pkg().Path(), obj.Name(), false) {
			name = obj.Pkg().Path() + "." + obj.Name()
		}
	}
	if name != "" {
		c.report(id.Pos(), RuleSymbol, name+" is not allowed in the core")
	}
}

// packageLevel reports whether obj is declared at the top level of its
// package, not as a method, field, or local.
func packageLevel(obj types.Object) bool {
	return obj.Pkg() != nil && obj.Pkg().Scope().Lookup(obj.Name()) == obj
}

// receiverName is the name of the type a method is declared on, or "" for a
// function.
func receiverName(fn *types.Func) string {
	recv := fn.Signature().Recv()
	if recv == nil || fn.Pkg() == nil {
		return ""
	}
	t := recv.Type()
	if ptr, ok := t.(*types.Pointer); ok {
		t = ptr.Elem()
	}
	if named, ok := t.(*types.Named); ok {
		return named.Obj().Name()
	}
	return ""
}

// bannedPackageLevel reports whether a package-level name reads the clock,
// prints, scans, reaches the operating system or shared memory, or draws
// randomness. funcOrVar says the name is a function or a variable, which is
// what math/rand bans.
func bannedPackageLevel(pkgPath, name string, funcOrVar bool) bool {
	switch pkgPath {
	case "time":
		switch name {
		case "Now", "Since", "Until", "Sleep", "After", "AfterFunc", "Tick",
			"NewTimer", "NewTicker", "Local", "LoadLocation":
			return true
		}
	case "fmt":
		switch name {
		case "Print", "Printf", "Println", "Fprint", "Fprintf", "Fprintln",
			"Scan", "Scanf", "Scanln", "Fscan", "Fscanf", "Fscanln":
			return true
		}
	case "os", "syscall", "unsafe", "sync", "sync/atomic":
		return true
	case "math/rand", "math/rand/v2":
		return funcOrVar && !strings.HasPrefix(name, "New")
	}
	return false
}

// bannedMethod reports whether a method of a standard type converts to the
// machine's local time zone or drives a running timer.
func bannedMethod(pkgPath, typeName, name string) bool {
	if pkgPath != "time" {
		return false
	}
	switch typeName {
	case "Time":
		return name == "Local"
	case "Timer", "Ticker":
		return name == "Reset" || name == "Stop"
	}
	return false
}

func isChan(t types.Type) bool {
	if t == nil {
		return false
	}
	_, ok := t.Underlying().(*types.Chan)
	return ok
}

// pureStandardLibrary reports whether a standard package holds no I/O, global
// state, randomness, or synchronization, so the core may import it.
func pureStandardLibrary(path string) bool {
	switch path {
	case "bytes", "cmp", "container/heap", "container/list", "container/ring",
		"crypto/sha256", "crypto/sha512",
		"encoding/base32", "encoding/base64", "encoding/binary", "encoding/hex",
		"errors", "fmt",
		"hash", "hash/adler32", "hash/crc32", "hash/crc64", "hash/fnv",
		"iter", "maps", "math", "math/big", "math/bits", "math/cmplx",
		"net/netip", "net/url", "path", "regexp", "regexp/syntax",
		"slices", "sort", "strconv", "strings", "time",
		"unicode", "unicode/utf16", "unicode/utf8", "unique":
		return true
	}
	return false
}
