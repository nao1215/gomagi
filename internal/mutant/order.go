package mutant

import (
	"go/ast"
	"go/constant"
	"go/token"
	"go/types"
	"math"
	"slices"
	"strings"
)

// The switched binary passes the operands of a site to a helper, and a
// call takes its arguments from left to right. Compiled as written, an
// expression runs its calls first and reads its variables after them: in
// p.n*2 + p.next(), next runs before p.n is read. A helper around p.n*2
// would read p.n first, and the switched binary would compute another
// value than the mutant compiled alone. Go leaves the order open, but one
// compiler always picks the same, and tests pass on what it picks. A site
// whose operand holds such a read, before a call that may write what it
// reads, is compiled one mutant at a time.

// locals holds what Find learns of the local variables of a file once.
type locals struct {
	// exposed holds the variables a call can write: one whose address is
	// taken, one a function literal uses, and one a method with a pointer
	// receiver is called on.
	exposed map[types.Object]bool
	// reads counts the places that use a variable, which an assignment to
	// it with = or := is not. The compiler rejects a variable with none.
	reads map[types.Object]int
	// bare holds the variables declared without a value, as var zero T,
	// and written those that a statement sets after their declaration.
	bare, written map[types.Object]bool
	// ranged holds the indexes that a range statement declares over a
	// slice, an array, a string or an integer, none of which is negative.
	ranged map[types.Object]bool
	// steps holds the post statements of the for statements that declare
	// a variable of ranged, which are no writes that could make it negative.
	steps map[ast.Stmt]bool
	// replaced holds the variables that a statement sets as a whole, which
	// s[i] = v does not do to s.
	replaced map[types.Object]bool
	// bounds holds, by the counter in its condition, the for statements
	// that count a variable of ranged up to a bound.
	bounds map[ast.Expr]*ast.ForStmt
	// started holds the variables declared with an integer constant not
	// below zero, and reset those that a statement other than v++ and
	// v = c with such a constant sets.
	started, reset map[types.Object]bool
	// found holds the variables declared with the result of a search that
	// gives -1 or an index.
	found map[types.Object]bool
	// over holds, by the index a range statement declares, the variable
	// it ranges over.
	over map[types.Object]types.Object
}

// local reports whether obj is a variable declared in a function.
func (f *finder) local(obj types.Object) bool {
	v, ok := obj.(*types.Var)
	// A dot import brings in the variables of another package, whose
	// scope is not that of this one either.
	return ok && !v.IsField() && v.Pkg() == f.pkg && v.Parent() != nil && v.Parent() != f.pkg.Scope() && v.Parent() != types.Universe
}

// facts returns the locals of the file, which it walks on the first call.
func (f *finder) facts() *locals {
	if f.vars != nil {
		return f.vars
	}
	l := &locals{exposed: map[types.Object]bool{}, reads: map[types.Object]int{}, bare: map[types.Object]bool{}, written: map[types.Object]bool{}, ranged: map[types.Object]bool{}, steps: map[ast.Stmt]bool{}, replaced: map[types.Object]bool{}, bounds: map[ast.Expr]*ast.ForStmt{}, started: map[types.Object]bool{}, reset: map[types.Object]bool{}, found: map[types.Object]bool{}, over: map[types.Object]types.Object{}}
	f.vars = l
	expose := func(e ast.Expr) {
		if id := base(e); id != nil {
			if obj := f.info.Uses[id]; obj != nil && f.local(obj) {
				l.exposed[obj] = true
			}
		}
	}
	ast.PreorderStack(f.file, nil, func(n ast.Node, stack []ast.Node) bool {
		if e := f.addressed(n); e != nil {
			expose(e)
		}
		if id, ok := n.(*ast.Ident); ok {
			f.use(l, id, stack)
		} else {
			f.write(l, n)
			f.start(l, n)
		}
		return true
	})
	return l
}

// addressed returns the operand that n lets other code write through, or
// nil: that of &v, of v[:] when v is an array or of a type parameter that
// may be one, which shares it with whoever gets the slice, and of v.M with
// a pointer receiver.
func (f *finder) addressed(n ast.Node) ast.Expr {
	switch n := n.(type) {
	case *ast.UnaryExpr:
		if n.Op == token.AND {
			return n.X
		}
	case *ast.SliceExpr:
		if t := f.info.TypeOf(n.X); t != nil {
			if _, ok := t.Underlying().(*types.Array); ok {
				return n.X
			}
			// A type parameter may stand for an array.
			if _, ok := types.Unalias(t).(*types.TypeParam); ok {
				return n.X
			}
		}
	case *ast.SelectorExpr:
		if f.pointerMethod(n) {
			return n.X
		}
	}
	return nil
}

