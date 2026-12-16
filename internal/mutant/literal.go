package mutant

import (
	"go/ast"
	"go/constant"
	"go/token"
	"go/types"
	"slices"
)

// literalSite finds the site of the literal n, with parents stack, that
// InvertBooleans or ChangeNumbers makes. A literal in a constant
// declaration, an array length or a larger constant expression is left
// alone: there no call can stand, and a call inside a constant expression
// would make the compiler compute the rest of it in a fixed type rather
// than exactly.
func (f *finder) literalSite(n ast.Expr, stack []ast.Node) (Site, bool) {
	if len(stack) == 0 || constantContext(n, stack) {
		return Site{}, false
	}
	if p, ok := stack[len(stack)-1].(ast.Expr); ok && f.info.Types[p].Value != nil {
		return Site{}, false
	}
	switch n := n.(type) {
	case *ast.Ident:
		if slices.Contains(f.optional, InvertBooleans) {
			return f.invertBoolean(n, stack)
		}
	case *ast.BasicLit:
		if (n.Kind == token.INT || n.Kind == token.FLOAT) && slices.Contains(f.optional, ChangeNumbers) {
			return f.changeNumber(n, stack)
		}
	}
	return Site{}, false
}

// invertBoolean makes the predeclared true or false n the other.
func (f *finder) invertBoolean(n *ast.Ident, stack []ast.Node) (Site, bool) {
	c, ok := f.info.Uses[n].(*types.Const)
	if !ok || c.Parent() != types.Universe || (n.Name != "true" && n.Name != "false") {
		return Site{}, false
	}
	s := f.forceSite(n, stack)
	to := n.Name == "false"
	s.Text, s.Replacement = n.Name, forcedText(to)
	s.Mutants = []Mutant{{Kind: InvertBooleans, Forced: forcedText(to)}}
	return s, true
}

// changeNumber makes the number literal n one more and one less, leaving
// out a value its type cannot hold, a zero made negative, which a length,
// a capacity, an index or a shift count rejects, and a divisor of 1 made 0.
func (f *finder) changeNumber(n *ast.BasicLit, stack []ast.Node) (Site, bool) {
	tv := f.info.Types[n]
	if tv.Value == nil {
		return Site{}, false
	}
	s := f.newSite(ShapeNumber, n.Kind, n.Pos(), n.End(), n.Pos())
	s.Text = n.Value
	f.nameResult(&s, n)
	one := constant.MakeInt64(1)
	for _, op := range []token.Token{token.ADD, token.SUB} {
		v := constant.BinaryOp(tv.Value, op, one)
		switch {
		case op == token.SUB && constant.Sign(tv.Value) == 0:
		case op == token.SUB && divisor(n, stack) && constant.Compare(tv.Value, token.EQL, one):
		case !holdsValue(f.info.TypeOf(n), v):
		default:
			s.Mutants = append(s.Mutants, Mutant{Kind: ChangeNumbers, From: n.Kind, To: op})
		}
	}
	// A value made equal to another case or key, or an index made out of
	// range, does not compile, though it runs in the switched binary.
	s.CheckEach = checkedPlace(n, stack)
	return s, len(s.Mutants) > 0
}

// divisor reports whether n is the right operand of a division or a
// remainder.
func divisor(n ast.Expr, stack []ast.Node) bool {
	switch p := stack[len(stack)-1].(type) {
	case *ast.BinaryExpr:
		return p.Y == n && (p.Op == token.QUO || p.Op == token.REM)
	case *ast.AssignStmt:
		return slices.Contains(p.Rhs, n) && (p.Tok == token.QUO_ASSIGN || p.Tok == token.REM_ASSIGN)
	}
	return false
}

// checkedPlace reports whether n is a case of a switch, a key of a
// composite literal or an index, where a changed value can clash with
// another or fall out of range at compile time.
func checkedPlace(n ast.Expr, stack []ast.Node) bool {
	switch p := stack[len(stack)-1].(type) {
	case *ast.CaseClause:
		return true
	case *ast.KeyValueExpr:
		return p.Key == n
	case *ast.IndexExpr, *ast.SliceExpr:
		return true
	}
	return false
}

// holdsValue reports whether a value of type t, an integer type, can hold
// v; int, uint and uintptr hold only what 32 bits hold, as on 32-bit
// platforms. Other types hold any v.
func holdsValue(t types.Type, v constant.Value) bool {
	b, ok := types.Unalias(t).Underlying().(*types.Basic)
	if !ok || b.Info()&types.IsInteger == 0 {
		return true
	}
	bits := map[types.BasicKind]int{
		types.Int8: 8, types.Int16: 16, types.Int32: 32, types.Int64: 64, types.Int: 32,
		types.Uint8: 8, types.Uint16: 16, types.Uint32: 32, types.Uint64: 64, types.Uint: 32, types.Uintptr: 32,
	}[b.Kind()]
	if bits == 0 {
		// An untyped integer holds any value.
		return true
	}
	lo, hi := constant.MakeInt64(0), constant.Shift(constant.MakeInt64(1), token.SHL, uint(bits))
	if b.Info()&types.IsUnsigned == 0 {
		hi = constant.Shift(constant.MakeInt64(1), token.SHL, uint(bits-1))
		lo = constant.UnaryOp(token.SUB, hi, 0)
	}
	return constant.Compare(v, token.GEQ, lo) && constant.Compare(v, token.LSS, hi)
}
