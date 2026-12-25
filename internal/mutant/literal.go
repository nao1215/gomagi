package mutant

import (
	"go/ast"
	"go/constant"
	"go/token"
	"go/types"
	"slices"
	"strconv"
	"strings"
)

// literalSite finds the site of the literal n, with parents stack, that
// InvertBooleans, ChangeNumbers or ChangeStrings makes. A literal in a constant
// declaration, an array length or a larger constant expression is left
// alone: there no call can stand, and a call inside a constant expression
// would make the compiler compute the rest of it in a fixed type rather
// than exactly.
func (f *finder) literalSite(n ast.Expr, stack []ast.Node) (Site, bool) {
	if len(stack) == 0 || constantContext(n, stack) || f.insideConstant(stack) || f.fixedPlace(n, stack) {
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
		if n.Kind == token.STRING && (slices.Contains(f.optional, ChangeStrings) || slices.Contains(f.optional, UnwrapErrors)) {
			return f.changeString(n, stack)
		}
	}
	return Site{}, false
}

// insideConstant reports whether an expression around the literal, up to
// the statement that holds it, has a constant value. A call there would
// make the compiler evaluate at run time what it never evaluated, such as
// the elements of an array whose len is constant.
func (f *finder) insideConstant(stack []ast.Node) bool {
	for _, p := range slices.Backward(stack) {
		e, ok := p.(ast.Expr)
		if !ok {
			return false
		}
		if f.info.Types[e].Value != nil {
			return true
		}
	}
	return false
}

// fixedPlace reports whether the literal n, with parents stack, stands
// where a call cannot or where a helper cannot keep its type: the index of
// an element of an array or slice literal, which must be constant, and the
// operand of a conversion to a type parameter, which converts only an
// untyped constant to every type the parameter allows.
func (f *finder) fixedPlace(n ast.Expr, stack []ast.Node) bool {
	switch p := stack[len(stack)-1].(type) {
	case *ast.KeyValueExpr:
		if p.Key != n || len(stack) < 2 {
			return false
		}
		switch f.info.TypeOf(stack[len(stack)-2].(ast.Expr)).Underlying().(type) {
		case *types.Array, *types.Slice:
			return true
		}
	case *ast.CallExpr:
		tv := f.info.Types[p.Fun]
		_, param := types.Unalias(tv.Type).(*types.TypeParam)
		return tv.IsType() && param
	}
	return false
}

// fixedAbove reports whether the constant expression n, or a constant
// expression that holds it, stands in a fixed place.
func (f *finder) fixedAbove(n ast.Expr, stack []ast.Node) bool {
	for i, parent := range slices.Backward(stack) {
		if f.fixedPlace(n, stack[:i+1]) {
			return true
		}
		e, ok := parent.(ast.Expr)
		if !ok || f.info.Types[e].Value == nil {
			return false
		}
		n = e
	}
	return false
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
	// Two keys of a map made equal do not compile.
	s.CheckEach = checkedPlace(n, stack)
	return s, true
}

// changeNumber makes the number literal n one more and one less, leaving
// out a value its type cannot hold, a zero made negative, which a length,
// a capacity, an index or a shift count rejects, and a divisor of 1 made 0.
func (f *finder) changeNumber(n *ast.BasicLit, stack []ast.Node) (Site, bool) {
	tv := f.info.Types[n]
	// A value of a type parameter can overflow in one type of its
	// constraint and not in another, which a separate build rejects.
	if _, param := types.Unalias(tv.Type).(*types.TypeParam); tv.Value == nil || param {
		return Site{}, false
	}
	s := f.newSite(ShapeNumber, n.Kind, n.Pos(), n.End(), n.Pos())
	s.Text = n.Value
	f.nameNumber(&s, n, stack)
	one := constant.MakeInt64(1)
	for _, op := range []token.Token{token.ADD, token.SUB} {
		v := constant.BinaryOp(tv.Value, op, one)
		switch {
		case op == token.SUB && constant.Sign(tv.Value) == 0:
		case op == token.SUB && divisor(n, stack) && constant.Compare(tv.Value, token.EQL, one):
		case !holdsValue(f.info.TypeOf(n), v) || f.pastArray(n, stack, v):
		case f.otherCase(n, stack, f.written(n, op, one)):
		default:
			s.Mutants = append(s.Mutants, Mutant{Kind: ChangeNumbers, From: n.Kind, To: op})
		}
	}
	// A float other than zero also becomes zero, as go-mutesting makes it,
	// unless it divides: a constant zero divisor does not compile. One is
	// zero already when it is one less; the literal is compared as written,
	// since a float32 near one rounds to it.
	if n.Kind == token.FLOAT && constant.Sign(tv.Value) != 0 && f.zeroable(n, stack) {
		s.Mutants = append(s.Mutants, Mutant{Kind: ChangeNumbers, From: n.Kind, To: token.ILLEGAL})
	}
	// A value made equal to another case or key, or an index made out of
	// range, does not compile, though it runs in the switched binary.
	s.CheckEach = checkedPlace(n, stack)
	return s, len(s.Mutants) > 0
}

