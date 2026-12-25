package mutant

import (
	"go/ast"
	"go/constant"
	"go/token"
	"go/types"
	"slices"
)

// A mutant that is the program it came from can never be killed. It costs
// a run of the tests and counts against the score. The few that the types
// and the constants of one expression prove are left out.

// identities are the operators that give x with a zero on the right of an
// integer x, and with a one on the right of an integer or a float.
var (
	zeroIdentities = []token.Token{token.ADD, token.SUB, token.OR, token.XOR, token.AND_NOT, token.SHL, token.SHR}
	oneIdentities  = []token.Token{token.MUL, token.QUO}
)

// realNumber reports whether t is an integer or floating-point type, or a
// type parameter that holds only those. x * 1 and x / 1 are x for them; a
// complex zero keeps the sign of its parts through * 1 and not through / 1.
func realNumber(t types.Type) bool {
	return t != nil && operable(t, types.IsInteger|types.IsFloat)
}

// dropSame takes out of s, the site of x op y, the mutants that give the
// same value for every x and y: one identity for another, and against the
// least value of the other side a comparison that cannot be told from op,
// or from a mutant before it.
func (f *finder) dropSame(s *Site, x, y ast.Expr, op token.Token) {
	var classes [][]token.Token
	switch {
	case isComparison(op):
		classes = f.sameComparisons(x, y)
	case f.constantInt(y, 0) && integer(f.info.TypeOf(x)) && slices.Contains(zeroIdentities, op):
		classes = [][]token.Token{zeroIdentities}
	case f.constantInt(y, 1) && realNumber(f.info.TypeOf(x)) && slices.Contains(oneIdentities, op):
		classes = [][]token.Token{oneIdentities}
	}
	for _, same := range classes {
		// The operator stands for its class, and otherwise the first
		// mutant of a kind the run makes does.
		taken := slices.Contains(same, op)
		s.Mutants = slices.DeleteFunc(s.Mutants, func(m Mutant) bool {
			if !slices.Contains(same, OperatorOf(m.To)) {
				return false
			}
			if taken {
				return true
			}
			taken = !slices.Contains(f.disabled, m.Kind)
			return false
		})
	}
}

// sameComparisons returns the comparisons that cannot be told from each
// other when one of x and y is the least value of the other: zero beside a
// value never below it, or the empty string beside a string. There == is
// <= and != is >, and with the least value on the left == is >= and != is
// <.
func (f *finder) sameComparisons(x, y ast.Expr) [][]token.Token {
	switch {
	case f.leastOf(y, x):
		return [][]token.Token{{token.EQL, token.LEQ}, {token.NEQ, token.GTR}}
	case f.leastOf(x, y):
		return [][]token.Token{{token.EQL, token.GEQ}, {token.NEQ, token.LSS}}
	}
	return nil
}

// leastOf reports whether least is a constant that no value of other is
// below: zero for a length, a capacity or an unsigned number, and the
// empty string for a string that is no constant.
func (f *finder) leastOf(least, other ast.Expr) bool {
	if f.constantInt(least, 0) {
		return f.neverNegative(other)
	}
	c := f.info.Types[least].Value
	if c == nil || c.Kind() != constant.String || constant.StringVal(c) != "" {
		return false
	}
	tv := f.info.Types[other]
	return tv.Value == nil && tv.Type != nil && operable(tv.Type, types.IsString)
}

// constantInt reports whether e is a constant equal to v.
func (f *finder) constantInt(e ast.Expr, v int64) bool {
	c := f.info.Types[e].Value
	if c == nil {
		return false
	}
	switch c.Kind() {
	case constant.Int, constant.Float:
		return constant.Compare(c, token.EQL, constant.MakeInt64(v))
	default:
		return false
	}
}

// neverNegative reports whether e is a length, a capacity, a value of an
// unsigned type or the index of a range statement that nothing else sets,
// and no constant.
func (f *finder) neverNegative(e ast.Expr) bool {
	tv := f.info.Types[e]
	if tv.Value != nil || tv.Type == nil {
		return false
	}
	if b, ok := tv.Type.Underlying().(*types.Basic); ok && b.Info()&types.IsUnsigned != 0 {
		return true
	}
	if id, ok := ast.Unparen(e).(*ast.Ident); ok {
		obj := f.info.Uses[id]
		l := f.facts()
		return obj != nil && l.ranged[obj] && !l.written[obj] && !l.exposed[obj]
	}
	call, ok := ast.Unparen(e).(*ast.CallExpr)
	if !ok {
		return false
	}
	id, ok := ast.Unparen(call.Fun).(*ast.Ident)
	if !ok {
		return false
	}
	b, ok := f.info.Uses[id].(*types.Builtin)
	return ok && (b.Name() == "len" || b.Name() == "cap")
}

// zeroVariable reports whether e names a local variable declared without a
// value, as var zero T, that nothing writes, so that it holds the zero
// value of dst, its type.
func (f *finder) zeroVariable(e ast.Expr, dst types.Type) bool {
	id, ok := ast.Unparen(e).(*ast.Ident)
	if !ok {
		return false
	}
	obj := f.info.Uses[id]
	if obj == nil || !f.local(obj) || !types.Identical(obj.Type(), dst) {
		return false
	}
	l := f.facts()
	return l.bare[obj] && !l.written[obj] && !l.exposed[obj]
}

// endsIteration reports whether the break or continue that stack leads to
// stands in a switch or select statement after which the loop body ends. A
// break there leaves the statement and the next iteration starts, as after
// a continue, so one in place of the other is the same program.
func endsIteration(stack []ast.Node) bool {
	i := len(stack) - 1
	for ; i >= 0; i-- {
		switch stack[i].(type) {
		case *ast.SwitchStmt, *ast.TypeSwitchStmt, *ast.SelectStmt:
			return lastOfLoopBody(stack[:i], stack[i])
		case *ast.ForStmt, *ast.RangeStmt, *ast.FuncLit, *ast.FuncDecl:
			return false
		}
	}
	return false
}

// lastOfLoopBody reports whether nothing runs between the end of child and
// the end of the body of the loop around it, with stack the nodes around
// child: each statement on the way out is the last of its block or clause.
func lastOfLoopBody(stack []ast.Node, child ast.Node) bool {
	for _, parent := range slices.Backward(stack) {
		switch p := parent.(type) {
		case *ast.BlockStmt:
			if !lastStatement(p.List, child) {
				return false
			}
		case *ast.CaseClause:
			if !lastStatement(p.Body, child) {
				return false
			}
		case *ast.CommClause:
			if !lastStatement(p.Body, child) {
				return false
			}
		case *ast.IfStmt:
			if child != p.Body && child != p.Else {
				return false
			}
		case *ast.SwitchStmt, *ast.TypeSwitchStmt, *ast.SelectStmt, *ast.LabeledStmt:
			// The end of one of them is the end of what holds it.
		case *ast.ForStmt:
			return child == p.Body
		case *ast.RangeStmt:
			return child == p.Body
		default:
			return false
		}
		child = parent
	}
	return false
}

// lastStatement reports whether child ends list, or is a clause of a
// switch or select statement, none of which runs on into the next.
func lastStatement(list []ast.Stmt, child ast.Node) bool {
	switch child.(type) {
	case *ast.CaseClause, *ast.CommClause:
		return true
	}
	return len(list) > 0 && list[len(list)-1] == child
}
