package mutant

import (
	"go/ast"
	"go/constant"
	"go/token"
	"go/types"
	"slices"
)

// forced finds the site of n, with parents stack, that forces a boolean to
// a constant: a condition of an if, a for or a case of a switch without a
// tag, which ForceConditions makes true and false, or an operand of && or
// ||, which RemoveOperands drops by making it the value that lets the
// other operand decide, true for && and false for ||.
func (f *finder) forced(n ast.Node, stack []ast.Node) (Site, bool) {
	e, ok := n.(ast.Expr)
	if !ok || len(stack) == 0 {
		return Site{}, false
	}
	if p, ok := stack[len(stack)-1].(*ast.BinaryExpr); ok && (p.Op == token.LAND || p.Op == token.LOR) {
		if slices.Contains(f.optional, RemoveOperands) {
			return f.removeOperand(p, e, stack)
		}
		return Site{}, false
	}
	if r, ok := stack[len(stack)-1].(*ast.ReturnStmt); ok {
		if slices.Contains(f.optional, TrueReturns) {
			return f.trueReturn(r, e, stack)
		}
		return Site{}, false
	}
	if !f.condition(e, stack) {
		return Site{}, false
	}
	_, loop := stack[len(stack)-1].(*ast.ForStmt)
	if slices.Contains(f.optional, ForceConditions) || slices.Contains(f.optional, NegateConditions) || (loop && slices.Contains(f.optional, ForceLoops)) {
		return f.forceCondition(e, stack, loop)
	}
	return Site{}, false
}

// trueReturn makes e, the only result of the return statement r, true: a
// return of false is a mutant of ZeroReturns already, and one of true
// changes nothing.
func (f *finder) trueReturn(r *ast.ReturnStmt, e ast.Expr, stack []ast.Node) (Site, bool) {
	sig := f.signature(stack)
	if len(r.Results) != 1 || sig == nil || sig.Results().Len() != 1 || !isBool(sig.Results().At(0).Type()) || !isBool(f.info.TypeOf(e)) {
		return Site{}, false
	}
	if v := f.info.Types[e].Value; v != nil && v.Kind() == constant.Bool && constant.BoolVal(v) {
		return Site{}, false
	}
	s := f.forceSite(e, stack)
	s.Text = shorten(f.source(e))
	s.Mutants = []Mutant{{Kind: TrueReturns, Forced: forcedText(true)}}
	return s, true
}

// condition reports whether e, with parents stack, is the condition of an
// if, a for or a case of a switch without a tag.
func (f *finder) condition(e ast.Expr, stack []ast.Node) bool {
	switch p := stack[len(stack)-1].(type) {
	case *ast.IfStmt:
		return p.Cond == e
	case *ast.ForStmt:
		return p.Cond == e
	case *ast.CaseClause:
		return f.taglessCase(p, e, stack)
	}
	return false
}

// taglessCase reports whether e is an expression of the case clause c of a
// switch without a tag, whose cases are conditions.
func (f *finder) taglessCase(c *ast.CaseClause, e ast.Expr, stack []ast.Node) bool {
	if len(stack) < 3 || !slices.Contains(c.List, e) {
		return false
	}
	s, ok := stack[len(stack)-3].(*ast.SwitchStmt)
	return ok && s.Tag == nil
}

// forceCondition makes the condition e true and false, leaving out the
// value a constant condition has already. ForceConditions makes the
// condition of a loop only false: a loop whose condition is true ends only
// by a break or a return, and go-mutesting, ooze and StrykerJS force a loop
// condition only to false. ForceLoops makes it true, as gomu does; a loop
// that then does not end is stopped as an endless loop.
// NegateConditions makes it its negation, unless it is a constant, whose
// negation is one of the values forced already.
func (f *finder) forceCondition(e ast.Expr, stack []ast.Node, loop bool) (Site, bool) {
	s := f.forceSite(e, stack)
	s.Text = shorten(f.source(e))
	v := f.info.Types[e].Value
	for _, to := range []bool{true, false} {
		kind := ForceConditions
		if loop && to {
			kind = ForceLoops
		}
		if (v != nil && v.Kind() == constant.Bool && constant.BoolVal(v) == to) || !slices.Contains(f.optional, kind) {
			continue
		}
		s.Mutants = append(s.Mutants, Mutant{Kind: kind, Forced: forcedText(to)})
	}
	// A case of a switch without a tag can compare a value of any type
	// with true, which ! does not take.
	if v == nil && isBool(f.info.TypeOf(e)) && slices.Contains(f.optional, NegateConditions) && !f.negatedComparison(e) && !f.droppedNot(e) {
		s.Mutants = append(s.Mutants, Mutant{Kind: NegateConditions, Forced: Negated})
	}
	return s, len(s.Mutants) > 0
}

