// Package schemata rewrites a package so that one compiled test binary holds
// every mutant at once. Each site becomes a call to a small helper that runs
// the original operator unless the GOMAGI_ACTIVE environment variable names
// one of its mutants. Rewriting splices text into the original source rather
// than printing a new syntax tree, so every line keeps its number and a
// compiler error points at the site that caused it.
package schemata

import (
	"bytes"
	"go/ast"
	"go/parser"
	"go/token"
	"math"
	"slices"
	"sort"
	"strconv"
	"strings"

	"github.com/nao1215/gomagi/internal/mutant"
)

// Rewrite returns the rewritten content of every file that has a switchable
// site, keyed by its path. Sites marked Fallback are left as they are, and
// so are sites whose every mutant is NotViable: their switched call would
// not compile either.
//
// A function declaration with switched sites keeps its body as written and
// gains a switched copy of it after a check of the active mutant, so the
// body runs at the speed of the original unless one of the function's own
// mutants is active. Both copies run in the same frame, which keeps
// recover, runtime.Caller and the names of the original's function
// literals as they were. A //line directive maps the copy's lines to the
// original ones, so a stack trace or a compiler error points where it
// would without gomagi. A function with a compiler directive, such as
// //go:noinline, keeps its helpers in place.
func Rewrite(sources map[string][]byte, sites []mutant.Site) map[string][]byte {
	byFile := map[string][]*mutant.Site{}
	for i := range sites {
		if s := &sites[i]; switched(s) {
			byFile[s.File] = append(byFile[s.File], s)
		}
	}
	out := make(map[string][]byte, len(byFile))
	for file, ss := range byFile {
		out[file] = rewriteFile(file, sources[file], ss)
	}
	return out
}

// switched reports whether s is rewritten into a helper call.
func switched(s *mutant.Site) bool {
	return !s.Fallback && slices.ContainsFunc(s.Mutants, func(m mutant.Mutant) bool { return !m.NotViable })
}

// rewriteFile rewrites src, the file at path, for sites.
func rewriteFile(path string, src []byte, sites []*mutant.Site) []byte {
	bodies := cloneable(src)
	inside := map[int][]*mutant.Site{}
	var es []edit
	for _, s := range sites {
		// A site in the signature, as in the length of an array type, is
		// in the declaration and outside the body that is copied.
		if b, ok := bodies[s.Func[0]]; ok && s.Func[1] > 0 && s.Start > b.lbrace {
			inside[s.Func[0]] = append(inside[s.Func[0]], s)
			continue
		}
		es = append(es, edits(s)...)
	}
	for start, ss := range inside {
		es = append(es, bodies[start].split(path, src, ss))
	}
	return apply(src, es)
}

// body is the block of a function declaration whose body can be copied:
// the offsets of its braces and of the labels in it.
type body struct {
	lbrace, rbrace int
	labels         []label
	// loops holds the loops in it, function literals included.
	loops []loop
	// jumps holds the offsets of the statements whose label a goto names.
	jumps []int
}

// loop is a for statement's offsets: where it starts and ends, and the
// opening brace of its body. A labeled loop counts each iteration on its
// own, since the counter of the others goes before the statement, where
// the label is.
type loop struct {
	start, end, lbrace int
	labeled            bool
}

// label is the name of a label and the offset of one of its uses.
type label struct {
	offset int
	name   string
}

