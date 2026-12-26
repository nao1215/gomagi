package mutant

import (
	"go/ast"
	"go/constant"
	"go/token"
	"go/types"
	"slices"
	"strings"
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
	if f.zeroInteger(y) && !f.usesIota(y) {
		// An integer divided by a constant zero does not compile.
		s.Mutants = slices.DeleteFunc(s.Mutants, func(m Mutant) bool {
			to := OperatorOf(m.To)
			return to == token.QUO || to == token.REM
		})
	}
	classes := f.sameClasses(x, y, op)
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

// sameClasses returns the groups of operators that give the same program
// between x and y, where op stands.
func (f *finder) sameClasses(x, y ast.Expr, op token.Token) [][]token.Token {
	switch {
	case isComparison(op):
		return f.sameComparisons(x, y)
	case f.usesIota(y):
		// The value go/types holds for y is the one of the last constant
		// that repeats it, and the others have their own.
	case f.constantInt(y, 0) && integer(f.info.TypeOf(x)) && slices.Contains(zeroIdentities, op):
		return [][]token.Token{zeroIdentities}
	case f.constantInt(y, 1) && realNumber(f.info.TypeOf(x)) && slices.Contains(oneIdentities, op):
		return [][]token.Token{oneIdentities}
	case (op == token.OR || op == token.XOR) && !f.usesIota(x) && f.bitsOf(x)&f.bitsOf(y) == 0 && !f.repeats(x):
		// No bit is set on both sides, so | and ^ set the same ones.
		return [][]token.Token{{token.OR, token.XOR}}
	}
	return nil
}

// repeats reports whether e is in a constant declaration that a constant
// without a value repeats. Its names can mean other constants each time, as
// one the group itself declares, and the type checker keeps the values of
// the last time only.
func (f *finder) repeats(e ast.Expr) bool {
	found := false
	ast.Inspect(f.file, func(n ast.Node) bool {
		if n == nil || found || n.Pos() > e.Pos() || n.End() < e.End() {
			return false
		}
		d, ok := n.(*ast.GenDecl)
		if !ok || d.Tok != token.CONST {
			return true
		}
		for _, spec := range d.Specs {
			if v, ok := spec.(*ast.ValueSpec); ok && len(v.Values) == 0 {
				found = true
			}
		}
		return false
	})
	return found
}

// usesIota reports whether e reads iota, the counter of a constant
// declaration.
func (f *finder) usesIota(e ast.Expr) bool {
	found := false
	ast.Inspect(e, func(n ast.Node) bool {
		if id, ok := n.(*ast.Ident); ok && f.info.Uses[id] == types.Universe.Lookup("iota") {
			found = true
		}
		return !found
	})
	return found
}

// sameComparisons returns the comparisons that cannot be told from each
// other when one of x and y is the least value of the other: zero beside a
// value never below it, -1 beside the index a search returns, or the empty
// string beside a string. There == is
// <= and != is >, and with the least value on the left == is >= and != is
// <.
func (f *finder) sameComparisons(x, y ast.Expr) [][]token.Token {
	switch {
	case f.leastOf(y, x):
		return [][]token.Token{{token.EQL, token.LEQ}, {token.NEQ, token.GTR}}
	case f.leastOf(x, y):
		return [][]token.Token{{token.EQL, token.GEQ}, {token.NEQ, token.LSS}}
	case f.mostOf(y, x), f.lastOf(y, x):
		return [][]token.Token{{token.EQL, token.GEQ}, {token.NEQ, token.LSS}}
	case f.mostOf(x, y), f.lastOf(x, y):
		return [][]token.Token{{token.EQL, token.LEQ}, {token.NEQ, token.GTR}}
	case f.countsTo(x, y):
		return [][]token.Token{{token.LSS, token.NEQ}}
	case f.countsTo(y, x):
		return [][]token.Token{{token.GTR, token.NEQ}}
	}
	return nil
}

// countsTo reports whether i < bound is the condition of a for statement
// that i != bound would end at the same step: i starts at a constant not
// above bound, grows by one and is set nowhere else, and bound is a
// constant, or the length of a string or a slice that nothing replaces
// while i starts at zero.
func (f *finder) countsTo(i, bound ast.Expr) bool {
	l := f.facts()
	loop := l.bounds[i]
	if loop == nil || loop != l.bounds[bound] {
		return false
	}
	start := f.startOf(l, loop, i)
	if start == nil {
		return false
	}
	if end := f.info.Types[bound].Value; end != nil {
		return end.Kind() == constant.Int && constant.Compare(start, token.LEQ, end)
	}
	return constant.Sign(start) == 0 && f.fixedLength(bound)
}

// startOf returns the constant that loop starts its counter i at, or nil
// when i is not its counter or something besides its post statement sets
// i: an unsigned counter, or one that only grows, is never below zero and
// can still skip the bound.
func (f *finder) startOf(l *locals, loop *ast.ForStmt, i ast.Expr) constant.Value {
	init, ok := loop.Init.(*ast.AssignStmt)
	if !ok || len(init.Lhs) != 1 || len(init.Rhs) != 1 {
		return nil
	}
	counter, ok := init.Lhs[0].(*ast.Ident)
	use, isUse := ast.Unparen(i).(*ast.Ident)
	if !ok || !isUse {
		return nil
	}
	obj := f.info.Defs[counter]
	if obj == nil || f.info.Uses[use] != obj || !l.ranged[obj] || l.written[obj] || l.exposed[obj] {
		return nil
	}
	return f.info.Types[init.Rhs[0]].Value
}

// fixedLength reports whether e is len(v) of a local string or slice v
// that no statement replaces and no other code can write.
func (f *finder) fixedLength(e ast.Expr) bool {
	call, ok := ast.Unparen(e).(*ast.CallExpr)
	if !ok || len(call.Args) != 1 {
		return false
	}
	fun, ok := ast.Unparen(call.Fun).(*ast.Ident)
	if !ok {
		return false
	}
	if b, ok := f.info.Uses[fun].(*types.Builtin); !ok || b.Name() != "len" {
		return false
	}
	v, ok := ast.Unparen(call.Args[0]).(*ast.Ident)
	if !ok {
		return false
	}
	obj := f.info.Uses[v]
	if obj == nil || !f.local(obj) {
		return false
	}
	switch u := obj.Type().Underlying().(type) {
	case *types.Slice:
	case *types.Basic:
		if u.Info()&types.IsString == 0 {
			return false
		}
	default:
		return false
	}
	l := f.facts()
	return !l.replaced[obj] && !l.exposed[obj]
}

// leastOf reports whether least is a constant that no value of other is
// below: zero for a length, a capacity, an unsigned number or a number
// under a mask, the least value of the type of other, and the empty string
// for a string that is no constant.
func (f *finder) leastOf(least, other ast.Expr) bool {
	if f.constantInt(least, 0) {
		return f.neverNegative(other) || f.maskOf(other) != nil
	}
	if f.constantInt(least, -1) {
		return f.searched(other)
	}
	if f.endOf(least, other, false) {
		return true
	}
	c := f.info.Types[least].Value
	if c == nil || c.Kind() != constant.String || constant.StringVal(c) != "" {
		return false
	}
	tv := f.info.Types[other]
	return tv.Value == nil && tv.Type != nil && operable(tv.Type, types.IsString)
}

// searched reports whether e is the result of a search that gives -1 or
// an index: the call itself, or a local variable declared with one that
// nothing sets again and no other code can write.
func (f *finder) searched(e ast.Expr) bool {
	if f.searches(e) {
		return true
	}
	id, ok := ast.Unparen(e).(*ast.Ident)
	if !ok {
		return false
	}
	obj := f.info.Uses[id]
	l := f.facts()
	return obj != nil && f.local(obj) && l.found[obj] && !l.written[obj] && !l.exposed[obj]
}

// searches reports whether e calls a function of strings, bytes or slices
// whose name starts with Index or LastIndex. Each returns an int that is
// -1 when it finds nothing and an index otherwise.
func (f *finder) searches(e ast.Expr) bool {
	call, ok := ast.Unparen(e).(*ast.CallExpr)
	if !ok {
		return false
	}
	fun := ast.Unparen(call.Fun)
	if ix, ok := fun.(*ast.IndexExpr); ok {
		fun = ix.X
	}
	if ix, ok := fun.(*ast.IndexListExpr); ok {
		fun = ix.X
	}
	sel, ok := fun.(*ast.SelectorExpr)
	if !ok {
		return false
	}
	fn, ok := f.info.Uses[sel.Sel].(*types.Func)
	if !ok || fn.Pkg() == nil || fn.Signature().Recv() != nil {
		return false
	}
	switch fn.Pkg().Path() {
	case "strings", "bytes", "slices":
		return strings.HasPrefix(fn.Name(), "Index") || strings.HasPrefix(fn.Name(), "LastIndex")
	}
	return false
}

// lastOf reports whether last is len(xs)-1 and i the index of a range over
// xs, a slice or a string that nothing replaces, so i is never above it.
// The index is one that the range alone sets.
func (f *finder) lastOf(last, i ast.Expr) bool {
	b, ok := ast.Unparen(last).(*ast.BinaryExpr)
	if !ok || b.Op != token.SUB || !f.constantInt(b.Y, 1) || !f.fixedLength(b.X) {
		return false
	}
	id, ok := ast.Unparen(i).(*ast.Ident)
	if !ok {
		return false
	}
	obj := f.info.Uses[id]
	l := f.facts()
	if obj == nil || l.over[obj] == nil || !l.ranged[obj] || l.written[obj] || l.exposed[obj] {
		return false
	}
	name, xs := f.sized(b.X)
	return name == "len" && types.Object(xs) == l.over[obj]
}

// mostOf reports whether most is a constant that no value of other is
// above: the greatest value of its type, or the mask of other, a number
// masked by it.
func (f *finder) mostOf(most, other ast.Expr) bool {
	if f.endOf(most, other, true) {
		return true
	}
	c := f.info.Types[most].Value
	mask := f.maskOf(other)
	return c != nil && mask != nil && c.Kind() == constant.Int && constant.Compare(c, token.EQL, mask)
}

// maskOf returns the constant c of e when e is x&c or c&x with a c above
// zero, which leaves a number from zero to c, or nil.
func (f *finder) maskOf(e ast.Expr) constant.Value {
	b, ok := ast.Unparen(e).(*ast.BinaryExpr)
	if !ok || b.Op != token.AND || f.info.Types[e].Value != nil {
		return nil
	}
	for _, side := range []ast.Expr{b.X, b.Y} {
		if c := f.info.Types[side].Value; c != nil && c.Kind() == constant.Int && constant.Sign(c) > 0 {
			return c
		}
	}
	return nil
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
// unsigned type, the index of a range statement that nothing else sets, a
// counter that only grows or an operation that keeps the sign of such a
// number, and no constant.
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
		if obj == nil || !f.local(obj) || l.exposed[obj] {
			return false
		}
		return l.ranged[obj] && !l.written[obj] || f.onlyGrows(l, obj)
	}
	if b, ok := ast.Unparen(e).(*ast.BinaryExpr); ok {
		return f.keepsSign(b)
	}
	return f.measures(e)
}

