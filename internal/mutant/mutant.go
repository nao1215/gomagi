package mutant

import (
	"go/ast"
	"go/token"
	"go/types"
	"slices"
	"sort"
)

// Kind names a mutation operator. The values are the gremlins names, so a
// report can be compared with a gremlins report line by line.
type Kind string

// The mutation operators gomagi applies.
const (
	// ArithmeticBase swaps + and -, * and /, and turns % into *.
	ArithmeticBase Kind = "ARITHMETIC_BASE"
	// ConditionalsBoundary moves the boundary of an ordered comparison: < becomes <=.
	ConditionalsBoundary Kind = "CONDITIONALS_BOUNDARY"
	// ConditionalsNegation negates a comparison: < becomes >=, == becomes !=.
	ConditionalsNegation Kind = "CONDITIONALS_NEGATION"
	// IncrementDecrement swaps ++ and --.
	IncrementDecrement Kind = "INCREMENT_DECREMENT"
	// InvertNegatives drops a unary minus: -x becomes +x.
	InvertNegatives Kind = "INVERT_NEGATIVES"
)

// Shape is how a site is rewritten so that one compiled binary can switch
// between the original and each of its mutants at run time.
type Shape int

// The rewriting shapes. Each one keeps every operand evaluated exactly once
// and in the original order.
const (
	// ShapeOrdered rewrites x < y as a call to an ordered-comparison helper.
	ShapeOrdered Shape = iota + 1
	// ShapeEquality rewrites x == y as ((x == y) != switch), which needs no types.
	ShapeEquality
	// ShapeArithmetic rewrites x + y as a call to an arithmetic helper.
	ShapeArithmetic
	// ShapeIncDec rewrites x++ as a call that receives the address of x.
	ShapeIncDec
	// ShapeNegation rewrites -x as a call to a negation helper.
	ShapeNegation
)

// Mutant is one replacement of one operator.
type Mutant struct {
	// ID is unique within a package and starts at 1; 0 selects no mutant.
	ID   int
	Kind Kind
	From token.Token
	To   token.Token
}

// Site is one operator occurrence and the mutants that replace it.
type Site struct {
	Shape Shape
	Op    token.Token
	// File is the absolute path of the source file.
	File string
	// Line and Column locate the operator, 1-based, in the original file.
	Line   int
	Column int
	// AnchorLine and AnchorColumn locate the start of the statement, listed
	// directly in a block, that evaluates the site. Coverage profiles mark
	// statements, not every expression: the condition of a case clause or
	// the post statement of a for loop lies outside every counted block, but
	// the statement that holds it does not.
	AnchorLine   int
	AnchorColumn int
	// Start and End are byte offsets of the rewritten expression or
	// statement; OpOffset is the byte offset of the operator token.
	Start    int
	End      int
	OpOffset int
	// TypeArg is an explicit type argument for the helper when the operands
	// are untyped constants and inference alone would pick the wrong type.
	TypeArg string
	// Fallback reports that the site cannot be switched at run time (for
	// example it sits in a constant declaration) and each mutant must be
	// compiled on its own.
	Fallback bool
	// Constant reports that the site sits in a constant declaration or an
	// array length. Coverage never marks such a line, so every test is a
	// candidate to kill its mutants.
	Constant bool
	Mutants  []Mutant
}

// Find returns the sites of every file in files, in source order, with
// mutant IDs numbered from 1. Generated files and cgo files are skipped.
func Find(fset *token.FileSet, files []*ast.File, info *types.Info, pkg *types.Package) []Site {
	var sites []Site
	for _, file := range files {
		if ast.IsGenerated(file) || importsC(file) {
			continue
		}
		f := finder{fset: fset, info: info, pkg: pkg, names: importNames(file, info)}
		ast.PreorderStack(file, nil, func(n ast.Node, stack []ast.Node) bool {
			if site, ok := f.site(n, stack); ok {
				site.AnchorLine, site.AnchorColumn = f.anchor(n, stack)
				sites = append(sites, site)
			}
			return true
		})
	}
	sort.SliceStable(sites, func(i, j int) bool {
		if sites[i].File != sites[j].File {
			return sites[i].File < sites[j].File
		}
		return sites[i].OpOffset < sites[j].OpOffset
	})
	id := 0
	for i := range sites {
		for j := range sites[i].Mutants {
			id++
			sites[i].Mutants[j].ID = id
		}
	}
	return sites
}