// cloneable returns the bodies of the function declarations of src that
// carry no compiler directive, by the offset of their func keyword.
func cloneable(src []byte) map[int]body {
	fset := token.NewFileSet()
	file, err := parser.ParseFile(fset, "", src, parser.ParseComments|parser.SkipObjectResolution)
	if err != nil {
		return nil
	}
	out := map[int]body{}
	for _, d := range file.Decls {
		fn, ok := d.(*ast.FuncDecl)
		if !ok || fn.Body == nil || directive(fn.Doc) || redeclares(fn) {
			continue
		}
		b := body{lbrace: fset.Position(fn.Body.Lbrace).Offset, rbrace: fset.Position(fn.Body.Rbrace).Offset}
		labeled := map[ast.Stmt]bool{}
		ast.Inspect(fn.Body, func(n ast.Node) bool {
			var id *ast.Ident
			var body *ast.BlockStmt
			var st ast.Stmt
			switch n := n.(type) {
			case *ast.LabeledStmt:
				id = n.Label
				labeled[n.Stmt] = true
				if mutant.JumpTarget(n) {
					b.jumps = append(b.jumps, fset.Position(n.Stmt.Pos()).Offset)
				}
			case *ast.BranchStmt:
				id = n.Label
			case *ast.ForStmt:
				body, st = n.Body, n
			case *ast.RangeStmt:
				body, st = n.Body, n
			}
			if body != nil {
				b.loops = append(b.loops, loop{
					start: fset.Position(st.Pos()).Offset, end: fset.Position(st.End()).Offset,
					lbrace: fset.Position(body.Lbrace).Offset, labeled: labeled[st],
				})
			}
			if id != nil {
				b.labels = append(b.labels, label{offset: fset.Position(id.Pos()).Offset, name: id.Name})
			}
			return true
		})
		out[fset.Position(fn.Pos()).Offset] = b
	}
	return out
}

// redeclares reports whether a := at the top level of fn's body names one
// of its parameters, results or receiver. There it assigns the parameter;
// inside the block that holds each copy of the body it would declare a new
// variable, which a deferred function or a bare return would then not see.
func redeclares(fn *ast.FuncDecl) bool {
	names := map[string]bool{}
	for _, l := range []*ast.FieldList{fn.Recv, fn.Type.Params, fn.Type.Results} {
		if l == nil {
			continue
		}
		for _, f := range l.List {
			for _, n := range f.Names {
				names[n.Name] = true
			}
		}
	}
	for _, st := range fn.Body.List {
		for l, ok := st.(*ast.LabeledStmt); ok; l, ok = st.(*ast.LabeledStmt) {
			st = l.Stmt
		}
		a, ok := st.(*ast.AssignStmt)
		if !ok || a.Tok != token.DEFINE {
			continue
		}
		for _, e := range a.Lhs {
			if id, ok := e.(*ast.Ident); ok && names[id.Name] {
				return true
			}
		}
	}
	return false
}

// directive reports whether doc holds a //go: compiler directive.
func directive(doc *ast.CommentGroup) bool {
	return doc != nil && slices.ContainsFunc(doc.List, func(c *ast.Comment) bool { return strings.HasPrefix(c.Text, "//go:") })
}

// split returns the edit that turns b's body, inside src at path, into the
// original body, run unless a mutant of sites is active, and the switched
// copy, run when one is.
func (b body) split(path string, src []byte, sites []*mutant.Site) edit {
	start := b.lbrace + 1
	original := src[start:b.rbrace]
	var es []edit
	lo, hi := 0, 0
	for _, s := range sites {
		for _, e := range edits(s) {
			e.offset -= start
			es = append(es, e)
		}
		for _, m := range s.Mutants {
			if lo == 0 || m.ID < lo {
				lo = m.ID
			}
			hi = max(hi, m.ID)
		}
	}
	for _, l := range b.labels {
		// A function has one namespace of labels, which both copies share.
		es = append(es, edit{offset: l.offset - start, class: replace, cut: len(l.name), text: l.name + "_gomagi"})
	}
	for _, l := range b.loops {
		es = append(es, l.count(start)...)
	}
	for _, offset := range b.jumps {
		// A goto back to the label loops without a for statement.
		es = append(es, edit{offset: offset - start, class: prefix, span: math.MaxInt, text: "_gomagiTick();"})
	}
	line := bytes.Count(src[:b.lbrace], []byte("\n")) + 1
	column := b.lbrace - bytes.LastIndexByte(src[:b.lbrace], '\n') + 1
	var t strings.Builder
	t.WriteString("if !_gomagiIn(" + strconv.Itoa(lo) + ", " + strconv.Itoa(hi) + ") {")
	t.Write(original)
	t.WriteString("} else {\n//line " + path + ":" + strconv.Itoa(line) + ":" + strconv.Itoa(column) + "\n")
	t.Write(apply(original, es))
	t.WriteString("}")
	return edit{offset: start, class: replace, cut: len(original), text: t.String()}
}