// measures reports whether e calls len or cap.
func (f *finder) measures(e ast.Expr) bool {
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

// keepsSign reports whether b gives no number below zero because its left
// side is never below zero: a remainder, which takes the sign of the number
// divided, a quotient by a constant above zero, or a shift to the right.
func (f *finder) keepsSign(b *ast.BinaryExpr) bool {
	switch b.Op {
	case token.REM, token.SHR:
	case token.QUO:
		if c := f.info.Types[b.Y].Value; c == nil || c.Kind() != constant.Int || constant.Sign(c) <= 0 {
			return false
		}
	default:
		return false
	}
	return f.neverNegative(b.X)
}

// endOf reports whether end is a constant equal to the least value of the
// type of other, or to its greatest when greatest is set. The type is an
// integer type of a fixed size, since int and uint have other ends where
// they have 32 bits, and other is no constant.
func (f *finder) endOf(end, other ast.Expr, greatest bool) bool {
	c, tv := f.info.Types[end].Value, f.info.Types[other]
	if c == nil || c.Kind() != constant.Int || tv.Value != nil || tv.Type == nil {
		return false
	}
	b, ok := tv.Type.Underlying().(*types.Basic)
	if !ok || b.Info()&types.IsInteger == 0 || slices.Contains([]types.BasicKind{types.Int, types.Uint, types.Uintptr}, b.Kind()) {
		return false
	}
	bits, unsigned := widthOf(b), b.Info()&types.IsUnsigned != 0
	one := constant.MakeInt64(1)
	var want constant.Value
	switch {
	case greatest && unsigned:
		want = constant.BinaryOp(constant.Shift(one, token.SHL, bits), token.SUB, one)
	case greatest:
		want = constant.BinaryOp(constant.Shift(one, token.SHL, bits-1), token.SUB, one)
	case unsigned:
		return false // zero, which leastOf knows
	default:
		want = constant.UnaryOp(token.SUB, constant.Shift(one, token.SHL, bits-1), 0)
	}
	return constant.Compare(c, token.EQL, want)
}

// onlyGrows reports whether obj is an int or an int64 that starts at zero or
// at a constant above it and that only v++ and v = c with such a constant
// set. A narrower type could
// pass its greatest value.
func (f *finder) onlyGrows(l *locals, obj types.Object) bool {
	b, ok := obj.Type().Underlying().(*types.Basic)
	if !ok || (b.Kind() != types.Int && b.Kind() != types.Int64) {
		return false
	}
	return (l.started[obj] || l.bare[obj]) && !l.reset[obj]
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

// dropTie takes out of s, the site of the comparison n, the mutant that
// moves its boundary when both ways give the same at the only place they
// part, the two sides being equal: a clamp that writes one side over the
// other, as if n > max { n = max } does, and a choice that returns one
// side or else the other, as if a < b { return a } followed by return b,
// and a cut of a string or slice to a length, which at that length gives
// what it had, as if len(s) > n { s = s[:n] } does.
func (f *finder) dropTie(s *Site, n *ast.BinaryExpr, stack []ast.Node) {
	to, ok := boundarySwap[n.Op]
	if !ok || len(stack) == 0 {
		return
	}
	stmt, ok := stack[len(stack)-1].(*ast.IfStmt)
	if !ok || stmt.Cond != n || stmt.Init != nil || len(stmt.Body.List) != 1 || !f.exact(n.X) || !f.exact(n.Y) {
		return
	}
	if !f.tieAssigns(stmt, n) && !f.tieCuts(stmt, n) && !f.tieReturns(stmt, n, stack[:len(stack)-1]) {
		return
	}
	s.Mutants = slices.DeleteFunc(s.Mutants, func(m Mutant) bool { return OperatorOf(m.To) == to })
}

// bitsOf returns the bits that the integer e may have set, as a number of
// 64 bits, and all of them when it cannot tell. It follows constants,
// unsigned types, conversions, shifts by a constant and the bitwise
// operators: uint16(b[0])<<8 has the bits of 0xff00.
func (f *finder) bitsOf(e ast.Expr) uint64 {
	e = ast.Unparen(e)
	tv := f.info.Types[e]
	b, ok := basicOf(tv.Type)
	if !ok || b.Info()&types.IsInteger == 0 {
		return ^uint64(0)
	}
	if tv.Value != nil {
		if v, exact := constant.Uint64Val(constant.ToInt(tv.Value)); exact {
			return v
		}
		return ^uint64(0)
	}
	all := ^uint64(0)
	if b.Info()&types.IsUnsigned != 0 {
		all = lowBits(widthOf(b))
	}
	switch e := e.(type) {
	case *ast.BinaryExpr:
		return all & f.bitsOfBinary(e, b)
	case *ast.CallExpr:
		if len(e.Args) == 1 && f.info.Types[e.Fun].IsType() {
			return all & f.widened(e.Args[0])
		}
	}
	return all
}

// bitsOfBinary returns the bits that the operation e of type b may set.
func (f *finder) bitsOfBinary(e *ast.BinaryExpr, b *types.Basic) uint64 {
	switch e.Op {
	case token.AND:
		return f.bitsOf(e.X) & f.bitsOf(e.Y)
	case token.OR, token.XOR:
		return f.bitsOf(e.X) | f.bitsOf(e.Y)
	case token.AND_NOT:
		return f.bitsOf(e.X)
	case token.SHL, token.SHR:
		count, exact := constant.Uint64Val(constant.ToInt(f.valueOf(e.Y)))
		if !exact || count > 63 {
			break
		}
		m := f.bitsOf(e.X)
		if e.Op == token.SHL {
			return m << count
		}
		// A negative number shifts its sign in from the left.
		if b.Info()&types.IsUnsigned != 0 || m&^lowBits(signedWidth(b)-1) == 0 {
			return m >> count
		}
	default:
	}
	return ^uint64(0)
}

// valueOf returns the constant of e, or an unknown value.
func (f *finder) valueOf(e ast.Expr) constant.Value {
	if v := f.info.Types[e].Value; v != nil {
		return v
	}
	return constant.MakeUnknown()
}

// widened returns the bits of arg once converted to another integer type.
// A number that may be negative fills a wider type with its sign.
func (f *finder) widened(arg ast.Expr) uint64 {
	from, ok := basicOf(f.info.TypeOf(arg))
	if !ok || from.Info()&types.IsInteger == 0 {
		return ^uint64(0)
	}
	m := f.bitsOf(arg)
	if from.Info()&types.IsUnsigned == 0 && m&^lowBits(signedWidth(from)-1) != 0 {
		return ^uint64(0)
	}
	return m
}

// basicOf returns the basic type under t.
func basicOf(t types.Type) (*types.Basic, bool) {
	if t == nil {
		return nil, false
	}
	b, ok := t.Underlying().(*types.Basic)
	return b, ok
}

// widthOf returns the bits of the integer type b, 64 for int, uint and
// uintptr, which have no fewer bits on any platform that has more.
func widthOf(b *types.Basic) uint {
	switch b.Kind() {
	case types.Int8, types.Uint8:
		return 8
	case types.Int16, types.Uint16:
		return 16
	case types.Int32, types.Uint32:
		return 32
	default:
		return 64
	}
}

// signedWidth returns the bits of the signed type b, and 32 for int, whose
// sign is its bit 31 where it has no more.
func signedWidth(b *types.Basic) uint {
	if b.Kind() == types.Int {
		return 32
	}
	return widthOf(b)
}

// lowBits returns a number with its n lowest bits set.
func lowBits(n uint) uint64 {
	if n >= 64 {
		return ^uint64(0)
	}
	return 1<<n - 1
}

// zeroJoins are the operators that give y for a zero x of an integer: x + y,
// x | y and x ^ y, and with them the plain assignment of y.
var zeroJoins = []token.Token{token.ADD, token.OR, token.XOR, token.ASSIGN}

// dropFirst removes from s, the site of the assignment n, the mutants that
// are the program they came from because the variable still holds its zero
// value: the statement before n declares it with none, or with a constant
// zero, and nothing runs between the two. Then s += x is s = x for a
// string, and n += x, n |= x, n ^= x and n = x are one for an integer. A
// float is left alone, as 0 + -0 is 0 and no -0.
func (f *finder) dropFirst(s *Site, n *ast.AssignStmt, stack []ast.Node) {
	op := OperatorOf(n.Tok)
	t := f.info.TypeOf(n.Lhs[0])
	if len(stack) == 0 || t == nil || !slices.Contains(zeroJoins, op) || n.Tok == token.ASSIGN {
		return
	}
	same := zeroJoins
	if stringType(t) {
		same = []token.Token{token.ADD, token.ASSIGN}
	} else if !integer(t) {
		return
	}
	id, ok := ast.Unparen(n.Lhs[0]).(*ast.Ident)
	if !ok || !f.declaresZero(before(stack[len(stack)-1], n), f.info.Uses[id]) {
		return
	}
	s.Mutants = slices.DeleteFunc(s.Mutants, func(m Mutant) bool { return slices.Contains(same, OperatorOf(m.To)) })
}

// declaresZero reports whether stmt declares the variable obj, alone, with
// no value or with a constant zero or empty string.
func (f *finder) declaresZero(stmt ast.Stmt, obj types.Object) bool {
	name, value := declared(stmt)
	if obj == nil || name == nil || f.info.Defs[name] != obj {
		return false
	}
	if value == nil {
		return true
	}
	c := f.info.Types[value].Value
	if c == nil {
		return false
	}
	if c.Kind() == constant.String {
		return constant.StringVal(c) == ""
	}
	return c.Kind() == constant.Int && constant.Sign(c) == 0
}

// declared returns the one variable that stmt declares and its value, nil
// for none: v := x, var v T or var v = x.
func declared(stmt ast.Stmt) (*ast.Ident, ast.Expr) {
	switch d := stmt.(type) {
	case *ast.AssignStmt:
		if d.Tok == token.DEFINE && len(d.Lhs) == 1 && len(d.Rhs) == 1 {
			if name, ok := d.Lhs[0].(*ast.Ident); ok {
				return name, d.Rhs[0]
			}
		}
	case *ast.DeclStmt:
		decl, ok := d.Decl.(*ast.GenDecl)
		if !ok || decl.Tok != token.VAR || len(decl.Specs) != 1 {
			return nil, nil
		}
		spec, ok := decl.Specs[0].(*ast.ValueSpec)
		if !ok || len(spec.Names) != 1 || len(spec.Values) > 1 {
			return nil, nil
		}
		if len(spec.Values) == 1 {
			return spec.Names[0], spec.Values[0]
		}
		return spec.Names[0], nil
	}
	return nil, nil
}

// before returns the statement that precedes s in the list of parent, or
// nil.
func before(parent ast.Node, s ast.Stmt) ast.Stmt {
	if i := slices.Index(stmtsOf(parent), s); i > 0 {
		return stmtsOf(parent)[i-1]
	}
	return nil
}

// stmtsOf returns the statements of a block or of a clause.
func stmtsOf(parent ast.Node) []ast.Stmt {
	switch p := parent.(type) {
	case *ast.BlockStmt:
		return p.List
	case *ast.CaseClause:
		return p.Body
	case *ast.CommClause:
		return p.Body
	}
	return nil
}

// dropApart removes from s, the site of the comparison n, the mutant that
// moves its boundary when the two sides are known to differ where n runs:
// < and <= part only when they are equal. Each side is read the same way
// under the mutant, so the race detector sees no more of it.
func (f *finder) dropApart(s *Site, n *ast.BinaryExpr, stack []ast.Node) {
	to, ok := boundarySwap[n.Op]
	if !ok || !f.apart(n, stack) {
		return
	}
	s.Mutants = slices.DeleteFunc(s.Mutants, func(m Mutant) bool { return OperatorOf(m.To) == to })
}

// apart reports whether the sides of n differ whenever n runs: n is the
// result of a return or the condition of an if that is the first statement
// under if a != b, or the statement right after an if a == b that always
// leaves, with no else. Nothing runs between the two comparisons, and the
// sides hold no call, so both read the same values.
func (f *finder) apart(n *ast.BinaryExpr, stack []ast.Node) bool {
	if len(stack) < 2 || !still(n.X) || !still(n.Y) {
		return false
	}
	stmt, ok := stack[len(stack)-1].(ast.Stmt)
	block, in := stack[len(stack)-2].(*ast.BlockStmt)
	if !ok || !in || !decides(stmt, n) {
		return false
	}
	switch i := slices.Index(block.List, stmt); {
	case i == 0 && len(stack) > 2:
		guard, ok := stack[len(stack)-3].(*ast.IfStmt)
		return ok && guard.Body == block && guard.Init == nil && f.compares(guard.Cond, token.NEQ, n)
	case i > 0:
		return f.leftEqual(block.List[i-1], n)
	}
	return false
}

// leftEqual reports whether stmt is an if with no else that always leaves
// when the sides of n are equal.
func (f *finder) leftEqual(stmt ast.Stmt, n *ast.BinaryExpr) bool {
	guard, ok := stmt.(*ast.IfStmt)
	return ok && guard.Init == nil && guard.Else == nil && leaves(guard.Body) && f.compares(guard.Cond, token.EQL, n)
}

// decides reports whether n is a result of the return stmt or the
// condition of the if stmt, which has no statement before it.
func decides(stmt ast.Stmt, n *ast.BinaryExpr) bool {
	switch p := stmt.(type) {
	case *ast.ReturnStmt:
		return true
	case *ast.IfStmt:
		return p.Cond == n && p.Init == nil
	}
	return false
}

// compares reports whether cond compares the two sides of n with op.
func (f *finder) compares(cond ast.Expr, op token.Token, n *ast.BinaryExpr) bool {
	c, ok := ast.Unparen(cond).(*ast.BinaryExpr)
	if !ok || c.Op != op {
		return false
	}
	return f.alike(c.X, n.X) && f.alike(c.Y, n.Y) || f.alike(c.X, n.Y) && f.alike(c.Y, n.X)
}

// leaves reports whether the block ends in a return, or in a break, a
// continue or a goto, so what follows it does not run after it.
func leaves(b *ast.BlockStmt) bool {
	if len(b.List) == 0 {
		return false
	}
	switch last := b.List[len(b.List)-1].(type) {
	case *ast.ReturnStmt:
		return true
	case *ast.BranchStmt:
		return last.Tok != token.FALLTHROUGH
	}
	return false
}

// still reports whether e is made of names, fields, elements, constants
// and the pointers to them alone, so reading it runs no code.
func still(e ast.Expr) bool {
	switch e := ast.Unparen(e).(type) {
	case *ast.Ident, *ast.BasicLit:
		return true
	case *ast.SelectorExpr:
		return still(e.X)
	case *ast.IndexExpr:
		return still(e.X) && still(e.Index)
	case *ast.StarExpr:
		return still(e.X)
	}
	return false
}

// alike reports whether a and b, each still, are the same expression:
// they read the same, and each name in the one is the object it is in the
// other.
func (f *finder) alike(a, b ast.Expr) bool {
	if types.ExprString(a) != types.ExprString(b) {
		return false
	}
	names := func(e ast.Expr) []types.Object {
		var out []types.Object
		ast.Inspect(e, func(n ast.Node) bool {
			if id, ok := n.(*ast.Ident); ok {
				out = append(out, f.info.Uses[id])
			}
			return true
		})
		return out
	}
	return slices.Equal(names(a), names(b))
}

// exact reports whether e is a variable, a constant or a length of a type whose
// equal values are the same value: an integer or a string. Of floats, 0
// and -0 are equal.
func (f *finder) exact(e ast.Expr) bool {
	t := f.info.TypeOf(e)
	if t == nil {
		return false
	}
	b, ok := t.Underlying().(*types.Basic)
	if !ok || b.Info()&(types.IsInteger|types.IsString) == 0 {
		return false
	}
	if f.info.Types[e].Value != nil {
		return true
	}
	if name, _ := f.sized(e); name != "" {
		return true
	}
	id, ok := ast.Unparen(e).(*ast.Ident)
	if !ok {
		return false
	}
	_, isVar := f.info.Uses[id].(*types.Var)
	return isVar
}

// sized returns the builtin, len or cap, and the variable of e when e
// measures a slice, an array, a map or a string that a variable holds. A
// channel is left out, as its length is another one at the next reading.
func (f *finder) sized(e ast.Expr) (string, *types.Var) {
	call, ok := ast.Unparen(e).(*ast.CallExpr)
	if !ok || len(call.Args) != 1 {
		return "", nil
	}
	fun, ok := ast.Unparen(call.Fun).(*ast.Ident)
	if !ok {
		return "", nil
	}
	b, ok := f.info.Uses[fun].(*types.Builtin)
	if !ok || (b.Name() != "len" && b.Name() != "cap") {
		return "", nil
	}
	arg, ok := ast.Unparen(call.Args[0]).(*ast.Ident)
	if !ok {
		return "", nil
	}
	v, ok := f.info.Uses[arg].(*types.Var)
	if !ok {
		return "", nil
	}
	switch t := v.Type().Underlying().(type) {
	case *types.Slice, *types.Array, *types.Map:
	case *types.Basic:
		if t.Info()&types.IsString == 0 {
			return "", nil
		}
	default:
		return "", nil
	}
	return b.Name(), v
}

// sameOperand reports whether a and b, each a variable, a constant or a
// length, are the same variable, the same constant of one type or the same
// length of one variable.
func (f *finder) sameOperand(a, b ast.Expr) bool {
	if !types.Identical(f.info.TypeOf(a), f.info.TypeOf(b)) {
		return false
	}
	va, vb := f.info.Types[a].Value, f.info.Types[b].Value
	if va != nil || vb != nil {
		return va != nil && vb != nil && constant.Compare(va, token.EQL, vb)
	}
	na, sa := f.sized(a)
	nb, sb := f.sized(b)
	if na != "" || nb != "" {
		return na == nb && sa == sb
	}
	ia, okA := ast.Unparen(a).(*ast.Ident)
	ib, okB := ast.Unparen(b).(*ast.Ident)
	return okA && okB && f.info.Uses[ia] != nil && f.info.Uses[ia] == f.info.Uses[ib]
}

// tieAssigns reports whether stmt, an if of n with no else, only writes
// one side of n over the other.
func (f *finder) tieAssigns(stmt *ast.IfStmt, n *ast.BinaryExpr) bool {
	assign, ok := stmt.Body.List[0].(*ast.AssignStmt)
	if !ok || stmt.Else != nil || assign.Tok != token.ASSIGN || len(assign.Lhs) != 1 || len(assign.Rhs) != 1 {
		return false
	}
	if !f.ownVar(assign.Lhs[0]) {
		return false
	}
	return f.sameOperand(assign.Lhs[0], n.X) && f.sameOperand(assign.Rhs[0], n.Y) ||
		f.sameOperand(assign.Lhs[0], n.Y) && f.sameOperand(assign.Rhs[0], n.X)
}

// tieCuts reports whether stmt, an if of n with no else, only cuts a
// variable of the function from its start to the length n compares its
// length with: s = s[:m] under len(s) > m. A cut with a capacity sets
// another capacity, and one to the capacity sets another length.
func (f *finder) tieCuts(stmt *ast.IfStmt, n *ast.BinaryExpr) bool {
	assign, ok := stmt.Body.List[0].(*ast.AssignStmt)
	if !ok || stmt.Else != nil || assign.Tok != token.ASSIGN || len(assign.Lhs) != 1 || len(assign.Rhs) != 1 {
		return false
	}
	cut, ok := ast.Unparen(assign.Rhs[0]).(*ast.SliceExpr)
	if !ok || !f.ownVar(assign.Lhs[0]) || !f.sameOperand(assign.Lhs[0], cut.X) {
		return false
	}
	return f.cutsTo(cut, n.X, n.Y) || f.cutsTo(cut, n.Y, n.X)
}

// cutsTo reports whether cut takes its variable from the start to the
// length to, and length is the len of that variable.
func (f *finder) cutsTo(cut *ast.SliceExpr, length, to ast.Expr) bool {
	if cut.Slice3 || cut.High == nil || !f.zeroOrNone(cut.Low) {
		return false
	}
	name, v := f.sized(length)
	id, ok := ast.Unparen(cut.X).(*ast.Ident)
	return ok && name == "len" && f.info.Uses[id] == types.Object(v) && f.sameOperand(cut.High, to)
}

// zeroOrNone reports whether e is absent or the constant 0.
func (f *finder) zeroOrNone(e ast.Expr) bool {
	if e == nil {
		return true
	}
	v := f.info.Types[e].Value
	return v != nil && constant.Compare(v, token.EQL, constant.MakeInt64(0))
}

// ownVar reports whether e names a variable of a function that no
// function literal uses and whose address is not taken. A write of the
// value a variable holds already is one more write for the race detector
// to see, in a variable of the package or one another goroutine can reach.
func (f *finder) ownVar(e ast.Expr) bool {
	id, ok := ast.Unparen(e).(*ast.Ident)
	if !ok {
		return false
	}
	obj := f.info.Uses[id]
	return obj != nil && f.local(obj) && !f.facts().exposed[obj]
}

// tieReturns reports whether stmt, an if of n under the nodes of stack,
// returns one side of n, and what runs otherwise, its else or the
// statement after it, returns the other.
func (f *finder) tieReturns(stmt *ast.IfStmt, n *ast.BinaryExpr, stack []ast.Node) bool {
	then := soleResult(stmt.Body.List[0])
	var otherwise ast.Expr
	switch e := stmt.Else.(type) {
	case nil:
		if len(stack) == 0 {
			return false
		}
		otherwise = soleResult(after(stack[len(stack)-1], stmt))
	case *ast.BlockStmt:
		if len(e.List) == 1 {
			otherwise = soleResult(e.List[0])
		}
	}
	if then == nil || otherwise == nil {
		return false
	}
	return f.sameOperand(then, n.X) && f.sameOperand(otherwise, n.Y) ||
		f.sameOperand(then, n.Y) && f.sameOperand(otherwise, n.X)
}

// soleResult returns the one result of the return statement s, nil for
// any other statement.
func soleResult(s ast.Stmt) ast.Expr {
	ret, ok := s.(*ast.ReturnStmt)
	if !ok || len(ret.Results) != 1 {
		return nil
	}
	return ret.Results[0]
}

// after returns the statement that follows s in the list of parent, nil
// when parent holds no list with s or s ends it.
func after(parent ast.Node, s ast.Stmt) ast.Stmt {
	list := stmtsOf(parent)
	if i := slices.Index(list, s); i >= 0 && i+1 < len(list) {
		return list[i+1]
	}
	return nil
}

// onlyFlags reports whether n, a break under the nodes of stack, ends a
// range whose whole body is one if that writes constants and breaks. Every
// later element that the condition holds for writes the same constants
// again, so a continue in place of the break gives the same.
func (f *finder) onlyFlags(n *ast.BranchStmt, stack []ast.Node) bool {
	loop, cond := searchLoop(stack)
	if loop == nil {
		return false
	}
	last := len(cond.Body.List) - 1
	if last < 0 || cond.Body.List[last] != ast.Stmt(n) {
		return false
	}
	each := map[types.Object]bool{}
	for _, e := range []ast.Expr{loop.Key, loop.Value} {
		if id, ok := e.(*ast.Ident); ok {
			each[f.info.Defs[id]] = true
		}
	}
	return f.ends(loop.X) && f.reads(cond.Cond) && f.writesConstants(cond.Body.List[:last], each)
}

// searchLoop returns the range and the if at the end of stack when the
// body of the range is that if alone, with no else and no statement of its
// own, and the body of the if is the last node. It returns nil for a range
// that assigns its key or value to variables declared before it, which
// hold the place of the break after the loop.
func searchLoop(stack []ast.Node) (*ast.RangeStmt, *ast.IfStmt) {
	if len(stack) < 4 {
		return nil, nil
	}
	body, okBody := stack[len(stack)-1].(*ast.BlockStmt)
	cond, okCond := stack[len(stack)-2].(*ast.IfStmt)
	all, okAll := stack[len(stack)-3].(*ast.BlockStmt)
	loop, okLoop := stack[len(stack)-4].(*ast.RangeStmt)
	if !okBody || !okCond || !okAll || !okLoop {
		return nil, nil
	}
	if cond.Body != body || cond.Init != nil || cond.Else != nil {
		return nil, nil
	}
	if loop.Body != all || len(all.List) != 1 || loop.Tok == token.ASSIGN {
		return nil, nil
	}
	return loop, cond
}

// ends reports whether a range over e ends by itself and takes its
// elements without running code: e is a slice, an array, a map, a string
// or an integer, and not a channel or a function.
func (f *finder) ends(e ast.Expr) bool {
	t := f.info.TypeOf(e)
	if t == nil {
		return false
	}
	switch t := t.Underlying().(type) {
	case *types.Slice, *types.Array, *types.Map:
		return true
	case *types.Basic:
		return t.Info()&(types.IsString|types.IsInteger) != 0
	}
	return false
}

// reads reports whether evaluating e only reads values and cannot panic:
// e is made of variables, constants and fields reached without a pointer,
// compared as basic types and joined with !, && and ||.
func (f *finder) reads(e ast.Expr) bool {
	switch e := ast.Unparen(e).(type) {
	case *ast.BasicLit:
		return true
	case *ast.Ident:
		return f.value(e)
	case *ast.UnaryExpr:
		return e.Op == token.NOT && f.reads(e.X)
	case *ast.BinaryExpr:
		return f.readsBoth(e)
	case *ast.SelectorExpr:
		if sel, ok := f.info.Selections[e]; ok {
			return sel.Kind() == types.FieldVal && !sel.Indirect() && f.reads(e.X)
		}
		// A name of another package.
		return f.value(e.Sel)
	}
	return false
}

// readsBoth reports whether the two sides of e only read values, and e
// joins them with && or || or compares them as basic types.
func (f *finder) readsBoth(e *ast.BinaryExpr) bool {
	switch e.Op {
	case token.LAND, token.LOR:
	case token.EQL, token.NEQ, token.LSS, token.LEQ, token.GTR, token.GEQ:
		if !f.basic(e.X) || !f.basic(e.Y) {
			return false
		}
	default:
		return false
	}
	return f.reads(e.X) && f.reads(e.Y)
}

// value reports whether id names a variable or a constant.
func (f *finder) value(id *ast.Ident) bool {
	switch f.info.Uses[id].(type) {
	case *types.Var, *types.Const:
		return true
	}
	return false
}

// basic reports whether e has a basic type, whose comparison cannot panic
// as that of two interfaces can.
func (f *finder) basic(e ast.Expr) bool {
	t := f.info.TypeOf(e)
	if t == nil {
		return false
	}
	b, ok := t.Underlying().(*types.Basic)
	return ok && b.Kind() != types.UntypedNil
}

// writesConstants reports whether each of stmts assigns constants to
// variables or to fields of variables that none of them assigns, so that
// running them a second time changes nothing and fails nowhere the first
// time did not. The variables of each, the key and the value of the range,
// are another place at each element, so a write to or through one is not
// the same write again.
func (f *finder) writesConstants(stmts []ast.Stmt, each map[types.Object]bool) bool {
	set := map[types.Object]bool{}
	var roots []types.Object
	for _, s := range stmts {
		assign, ok := s.(*ast.AssignStmt)
		if !ok || assign.Tok != token.ASSIGN || len(assign.Lhs) != len(assign.Rhs) {
			return false
		}
		for i, lhs := range assign.Lhs {
			whole, root := f.placeOf(lhs)
			if f.info.Types[assign.Rhs[i]].Value == nil || each[whole] || each[root] || (whole == nil && root == nil) {
				return false
			}
			if whole != nil {
				set[whole] = true
			} else {
				roots = append(roots, root)
			}
		}
	}
	return !slices.ContainsFunc(roots, func(o types.Object) bool { return set[o] })
}

// placeOf returns the variable that lhs names, or the variable whose field
// lhs names, and neither for another place.
func (f *finder) placeOf(lhs ast.Expr) (whole, root types.Object) {
	switch lhs := lhs.(type) {
	case *ast.Ident:
		return f.info.Uses[lhs], nil
	case *ast.SelectorExpr:
		if id, ok := lhs.X.(*ast.Ident); ok {
			return nil, f.info.Uses[id]
		}
	}
	return nil, nil
}
