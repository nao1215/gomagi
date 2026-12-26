package mutant

import (
	"go/ast"
	"go/constant"
	"go/token"
	"go/types"
	"slices"
	"strings"
)

// wrapped finds the site of n, with parents stack, that wraps a value,
// a call or a statement for one of the Optional kinds f makes: a field
// value, a context or cancel argument, recover(), a select case, a range
// loop or a defer or go statement.
func (f *finder) wrapped(n ast.Node, stack []ast.Node) (Site, bool) {
	if len(stack) == 0 {
		return Site{}, false
	}
	switch n := n.(type) {
	case *ast.RangeStmt:
		if slices.Contains(f.optional, BreakRanges) {
			return f.breakRange(n)
		}
	case *ast.DeferStmt:
		if slices.Contains(f.optional, RunNow) {
			return f.runNow(n, n.Call, "defer")
		}
	case *ast.GoStmt:
		if slices.Contains(f.optional, RunNow) {
			return f.runNow(n, n.Call, "go")
		}
	case *ast.SelectStmt:
		if slices.Contains(f.optional, RemoveSelectCases) {
			return f.removeDefault(n, stack)
		}
	case *ast.BranchStmt:
		if slices.Contains(f.optional, RemoveLoopCtrl) {
			return f.removeBranch(n, stack)
		}
	case ast.Expr:
		return f.wrappedValue(n, stack)
	}
	return Site{}, false
}

// deferred reports whether call is the call of a defer or go statement,
// which runs later. Wrapped in a helper it would be an argument, and the
// statement evaluates its arguments at once.
func deferred(call *ast.CallExpr, stack []ast.Node) bool {
	switch p := stack[len(stack)-1].(type) {
	case *ast.DeferStmt:
		return p.Call == call
	case *ast.GoStmt:
		return p.Call == call
	}
	return false
}

// wrappedValue finds the site of the expression n that a ShapeZero or a
// ShapeRepanic site wraps.
func (f *finder) wrappedValue(n ast.Expr, stack []ast.Node) (Site, bool) {
	if call, ok := n.(*ast.CallExpr); ok && f.builtin(call, "recover") && f.predeclared("panic", n.Pos()) && slices.Contains(f.optional, IgnoreRecovers) && !deferred(call, stack) {
		s := f.newSite(ShapeRepanic, token.ILLEGAL, n.Pos(), n.End(), n.Pos())
		// The switched binary has to call recover to tell whether there
		// is a panic, so it panics again with what recover returned; the
		// separate build does the same. The call keeps its line breaks,
		// and a local zero, which a parameter called nil cannot hide,
		// tells whether there was a panic.
		s.Text, s.Replacement = "recover()", "panic again"
		s.Mutants = []Mutant{{Kind: IgnoreRecovers, Forced: "func(r interface{}) interface{} { var none interface{}; if r != none { panic(r) }; return r }(" + Operand + ")"}}
		return s, true
	}
	switch p := stack[len(stack)-1].(type) {
	case *ast.KeyValueExpr:
		if p.Value == n && slices.Contains(f.optional, ZeroFields) {
			return f.zeroField(p, stack)
		}
	case *ast.CallExpr:
		if p.Fun == n {
			return f.swapCall(n)
		}
		return f.nilArgument(p, n)
	case *ast.ReturnStmt:
		if slices.Contains(f.optional, EmptyReturns) {
			return f.emptyReturn(p, n, stack)
		}
	}
	if slices.Contains(f.optional, RemoveSelectCases) {
		return f.removeCase(n, stack)
	}
	return Site{}, false
}

// builtin reports whether call calls the builtin function name.
func (f *finder) builtin(call *ast.CallExpr, name string) bool {
	id, ok := ast.Unparen(call.Fun).(*ast.Ident)
	if !ok {
		return false
	}
	b, ok := f.info.Uses[id].(*types.Builtin)
	return ok && b.Name() == name
}

// predeclared reports whether name means the predeclared object at pos,
// which no local name, such as a parameter called panic, hides.
func (f *finder) predeclared(name string, pos token.Pos) bool {
	scope := f.pkg.Scope().Innermost(pos)
	if scope == nil {
		return true
	}
	_, obj := scope.LookupParent(name, pos)
	return obj == types.Universe.Lookup(name)
}

// zeroSite returns the ShapeZero site of n, whose mutant of kind k makes
// it the zero value of the type named name, shown as shown; the separate
// build writes forced in its place.
func (f *finder) zeroSite(n ast.Expr, k Kind, name, shown, forced string) Site {
	s := f.newSite(ShapeZero, token.ILLEGAL, n.Pos(), n.End(), n.Pos())
	s.TypeArg = name
	s.Text, s.Replacement = shorten(f.source(n)), shown
	s.Mutants = []Mutant{{Kind: k, Forced: forced}}
	return s
}