// count returns the edits, in a body copied from offset start, that count
// the iterations of l, so a mutant that makes another loop of its function
// endless stops by the count too. The loop gets a block of its own holding
// a counter, which adds to the shared one every 1024 iterations: an atomic
// add on each would slow a loop that scans bytes several times over. The
// block keeps the counter out of reach of a goto past the loop.
func (l loop) count(start int) []edit {
	span := l.end - l.start
	body := edit{offset: l.lbrace + 1 - start, class: prefix, span: math.MaxInt}
	if l.labeled {
		body.text = "_gomagiTick();"
		return []edit{body}
	}
	body.text = "_gomagiN++; if _gomagiN&1023 == 0 { _gomagiTicks(1024) };"
	return []edit{
		{offset: l.start - start, class: prefix, span: span, text: "{_gomagiN := 0;"},
		body,
		{offset: l.end - start, class: closer, span: span, text: "}"},
	}
}

type class int

const (
	closer class = iota
	prefix
	replace
)

type edit struct {
	offset int
	class  class
	span   int
	cut    int
	text   string
}

// orderedEdits returns the edits of the ShapeOrdered site s, whose operator
// edit is op and whose mutants are ids.
func orderedEdits(s *mutant.Site, op edit, ids string) []edit {
	span := s.End - s.Start
	start := edit{offset: s.Start, class: prefix, span: span}
	end := edit{offset: s.End, class: closer, span: span}
	if s.Op == token.EQL || s.Op == token.NEQ {
		// An == or != of ordered values, left with its negation alone once
		// the other comparisons are gone, as among the survivors that the
		// tests of an importer run: no helper compares for equality, so it
		// is switched as an equality is.
		start.text, end.text = "((", ") != _gomagiOn("+ids+"))"
		return []edit{start, end}
	}
	op.text = ","
	start.text = helper(helperNames[s.Op], s.TypeArg) + "(" + pairIDs(s.Mutants, mutant.ConditionalsNegation) + ", "
	end.text = ")"
	return []edit{start, op, end}
}

// logicalEdits returns the edits of the ShapeLogical site s, whose operator
// edit is op and whose mutants are ids.
func logicalEdits(s *mutant.Site, op edit, ids string) []edit {
	span := s.End - s.Start
	// The parenthesis keeps a right side that starts on the next line the
	// value of the return: a line that ends in return ends the statement.
	open, shut := helperNames[s.Op]+"("+ids+", ", ") })"
	op.text = ", func() _gomagiBool { return ("
	if s.TypeArg != "" {
		// Operands of a boolean type of their own: the helper takes them
		// as bool, and its result goes back to their type.
		open, shut = s.TypeArg+"("+helperNames[s.Op]+"("+ids+", _gomagiBool(", ")) }))"
		op.text = "), func() _gomagiBool { return _gomagiBool(("
	}
	return []edit{
		{offset: s.Start, class: prefix, span: span, text: open},
		op,
		{offset: s.End, class: closer, span: span, text: shut},
	}
}

