package mutant

import (
	"go/ast"
	"go/token"
	"go/types"
)

// runNow finds the mutant that calls the function of stmt, a defer or a go
// statement with the call call, at once. The switched binary writes the
// call a second time, which keeps every line where it was only when the
// statement is on one line; a function literal called with no arguments
// is kept in a variable instead.
func (f *finder) runNow(stmt ast.Stmt, call *ast.CallExpr, keyword string) (Site, bool) {
	s := f.newSite(ShapeRunNow, token.ILLEGAL, stmt.Pos(), stmt.End(), call.Pos())
	_, literal := call.Fun.(*ast.FuncLit)
	switch {
	case f.fset.Position(stmt.Pos()).Line == f.fset.Position(stmt.End()).Line:
		s.Zero = f.source(call)
	case literal && len(call.Args) == 0 && f.fset.Position(call.Lparen).Line == f.fset.Position(call.Rparen).Line &&
		f.fset.Position(stmt.Pos()).Line == f.fset.Position(call.Pos()).Line:
		// The keyword and the literal on one line: the rewrite replaces
		// what lies between them, which then holds no line break.
		s.Split = f.fset.Position(call.Fun.End()).Offset
	default:
		return Site{}, false
	}
	s.Text = keyword + " " + callText(call)
	s.Replacement = callText(call) + " at once"
	s.Mutants = []Mutant{{Kind: RunNow}}
	return s, true
}

// breakRange finds the mutant that leaves the range loop n before the
// body of its first iteration.
func (f *finder) breakRange(n *ast.RangeStmt) (Site, bool) {
	s := f.newSite(ShapeBreak, token.ILLEGAL, n.Pos(), n.End(), n.Pos())
	s.Split = f.fset.Position(n.Body.Lbrace).Offset + 1
	s.Text, s.Replacement = "for range "+shorten(types.ExprString(n.X)), "break first"
	s.Mutants = []Mutant{{Kind: BreakRanges}}
	return s, true
}

// selectOf returns the select whose comm clause holds n, with parents
// stack, as its channel, and whether n is that channel.
func selectOf(n ast.Expr, stack []ast.Node) (*ast.SelectStmt, *ast.CommClause, bool) {
	i := len(stack) - 1
	switch p := stack[i].(type) {
	case *ast.SendStmt:
		if p.Chan != n {
			return nil, nil, false
		}
	case *ast.UnaryExpr:
		if p.Op != token.ARROW || i < 1 {
			return nil, nil, false
		}
		i--
		switch q := stack[i].(type) {
		case *ast.ExprStmt:
		case *ast.AssignStmt:
			if len(q.Rhs) != 1 || q.Rhs[0] != p {
				return nil, nil, false
			}
		default:
			return nil, nil, false
		}
	default:
		return nil, nil, false
	}
	if i < 3 {
		return nil, nil, false
	}
	clause, ok := stack[i-1].(*ast.CommClause)
	if !ok || clause.Comm != stack[i] {
		return nil, nil, false
	}
	sel, ok := stack[i-3].(*ast.SelectStmt)
	return sel, clause, ok && len(sel.Body.List) >= 2
}

// removeCase finds the mutant that keeps the case of a select whose
// channel n is from being chosen: the channel becomes nil, on which no
// send or receive is ready.
func (f *finder) removeCase(n ast.Expr, stack []ast.Node) (Site, bool) {
	_, clause, ok := selectOf(n, stack)
	if !ok {
		return Site{}, false
	}
	t := f.info.TypeOf(n)
	name, ok := f.typeName(t, n.Pos())
	if !ok {
		return Site{}, false
	}
	s := f.zeroSite(n, RemoveSelectCases, "", "never chosen", nilOf(name))
	s.Text = "case " + shorten(f.source(clause.Comm)) + ":"
	return s, true
}

// plainComm reports whether the send or receive comm, nil for a default,
// reads only variables, fields and constants. The receive of a receive
// case is the case itself; a receive in the value a case sends is not.
func plainComm(comm ast.Stmt) bool {
	switch c := comm.(type) {
	case nil:
		return true
	case *ast.SendStmt:
		return plain(c.Chan) && plain(c.Value)
	case *ast.ExprStmt:
		return plainReceive(c.X)
	case *ast.AssignStmt:
		return len(c.Rhs) == 1 && plainReceive(c.Rhs[0])
	}
	return false
}

// plainReceive reports whether e receives from a variable, a field or a
// constant.
func plainReceive(e ast.Expr) bool {
	u, ok := ast.Unparen(e).(*ast.UnaryExpr)
	return ok && u.Op == token.ARROW && plain(u.X)
}

// plain reports whether e is a name, a field of one or a literal.
func plain(e ast.Expr) bool {
	switch x := ast.Unparen(e).(type) {
	case *ast.Ident, *ast.BasicLit:
		return true
	case *ast.SelectorExpr:
		return plain(x.X)
	}
	return false
}

// removeDefault finds the mutant that removes the default of the select n
// with two or more clauses, so the select waits for another case. The
// switched binary goes back to the select from its default; a labeled
// select is left alone, as break and continue name its label.
func (f *finder) removeDefault(n *ast.SelectStmt, stack []ast.Node) (Site, bool) {
	if len(n.Body.List) < 2 {
		return Site{}, false
	}
	if _, labeled := stack[len(stack)-1].(*ast.LabeledStmt); labeled {
		return Site{}, false
	}
	// The switched binary evaluates the channels and values again each
	// time it goes back to the select, a separate build once: they must
	// be variables, fields or constants, which reading again changes
	// nothing.
	for _, c := range n.Body.List {
		if clause, ok := c.(*ast.CommClause); ok && !plainComm(clause.Comm) {
			return Site{}, false
		}
	}
	for _, c := range n.Body.List {
		clause, ok := c.(*ast.CommClause)
		if !ok || clause.Comm != nil {
			continue
		}
		s := f.newSite(ShapeDefault, token.ILLEGAL, n.Pos(), clause.End(), clause.Pos())
		s.Split = f.fset.Position(clause.Colon).Offset + 1
		s.Text, s.Replacement = "select default", "removed"
		s.Mutants = []Mutant{{Kind: RemoveSelectCases}}
		// A local that only the default reads, or a label that only it
		// branches to, is unused without it, which does not compile; the
		// switched binary keeps the default.
		s.CheckEach = f.readsLocal(clause.Body)
		return s, true
	}
	return Site{}, false
}

// readsLocal reports whether one of stmts names a local variable or a label
// declared outside them.
func (f *finder) readsLocal(stmts []ast.Stmt) bool {
	if len(stmts) == 0 {
		return false
	}
	start, end := stmts[0].Pos(), stmts[len(stmts)-1].End()
	found := false
	for _, st := range stmts {
		ast.Inspect(st, func(n ast.Node) bool {
			id, ok := n.(*ast.Ident)
			if !ok || found {
				return !found
			}
			obj := f.info.Uses[id]
			if obj == nil || (obj.Pos() >= start && obj.Pos() < end) {
				return true
			}
			if _, label := obj.(*types.Label); label || f.local(obj) {
				found = true
			}
			return !found
		})
	}
	return found
}