// pastArray reports whether v, a value the literal n becomes, is an index
// or a bound that its array, pointer to an array or constant string does
// not have, or a bound on the wrong side of the other one. None compiles.
func (f *finder) pastArray(n *ast.BasicLit, stack []ast.Node, v constant.Value) bool {
	switch p := stack[len(stack)-1].(type) {
	case *ast.IndexExpr:
		size, ok := f.fixedLen(p.X)
		return ok && p.Index == n && constant.Compare(v, token.GEQ, size)
	case *ast.SliceExpr:
		if size, ok := f.fixedLen(p.X); ok && constant.Compare(v, token.GTR, size) {
			return true
		}
		// The bounds of a slice are in order: low, high, max.
		bounds := []ast.Expr{p.Low, p.High, p.Max}
		at := slices.Index(bounds, ast.Expr(n))
		for i, b := range bounds {
			if b == nil || i == at || f.info.Types[b].Value == nil {
				continue
			}
			if other := f.info.Types[b].Value; (i < at && constant.Compare(v, token.LSS, other)) || (i > at && constant.Compare(v, token.GTR, other)) {
				return true
			}
		}
	}
	return false
}

// fixedLen returns the length of x when the compiler knows it: x is an
// array, a pointer to one or a constant string.
func (f *finder) fixedLen(x ast.Expr) (constant.Value, bool) {
	tv := f.info.Types[x]
	if tv.Type == nil {
		return nil, false
	}
	if tv.Value != nil && tv.Value.Kind() == constant.String {
		return constant.MakeInt64(int64(len(constant.StringVal(tv.Value)))), true
	}
	t := types.Unalias(tv.Type).Underlying()
	if ptr, ok := t.(*types.Pointer); ok {
		t = types.Unalias(ptr.Elem()).Underlying()
	}
	if a, ok := t.(*types.Array); ok {
		return constant.MakeInt64(a.Len()), true
	}
	return nil, false
}

// nameNumber names the type of the number literal n as nameResult does,
// and uint for the count of a shift, whose own type is untyped.
func (f *finder) nameNumber(s *Site, n *ast.BasicLit, stack []ast.Node) {
	f.nameResult(s, n)
	if !s.Fallback || !f.shiftCount(n, stack) {
		return
	}
	// A function may have a variable of its own named uint.
	if name, ok := f.typeName(types.Typ[types.Uint], n.Pos()); ok {
		s.Fallback, s.TypeArg = false, name
	}
}

// shiftCount reports whether the integer literal n is the count of a shift
// of a value that is no constant. The count is untyped, which no helper
// can return, but a uint holds every count a shift accepts and shifts the
// value as the untyped constant does. A constant shifted takes its type
// from where the shift stands, which a typed count would change.
func (f *finder) shiftCount(n *ast.BasicLit, stack []ast.Node) bool {
	if n.Kind != token.INT || !holdsValue(types.Typ[types.Uint], constant.BinaryOp(f.info.Types[n].Value, token.ADD, constant.MakeInt64(1))) {
		return false
	}
	switch p := stack[len(stack)-1].(type) {
	case *ast.BinaryExpr:
		return shift(p.Op) && p.Y == n && f.info.Types[p.X].Value == nil
	case *ast.AssignStmt:
		return (p.Tok == token.SHL_ASSIGN || p.Tok == token.SHR_ASSIGN) && len(p.Rhs) == 1 && p.Rhs[0] == n
	}
	return false
}