// write notes in l the variables that the statement n declares without a
// value or sets.
func (f *finder) write(l *locals, n ast.Node) {
	var set []ast.Expr
	grows := f.grows(n)
	switch n := n.(type) {
	case *ast.ValueSpec:
		if len(n.Values) == 0 {
			for _, name := range n.Names {
				l.bare[f.info.Defs[name]] = true
			}
		}
	case *ast.AssignStmt:
		set = n.Lhs
	case *ast.IncDecStmt:
		if !l.steps[n] {
			set = []ast.Expr{n.X}
		}
	case *ast.ForStmt, *ast.RangeStmt:
		set = f.loop(l, n)
	}
	for _, e := range set {
		if id := base(e); id != nil {
			if obj := f.info.Uses[id]; obj != nil {
				l.written[obj] = true
				l.reset[obj] = l.reset[obj] || !grows
				if ast.Unparen(e) == ast.Expr(id) {
					l.replaced[obj] = true
				}
			}
		}
	}
}

// start notes in l the variables that the statement n declares with an
// integer constant not below zero, as i := 0 and var i = 0.
func (f *finder) start(l *locals, n ast.Node) {
	var names, values []ast.Expr
	switch n := n.(type) {
	case *ast.AssignStmt:
		if n.Tok == token.DEFINE {
			names, values = n.Lhs, n.Rhs
		}
	case *ast.ValueSpec:
		for _, name := range n.Names {
			names = append(names, name)
		}
		values = n.Values
	}
	if len(names) != len(values) {
		return
	}
	for i, name := range names {
		id, ok := name.(*ast.Ident)
		if ok && f.notNegative(values[i]) {
			l.started[f.info.Defs[id]] = true
		}
		if ok && f.searches(values[i]) {
			l.found[f.info.Defs[id]] = true
		}
	}
}

// loop notes in l the index or the counter that the for or range statement
// n declares and that it alone sets, and returns what a range statement
// sets.
func (f *finder) loop(l *locals, n ast.Node) []ast.Expr {
	switch n := n.(type) {
	case *ast.ForStmt:
		if obj := f.counter(n); obj != nil {
			l.ranged[obj] = true
			l.steps[n.Post] = true
			if cond, ok := ast.Unparen(n.Cond).(*ast.BinaryExpr); ok {
				l.bounds[cond.X], l.bounds[cond.Y] = n, n
			}
		}
	case *ast.RangeStmt:
		if key, ok := n.Key.(*ast.Ident); ok && n.Tok == token.DEFINE && indexed(f.info.TypeOf(n.X)) {
			l.ranged[f.info.Defs[key]] = true
			if x, ok := ast.Unparen(n.X).(*ast.Ident); ok {
				l.over[f.info.Defs[key]] = f.info.Uses[x]
			}
		}
		return []ast.Expr{n.Key, n.Value}
	}
	return nil
}

// grows reports whether n is v++ or v = c with a constant c not below zero,
// neither of which takes a v from zero or above to below it.
func (f *finder) grows(n ast.Node) bool {
	switch n := n.(type) {
	case *ast.AssignStmt:
		return n.Tok == token.ASSIGN && len(n.Lhs) == 1 && len(n.Rhs) == 1 && f.notNegative(n.Rhs[0])
	case *ast.IncDecStmt:
		return n.Tok == token.INC
	}
	return false
}

// notNegative reports whether e is an integer constant not below zero, and
// far enough below the greatest value of an int that no run counts up to
// it.
func (f *finder) notNegative(e ast.Expr) bool {
	v := f.info.Types[e].Value
	return v != nil && v.Kind() == constant.Int && constant.Sign(v) >= 0 && constant.Compare(v, token.LEQ, constant.MakeInt64(math.MaxInt32))
}