func edits(s *mutant.Site) []edit {
	span := s.End - s.Start
	ins := func(offset int, c class, text string) edit {
		return edit{offset: offset, class: c, span: span, text: text}
	}
	op := edit{offset: s.OpOffset, class: replace, span: span, cut: len(s.Op.String())}
	ids := idList(s.Mutants)
	if s.Wide() {
		return wideEdits(s, op, span)
	}
	switch s.Shape {
	case mutant.ShapeOrdered:
		return orderedEdits(s, op, ids)
	case mutant.ShapeArithmetic, mutant.ShapeBitwise:
		open, shut := operand(s)
		op.text = "," + open
		return []edit{ins(s.Start, prefix, helper(helperNames[s.Op], s.TypeArg)+"("+ids+", "), op, ins(s.End, closer, shut+")")}
	case mutant.ShapeLogical:
		return logicalEdits(s, op, ids)
	case mutant.ShapeBranch:
		other := "continue"
		if s.Op == token.CONTINUE {
			other = "break"
		}
		op.text = "if _gomagiOn(" + ids + ") { " + other + " } else { " + s.Op.String() + " }"
		return []edit{op}
	case mutant.ShapeAssign:
		return assignEdits(s, op, span)
	case mutant.ShapeEquality:
		return []edit{ins(s.Start, prefix, "(("), ins(s.End, closer, ") != _gomagiOn("+ids+"))")}
	case mutant.ShapeIncDec:
		op.text = "))"
		name := "_gomagiInc"
		if s.Op == token.DEC {
			name = "_gomagiDec"
		}
		return []edit{ins(s.Start, prefix, name+"("+ids+", &("), op}
	case mutant.ShapeNegation:
		op.text = helper("_gomagiNeg", s.TypeArg) + "(" + ids + ", "
		return []edit{op, ins(s.End, closer, ")")}
	case mutant.ShapeRemove:
		// The block holds whole statements, so a site of the same span, such
		// as the x += y that is the only statement of a removed body, lies
		// inside it: one more byte of span puts it outside that site.
		return []edit{{offset: s.Start, class: prefix, span: span + 1, text: "if !_gomagiOn(" + ids + ") { "}, {offset: s.End, class: closer, span: span + 1, text: " }"}}
	case mutant.ShapeReturn:
		return []edit{ins(s.Start, prefix, "if _gomagiOn("+ids+") { return "+s.Zero+" }; ")}
	case mutant.ShapeForce, mutant.ShapeNot, mutant.ShapeNumber, mutant.ShapeString, mutant.ShapeNilError:
		return valueEdits(s, op, span)
	default:
		return flowEdits(s, span)
	}
}

// flowEdits returns the edits of a site s of a shape that wraps a value or
// a call or changes where the code goes, spanning span bytes.
func flowEdits(s *mutant.Site, span int) []edit {
	ids := idList(s.Mutants)
	switch s.Shape {
	case mutant.ShapeZero:
		// A site of the same span, such as a string, lies inside.
		return []edit{{offset: s.Start, class: prefix, span: span + 1, text: helper("_gomagiZero", s.TypeArg) + "(" + ids + ", "}, {offset: s.End, class: closer, span: span + 1, text: ")"}}
	case mutant.ShapeRepanic:
		return []edit{{offset: s.Start, class: prefix, span: span + 1, text: "_gomagiRepanic(" + ids + ", "}, {offset: s.End, class: closer, span: span + 1, text: ")"}}
	case mutant.ShapeRunNow:
		keyword, _, _ := strings.Cut(s.Text, " ")
		if s.Split == 0 {
			return []edit{{offset: s.Start, class: prefix, span: span, text: "if _gomagiOn(" + ids + ") { " + s.Zero + " } else { "}, {offset: s.End, class: closer, span: span, text: " }"}}
		}
		return []edit{
			{offset: s.Start, class: replace, span: span, cut: s.OpOffset - s.Start, text: "{ _gomagiF := "},
			{offset: s.Split, class: replace, span: span, cut: s.End - s.Split, text: "; if _gomagiOn(" + ids + ") { _gomagiF() } else { " + keyword + " _gomagiF() } }"},
		}
	case mutant.ShapeBreak:
		return []edit{{offset: s.Split, class: prefix, span: span, text: "if _gomagiOn(" + ids + ") { break }; "}}
	case mutant.ShapeDefault:
		label := "_gomagiS" + ids
		return []edit{
			{offset: s.Start, class: prefix, span: span, text: label + ": "},
			{offset: s.Split, class: prefix, span: span, text: " if _gomagiOn(" + ids + ") { _gomagiYield(); goto " + label + " };"},
		}
	default:
		return callEdits(s, span)
	}
}

