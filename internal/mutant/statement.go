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

// removeBranch finds the mutant that removes n, a break or a continue
// without a label that ends or skips an iteration of a loop. A break of a
// switch or a select ends a case that ends anyway, and a continue that
// ends the body of its loop skips nothing, so neither has a mutant.
func (f *finder) removeBranch(n *ast.BranchStmt, stack []ast.Node) (Site, bool) {
	if n.Label != nil || !listed(n, stack) {
		return Site{}, false
	}
	if (n.Tok == token.BREAK && !breaksLoop(stack)) || (n.Tok == token.CONTINUE && endsBody(n, stack)) || (n.Tok != token.BREAK && n.Tok != token.CONTINUE) {
		return Site{}, false
	}
	s := f.newSite(ShapeRemove, token.ILLEGAL, n.Pos(), n.End(), n.Pos())
	s.Text, s.Replacement = n.Tok.String(), "removed"
	s.Mutants = []Mutant{{Kind: RemoveLoopCtrl}}
	return s, true
}

// breaksLoop reports whether a break without a label in stack ends a loop:
// whether the innermost for, range, switch or select around it is a loop.
func breaksLoop(stack []ast.Node) bool {
	for _, n := range slices.Backward(stack) {
		switch n.(type) {
		case *ast.ForStmt, *ast.RangeStmt:
			return true
		case *ast.SwitchStmt, *ast.TypeSwitchStmt, *ast.SelectStmt, *ast.FuncLit, *ast.FuncDecl:
			return false
		}
	}
	return false
}

// endsBody reports whether nothing runs after n before the next iteration
// of its loop: n is the last statement of the loop's body, or of a block,
// an if or an else, or a case of a switch, that is itself last that way.
func endsBody(n ast.Stmt, stack []ast.Node) bool {
	var last ast.Node = n
	for _, p := range slices.Backward(stack) {
		switch p := p.(type) {
		case *ast.BlockStmt:
			// A case ends its switch wherever it stands among the cases.
			if _, isCase := last.(*ast.CaseClause); !isCase && (len(p.List) == 0 || p.List[len(p.List)-1] != last) {
				return false
			}
			last = p
		case *ast.CaseClause:
			if len(p.Body) == 0 || p.Body[len(p.Body)-1] != last {
				return false
			}
			last = p
		case *ast.IfStmt:
			// The if ends where its body or its else does.
			last = p
		case *ast.SwitchStmt, *ast.TypeSwitchStmt:
			last = p
		case *ast.ForStmt:
			return p.Body == last
		case *ast.RangeStmt:
			return p.Body == last
		default:
			return false
		}
	}
	return false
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