// removeOperand drops the operand e of b by forcing it to the value that
// lets the other operand decide.
func (f *finder) removeOperand(b *ast.BinaryExpr, e ast.Expr, stack []ast.Node) (Site, bool) {
	other := b.Y
	if e == b.Y {
		other = b.X
	} else if e != b.X {
		return Site{}, false
	}
	s := f.forceSite(e, stack)
	s.Text, s.Replacement = shorten(f.source(b)), shorten(f.source(other))
	s.Mutants = []Mutant{{Kind: RemoveOperands, Forced: forcedText(b.Op == token.LAND)}}
	return s, true
}

// forceSite returns the site of e that a helper forces, compiled one
// mutant at a time where no helper can stand: in a constant context, or
// where e has a boolean type of its own, which the helper's bool result
// would not match.
func (f *finder) forceSite(e ast.Expr, stack []ast.Node) Site {
	s := f.newSite(ShapeForce, token.ILLEGAL, e.Pos(), e.End(), e.Pos())
	if constantContext(e, stack) {
		s.Fallback, s.Constant = true, true
	} else if !plainBool(f.info.TypeOf(e)) {
		s.Fallback = true
	}
	return s
}

// removeNot finds the site of the ! of n, which RemoveNot drops.
func (f *finder) removeNot(n *ast.UnaryExpr, stack []ast.Node) (Site, bool) {
	s := f.newSite(ShapeNot, n.Op, n.Pos(), n.End(), n.OpPos)
	s.Text, s.Replacement = shorten(f.source(n)), shorten(f.source(n.X))
	s.Mutants = []Mutant{{Kind: RemoveNot, From: token.NOT}}
	if constantContext(n, stack) {
		s.Fallback, s.Constant = true, true
	} else if !plainBool(f.info.TypeOf(n)) {
		s.Fallback = true
	}
	return s, true
}

// droppedNot reports whether REMOVE_NOT makes of e the program !(e) is: e
// is !x, which it turns into x, and the run makes that kind and does not
// leave it out.
func (f *finder) droppedNot(e ast.Expr) bool {
	u, ok := e.(*ast.UnaryExpr)
	return ok && u.Op == token.NOT && slices.Contains(f.optional, RemoveNot) && !slices.Contains(f.disabled, RemoveNot)
}

// isBool reports whether t is a boolean type, bool or one defined on it.
func isBool(t types.Type) bool {
	b, ok := t.Underlying().(*types.Basic)
	return ok && b.Info()&types.IsBoolean != 0
}

// plainBool reports whether t is bool or an untyped boolean, which the
// helpers take and return.
func plainBool(t types.Type) bool {
	b, ok := types.Unalias(t).(*types.Basic)
	return ok && (b.Kind() == types.Bool || b.Kind() == types.UntypedBool)
}

// Negated is the Mutant.Forced of a ShapeForce mutant that negates its
// condition instead of forcing it to a constant.
const Negated = "!"

// forcedText is the Go source of the constant a forcing mutant gives.
func forcedText(to bool) string {
	if to {
		return "true"
	}
	return "false"
}

// negatedComparison reports whether CONDITIONALS_NEGATION makes of e the
// program !(e) is: e is a comparison it negates, of values that are not
// floats unless it is == or !=, as !(a < b) holds for NaN and a >= b does
// not, its operator is on the line it starts on, and the run does not
// leave CONDITIONALS_NEGATION out.
func (f *finder) negatedComparison(e ast.Expr) bool {
	b, ok := ast.Unparen(e).(*ast.BinaryExpr)
	if !ok || slices.Contains(f.disabled, ConditionalsNegation) {
		return false
	}
	// The site of the negation is on the line e starts on, and the other
	// on the line of the operator; --diff keeps them together only when
	// the two lines are one.
	if f.fset.Position(e.Pos()).Line != f.fset.Position(b.OpPos).Line {
		return false
	}
	if _, negated := negationSwap[b.Op]; !negated {
		return false
	}
	if b.Op == token.EQL || b.Op == token.NEQ {
		return true
	}
	t, ok := f.info.TypeOf(b.X).Underlying().(*types.Basic)
	return ok && t.Info()&types.IsFloat == 0
}
