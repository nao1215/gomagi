package engine

import (
	"go/ast"
	"go/parser"
	"go/token"
	"go/types"
	"maps"
	"path"
	"path/filepath"
	"strconv"
	"strings"
)

// stateLeavers returns the names of the functions in the test files of dir
// that leave a package variable changed when they return: they add to it,
// write an element or a field of it through an index or a pointer, clear
// it, or assign it and do not put back the value they saved first, as
//
//	old := timeout
//	timeout = time.Second
//	defer func() { timeout = old }()
//
// does. The variable is one of the package or one of a package the file
// imports, such as os.Args. A function that names one of those functions
// is one of them too.
//
// A serving process runs a test once for each mutant, so such a test meets
// there what its earlier runs left, and can fail with a mutant it passes
// with in a process of its own, where every variable starts over. It also
// changes what the tests after it meet.
//
// The test files are read as syntax, without types: a write through a
// local pointer to a package variable, or by a method of its type, is not
// seen. A file that does not parse is skipped, as the build does not hold
// it or fails on it.
func stateLeavers(dir string) map[string]bool {
	vars, tests := testFiles(dir)
	leavers := map[string]bool{}
	uses := map[string][]map[string]bool{}
	for _, file := range tests {
		imports := importNames(file)
		for _, fn := range testFuncs(file) {
			scope := stateScope{vars: vars, imports: imports, locals: localNames(fn.node)}
			leaves, named := scope.use(fn.node)
			for _, name := range fn.names {
				leavers[name] = leavers[name] || leaves
				uses[name] = append(uses[name], named)
			}
		}
	}
	for changed := true; changed; {
		changed = false
		for name, all := range uses {
			if !leavers[name] && namesOne(all, leavers) {
				leavers[name], changed = true, true
			}
		}
	}
	maps.DeleteFunc(leavers, func(_ string, leaves bool) bool { return !leaves })
	return leavers
}

// testFiles parses the Go files of dir and returns the names of the
// package variables they declare, and the test files among them.
func testFiles(dir string) (vars map[string]bool, tests []*ast.File) {
	vars = map[string]bool{}
	paths, err := filepath.Glob(filepath.Join(dir, "*.go"))
	if err != nil {
		return vars, nil
	}
	fset := token.NewFileSet()
	for _, p := range paths {
		file, err := parser.ParseFile(fset, p, nil, parser.SkipObjectResolution)
		if err != nil {
			continue
		}
		for _, d := range file.Decls {
			for _, spec := range varSpecs(d) {
				for _, name := range spec.Names {
					vars[name.Name] = true
				}
			}
		}
		if strings.HasSuffix(p, "_test.go") {
			tests = append(tests, file)
		}
	}
	return vars, tests
}

// namesOne reports whether one of all, the names each declaration of a
// function uses, holds one of leavers.
func namesOne(all []map[string]bool, leavers map[string]bool) bool {
	for _, named := range all {
		for name := range named {
			if leavers[name] {
				return true
			}
		}
	}
	return false
}

// varSpecs returns the specs of d when it declares package variables.
func varSpecs(d ast.Decl) []*ast.ValueSpec {
	gen, ok := d.(*ast.GenDecl)
	if !ok || gen.Tok != token.VAR {
		return nil
	}
	var specs []*ast.ValueSpec
	for _, spec := range gen.Specs {
		if vs, ok := spec.(*ast.ValueSpec); ok {
			specs = append(specs, vs)
		}
	}
	return specs
}

// testFunc is a function of a test file: a declaration, or the spec of
// package variables that hold function literals, with the names it goes by.
type testFunc struct {
	node  ast.Node
	names []string
}