// counter returns the variable that n declares as i := c with a constant c
// not below zero, steps with i++, and runs its body only while i < x, or
// nil. Below a bound, i++ cannot take i past the greatest value of its
// type, as i += 3 can.
func (f *finder) counter(n *ast.ForStmt) types.Object {
	obj := f.declared(n.Init)
	is := func(e ast.Expr) bool {
		use, ok := ast.Unparen(e).(*ast.Ident)
		return ok && f.info.Uses[use] == obj
	}
	post, ok := n.Post.(*ast.IncDecStmt)
	if obj == nil || !ok || post.Tok != token.INC || !is(post.X) {
		return nil
	}
	cond, ok := ast.Unparen(n.Cond).(*ast.BinaryExpr)
	if ok && (cond.Op == token.LSS && is(cond.X) || cond.Op == token.GTR && is(cond.Y)) {
		return obj
	}
	return nil
}

// declared returns the variable that init declares as i := c with an
// integer constant c not below zero, or nil.
func (f *finder) declared(init ast.Stmt) types.Object {
	a, ok := init.(*ast.AssignStmt)
	if !ok || a.Tok != token.DEFINE || len(a.Lhs) != 1 || len(a.Rhs) != 1 {
		return nil
	}
	id, ok := a.Lhs[0].(*ast.Ident)
	if v := f.info.Types[a.Rhs[0]].Value; !ok || v == nil || v.Kind() != constant.Int || constant.Sign(v) < 0 {
		return nil
	}
	return f.info.Defs[id]
}

// indexed reports whether a range over a value of type t counts from zero:
// a slice, an array or a pointer to one, a string, or an integer.
func indexed(t types.Type) bool {
	if t == nil {
		return false
	}
	if p, ok := t.Underlying().(*types.Pointer); ok {
		_, array := p.Elem().Underlying().(*types.Array)
		return array
	}
	switch u := t.Underlying().(type) {
	case *types.Slice, *types.Array:
		return true
	case *types.Basic:
		return u.Info()&(types.IsString|types.IsInteger) != 0
	}
	return false
}

// pointerMethod reports whether n selects a method with a pointer receiver.
func (f *finder) pointerMethod(n *ast.SelectorExpr) bool {
	sel := f.info.Selections[n]
	if sel == nil || sel.Kind() == types.FieldVal {
		return false
	}
	sig, ok := sel.Obj().Type().(*types.Signature)
	if !ok || sig.Recv() == nil {
		return false
	}
	_, ptr := types.Unalias(sig.Recv().Type()).(*types.Pointer)
	return ptr
}

// use notes in l the use id, with parents stack, makes of a local variable:
// a read unless an assignment sets it there, and an exposure when a function
// literal that does not declare it holds the use.
func (f *finder) use(l *locals, id *ast.Ident, stack []ast.Node) {
	obj := f.info.Uses[id]
	if obj == nil || !f.local(obj) {
		return
	}
	if !assigned(id, stack) {
		l.reads[obj]++
	}
	for _, p := range stack {
		if lit, ok := p.(*ast.FuncLit); ok && (obj.Pos() < lit.Pos() || obj.Pos() >= lit.End()) {
			l.exposed[obj] = true
		}
	}
}

// assigned reports whether id, with parents stack, is a variable that an
// assignment with = or := sets, which is no use of it.
func assigned(id *ast.Ident, stack []ast.Node) bool {
	if len(stack) == 0 {
		return false
	}
	a, ok := stack[len(stack)-1].(*ast.AssignStmt)
	if !ok || (a.Tok != token.ASSIGN && a.Tok != token.DEFINE) {
		return false
	}
	return slices.Contains(a.Lhs, ast.Expr(id))
}

// base returns the variable e is or is a part of: v of v, v.f, v[i] and
// (v), and nil for any other expression.
func base(e ast.Expr) *ast.Ident {
	for {
		switch x := e.(type) {
		case *ast.Ident:
			return x
		case *ast.ParenExpr:
			e = x.X
		case *ast.SelectorExpr:
			e = x.X
		case *ast.IndexExpr:
			e = x.X
		default:
			return nil
		}
	}
}

// onlyUse reports whether e is a local variable that nothing uses but one
// place. When that place is x += y, the mutant x = y leaves the variable
// unused, which the compiler rejects.
func (f *finder) onlyUse(e ast.Expr) bool {
	id, ok := ast.Unparen(e).(*ast.Ident)
	if !ok {
		return false
	}
	obj := f.info.Uses[id]
	return obj != nil && f.local(obj) && f.facts().reads[obj] <= 1
}