// zeroField finds the mutant that makes the value of the keyed field kv of
// a struct or map literal the zero value. The value still runs, as in the
// switched binary, so the separate build reads it before it gives zero.
func (f *finder) zeroField(kv *ast.KeyValueExpr, stack []ast.Node) (Site, bool) {
	lit, ok := stack[len(stack)-2].(*ast.CompositeLit)
	if !ok || elided(kv.Value) {
		return Site{}, false
	}
	var t types.Type
	switch u := f.info.TypeOf(lit).Underlying().(type) {
	case *types.Struct:
		key, ok := kv.Key.(*ast.Ident)
		if !ok {
			return Site{}, false
		}
		field, ok := f.info.Uses[key].(*types.Var)
		if !ok {
			return Site{}, false
		}
		t = field.Type()
	case *types.Map:
		t = u.Elem()
	default:
		return Site{}, false
	}
	if f.zeroValue(kv.Value, t) || f.literalZeroes(kv.Value, t, stack) {
		return Site{}, false
	}
	name, ok := f.typeName(t, kv.Pos())
	if !ok {
		return Site{}, false
	}
	// The value goes to a parameter of the field's type, so an untyped
	// constant keeps that type, as 1<<63 for a uint64 does.
	forced := "func(" + name + ") (z " + name + ") { return }(" + Operand + ")"
	s := f.zeroSite(kv.Value, ZeroFields, name, zeroText(t, name), forced)
	// The report shows the field with its key, from where the key starts.
	key := f.fset.Position(kv.Pos())
	s.Line, s.Column = key.Line, key.Column
	s.Text = shorten(f.source(kv))
	s.Replacement = shorten(f.source(kv.Key)) + ": " + zeroText(t, name)
	return s, true
}

// elided reports whether e is a composite literal, or the address of one,
// whose type its parent literal implies, which no other place can spell.
func elided(e ast.Expr) bool {
	if u, ok := e.(*ast.UnaryExpr); ok && u.Op == token.AND {
		e = u.X
	}
	lit, ok := e.(*ast.CompositeLit)
	return ok && lit.Type == nil
}

// nilArgument finds the mutant that passes nil for n, an argument of call:
// a context.Context, which NilContexts makes nil, or the cause a
// context.CancelCauseFunc receives, which NilErrors makes nil.
func (f *finder) nilArgument(call *ast.CallExpr, n ast.Expr) (Site, bool) {
	// A builtin such as new or unsafe.Offsetof takes a type or a selector
	// where a value cannot stand; append takes values.
	if !slices.Contains(call.Args, n) || f.info.Types[n].IsNil() || (f.info.Types[call.Fun].IsBuiltin() && !f.builtin(call, "append")) {
		return Site{}, false
	}
	if named(f.info.TypeOf(n), "context", "Context") && (slices.Contains(f.optional, NilContexts) || slices.Contains(f.optional, DetachContexts)) {
		return f.contextSite(n)
	}
	if named(f.info.TypeOf(call.Fun), "context", "CancelCauseFunc") && slices.Contains(f.optional, NilErrors) {
		// The cause goes through the helper of a returned error, which
		// takes an error whatever the argument's type, so the mutant
		// gives a nil error, not a nil *E that is an error all the same,
		// and the recorder notes it only for a cause that is not nil.
		name, ok := f.typeName(types.Universe.Lookup("error").Type(), n.Pos())
		if !ok {
			return Site{}, false
		}
		s := f.newSite(ShapeNilError, token.ILLEGAL, n.Pos(), n.End(), n.Pos())
		s.Text, s.Replacement = shorten(f.source(n)), "nil"
		s.Mutants = []Mutant{{Kind: NilErrors, Forced: nilOf(name)}}
		return s, true
	}
	return Site{}, false
}

// contextSite finds the mutants of n, an argument of type
// context.Context: NilContexts passes nil and DetachContexts
// context.Background(), which needs the package context under the name the
// file spells the type with.
func (f *finder) contextSite(n ast.Expr) (Site, bool) {
	name, ok := f.typeName(f.info.TypeOf(n), n.Pos())
	if !ok {
		return Site{}, false
	}
	s := f.newSite(ShapeContext, token.ILLEGAL, n.Pos(), n.End(), n.Pos())
	s.Text = shorten(f.source(n))
	if slices.Contains(f.optional, NilContexts) {
		s.Mutants = append(s.Mutants, Mutant{Kind: NilContexts, Forced: nilOf(name)})
	}
	// The Background of the mutant is package context's, spelled through
	// context.Context itself, as an alias such as aux.Context names a
	// package whose Background, if it has one, may be another function.
	if slices.Contains(f.optional, DetachContexts) && !f.callsPackage(n, "context", "Background") {
		if plain, ok := f.typeName(types.Unalias(f.info.TypeOf(n)), n.Pos()); ok {
			if pkg, ok := strings.CutSuffix(plain, ".Context"); ok {
				s.Mutants = append(s.Mutants, Mutant{Kind: DetachContexts, Forced: "func(" + plain + ") " + plain + " { return " + pkg + ".Background() }(" + Operand + ")"})
			}
		}
	}
	return s, len(s.Mutants) > 0
}