// Count returns the number of mutants across sites.
func Count(sites []Site) int {
	n := 0
	for i := range sites {
		n += len(sites[i].Mutants)
	}
	return n
}

type finder struct {
	fset  *token.FileSet
	info  *types.Info
	pkg   *types.Package
	names map[string]string
}

func (f *finder) site(n ast.Node, stack []ast.Node) (Site, bool) {
	switch n := n.(type) {
	case *ast.BinaryExpr:
		return f.binary(n, stack)
	case *ast.UnaryExpr:
		if n.Op != token.SUB {
			return Site{}, false
		}
		s := f.newSite(ShapeNegation, n.Op, n.Pos(), n.End(), n.OpPos)
		s.Mutants = []Mutant{{Kind: InvertNegatives, From: token.SUB, To: token.ADD}}
		f.constant(&s, n, stack)
		return s, true
	case *ast.IncDecStmt:
		s := f.newSite(ShapeIncDec, n.Tok, n.X.Pos(), n.End(), n.TokPos)
		s.Mutants = []Mutant{{Kind: IncrementDecrement, From: n.Tok, To: opposite(n.Tok)}}
		// The helper receives &x, and a map element has no address.
		s.Fallback = f.mapElement(n.X)
		return s, true
	}
	return Site{}, false
}

func (f *finder) mapElement(x ast.Expr) bool {
	index, ok := ast.Unparen(x).(*ast.IndexExpr)
	if !ok {
		return false
	}
	_, isMap := f.info.TypeOf(index.X).Underlying().(*types.Map)
	return isMap
}

func (f *finder) binary(n *ast.BinaryExpr, stack []ast.Node) (Site, bool) {
	var s Site
	switch n.Op {
	case token.ADD, token.SUB, token.MUL, token.QUO, token.REM:
		if !arithmetic(f.info.TypeOf(n.X)) {
			return Site{}, false
		}
		s = f.newSite(ShapeArithmetic, n.Op, n.Pos(), n.End(), n.OpPos)
		s.Mutants = []Mutant{{Kind: ArithmeticBase, From: n.Op, To: arithmeticSwap[n.Op]}}
	case token.LSS, token.LEQ, token.GTR, token.GEQ:
		s = f.newSite(ShapeOrdered, n.Op, n.Pos(), n.End(), n.OpPos)
		s.Mutants = []Mutant{
			{Kind: ConditionalsBoundary, From: n.Op, To: boundarySwap[n.Op]},
			{Kind: ConditionalsNegation, From: n.Op, To: negationSwap[n.Op]},
		}
	case token.EQL, token.NEQ:
		s = f.newSite(ShapeEquality, n.Op, n.Pos(), n.End(), n.OpPos)
		s.Mutants = []Mutant{{Kind: ConditionalsNegation, From: n.Op, To: negationSwap[n.Op]}}
		if constantContext(n, stack) {
			s.Fallback, s.Constant = true, true
		}
		return s, true
	default:
		return Site{}, false
	}
	f.constant(&s, n, stack)
	return s, true
}

// constant decides how a site whose operands are all constants is handled:
// inside a constant context it cannot hold a call, elsewhere the helper needs
// the constant's final type spelled out.
func (f *finder) constant(s *Site, n ast.Expr, stack []ast.Node) {
	operand := n
	if b, ok := n.(*ast.BinaryExpr); ok && s.Shape == ShapeOrdered {
		operand = b.X
	}
	if tv, ok := f.info.Types[n]; !ok || tv.Value == nil {
		return
	}
	if constantContext(n, stack) {
		s.Fallback, s.Constant = true, true
		return
	}
	t := f.info.TypeOf(operand)
	if b, ok := t.(*types.Basic); ok && b.Info()&types.IsUntyped != 0 {
		s.Fallback = true
		return
	}
	name, ok := f.typeName(t)
	if !ok {
		s.Fallback = true
		return
	}
	s.TypeArg = name
}