// callEdits returns the edits of a site s of a shape that changes a call or
// what a call or a return gives, spanning span bytes.
func callEdits(s *mutant.Site, span int) []edit {
	ids := idList(s.Mutants)
	wrap := func(open, shut string) []edit {
		// A site of the same span lies inside.
		return []edit{{offset: s.Start, class: prefix, span: span + 1, text: open}, {offset: s.End, class: closer, span: span + 1, text: shut}}
	}
	switch s.Shape {
	case mutant.ShapeContext:
		z, b := 0, 0
		for _, m := range s.Mutants {
			if m.Kind == mutant.NilContexts {
				z = m.ID
			} else {
				b = m.ID
			}
		}
		return wrap("_gomagiCtx("+strconv.Itoa(z)+", "+strconv.Itoa(b)+", ", ")")
	case mutant.ShapeCall:
		return wrap("_gomagiCall("+ids+", ", ", "+s.Mutants[0].Forced+")")
	case mutant.ShapeEmpty:
		// The type argument is the result's, which a value of another type
		// with the same underlying type is assigned to.
		return wrap(helper("_gomagiEmpty", s.TypeArg)+"("+ids+", ", ", func() "+s.TypeArg+" { return "+s.TypeArg+"{} })")
	case mutant.ShapeBuffer:
		return []edit{{offset: s.Split, class: prefix, span: span, text: ", _gomagiBuf(" + ids + ")"}}
	case mutant.ShapeMinMax:
		// The arguments run once, in their order, as the parameters of a
		// function that computes min or max of them.
		to := s.Mutants[0].Forced
		from := "min"
		if to == "min" {
			from = "max"
		}
		t := s.TypeArg
		return []edit{{offset: s.Start, class: replace, span: span, cut: s.Split - s.Start, text: "func(_gomagiA, _gomagiB " + t + ") " + t + " { if _gomagiOn(" + ids + ") { return " + to + "(_gomagiA, _gomagiB) }; return " + from + "(_gomagiA, _gomagiB) }("}}
	default:
		// edits handles the other shapes.
		return nil
	}
}

// assignEdits returns the edits of a ShapeAssign site s, whose operator
// edit is op and whose statement spans span bytes.
func assignEdits(s *mutant.Site, op edit, span int) []edit {
	open, shut := operand(s)
	op.text = ")," + open
	ids := idList(s.Mutants)
	name := helperNames[s.Op]
	switch {
	case s.Concat:
		name = "_gomagiStrAddAssign"
	case s.Op == token.REM_ASSIGN:
		// %= has only the removal mutant.
	default:
		ids = pairIDs(s.Mutants, mutant.RemoveSelfAssignments)
	}
	return []edit{{offset: s.Start, class: prefix, span: span, text: name + "(" + ids + ", &("}, op, {offset: s.End, class: closer, span: span, text: shut + ")"}}
}

// operand returns what goes around the right operand of s: a conversion of
// a shift count that inference would give another type than Go does.
func operand(s *mutant.Site) (open, shut string) {
	if s.UintCount {
		return " _gomagiUint(", ")"
	}
	return "", ""
}

