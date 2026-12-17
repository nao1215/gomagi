package mutant

import (
	"go/ast"
	"go/token"
	"go/types"
	"slices"
)

// statement finds the mutant that removes n, a defer, go or channel send
// statement that stands in a list of statements.
func (f *finder) statement(n ast.Stmt, stack []ast.Node) (Site, bool) {
	if !listed(n, stack) {
		return Site{}, false
	}
	s := f.newSite(ShapeRemove, token.ILLEGAL, n.Pos(), n.End(), n.Pos())
	switch n := n.(type) {
	case *ast.DeferStmt:
		s.Text = "defer " + callText(n.Call)
	case *ast.GoStmt:
		s.Text = "go " + callText(n.Call)
	case *ast.SendStmt:
		s.Text = shorten(types.ExprString(n.Chan) + " <- " + types.ExprString(n.Value))
	default:
		return Site{}, false
	}
	s.Replacement = "removed"
	s.Mutants = []Mutant{{Kind: RemoveStatements}}
	return s, true
}

// callText shows call as a report line does: the function, and ... for its
// arguments.
func callText(call *ast.CallExpr) string {
	if _, ok := call.Fun.(*ast.FuncLit); ok {
		return "func(){…}()"
	}
	if len(call.Args) > 0 {
		return shorten(types.ExprString(call.Fun)) + "(...)"
	}
	return shorten(types.ExprString(call.Fun)) + "()"
}

// nilError finds the mutant that makes n, a variable of type error that a
// return statement returns, nil.
func (f *finder) nilError(n *ast.Ident, stack []ast.Node) (Site, bool) {
	if len(stack) == 0 {
		return Site{}, false
	}
	if _, ok := stack[len(stack)-1].(*ast.ReturnStmt); !ok {
		return Site{}, false
	}
	v, ok := f.info.Uses[n].(*types.Var)
	if !ok || !types.Identical(v.Type(), types.Universe.Lookup("error").Type()) {
		return Site{}, false
	}
	s := f.newSite(ShapeNilError, token.ILLEGAL, n.Pos(), n.End(), n.Pos())
	s.Text, s.Replacement = n.Name, "nil"
	s.Mutants = []Mutant{{Kind: NilErrors}}
	return s, true
}

// identSite finds the site of the identifier n, with parents stack, that
// NilErrors or a literal kind makes.
func (f *finder) identSite(n *ast.Ident, stack []ast.Node) (Site, bool) {
	if slices.Contains(f.optional, NilErrors) {
		if s, ok := f.nilError(n, stack); ok {
			return s, true
		}
	}
	return f.literalSite(n, stack)
}