// typeName spells t as it must appear in this file, or reports false when the
// file cannot name it (an unexported type of another package, or a package
// the file does not import).
func (f *finder) typeName(t types.Type) (string, bool) {
	ok := true
	name := types.TypeString(t, func(p *types.Package) string {
		if p == f.pkg {
			return ""
		}
		local, imported := f.names[p.Path()]
		if !imported {
			ok = false
		}
		return local
	})
	return name, ok
}

// anchor returns the position of the innermost statement around n that sits
// directly in a statement list. A site outside any function, such as a
// package-level variable, anchors at itself.
func (f *finder) anchor(n ast.Node, stack []ast.Node) (int, int) {
	path := append(slices.Clip(stack), n)
	for i := len(path) - 1; i > 0; i-- {
		stmt, ok := path[i].(ast.Stmt)
		if !ok {
			continue
		}
		switch stmt.(type) {
		case *ast.CaseClause, *ast.CommClause:
			continue
		}
		switch path[i-1].(type) {
		case *ast.BlockStmt, *ast.CaseClause, *ast.CommClause:
			p := f.fset.Position(stmt.Pos())
			return p.Line, p.Column
		}
	}
	p := f.fset.Position(n.Pos())
	return p.Line, p.Column
}

func (f *finder) newSite(shape Shape, op token.Token, start, end, opPos token.Pos) Site {
	p := f.fset.Position(opPos)
	return Site{
		Shape:    shape,
		Op:       op,
		File:     p.Filename,
		Line:     p.Line,
		Column:   p.Column,
		Start:    f.fset.Position(start).Offset,
		End:      f.fset.Position(end).Offset,
		OpOffset: p.Offset,
	}
}

// constantContext reports whether n sits where Go requires a constant: a
// constant declaration or the length of an array type.
func constantContext(n ast.Node, stack []ast.Node) bool {
	for i, parent := range stack {
		switch p := parent.(type) {
		case *ast.GenDecl:
			if p.Tok == token.CONST {
				return true
			}
		case *ast.ArrayType:
			child := n
			if i+1 < len(stack) {
				child = stack[i+1]
			}
			if p.Len != nil && child == p.Len {
				return true
			}
		}
	}
	return false
}

// arithmetic reports whether t supports + - * / % as numbers. Strings are
// excluded because only + is defined on them. Type parameters are accepted;
// a constraint that does not fit is caught when the package is compiled.
func arithmetic(t types.Type) bool {
	switch u := t.Underlying().(type) {
	case *types.Basic:
		return u.Info()&types.IsNumeric != 0
	case *types.Interface:
		_, isParam := t.(*types.TypeParam)
		return isParam
	}
	return false
}

func importsC(file *ast.File) bool {
	for _, spec := range file.Imports {
		if spec.Path.Value == `"C"` {
			return true
		}
	}
	return false
}

// importNames maps each import path of file to the name the file uses for it.
func importNames(file *ast.File, info *types.Info) map[string]string {
	names := make(map[string]string, len(file.Imports))
	for _, spec := range file.Imports {
		pkgName := info.PkgNameOf(spec)
		if pkgName == nil || pkgName.Name() == "_" {
			continue
		}
		name := pkgName.Name()
		if name == "." {
			name = ""
		}
		names[pkgName.Imported().Path()] = name
	}
	return names
}

func opposite(t token.Token) token.Token {
	if t == token.INC {
		return token.DEC
	}
	return token.INC
}

var arithmeticSwap = map[token.Token]token.Token{
	token.ADD: token.SUB,
	token.SUB: token.ADD,
	token.MUL: token.QUO,
	token.QUO: token.MUL,
	token.REM: token.MUL,
}

var boundarySwap = map[token.Token]token.Token{
	token.LSS: token.LEQ,
	token.LEQ: token.LSS,
	token.GTR: token.GEQ,
	token.GEQ: token.GTR,
}

var negationSwap = map[token.Token]token.Token{
	token.LSS: token.GEQ,
	token.LEQ: token.GTR,
	token.GTR: token.LEQ,
	token.GEQ: token.LSS,
	token.EQL: token.NEQ,
	token.NEQ: token.EQL,
}
