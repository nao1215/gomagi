package mutant

import (
	"go/ast"
	"go/token"
	"go/types"
	"slices"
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
	case ast.Expr:
		return f.wrappedValue(n, stack)
	}
	return Site{}, false
}

// wrappedValue finds the site of the expression n that a ShapeZero or a
// ShapeRepanic site wraps.
func (f *finder) wrappedValue(n ast.Expr, stack []ast.Node) (Site, bool) {
	if call, ok := n.(*ast.CallExpr); ok && f.builtin(call, "recover") && f.predeclared("panic", n.Pos()) && slices.Contains(f.optional, IgnoreRecovers) {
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
		return f.nilArgument(p, n)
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
	if !ok || f.zeroValue(kv.Value) || elided(kv.Value) {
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
	name, ok := f.typeName(t, kv.Pos())
	if !ok {
		return Site{}, false
	}
	// The value goes to a parameter of the field's type, so an untyped
	// constant keeps that type, as 1<<63 for a uint64 does.
	forced := "func(" + name + ") (z " + name + ") { return }(" + Operand + ")"
	s := f.zeroSite(kv.Value, ZeroFields, name, zeroText(t, name), forced)
	s.Text = shorten(f.source(kv))
	s.Replacement = shorten(f.source(kv.Key)) + ": " + zeroText(t, name)
	return s, true
}

// zeroValue reports whether e is nil, a constant zero or an empty struct
// or array literal.
func (f *finder) zeroValue(e ast.Expr) bool {
	return f.allZero([]ast.Expr{e}, 1)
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
	if !slices.Contains(call.Args, n) || f.info.Types[n].IsNil() {
		return Site{}, false
	}
	if named(f.info.TypeOf(n), "context", "Context") && slices.Contains(f.optional, NilContexts) {
		name, ok := f.typeName(f.info.TypeOf(n), n.Pos())
		if !ok {
			return Site{}, false
		}
		return f.zeroSite(n, NilContexts, "", "nil", nilOf(name)), true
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