// zeroable reports whether the float literal n can become 0.0: it does not
// divide, is not one, which is zero already when it is one less, and no
// other case or key is zero.
func (f *finder) zeroable(n *ast.BasicLit, stack []ast.Node) bool {
	if divisor(n, stack) || constant.Compare(constant.MakeFromLiteral(n.Value, n.Kind, 0), token.EQL, constant.MakeInt64(1)) {
		return false
	}
	return !f.otherCase(n, stack, constant.MakeInt64(0)) && !f.pastArray(n, stack, constant.MakeInt64(0))
}

// written returns the value of the literal n op y as the mutant spells it,
// in the type of n. The value go/types holds for n is rounded to that
// type already: a float32 1.00000001 is 1, and 1.00000001 - 1 is no zero.
func (f *finder) written(n *ast.BasicLit, op token.Token, y constant.Value) constant.Value {
	v := constant.BinaryOp(constant.MakeFromLiteral(n.Value, n.Kind, 0), op, y)
	b, ok := f.info.TypeOf(n).Underlying().(*types.Basic)
	if !ok || v.Kind() != constant.Int && v.Kind() != constant.Float {
		return v
	}
	if b.Kind() == types.Float32 {
		r, _ := constant.Float32Val(v)
		return constant.MakeFloat64(float64(r))
	}
	if b.Kind() == types.Float64 {
		r, _ := constant.Float64Val(v)
		return constant.MakeFloat64(r)
	}
	return v
}

// changeString makes the string literal n empty, or "gomagi" when it is
// empty. A raw string over several lines is left alone: the one-at-a-time
// build would replace it on fewer lines. Import paths and struct tags have
// no value and are left alone too.
func (f *finder) changeString(n *ast.BasicLit, stack []ast.Node) (Site, bool) {
	tv := f.info.Types[n]
	if tv.Value == nil || strings.Contains(n.Value, "\n") {
		return Site{}, false
	}
	s := f.newSite(ShapeString, n.Kind, n.Pos(), n.End(), n.Pos())
	s.Text, s.Replacement = shorten(n.Value), `""`
	if constant.StringVal(tv.Value) == "" {
		s.Replacement = `"gomagi"`
	}
	f.nameResult(&s, n)
	to, err := strconv.Unquote(s.Replacement)
	if slices.Contains(f.optional, ChangeStrings) && err == nil && !f.otherCase(n, stack, constant.MakeString(to)) {
		s.Mutants = append(s.Mutants, Mutant{Kind: ChangeStrings, Forced: s.Replacement})
	}
	if unwrapped := unwrap(n.Value); unwrapped != n.Value && f.errorfFormat(n, stack) && slices.Contains(f.optional, UnwrapErrors) {
		s.Mutants = append(s.Mutants, Mutant{Kind: UnwrapErrors, Forced: unwrapped})
	}
	// Two cases or keys made equal do not compile.
	s.CheckEach = checkedPlace(n, stack)
	return s, len(s.Mutants) > 0
}

