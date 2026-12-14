package core

import (
	"go/ast"
	"go/types"
	"slices"
)

// ioPackage reports whether the functions and methods of the standard
// package at path do I/O, apart from those pureInIOPackage names.
func ioPackage(path string) bool {
	switch path {
	case "os", "os/exec", "os/signal", "os/user",
		"net", "net/http", "net/rpc", "net/smtp",
		"database/sql", "io", "io/fs", "io/ioutil", "bufio",
		"log", "log/slog", "log/syslog",
		"crypto/rand", "syscall", "plugin":
		return true
	}
	return false
}

// pureInIOPackageName reports whether the name is one of the functions and
// methods of an I/O package that do no I/O: path.Name for a function,
// path.Type.Name for a method, and path.Type.* for every method of the type.
func pureInIOPackageName(name string) bool {
	switch name {
	case "os.IsNotExist", "os.IsExist", "os.IsPermission", "os.IsTimeout",
		"os.IsPathSeparator", "os.SameFile",
		"net.JoinHostPort", "net.SplitHostPort", "net.ParseIP", "net.ParseCIDR",
		"net.IP.*", "net.IPMask.*", "net.IPNet.*",
		"net/http.StatusText", "net/http.CanonicalHeaderKey",
		"net/http.NewRequest", "net/http.NewRequestWithContext",
		"net/http.Header.Get", "net/http.Header.Set", "net/http.Header.Add",
		"net/http.Header.Del", "net/http.Header.Values", "net/http.Header.Clone",
		"io/fs.ValidPath":
		return true
	}
	return false
}

// ioInPurePackage reports whether the function of that path.Name belongs to
// another standard package and does I/O.
func ioInPurePackage(name string) bool {
	switch name {
	case "path/filepath.Abs", "path/filepath.EvalSymlinks", "path/filepath.Glob",
		"path/filepath.Walk", "path/filepath.WalkDir":
		return true
	}
	return false
}

// ioCall reports whether call does I/O: it calls a func parameter bound to
// I/O, or a function ioFunc counts as I/O.
func (f *finder) ioCall(call *ast.CallExpr) bool {
	if param, ok := f.info.ObjectOf(identOf(call.Fun)).(*types.Var); ok {
		return f.ioParams[param]
	}
	fn := f.callee(call)
	return fn != nil && f.ioFunc(fn)
}

// ioFunc reports whether calling fn does I/O: whether the core could not make
// the call. A core function, a pure function of an I/O package, a method of an
// interface the core may receive, and a function of another standard package,
// an -allow-import package, or a shell package are not I/O.
func (f *finder) ioFunc(fn *types.Func) bool {
	if f.inCore(fn.Pkg()) || pureInIOPackage(fn) {
		return false
	}
	if recv := fn.Signature().Recv(); recv != nil {
		if iface, ok := recv.Type().Underlying().(*types.Interface); ok {
			return !allowedInterface(iface, f.boundary.Core)
		}
	}
	if fn.Pkg() == nil {
		return false
	}
	path := fn.Pkg().Path()
	switch {
	case coreBanned(fn), ioPackage(path), ioInPurePackage(path + "." + fn.Name()):
		return true
	case f.boundary.Standard[path], slices.Contains(f.boundary.AllowImports, path):
		return false
	case f.shell[path]:
		return f.ioFuncs[fn.Origin().FullName()]
	}
	return true
}

// shellFunc is one function or method a shell package declares, keyed by the
// full name of its generic origin, so a call of an instantiation finds it.
type shellFunc struct {
	f    *finder
	key  string
	body *ast.BlockStmt
}

// markShellIO finds the shell functions whose bodies do I/O and the func
// parameters every caller binds to I/O. Each round can only add to them, so
// it stops at the first round that adds nothing, within one round more than
// there are functions and parameters.
func markShellIO(pkgs []Package, finders []*finder) {
	ioFuncs := map[string]bool{}
	var funcs []shellFunc
	rounds := 1
	for i, p := range pkgs {
		f := finders[i]
		f.ioFuncs = ioFuncs
		rounds += len(f.paramArgs)
		for _, file := range p.Files {
			for _, d := range file.Syntax.Decls {
				if fd, ok := d.(*ast.FuncDecl); ok && fd.Body != nil {
					funcs = append(funcs, shellFunc{f, f.info.Defs[fd.Name].(*types.Func).FullName(), fd.Body})
				}
			}
		}
	}
	rounds += len(funcs)
	for range rounds {
		grew := false
		for _, fn := range funcs {
			if ioFuncs[fn.key] || !fn.f.doesIO(fn.body) {
				continue
			}
			ioFuncs[fn.key] = true
			grew = true
		}
		for _, f := range finders {
			grew = f.bindIOParams() || grew
		}
		if !grew {
			return
		}
	}
}

// doesIO reports whether any call under n, in a function literal too, is I/O.
func (f *finder) doesIO(n ast.Node) bool {
	found := false
	ast.Inspect(n, func(n ast.Node) bool {
		if call, ok := n.(*ast.CallExpr); ok && f.ioCall(call) {
			found = true
		}
		return !found
	})
	return found
}

// bindIOParams marks each parameter that every caller binds to a function
// ioFunc counts as I/O, named by an identifier or a selector, and reports
// whether it marked one.
func (f *finder) bindIOParams() bool {
	grew := false
	for param, args := range f.paramArgs {
		if f.ioParams[param] || slices.ContainsFunc(args, f.notIOArg) {
			continue
		}
		f.ioParams[param] = true
		grew = true
	}
	return grew
}

// notIOArg reports whether an argument is anything but a function ioFunc
// counts as I/O: another value, or nil for arguments that do not line up.
func (f *finder) notIOArg(arg ast.Expr) bool {
	fn, ok := f.info.ObjectOf(identOf(arg)).(*types.Func)
	return !ok || !f.ioFunc(fn)
}

// pureInIOPackage reports whether fn is a function or method of an I/O
// package that does no I/O.
func pureInIOPackage(fn *types.Func) bool {
	if fn.Pkg() == nil {
		return false
	}
	path := fn.Pkg().Path()
	if owner := receiverName(fn); owner != "" {
		return pureInIOPackageName(path+"."+owner+".*") || pureInIOPackageName(path+"."+owner+"."+fn.Name())
	}
	return pureInIOPackageName(path + "." + fn.Name())
}

// coreBanned reports whether the core may not call fn, judged as checkSymbol
// judges a call in the core.
func coreBanned(fn *types.Func) bool {
	if owner := receiverName(fn); owner != "" {
		return bannedMethod(fn.Pkg().Path(), owner, fn.Name())
	}
	return packageLevel(fn) && bannedPackageLevel(fn.Pkg().Path(), fn.Name(), true)
}
