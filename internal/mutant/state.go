package mutant

import (
	"go/ast"
	"go/token"
	"go/types"
)

// stateWriters returns the functions of files that write a package
// variable, of this package or another: they assign to it, to a field or
// an element of it, or clear it, copy into it or delete from it. It adds
// the functions that call one of those in the same package, however deep.
// A function is a declaration, or the declaration of a package variable
// that holds a function literal, as in var reset = func() { total = 0 }.
//
// A process that serves many runs keeps what earlier runs wrote there. A
// mutant that drops such a write, as one that empties a Reset function
// does, then fails a test in that process which it passes in a process of
// its own, where the variables start at their zero values.
func stateWriters(files []*ast.File, info *types.Info) map[ast.Node]bool {
	owners := map[types.Object]ast.Node{}
	var all []ast.Node
	for _, file := range files {
		for _, d := range file.Decls {
			switch d := d.(type) {
			case *ast.FuncDecl:
				if d.Body != nil {
					owners[info.Defs[d.Name]] = d
					all = append(all, d)
				}
			case *ast.GenDecl:
				all = append(all, literalVars(d, info, owners)...)
			}
		}
	}
	writers := map[ast.Node]bool{}
	callers := map[ast.Node][]ast.Node{}
	var queue []ast.Node
	for _, owner := range all {
		writes, callees := stateUse(owner, info)
		if writes {
			writers[owner] = true
			queue = append(queue, owner)
		}
		for _, callee := range callees {
			if o := owners[callee]; o != nil {
				callers[o] = append(callers[o], owner)
			}
		}
	}
	spread(writers, queue, callers)
	return writers
}

// literalVars returns the specs of d, a declaration of package variables,
// that hold a function literal, and sets each as the owner of its names.
func literalVars(d *ast.GenDecl, info *types.Info, owners map[types.Object]ast.Node) []ast.Node {
	var specs []ast.Node
	if d.Tok != token.VAR {
		return nil
	}
	for _, spec := range d.Specs {
		vs, ok := spec.(*ast.ValueSpec)
		if !ok || !holdsLiteral(vs) {
			continue
		}
		for _, name := range vs.Names {
			owners[info.Defs[name]] = vs
		}
		specs = append(specs, vs)
	}
	return specs
}

// holdsLiteral reports whether a value of spec holds a function literal.
func holdsLiteral(spec *ast.ValueSpec) bool {
	found := false
	for _, v := range spec.Values {
		ast.Inspect(v, func(n ast.Node) bool {
			_, lit := n.(*ast.FuncLit)
			found = found || lit
			return !found
		})
	}
	return found
}

// spread adds to writers every function that reaches one of queue, the
// writers known so far, through callers.
func spread(writers map[ast.Node]bool, queue []ast.Node, callers map[ast.Node][]ast.Node) {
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

// stateUse reports whether owner, a function declaration or the spec of a
// package variable, itself writes a package variable, and the functions,
// methods and variables it calls by name.
func stateUse(owner ast.Node, info *types.Info) (writes bool, callees []types.Object) {
	ast.Inspect(owner, func(n ast.Node) bool {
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
func inWriter(writers map[ast.Node]bool, stack []ast.Node) bool {
	if len(stack) < 2 {
		return false
	}
	if _, vars := stack[1].(*ast.GenDecl); vars && len(stack) > 2 {
		return writers[stack[2]]
	}
	return writers[stack[1]]
}

// calleeOf returns the function, the method or the variable call names,
// the generic function when call instantiates it, or nil.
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
	switch o := obj.(type) {
	case *types.Func:
		return o.Origin()
	case *types.Var:
		return o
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
	case *ast.RangeStmt:
		// for total = range xs assigns; for total := range xs declares.
		return n.Tok == token.ASSIGN && (n.Key != nil && packageVar(n.Key, info) || n.Value != nil && packageVar(n.Value, info))
	case *ast.CallExpr:
		return changesPackageVar(n, info)
	}
	return false
}

// changesPackageVar reports whether call is a clear of, a copy into or a
// delete from a package variable.
func changesPackageVar(call *ast.CallExpr, info *types.Info) bool {
	id, ok := ast.Unparen(call.Fun).(*ast.Ident)
	if !ok || len(call.Args) == 0 {
		return false
	}
	b, ok := info.Uses[id].(*types.Builtin)
	if !ok || b.Name() != "clear" && b.Name() != "delete" && b.Name() != "copy" {
		return false
	}
	return packageVar(call.Args[0], info)
}

// packageVar reports whether e names a package variable or a field, an
// element or a slice of one, as total, cache[k], list[1:], conf.Name and
// os.Args do.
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
		case *ast.SliceExpr:
			e = x.X
		case *ast.StarExpr:
			e = x.X
		default:
			return false
		}
	}
}