// reorder sends the site s of n, with parents stack, to the one-at-a-time
// path when the helper around an operand of it would read a variable
// before a call that the code as written runs first.
func (f *finder) reorder(s *Site, n ast.Node, stack []ast.Node) {
	if s.Fallback {
		return
	}
	e, ok := n.(ast.Expr)
	if !ok || f.fset.Position(e.Pos()).Offset != s.Start || f.fset.Position(e.End()).Offset != s.End {
		return
	}
	var operands []ast.Expr
	switch s.Shape {
	case ShapeOrdered, ShapeArithmetic, ShapeBitwise:
		b, ok := e.(*ast.BinaryExpr)
		if !ok {
			return
		}
		operands = []ast.Expr{b.X, b.Y}
	case ShapeMinMax:
		call, ok := e.(*ast.CallExpr)
		if !ok {
			return
		}
		operands = call.Args
	case ShapeNegation, ShapeNot, ShapeForce, ShapeZero, ShapeNilError, ShapeContext, ShapeEmpty:
		operands = []ast.Expr{e}
	default:
		// A logical operator runs in its place as written too, an equality
		// stays an expression, and the other shapes wrap a statement, a
		// call or a literal.
		return
	}
	root := f.evaluated(n, stack)
	for _, operand := range operands {
		if f.readsShared(operand) && f.callsAfter(root, operand.End()) {
			s.Fallback = true
			return
		}
	}
}

// evaluated returns the code around n, with parents stack, that runs as
// one expression: its statement, the header of an if, a for or a switch it
// is in, the operand of && or || it is in, which runs before or after the
// other operand whatever calls they hold, or the call it is an argument
// of, which reads its arguments when it runs.
func (f *finder) evaluated(n ast.Node, stack []ast.Node) ast.Node {
	cur := n
	for _, parent := range slices.Backward(stack) {
		switch p := parent.(type) {
		case *ast.BinaryExpr:
			if p.Op == token.LAND || p.Op == token.LOR {
				return cur
			}
		case *ast.CallExpr:
			if cur != ast.Node(p.Fun) && f.called(p) {
				return p
			}
		case *ast.FuncLit, *ast.BlockStmt, *ast.IfStmt, *ast.ForStmt, *ast.RangeStmt, *ast.SwitchStmt, *ast.TypeSwitchStmt,
			*ast.CaseClause, *ast.CommClause, *ast.SelectStmt, *ast.LabeledStmt:
			return cur
		case ast.Stmt:
			return p
		case *ast.ValueSpec:
			return p
		}
		cur = parent
	}
	return cur
}

// callsAfter reports whether root holds a call that starts at or after
// pos and may write a variable.
func (f *finder) callsAfter(root ast.Node, pos token.Pos) bool {
	found := false
	ast.Inspect(root, func(n ast.Node) bool {
		if found {
			return false
		}
		switch n := n.(type) {
		case *ast.FuncLit:
			return false
		case *ast.CallExpr:
			if n.Pos() >= pos && f.writes(n) {
				found = true
			}
		}
		return true
	})
	return found
}

// writes reports whether the call may write a variable of the package: any
// call but a conversion, a builtin that writes nothing, and a function of
// the standard library whose arguments hold no pointer, which then has
// nothing of the package to write to.
func (f *finder) writes(call *ast.CallExpr) bool {
	if f.info.Types[call.Fun].IsType() {
		return false
	}
	id := callee(call)
	if id == nil {
		return true
	}
	switch obj := f.info.Uses[id].(type) {
	case *types.Builtin:
		switch obj.Name() {
		case "append", "copy", "delete", "clear", "close":
			return true
		}
		return false
	case *types.Func:
		sig, ok := obj.Type().(*types.Signature)
		if !ok || sig.Recv() != nil || obj.Pkg() == nil || obj.Pkg() == f.pkg || !standard(obj.Pkg().Path()) {
			return true
		}
		for _, arg := range call.Args {
			if !flat(f.info.TypeOf(arg)) {
				return true
			}
		}
		return false
	}
	return true
}

// callee returns the name of the function that call names, and nil when it
// calls the value of another expression.
func callee(call *ast.CallExpr) *ast.Ident {
	switch fun := ast.Unparen(call.Fun).(type) {
	case *ast.Ident:
		return fun
	case *ast.SelectorExpr:
		return fun.Sel
	case *ast.IndexExpr:
		// An instantiated generic function.
		if x, ok := ast.Unparen(fun.X).(*ast.Ident); ok {
			return x
		}
	}
	return nil
}

