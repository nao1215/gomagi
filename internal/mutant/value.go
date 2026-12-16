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
	if call, ok := n.(*ast.CallExpr); ok && f.builtin(call, "recover") && slices.Contains(f.optional, IgnoreRecovers) {
		s := f.newSite(ShapeRepanic, token.ILLEGAL, n.Pos(), n.End(), n.Pos())
		s.Text, s.Replacement = "recover()", "nil"
		s.Mutants = []Mutant{{Kind: IgnoreRecovers, Forced: "func() any { return nil }()"}}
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
	forced := "func() " + name + " { _ = " + f.source(kv.Value) + "; return *new(" + name + ") }()"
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
		return f.zeroSite(n, NilContexts, "", "nil", "nil"), true
	}
	if named(f.info.TypeOf(call.Fun), "context", "CancelCauseFunc") && slices.Contains(f.optional, NilErrors) {
		return f.zeroSite(n, NilErrors, "", "nil", "nil"), true
	}
	return Site{}, false
}

// named reports whether t is the type name of the package path.
func named(t types.Type, path, name string) bool {
	n, ok := types.Unalias(t).(*types.Named)
	return ok && n.Obj().Pkg() != nil && n.Obj().Pkg().Path() == path && n.Obj().Name() == name
}
