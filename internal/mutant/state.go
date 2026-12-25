package mutant

import (
	"go/ast"
	"go/token"
	"go/types"
)

// stateWriters returns the functions of files that write a package
// variable, of this package or another: they assign to it, to a field or
// an element of it, or clear it or delete from it. It adds the functions
// that call one of those in the same package, however deep.
//
// A process that serves many runs keeps what earlier runs wrote there. A
// mutant that drops such a write, as one that empties a Reset function
// does, then fails a test in that process which it passes in a process of
// its own, where the variables start at their zero values.
func stateWriters(files []*ast.File, info *types.Info) map[*ast.FuncDecl]bool {
	decls := map[types.Object]*ast.FuncDecl{}
	for _, file := range files {
		for _, d := range file.Decls {
			if fn, ok := d.(*ast.FuncDecl); ok && fn.Body != nil {
				decls[info.Defs[fn.Name]] = fn
			}
		}
	}
	writers := map[*ast.FuncDecl]bool{}
	callers := map[*ast.FuncDecl][]*ast.FuncDecl{}
	var queue []*ast.FuncDecl
	for _, fn := range decls {
		writes, callees := stateUse(fn, info)
		if writes {
			writers[fn] = true
			queue = append(queue, fn)
		}
		for _, callee := range callees {
			if decl := decls[callee]; decl != nil {
				callers[decl] = append(callers[decl], fn)
			}
		}
	}
	spread(writers, queue, callers)
	return writers
}

// spread adds to writers every function that reaches one of queue, the
// writers known so far, through callers.
func spread(writers map[*ast.FuncDecl]bool, queue []*ast.FuncDecl, callers map[*ast.FuncDecl][]*ast.FuncDecl) {
	for len(queue) > 0 {
		fn := queue[0]
		queue = queue[1:]
		for _, caller := range callers[fn] {
			if !writers[caller] {
				writers[caller] = true
				queue = append(queue, caller)
			}
		}
	}
}

// stateUse reports whether fn itself writes a package variable, and the
// functions and methods it calls by name.
func stateUse(fn *ast.FuncDecl, info *types.Info) (writes bool, callees []types.Object) {
	ast.Inspect(fn.Body, func(n ast.Node) bool {
		writes = writes || writesPackageVar(n, info)
		if call, ok := n.(*ast.CallExpr); ok {
			if callee := calleeOf(call, info); callee != nil {
				callees = append(callees, callee)
			}
		}
		return true
	})
	return writes, callees
}

// inWriter reports whether stack, the nodes from a file down to a site,
// passes through one of writers.
func inWriter(writers map[*ast.FuncDecl]bool, stack []ast.Node) bool {
	if len(stack) < 2 {
		return false
	}
	fn, ok := stack[1].(*ast.FuncDecl)
	return ok && writers[fn]
}

// calleeOf returns the function or method call names, the generic one when
// call instantiates it, or nil.
func calleeOf(call *ast.CallExpr, info *types.Info) types.Object {
	fun := ast.Unparen(call.Fun)
	switch x := fun.(type) {
	case *ast.IndexExpr:
		fun = ast.Unparen(x.X)
	case *ast.IndexListExpr:
		fun = ast.Unparen(x.X)
	}
	var obj types.Object
	switch x := fun.(type) {
	case *ast.Ident:
		obj = info.Uses[x]
	case *ast.SelectorExpr:
		obj = info.Uses[x.Sel]
	}
	if fn, ok := obj.(*types.Func); ok {
		return fn.Origin()
	}
	return nil
}

// writesPackageVar reports whether n writes a package variable.
func writesPackageVar(n ast.Node, info *types.Info) bool {
	switch n := n.(type) {
	case *ast.AssignStmt:
		if n.Tok == token.DEFINE {
			return false
		}
		for _, lhs := range n.Lhs {
			if packageVar(lhs, info) {
				return true
			}
		}
	case *ast.IncDecStmt:
		return packageVar(n.X, info)
	case *ast.CallExpr:
		id, ok := ast.Unparen(n.Fun).(*ast.Ident)
		if !ok || len(n.Args) == 0 {
			return false
		}
		if b, ok := info.Uses[id].(*types.Builtin); ok && (b.Name() == "clear" || b.Name() == "delete") {
			return packageVar(n.Args[0], info)
		}
	}
	return false
}

// packageVar reports whether e names a package variable or a field or an
// element of one, as total, cache[k], conf.Name and os.Args do.
func packageVar(e ast.Expr, info *types.Info) bool {
	for {
		switch x := ast.Unparen(e).(type) {
		case *ast.Ident:
			v, ok := info.Uses[x].(*types.Var)
			return ok && v.Pkg() != nil && v.Parent() == v.Pkg().Scope()
		case *ast.SelectorExpr:
			if v, ok := info.Uses[x.Sel].(*types.Var); ok && !v.IsField() {
				return v.Pkg() != nil && v.Parent() == v.Pkg().Scope()
			}
			e = x.X
		case *ast.IndexExpr:
			e = x.X
		case *ast.StarExpr:
			e = x.X
		default:
			return false
		}
	}
}