// testFuncs returns the functions file declares.
func testFuncs(file *ast.File) []testFunc {
	var fns []testFunc
	for _, d := range file.Decls {
		if fn, ok := d.(*ast.FuncDecl); ok {
			if fn.Body != nil {
				fns = append(fns, testFunc{node: fn, names: []string{fn.Name.Name}})
			}
			continue
		}
		for _, spec := range varSpecs(d) {
			if !holdsLiteral(spec) {
				continue
			}
			fn := testFunc{node: spec}
			for _, name := range spec.Names {
				fn.names = append(fn.names, name.Name)
			}
			fns = append(fns, fn)
		}
	}
	return fns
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

// importNames returns the names file's imports go by: the name the import
// gives, or the last element of the path, less a version such as /v2.
func importNames(file *ast.File) map[string]bool {
	names := map[string]bool{}
	for _, spec := range file.Imports {
		if spec.Name != nil {
			names[spec.Name.Name] = true
			continue
		}
		p, err := strconv.Unquote(spec.Path.Value)
		if err != nil {
			continue
		}
		base := path.Base(p)
		if rest, cut := strings.CutPrefix(base, "v"); cut && rest != "" && strings.Trim(rest, "0123456789") == "" {
			base = path.Base(path.Dir(p))
		}
		names[base] = true
	}
	delete(names, "_")
	delete(names, ".")
	return names
}

// localNames returns every name fn declares inside itself: its parameters
// and results, those of the function literals in it, and its variables.
// A name declared anywhere in fn counts as local all through it.
func localNames(fn ast.Node) map[string]bool {
	locals := map[string]bool{}
	ast.Inspect(fn, func(n ast.Node) bool {
		if n != fn {
			for _, e := range declared(n) {
				if id, ok := e.(*ast.Ident); ok {
					locals[id.Name] = true
				}
			}
		}
		switch n := n.(type) {
		case *ast.FuncDecl:
			addFields(locals, n.Recv)
		case *ast.FuncType:
			addFields(locals, n.TypeParams)
			addFields(locals, n.Params)
			addFields(locals, n.Results)
		}
		return true
	})
	return locals
}

// declared returns what the statement or the spec n declares.
func declared(n ast.Node) []ast.Expr {
	switch n := n.(type) {
	case *ast.AssignStmt:
		if n.Tok == token.DEFINE {
			return n.Lhs
		}
	case *ast.RangeStmt:
		if n.Tok == token.DEFINE {
			return []ast.Expr{n.Key, n.Value}
		}
	case *ast.ValueSpec:
		names := make([]ast.Expr, len(n.Names))
		for i, name := range n.Names {
			names[i] = name
		}
		return names
	}
	return nil
}

// addFields adds the names of fields, when it is not nil, to locals.
func addFields(locals map[string]bool, fields *ast.FieldList) {
	if fields == nil {
		return
	}
	for _, f := range fields.List {
		for _, name := range f.Names {
			locals[name.Name] = true
		}
	}
}

// stateScope is what a function of a test file sees: the package variables
// by name, the names of the file's imports, and its own locals.
type stateScope struct {
	vars, imports, locals map[string]bool
}

// use reports whether fn leaves a package variable changed, and the names
// it uses that are not its locals, which may be other functions.
func (s stateScope) use(fn ast.Node) (leaves bool, named map[string]bool) {
	w := assigns{saved: map[string]string{}, assigned: map[string]bool{}, restored: map[string]bool{}}
	named = map[string]bool{}
	ast.Inspect(fn, func(n ast.Node) bool {
		switch n := n.(type) {
		case *ast.Ident:
			if !s.locals[n.Name] {
				named[n.Name] = true
			}
		case *ast.SelectorExpr:
			// A function of another package is not one of the test files.
			if id, ok := n.X.(*ast.Ident); ok && s.imported(id.Name) {
				return false
			}
		}
		leaves = s.writes(n, &w) || leaves
		return true
	})
	for key := range w.assigned {
		leaves = leaves || !w.restored[key]
	}
	return leaves, named
}

// assigns holds what a function does to package variables with plain
// assignments: saved names, by local, the variable whose value the local
// took; assigned and restored hold the variables it assigned, and those it
// assigned such a local to.
type assigns struct {
	saved              map[string]string
	assigned, restored map[string]bool
}

// writes reports whether n leaves a package variable changed whatever else
// the function does, and notes in w the plain assignments n makes.
func (s stateScope) writes(n ast.Node, w *assigns) bool {
	switch n := n.(type) {
	case *ast.ValueSpec:
		if len(n.Names) == len(n.Values) {
			for i, name := range n.Names {
				s.save(w.saved, name, n.Values[i])
			}
		}
	case *ast.AssignStmt:
		return s.assign(n, w)
	case *ast.IncDecStmt:
		return s.written(n.X)
	case *ast.RangeStmt:
		return n.Tok == token.ASSIGN && (s.written(n.Key) || s.written(n.Value))
	case *ast.CallExpr:
		return s.changes(n)
	}
	return false
}

// imported reports whether name is an import of the file and nothing nearer
// goes by it.
func (s stateScope) imported(name string) bool {
	return s.imports[name] && !s.locals[name] && !s.vars[name]
}

// save records in saved that the local name holds the value of a package
// variable, when v is one.
func (s stateScope) save(saved map[string]string, name ast.Expr, v ast.Expr) {
	id, ok := name.(*ast.Ident)
	if !ok {
		return
	}
	if key, whole, ok := s.target(v); ok && whole {
		saved[id.Name] = key
	}
}

// assign reports whether stmt leaves a package variable changed whatever
// else the function does: it adds to one with += or the like, or writes
// through an index, a slice or a pointer. A plain assignment of a variable
// or of a field goes to w, as restored when it puts back a value that a
// local saved.
func (s stateScope) assign(stmt *ast.AssignStmt, w *assigns) bool {
	if stmt.Tok == token.DEFINE {
		if len(stmt.Lhs) == len(stmt.Rhs) {
			for i, lhs := range stmt.Lhs {
				s.save(w.saved, lhs, stmt.Rhs[i])
			}
		}
		return false
	}
	leaves := false
	for i, lhs := range stmt.Lhs {
		key, whole, ok := s.target(lhs)
		switch {
		case !ok:
		case stmt.Tok != token.ASSIGN || !whole:
			leaves = true
		case len(stmt.Lhs) == len(stmt.Rhs) && puts(w.saved, stmt.Rhs[i], key):
			w.restored[key] = true
		default:
			w.assigned[key] = true
		}
	}
	return leaves
}

// puts reports whether v is a local that saved the value of key.
func puts(saved map[string]string, v ast.Expr, key string) bool {
	id, ok := ast.Unparen(v).(*ast.Ident)
	return ok && saved[id.Name] == key
}

// written reports whether e, when it is not nil, is or is part of a package
// variable.
func (s stateScope) written(e ast.Expr) bool {
	if e == nil {
		return false
	}
	_, _, ok := s.target(e)
	return ok
}

// changes reports whether call clears, deletes from or copies into a
// package variable.
func (s stateScope) changes(call *ast.CallExpr) bool {
	id, ok := ast.Unparen(call.Fun).(*ast.Ident)
	if !ok || len(call.Args) == 0 || s.locals[id.Name] {
		return false
	}
	if id.Name != "clear" && id.Name != "delete" && id.Name != "copy" {
		return false
	}
	return s.written(call.Args[0])
}

// target reports whether e is a package variable or part of one, as
// total, conf.Name, cache[k], list[1:], *ptr and os.Args are. key is e as
// written. whole is false when e reaches the variable through an index, a
// slice or a pointer, where an assignment changes what other values share.
func (s stateScope) target(e ast.Expr) (key string, whole, ok bool) {
	whole = true
	for at := e; ; {
		switch x := ast.Unparen(at).(type) {
		case *ast.Ident:
			if x.Name == "_" || s.locals[x.Name] || !s.vars[x.Name] {
				return "", false, false
			}
			return types.ExprString(e), whole, true
		case *ast.SelectorExpr:
			if id, isName := ast.Unparen(x.X).(*ast.Ident); isName && s.imported(id.Name) {
				return types.ExprString(e), whole, true
			}
			at = x.X
		case *ast.IndexExpr:
			whole, at = false, x.X
		case *ast.SliceExpr:
			whole, at = false, x.X
		case *ast.StarExpr:
			whole, at = false, x.X
		default:
			return "", false, false
		}
	}
}