// called reports whether call runs a function, which a conversion and a
// builtin do not: the compiler computes those in place, with the
// expression around them.
func (f *finder) called(call *ast.CallExpr) bool {
	if f.info.Types[call.Fun].IsType() {
		return false
	}
	if id, ok := ast.Unparen(call.Fun).(*ast.Ident); ok {
		if _, builtin := f.info.Uses[id].(*types.Builtin); builtin {
			return false
		}
	}
	return true
}

// standard reports whether path is a package of the standard library that
// keeps no variable of its caller: flag writes the variables it was given
// earlier when it parses.
func standard(path string) bool {
	first, _, _ := strings.Cut(path, "/")
	return !strings.Contains(first, ".") && path != "flag"
}

// flat reports whether a value of type t holds no pointer to memory that
// another value shares: a number, a boolean or a string.
func flat(t types.Type) bool {
	if t == nil {
		return false
	}
	_, ok := t.Underlying().(*types.Basic)
	return ok
}

// readsShared reports whether e, run as written, reads a variable a call
// can write after the calls of its expression: a variable of a package, a
// local that is exposed, or what a pointer, a slice or a map leads to.
// What an argument of a call reads, the call reads when it runs, in the
// switched binary as well.
func (f *finder) readsShared(e ast.Expr) bool {
	found := false
	ast.Inspect(e, func(n ast.Node) bool {
		if found {
			return false
		}
		switch n := n.(type) {
		case *ast.FuncLit:
			return false
		case *ast.CallExpr:
			return !f.called(n)
		case *ast.UnaryExpr:
			if n.Op == token.ARROW {
				return false
			}
		}
		found = f.shared(n)
		return !found
	})
	return found
}

// shared reports whether n itself reads memory that a call can write: a
// dereference, an element of a slice or a map, a field through a pointer,
// a variable of a package or an exposed local.
func (f *finder) shared(n ast.Node) bool {
	switch n := n.(type) {
	case *ast.StarExpr:
		return true
	case *ast.IndexExpr:
		if t := f.info.TypeOf(n.X); t != nil {
			// A type parameter may stand for any of them.
			if _, param := types.Unalias(t).(*types.TypeParam); param {
				return true
			}
			switch t.Underlying().(type) {
			case *types.Slice, *types.Map, *types.Pointer:
				return true
			}
		}
	case *ast.SelectorExpr:
		sel := f.info.Selections[n]
		return sel != nil && sel.Kind() == types.FieldVal && sel.Indirect()
	case *ast.Ident:
		v, ok := f.info.Uses[n].(*types.Var)
		return ok && !v.IsField() && (!f.local(v) || f.facts().exposed[v])
	}
	return false
}

// array reports whether e is an array or a pointer to one, whose length is
// a constant.
func (f *finder) array(e ast.Expr) bool {
	t := f.info.TypeOf(e)
	if t == nil {
		return false
	}
	if p, ok := t.Underlying().(*types.Pointer); ok {
		t = p.Elem()
	}
	_, ok := t.Underlying().(*types.Array)
	return ok
}

// unevaluated reports whether the node with parents stack is inside a call
// that is a constant though its argument is none, as len([1]int{*p + 1})
// and unsafe.Sizeof(a + b) are: the program never computes the argument,
// and a call to a helper in it would make the program compute it, or stop
// the expression from being the constant that an array length must be.
func (f *finder) unevaluated(stack []ast.Node) bool {
	for i, n := range stack {
		// A range with at most one variable does not evaluate an array
		// that holds no call. Building the site alone is right where the
		// range has two variables too, and only slower.
		if loop, ok := n.(*ast.RangeStmt); ok && i+1 < len(stack) && stack[i+1] == ast.Node(loop.X) && f.array(loop.X) {
			return true
		}
		call, ok := n.(*ast.CallExpr)
		if !ok || f.info.Types[call].Value == nil {
			continue
		}
		fun := ast.Unparen(call.Fun)
		if sel, ok := fun.(*ast.SelectorExpr); ok {
			fun = sel.Sel
		}
		id, ok := fun.(*ast.Ident)
		if !ok {
			continue
		}
		if b, ok := f.info.Uses[id].(*types.Builtin); ok {
			switch b.Name() {
			case "len", "cap", "Sizeof", "Alignof", "Offsetof":
				return true
			}
		}
	}
	return false
}