// errorfFormat reports whether n is the format of a call of a function
// named Errorf. In a printf-style call the format precedes the variadic
// arguments, which may themselves contain string literals.
func (f *finder) errorfFormat(n *ast.BasicLit, stack []ast.Node) bool {
	call, ok := stack[len(stack)-1].(*ast.CallExpr)
	if !ok {
		return false
	}
	var name string
	switch fun := ast.Unparen(call.Fun).(type) {
	case *ast.Ident:
		name = fun.Name
	case *ast.SelectorExpr:
		name = fun.Sel.Name
	}
	if name != "Errorf" {
		return false
	}
	sig, ok := f.info.TypeOf(call.Fun).Underlying().(*types.Signature)
	if !ok {
		return false
	}
	if sig.Variadic() {
		i := sig.Params().Len() - 2
		return i >= 0 && call.Args[i] == n && stringType(sig.Params().At(i).Type())
	}
	// A method expression such as E.Errorf(e, format) passes the receiver
	// first, and the receiver is never the format.
	first := 0
	if sel, ok := ast.Unparen(call.Fun).(*ast.SelectorExpr); ok {
		if tv, ok := f.info.Types[sel.X]; ok && tv.IsType() {
			first = 1
		}
	}
	for i := first; i < sig.Params().Len(); i++ {
		if stringType(sig.Params().At(i).Type()) {
			return call.Args[i] == n
		}
	}
	return false
}

// unwrap returns the Go string literal text with every %w verb made %v,
// leaving %%w alone.
func unwrap(text string) string {
	b := []byte(text)
	for i := 0; i < len(b)-1; i++ {
		if b[i] != '%' {
			continue
		}
		if b[i+1] == 'w' {
			b[i+1] = 'v'
		}
		i++
	}
	return string(b)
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

// otherCase reports whether n is a case of a switch on a value, or a key of
// a composite literal, that has another case or key equal to v: two equal
// constant cases or keys do not compile.
func (f *finder) otherCase(n ast.Expr, stack []ast.Node, v constant.Value) bool {
	// The compiler takes two equal complex cases, though no two such keys.
	if _, isCase := stack[len(stack)-1].(*ast.CaseClause); isCase && operable(f.info.TypeOf(n), types.IsComplex) {
		return false
	}
	for _, e := range beside(n, stack) {
		c := f.info.Types[e].Value
		if e == n || c == nil || !comparableKinds(c, v) || !types.Identical(f.info.TypeOf(e), f.info.TypeOf(n)) {
			continue
		}
		if constant.Compare(c, token.EQL, v) {
			return true
		}
	}
	return false
}

// comparableKinds reports whether constant.Compare takes a and b: values of
// one kind, or two numbers, as the 3 of a float key is an integer inside a
// minus sign and a float on its own.
func comparableKinds(a, b constant.Value) bool {
	number := func(v constant.Value) bool {
		return v.Kind() == constant.Int || v.Kind() == constant.Float || v.Kind() == constant.Complex
	}
	return a.Kind() == b.Kind() || number(a) && number(b)
}

// beside returns the cases of the switch on a value that n is a case of,
// or the keys of the composite literal that n is a key of.
func beside(n ast.Expr, stack []ast.Node) []ast.Expr {
	if len(stack) < 3 {
		return nil
	}
	var all []ast.Expr
	switch p := stack[len(stack)-1].(type) {
	case *ast.CaseClause:
		sw, ok := stack[len(stack)-3].(*ast.SwitchStmt)
		if !ok || sw.Tag == nil {
			return nil
		}
		for _, st := range sw.Body.List {
			if clause, ok := st.(*ast.CaseClause); ok {
				all = append(all, clause.List...)
			}
		}
	case *ast.KeyValueExpr:
		lit, ok := stack[len(stack)-2].(*ast.CompositeLit)
		if !ok || p.Key != n {
			return nil
		}
		for _, elt := range lit.Elts {
			if kv, ok := elt.(*ast.KeyValueExpr); ok {
				all = append(all, kv.Key)
			}
		}
	}
	return all
}

// checkedPlace reports whether n is a case of a switch, a key of a
// composite literal, an index or an argument of make, where a changed value can clash with
// another or fall out of range at compile time.
func checkedPlace(n ast.Expr, stack []ast.Node) bool {
	switch p := stack[len(stack)-1].(type) {
	case *ast.CaseClause:
		return true
	case *ast.KeyValueExpr:
		return p.Key == n
	case *ast.IndexExpr, *ast.SliceExpr:
		return true
	case *ast.CallExpr:
		// make rejects a constant length over a constant capacity.
		fun, ok := ast.Unparen(p.Fun).(*ast.Ident)
		return ok && fun.Name == "make"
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
