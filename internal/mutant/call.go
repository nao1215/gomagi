package mutant

import (
	"go/ast"
	"go/token"
	"go/types"
	"slices"
)

// swaps maps a function of the standard library, by import path and name,
// to the function of the same signature that SwapCalls or SwapMinMax calls
// in its place.
var swaps = map[string]map[string]string{
	"strings": stringSwaps(),
	"bytes":   stringSwaps(),
	"math":    {"Floor": "Ceil", "Ceil": "Floor", "Min": "Max", "Max": "Min"},
}

// stringSwaps returns the swaps that package strings and package bytes
// share.
func stringSwaps() map[string]string {
	m := map[string]string{"HasPrefix": "Contains", "HasSuffix": "Contains"}
	pairs := []string{"TrimPrefix", "TrimSuffix", "CutPrefix", "CutSuffix", "Index", "LastIndex", "IndexByte", "LastIndexByte", "IndexAny", "LastIndexAny", "ToUpper", "ToLower"}
	for i := 0; i+1 < len(pairs); i += 2 {
		m[pairs[i]], m[pairs[i+1]] = pairs[i+1], pairs[i]
	}
	return m
}

// callSite finds the site of the call n that one of the Optional kinds f
// makes: min or max, which SwapMinMax swaps, or make(chan T), which
// BufferChannels gives a buffer.
func (f *finder) callSite(n *ast.CallExpr) (Site, bool) {
	switch {
	case (f.builtin(n, "min") || f.builtin(n, "max")) && slices.Contains(f.optional, SwapMinMax):
		return f.minMax(n)
	case f.builtin(n, "make") && slices.Contains(f.optional, BufferChannels):
		return f.bufferChannel(n)
	}
	return Site{}, false
}

// minMax finds the mutant that turns n, a call of the builtin min or max
// with two arguments, into the other, when the call spells it as a bare
// name, which the mutant overwrites, and the other is the builtin there too.
// A call of constants is a constant, which the other computes at compile
// time too.
func (f *finder) minMax(n *ast.CallExpr) (Site, bool) {
	_, bare := n.Fun.(*ast.Ident)
	if !bare || len(n.Args) != 2 || f.info.Types[n].Value != nil {
		return Site{}, false
	}
	name, ok := f.typeName(f.info.TypeOf(n), n.Pos())
	if !ok {
		return Site{}, false
	}
	from, to := "min", "max"
	if f.builtin(n, "max") {
		from, to = to, from
	}
	if !f.predeclared(to, n.Pos()) {
		return Site{}, false
	}
	s := f.newSite(ShapeMinMax, token.ILLEGAL, n.Pos(), n.End(), n.Pos())
	s.TypeArg, s.Split = name, f.fset.Position(n.Lparen).Offset+1
	s.Text, s.Replacement = from+"(...)", to+"(...)"
	s.Mutants = []Mutant{{Kind: SwapMinMax, Forced: to}}
	return s, true
}

// bufferChannel finds the mutant that gives n, a make of a channel without
// a capacity, a capacity of one.
func (f *finder) bufferChannel(n *ast.CallExpr) (Site, bool) {
	if len(n.Args) != 1 {
		return Site{}, false
	}
	if _, ok := f.info.TypeOf(n).Underlying().(*types.Chan); !ok {
		return Site{}, false
	}
	s := f.newSite(ShapeBuffer, token.ILLEGAL, n.Pos(), n.End(), n.Pos())
	// The capacity goes right after the type, so a trailing comma, which a
	// closing parenthesis on its own line needs, stays after it.
	s.Split = f.fset.Position(n.Args[0].End()).Offset
	s.Text, s.Replacement = shorten(f.source(n)), "make("+shorten(f.source(n.Args[0]))+", 1)"
	s.Mutants = []Mutant{{Kind: BufferChannels}}
	return s, true
}

// swapCall finds the mutant that calls, in place of fn, the function of
// call, the function swaps names for it, when fn is a function of the
// standard library spelled as package.Name.
func (f *finder) swapCall(fn ast.Expr) (Site, bool) {
	sel, pkg, path := f.packageFunc(fn)
	// The mutant spells the selector on one line, which must keep every
	// line where it is.
	if path == "" || f.fset.Position(sel.Pos()).Line != f.fset.Position(sel.End()).Line {
		return Site{}, false
	}
	to, ok := swaps[path][sel.Sel.Name]
	if !ok {
		return Site{}, false
	}
	kind := SwapCalls
	if path == "math" && (to == "Min" || to == "Max") {
		kind = SwapMinMax
	}
	if !slices.Contains(f.optional, kind) {
		return Site{}, false
	}
	s := f.newSite(ShapeCall, token.ILLEGAL, sel.Pos(), sel.End(), sel.Pos())
	s.Text, s.Replacement = pkg.Name+"."+sel.Sel.Name, pkg.Name+"."+to
	s.Mutants = []Mutant{{Kind: kind, Forced: s.Replacement}}
	return s, true
}

// packageFunc returns fn as a selector of an imported package, such as
// strings.HasPrefix, the package's name in the file and its import path, or
// an empty path when fn is something else.
func (f *finder) packageFunc(fn ast.Expr) (*ast.SelectorExpr, *ast.Ident, string) {
	if sel, ok := fn.(*ast.SelectorExpr); ok {
		if pkg, ok := sel.X.(*ast.Ident); ok {
			if imported, ok := f.info.Uses[pkg].(*types.PkgName); ok {
				return sel, pkg, imported.Imported().Path()
			}
		}
	}
	return nil, nil, ""
}
