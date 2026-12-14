package core

import (
	"go/ast"
	"go/token"
)

// A flags-only command rejects unconsumed positional arguments at its CLI boundary.
func (f *finder) rejectsFlags(s *ast.IfStmt) bool {
	if s.Else != nil || len(s.Body.List) != 1 {
		return false
	}
	ret, ok := s.Body.List[0].(*ast.ReturnStmt)
	if !ok || len(ret.Results) != 1 {
		return false
	}
	cond, ok := ast.Unparen(s.Cond).(*ast.BinaryExpr)
	if !ok || cond.Op != token.GTR {
		return false
	}
	zero, ok := ast.Unparen(cond.Y).(*ast.BasicLit)
	return ok && zero.Value == "0" && f.callsNamed(cond.X, "(*flag.FlagSet).NArg") && f.callsNamed(ret.Results[0], "fmt.Errorf")
}

func (f *finder) callsNamed(e ast.Expr, name string) bool {
	call, ok := ast.Unparen(e).(*ast.CallExpr)
	if !ok {
		return false
	}
	fn := f.callee(call)
	return fn != nil && fn.FullName() == name
}
