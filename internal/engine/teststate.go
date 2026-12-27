package engine

import (
	"go/ast"
	"go/parser"
	"go/token"
	"go/types"
	"maps"
	"path/filepath"
	"strings"
)

// stateLeavers returns the names of the functions in the test files of dir
// that leave a package variable changed when they return: they add to it,
// write an element of it through an index or a pointer, clear it, or
// assign it and do not put back the value they saved first, as
//
//	old := timeout
//	timeout = time.Second
//	defer func() { timeout = old }()
//
// does. The variable is one of the package or one of a package the file
// imports, such as os.Args. The value counts as put back only where that
// is sure to run: in a statement of the function's body with no return
// before it, or in a function the body defers or hands to Cleanup, and
// only when nothing else writes the local that holds it. A function that
// names one of those functions is one of them too.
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
		for _, fn := range testFuncs(file) {
			leaves, named := newStateWalk(vars, fn.node).use()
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

// stateWalk goes through one function of a test file. vars holds the
// package variables by name. scopes holds the names declared so far in
// each scope open around the node the walk is at, path the nodes around
// it, and opened whether each of them opened a scope.
type stateWalk struct {
	vars   map[string]bool
	fn     ast.Node
	body   *ast.BlockStmt
	scopes []map[string]bool
	path   []ast.Node
	opened []bool
	// returned is where the first return of the body outside a function
	// literal is, when there is one.
	returned token.Pos
	leaves   bool
	named    map[string]bool
	// saved names, by local, the variable whose value the local took, and
	// changed the locals written after that. assigned holds the variables
	// a plain assignment writes, and puts the assignments of a saved local
	// back to its variable where they are sure to run.
	saved    map[string]string
	changed  map[string]bool
	assigned map[string]bool
	puts     []putBack
}

// putBack is an assignment of the local to the variable key it saved, at
// pos in the function's body or, deferred, in a function that runs when
// the function or its test ends.
type putBack struct {
	key, local string
	pos        token.Pos
	deferred   bool
}

// newStateWalk returns the walk of fn, a function declaration or the spec
// of package variables that hold function literals.
func newStateWalk(vars map[string]bool, fn ast.Node) *stateWalk {
	w := &stateWalk{vars: vars, fn: fn, named: map[string]bool{}, saved: map[string]string{}, changed: map[string]bool{}, assigned: map[string]bool{}}
	if decl, ok := fn.(*ast.FuncDecl); ok {
		w.body = decl.Body
	}
	return w
}

// use reports whether the function leaves a package variable changed, and
// the names it uses that are not its locals, which may be other functions.
func (w *stateWalk) use() (leaves bool, named map[string]bool) {
	ast.Inspect(w.fn, w.visit)
	for key := range w.assigned {
		w.leaves = w.leaves || !w.putsBack(key)
	}
	return w.leaves, w.named
}

// putsBack reports whether the function is sure to put back the value of
// the variable key.
func (w *stateWalk) putsBack(key string) bool {
	for _, p := range w.puts {
		if p.key == key && !w.changed[p.local] && (p.deferred || !w.returned.IsValid() || w.returned > p.pos) {
			return true
		}
	}
	return false
}

// visit is the walk's step for ast.Inspect.
func (w *stateWalk) visit(n ast.Node) bool {
	if n == nil {
		w.leave()
		return true
	}
	w.path = append(w.path, n)
	opens := opensScope(n)
	w.opened = append(w.opened, opens)
	if opens {
		w.scopes = append(w.scopes, map[string]bool{})
	}
	switch n := n.(type) {
	case *ast.Ident:
		if !w.local(n.Name) {
			w.named[n.Name] = true
		}
	case *ast.SelectorExpr:
		// A function of another package is not one of the test files.
		if id, ok := n.X.(*ast.Ident); ok && w.imported(id.Name) {
			w.leave()
			return false
		}
	case *ast.ReturnStmt:
		if !w.returned.IsValid() && !w.inLiteral() {
			w.returned = n.Pos()
		}
	}
	w.leaves = w.writes(n) || w.leaves
	w.declare(n)
	return true
}

// leave ends the visit of the node the walk is at.
func (w *stateWalk) leave() {
	last := len(w.path) - 1
	if w.opened[last] {
		w.scopes = w.scopes[:len(w.scopes)-1]
	}
	w.path, w.opened = w.path[:last], w.opened[:last]
}

// opensScope reports whether the names n declares end with it.
func opensScope(n ast.Node) bool {
	switch n.(type) {
	case *ast.FuncDecl, *ast.FuncLit, *ast.BlockStmt, *ast.IfStmt, *ast.ForStmt, *ast.RangeStmt,
		*ast.SwitchStmt, *ast.TypeSwitchStmt, *ast.SelectStmt, *ast.CaseClause, *ast.CommClause:
		return true
	}
	return false
}

// inLiteral reports whether the walk is inside a function literal.
func (w *stateWalk) inLiteral() bool {
	for _, n := range w.path {
		if _, ok := n.(*ast.FuncLit); ok {
			return true
		}
	}
	return false
}

// local reports whether a scope open around the walk declares name.
func (w *stateWalk) local(name string) bool {
	for _, scope := range w.scopes {
		if scope[name] {
			return true
		}
	}
	return false
}

// imported reports whether name, the base of a selector, is a package: no
// scope declares it and it is no package variable. The name an import goes
// by is the one its package declares, which the path does not always give,
// so the imports of the file do not tell.
func (w *stateWalk) imported(name string) bool {
	return name != "_" && !w.local(name) && !w.vars[name]
}

// declare adds what n declares to the innermost scope. It runs after the
// writes of n are read, as the names of x := x + 1 start after it.
func (w *stateWalk) declare(n ast.Node) {
	if len(w.scopes) == 0 {
		return
	}
	scope := w.scopes[len(w.scopes)-1]
	switch n := n.(type) {
	case *ast.FuncDecl:
		addFields(scope, n.Recv)
	case *ast.FuncType:
		addFields(scope, n.TypeParams)
		addFields(scope, n.Params)
		addFields(scope, n.Results)
	}
	if n == w.fn {
		return
	}
	for _, e := range declared(n) {
		if id, ok := e.(*ast.Ident); ok {
			scope[id.Name] = true
		}
	}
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

// addFields adds the names of fields, when it is not nil, to scope.
func addFields(scope map[string]bool, fields *ast.FieldList) {
	if fields == nil {
		return
	}
	for _, f := range fields.List {
		for _, name := range f.Names {
			scope[name.Name] = true
		}
	}
}

// writes reports whether n leaves a package variable changed whatever else
// the function does, and notes the plain assignments n makes.
func (w *stateWalk) writes(n ast.Node) bool {
	switch n := n.(type) {
	case *ast.ValueSpec:
		if n != w.fn && len(n.Names) == len(n.Values) {
			for i, name := range n.Names {
				w.save(name, n.Values[i])
			}
		}
	case *ast.AssignStmt:
		return w.assign(n)
	case *ast.IncDecStmt:
		w.change(n.X)
		return w.written(n.X)
	case *ast.RangeStmt:
		w.change(n.Key)
		w.change(n.Value)
		return n.Tok == token.ASSIGN && (w.written(n.Key) || w.written(n.Value))
	case *ast.UnaryExpr:
		if n.Op == token.AND {
			w.change(n.X)
		}
	case *ast.CallExpr:
		return w.changes(n)
	}
	return false
}

// save records that the local name holds the value of a package variable,
// when v is one. A local that took a value before no longer holds one for
// sure.
func (w *stateWalk) save(name ast.Expr, v ast.Expr) {
	id, ok := name.(*ast.Ident)
	if !ok {
		return
	}
	if _, again := w.saved[id.Name]; again {
		w.changed[id.Name] = true
	}
	if key, whole, ok := w.target(v); ok && whole {
		w.saved[id.Name] = key
	}
}

// change records that e, when it is a local, is written or has its address
// taken, so it may not hold the value it saved.
func (w *stateWalk) change(e ast.Expr) {
	if e == nil {
		return
	}
	if id, ok := ast.Unparen(e).(*ast.Ident); ok && w.local(id.Name) {
		w.changed[id.Name] = true
	}
}

// assign reports whether stmt leaves a package variable changed whatever
// else the function does: it adds to one with += or the like, or writes
// through an index, a slice or a pointer. A plain assignment of a variable
// or of a field is noted, as one that puts a saved value back when it
// assigns a local that saved it where that is sure to run.
func (w *stateWalk) assign(stmt *ast.AssignStmt) bool {
	if stmt.Tok == token.DEFINE {
		if len(stmt.Lhs) == len(stmt.Rhs) {
			for i, lhs := range stmt.Lhs {
				w.save(lhs, stmt.Rhs[i])
			}
		}
		return false
	}
	leaves := false
	for i, lhs := range stmt.Lhs {
		w.change(lhs)
		key, whole, ok := w.target(lhs)
		switch {
		case !ok:
		case stmt.Tok != token.ASSIGN || !whole:
			leaves = true
		default:
			w.assigned[key] = true
			if len(stmt.Lhs) == len(stmt.Rhs) {
				w.put(key, stmt.Rhs[i])
			}
		}
	}
	return leaves
}

// put notes that the assignment the walk is at puts v back into the
// variable key, when v is a local that saved it and the assignment is sure
// to run.
func (w *stateWalk) put(key string, v ast.Expr) {
	id, ok := ast.Unparen(v).(*ast.Ident)
	if !ok || w.saved[id.Name] != key {
		return
	}
	i := len(w.path) - 1
	if i < 1 || w.body == nil {
		return
	}
	block, ok := w.path[i-1].(*ast.BlockStmt)
	switch {
	case !ok:
	case block == w.body:
		w.puts = append(w.puts, putBack{key: key, local: id.Name, pos: w.path[i].Pos()})
	case w.runsAtEnd(i - 1):
		w.puts = append(w.puts, putBack{key: key, local: id.Name, deferred: true})
	}
}

// runsAtEnd reports whether path[i], a block, is the body of a function
// literal that a statement of the function's body defers or hands to a
// method named Cleanup, as t.Cleanup(func() { ... }).
func (w *stateWalk) runsAtEnd(i int) bool {
	if i < 4 || w.path[i-4] != ast.Node(w.body) {
		return false
	}
	lit, ok := w.path[i-1].(*ast.FuncLit)
	if !ok {
		return false
	}
	call, ok := w.path[i-2].(*ast.CallExpr)
	if !ok {
		return false
	}
	switch stmt := w.path[i-3].(type) {
	case *ast.DeferStmt:
		return stmt.Call == call && call.Fun == ast.Expr(lit)
	case *ast.ExprStmt:
		sel, ok := call.Fun.(*ast.SelectorExpr)
		return ok && sel.Sel.Name == "Cleanup" && len(call.Args) == 1 && call.Args[0] == ast.Expr(lit)
	}
	return false
}

// written reports whether e, when it is not nil, is or is part of a package
// variable.
func (w *stateWalk) written(e ast.Expr) bool {
	if e == nil {
		return false
	}
	_, _, ok := w.target(e)
	return ok
}

// changes reports whether call clears, deletes from or copies into a
// package variable.
func (w *stateWalk) changes(call *ast.CallExpr) bool {
	id, ok := ast.Unparen(call.Fun).(*ast.Ident)
	if !ok || len(call.Args) == 0 || w.local(id.Name) {
		return false
	}
	if id.Name != "clear" && id.Name != "delete" && id.Name != "copy" {
		return false
	}
	return w.written(call.Args[0])
}

// target reports whether e is a package variable or part of one, as
// total, conf.Name, cache[k], list[1:], *ptr and os.Args are. key is e as
// written. whole is false when e reaches the variable through an index, a
// slice or a pointer, where an assignment changes what other values share.
func (w *stateWalk) target(e ast.Expr) (key string, whole, ok bool) {
	whole = true
	for at := e; ; {
		switch x := ast.Unparen(at).(type) {
		case *ast.Ident:
			if x.Name == "_" || w.local(x.Name) || !w.vars[x.Name] {
				return "", false, false
			}
			return types.ExprString(e), whole, true
		case *ast.SelectorExpr:
			if id, isName := ast.Unparen(x.X).(*ast.Ident); isName && w.imported(id.Name) {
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