// emptyReturn finds the mutant that makes n, a result of the return
// statement r whose type is a slice or a map, empty and not nil, unless it
// is an empty literal already. The type is the result's in the signature,
// which a nil has too.
func (f *finder) emptyReturn(r *ast.ReturnStmt, n ast.Expr, stack []ast.Node) (Site, bool) {
	sig := f.signature(stack)
	i := slices.Index(r.Results, n)
	if sig == nil || i < 0 || sig.Results().Len() != len(r.Results) {
		return Site{}, false
	}
	t := sig.Results().At(i).Type()
	switch t.Underlying().(type) {
	case *types.Slice, *types.Map:
	default:
		return Site{}, false
	}
	if f.empty(n) {
		return Site{}, false
	}
	name, ok := f.typeName(t, n.Pos())
	if !ok {
		return Site{}, false
	}
	s := f.newSite(ShapeEmpty, token.ILLEGAL, n.Pos(), n.End(), n.Pos())
	s.TypeArg = name
	s.Text, s.Replacement = shorten(f.source(n)), name+"{}"
	s.Mutants = []Mutant{{Kind: EmptyReturns, Forced: "func(" + name + ") " + name + " { return " + name + "{} }(" + Operand + ")"}}
	return s, true
}

// empty reports whether n gives an empty slice or map that is not nil
// already: an empty literal, a made map or a slice made of length zero
// without a capacity, which the mutant would give again.
func (f *finder) empty(n ast.Expr) bool {
	switch e := ast.Unparen(n).(type) {
	case *ast.CompositeLit:
		return len(e.Elts) == 0
	case *ast.CallExpr:
		if !f.builtin(e, "make") {
			return false
		}
		if _, ok := f.info.TypeOf(e).Underlying().(*types.Map); ok {
			return true
		}
		if len(e.Args) != 2 {
			return false
		}
		v := f.info.Types[e.Args[1]].Value
		return v != nil && v.String() == "0"
	}
	return false
}

// callsPackage reports whether n calls the function name of the package
// path, such as context.Background().
func (f *finder) callsPackage(n ast.Expr, path, name string) bool {
	call, ok := ast.Unparen(n).(*ast.CallExpr)
	if !ok {
		return false
	}
	sel, _, p := f.packageFunc(call.Fun)
	return p == path && sel.Sel.Name == name
}

// nilOf returns the text of a separate build's nil of the type name for
// an expression, which still runs once, as in the switched binary. The
// zero result is bare, so a parameter called nil cannot stand for it.
func nilOf(name string) string {
	return "func(" + name + ") (z " + name + ") { return }(" + Operand + ")"
}

// named reports whether t is the type name of the package path.
func named(t types.Type, path, name string) bool {
	n, ok := types.Unalias(t).(*types.Named)
	return ok && n.Obj().Pkg() != nil && n.Obj().Pkg().Path() == path && n.Obj().Name() == name
}

// literalZeroes reports whether a mutant of the literal n, the value of a
// field of type t with parents stack, already makes it t's zero value:
// CHANGE_STRINGS making a string empty, INVERT_BOOLEANS making true false,
// or CHANGE_NUMBERS making 1 one less or a float zero. A ZERO_FIELDS mutant
// there would be the same program. A field of an interface type holds the
// literal's default type, whose zero is not the field's.
func (f *finder) literalZeroes(n ast.Expr, t types.Type, stack []ast.Node) bool {
	if _, basic := t.Underlying().(*types.Basic); !basic || !types.Identical(f.info.TypeOf(n), t) {
		return false
	}
	lit, ok := f.literalSite(n, stack)
	if !ok {
		return false
	}
	for _, m := range lit.Mutants {
		switch {
		case m.Kind == ChangeStrings && m.Forced == `""`,
			m.Kind == InvertBooleans && lit.Text == "true",
			m.Kind == ChangeNumbers && m.To == token.ILLEGAL,
			m.Kind == ChangeNumbers && m.To == token.SUB && constant.Compare(f.info.Types[n].Value, token.EQL, constant.MakeInt64(1)):
			return true
		}
	}
	return false
}