// valueEdits returns the edits of a site s whose mutants replace a value:
// a ShapeForce, a ShapeNot, a ShapeNumber, a ShapeString or a
// ShapeNilError site, whose operator edit is op
// and whose expression spans span bytes.
func valueEdits(s *mutant.Site, op edit, span int) []edit {
	if s.Shape == mutant.ShapeNot {
		op.text = "_gomagiNot(" + idList(s.Mutants) + ", "
		return []edit{op, {offset: s.End, class: closer, span: span, text: ")"}}
	}
	if s.Shape == mutant.ShapeNilError {
		return []edit{{offset: s.Start, class: prefix, span: span, text: "_gomagiNilErr(" + idList(s.Mutants) + ", "}, {offset: s.End, class: closer, span: span, text: ")"}}
	}
	if s.Shape == mutant.ShapeString {
		// Each mutant wraps the one before it, so the active one decides.
		var open, shut strings.Builder
		for i, m := range s.Mutants {
			open.WriteString(helper("_gomagiStr", s.TypeArg) + "(" + strconv.Itoa(s.Mutants[len(s.Mutants)-1-i].ID) + ", ")
			shut.WriteString(", " + m.Forced + ")")
		}
		return []edit{{offset: s.Start, class: prefix, span: span, text: open.String()}, {offset: s.End, class: closer, span: span, text: shut.String()}}
	}
	if s.Shape == mutant.ShapeNumber {
		// The changed values are constant expressions, as in a separate
		// build: the compiler computes them exactly before it rounds them to
		// the literal's type. A value left out is the literal itself.
		up, down, zero := 0, 0, 0
		more, less := s.Text, s.Text
		for _, m := range s.Mutants {
			switch m.To {
			case token.ADD:
				up, more = m.ID, s.Text+" + 1"
			case token.SUB:
				down, less = m.ID, s.Text+" - 1"
			default:
				zero = m.ID
			}
		}
		return []edit{{offset: s.Start, class: prefix, span: span, text: helper("_gomagiNum", s.TypeArg) + "(" + strconv.Itoa(up) + ", " + strconv.Itoa(down) + ", " + strconv.Itoa(zero) + ", "}, {offset: s.End, class: closer, span: span, text: ", " + more + ", " + less + ")"}}
	}
	// The site of the operator that makes the value, such as a < b or
	// a && b, has the same span: one more byte puts the call around it.
	t, f, n := 0, 0, 0
	for _, m := range s.Mutants {
		switch m.Forced {
		case "true":
			t = m.ID
		case mutant.Negated:
			n = m.ID
		default:
			f = m.ID
		}
	}
	open, shut := "_gomagiForce("+strconv.Itoa(t)+", "+strconv.Itoa(f)+", ", ")"
	if n != 0 {
		open, shut = open+"_gomagiNegate("+strconv.Itoa(n)+", ", "))"
	}
	return []edit{{offset: s.Start, class: prefix, span: span + 1, text: open}, {offset: s.End, class: closer, span: span + 1, text: shut}}
}

// wideEdits returns the edits of a site s that holds mutants of the
// mutant.WideKinds, whose operator edit is op and whose expression or
// statement spans span bytes: one helper of the operator's family takes the
// number of the original operator and the ID of the mutant of each other
// one, 0 for an operator s does not make.
func wideEdits(s *mutant.Site, op edit, span int) []edit {
	family, name := mutant.ArithmeticOps, "_gomagiArith"
	switch {
	case slices.Contains(mutant.CompareOps, s.Op):
		family, name = mutant.CompareOps, "_gomagiCompare"
	case slices.Contains(mutant.BitwiseOps, mutant.OperatorOf(s.Op)):
		family, name = mutant.BitwiseOps, "_gomagiBits"
	case mutant.OperatorOf(s.Op) == token.REM || slices.ContainsFunc(s.Mutants, func(m mutant.Mutant) bool { return mutant.OperatorOf(m.To) == token.REM }):
		name = "_gomagiArithInt"
	}
	ids := make([]string, len(family))
	rem := "0"
	for i, o := range family {
		ids[i] = "0"
		for _, m := range s.Mutants {
			if mutant.OperatorOf(m.To) == o {
				ids[i] = strconv.Itoa(m.ID)
			}
		}
	}
	for _, m := range s.Mutants {
		if m.Kind == mutant.RemoveSelfAssignments {
			rem = strconv.Itoa(m.ID)
		}
	}
	args := strconv.Itoa(slices.Index(family, mutant.OperatorOf(s.Op))) + ", [" + strconv.Itoa(len(family)) + "]_gomagiInt{" + strings.Join(ids, ", ") + "}, "
	if s.Shape == mutant.ShapeAssign {
		op.text = "),"
		return []edit{{offset: s.Start, class: prefix, span: span, text: name + "Assign(" + args + rem + ", &("}, op, {offset: s.End, class: closer, span: span, text: ")"}}
	}
	op.text = ","
	return []edit{{offset: s.Start, class: prefix, span: span, text: helper(name, s.TypeArg) + "(" + args}, op, {offset: s.End, class: closer, span: span, text: ")"}}
}

func helper(name, typeArg string) string {
	if typeArg == "" {
		return name
	}
	return name + "[" + typeArg + "]"
}

func idList(ms []mutant.Mutant) string {
	var b bytes.Buffer
	for i, m := range ms {
		if i > 0 {
			b.WriteString(", ")
		}
		b.WriteString(strconv.Itoa(m.ID))
	}
	return b.String()
}

// apply splices es into src. At one offset, closers of the expressions that
// end there come first (innermost first), then the openings of expressions
// that start there (outermost first), then an operator replacement.
func apply(src []byte, es []edit) []byte {
	sort.SliceStable(es, func(i, j int) bool {
		a, b := es[i], es[j]
		if a.offset != b.offset {
			return a.offset < b.offset
		}
		if a.class != b.class {
			return a.class < b.class
		}
		if a.class == closer {
			return a.span < b.span
		}
		return a.span > b.span
	})
	var b bytes.Buffer
	b.Grow(len(src) + 48*len(es))
	pos := 0
	for _, e := range es {
		b.Write(src[pos:e.offset])
		// A helper name right after a keyword, as in return+a<b, would
		// join it into one identifier.
		if out := b.Bytes(); len(out) > 0 && e.text != "" && identByte(out[len(out)-1]) && identByte(e.text[0]) {
			b.WriteByte(' ')
		}
		b.WriteString(e.text)
		pos = e.offset + e.cut
	}
	b.Write(src[pos:])
	return b.Bytes()
}

// pairIDs lists the IDs of a helper with two mutant slots: the mutant of
// kind second goes last, the other first, and a missing one, such as a
// mutant a shard left out, is 0, which never runs. An ordered comparison
// lists its boundary and its negation, an assignment its inversion and its
// removal.
func pairIDs(ms []mutant.Mutant, second mutant.Kind) string {
	a, b := 0, 0
	for _, m := range ms {
		if m.Kind == second {
			b = m.ID
		} else {
			a = m.ID
		}
	}
	return strconv.Itoa(a) + ", " + strconv.Itoa(b)
}

// identByte reports whether c can be part of a Go identifier or number.
func identByte(c byte) bool {
	return c == '_' || '0' <= c && c <= '9' || 'a' <= c && c <= 'z' || 'A' <= c && c <= 'Z' || c >= 0x80
}

// helperNames maps each operator to the runtime helper that switches it.
var helperNames = map[token.Token]string{
	token.LSS:            "_gomagiLss",
	token.LEQ:            "_gomagiLeq",
	token.GTR:            "_gomagiGtr",
	token.GEQ:            "_gomagiGeq",
	token.ADD:            "_gomagiAdd",
	token.SUB:            "_gomagiSub",
	token.MUL:            "_gomagiMul",
	token.QUO:            "_gomagiQuo",
	token.REM:            "_gomagiRem",
	token.AND:            "_gomagiAnd",
	token.OR:             "_gomagiOr",
	token.XOR:            "_gomagiXor",
	token.AND_NOT:        "_gomagiAndNot",
	token.SHL:            "_gomagiShl",
	token.SHR:            "_gomagiShr",
	token.LAND:           "_gomagiLand",
	token.LOR:            "_gomagiLor",
	token.ADD_ASSIGN:     "_gomagiAddAssign",
	token.SUB_ASSIGN:     "_gomagiSubAssign",
	token.MUL_ASSIGN:     "_gomagiMulAssign",
	token.QUO_ASSIGN:     "_gomagiQuoAssign",
	token.REM_ASSIGN:     "_gomagiRemAssign",
	token.AND_ASSIGN:     "_gomagiAndAssign",
	token.OR_ASSIGN:      "_gomagiOrAssign",
	token.XOR_ASSIGN:     "_gomagiXorAssign",
	token.AND_NOT_ASSIGN: "_gomagiAndNotAssign",
	token.SHL_ASSIGN:     "_gomagiShlAssign",
	token.SHR_ASSIGN:     "_gomagiShrAssign",
}
