// Package schemata rewrites a package so that one compiled test binary holds
// every mutant at once. Each site becomes a call to a small helper that runs
// the original operator unless the GOMAGI_ACTIVE environment variable names
// one of its mutants. Rewriting splices text into the original source rather
// than printing a new syntax tree, so every line keeps its number and a
// compiler error points at the site that caused it.
package schemata

import (
	"bytes"
	"go/token"
	"path/filepath"
	"slices"
	"sort"
	"strconv"

	"github.com/nao1215/gomagi/internal/mutant"
)

// Rewrite returns the rewritten content of every file that has a switchable
// site, keyed by its path. Sites marked Fallback are left as they are, and
// so are sites whose every mutant is NotViable: their switched call would
// not compile either.
func Rewrite(sources map[string][]byte, sites []mutant.Site) map[string][]byte {
	byFile := map[string][]edit{}
	for i := range sites {
		s := &sites[i]
		if s.Fallback || !slices.ContainsFunc(s.Mutants, func(m mutant.Mutant) bool { return !m.NotViable }) {
			continue
		}
		byFile[s.File] = append(byFile[s.File], edits(s)...)
	}
	out := make(map[string][]byte, len(byFile))
	for file, es := range byFile {
		out[file] = apply(sources[file], es)
	}
	return out
}

// RuntimePath returns where the helper file goes for a package in dir.
func RuntimePath(dir string) string {
	return filepath.Join(dir, RuntimeFile)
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

func edits(s *mutant.Site) []edit {
	span := s.End - s.Start
	ins := func(offset int, c class, text string) edit {
		return edit{offset: offset, class: c, span: span, text: text}
	}
	op := edit{offset: s.OpOffset, class: replace, span: span, cut: len(s.Op.String())}
	ids := idList(s.Mutants)
	switch s.Shape {
	case mutant.ShapeOrdered:
		op.text = ","
		return []edit{ins(s.Start, prefix, helper(helperNames[s.Op], s.TypeArg)+"("+orderedIDs(s.Mutants)+", "), op, ins(s.End, closer, ")")}
	case mutant.ShapeArithmetic, mutant.ShapeBitwise:
		op.text = ","
		return []edit{ins(s.Start, prefix, helper(helperNames[s.Op], s.TypeArg)+"("+ids+", "), op, ins(s.End, closer, ")")}
	case mutant.ShapeLogical:
		// The parenthesis keeps a right side that starts on the next line
		// the value of the return: a line that ends in return ends the
		// statement.
		op.text = ", func() bool { return ("
		return []edit{ins(s.Start, prefix, helperNames[s.Op]+"("+ids+", "), op, ins(s.End, closer, ") })")}
	case mutant.ShapeBranch:
		other := "continue"
		if s.Op == token.CONTINUE {
			other = "break"
		}
		op.text = "if _gomagiOn(" + ids + ") { " + other + " } else { " + s.Op.String() + " }"
		return []edit{op}
	case mutant.ShapeAssign:
		op.text = "),"
		switch {
		case s.Concat:
			return []edit{ins(s.Start, prefix, "_gomagiStrAddAssign("+ids+", &("), op, ins(s.End, closer, ")")}
		case s.Op == token.REM_ASSIGN:
			// %= has only the removal mutant.
			return []edit{ins(s.Start, prefix, helperNames[s.Op]+"("+ids+", &("), op, ins(s.End, closer, ")")}
		}
		return []edit{ins(s.Start, prefix, helperNames[s.Op]+"("+assignIDs(s.Mutants)+", &("), op, ins(s.End, closer, ")")}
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
	}
	return nil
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
		if out := b.Bytes(); len(out) > 0 && len(e.text) > 0 && identByte(out[len(out)-1]) && identByte(e.text[0]) {
			b.WriteByte(' ')
		}
		b.WriteString(e.text)
		pos = e.offset + e.cut
	}
	b.Write(src[pos:])
	return b.Bytes()
}

// orderedIDs lists the boundary and the negation mutant of an ordered
// comparison, with 0, which never runs, for one a shard left out.
func orderedIDs(ms []mutant.Mutant) string {
	boundary, negation := 0, 0
	for _, m := range ms {
		if m.Kind == mutant.ConditionalsBoundary {
			boundary = m.ID
		} else {
			negation = m.ID
		}
	}
	return strconv.Itoa(boundary) + ", " + strconv.Itoa(negation)
}

// identByte reports whether c can be part of a Go identifier or number.
func identByte(c byte) bool {
	return c == '_' || '0' <= c && c <= '9' || 'a' <= c && c <= 'z' || 'A' <= c && c <= 'Z' || c >= 0x80
}

// assignIDs lists the inverted and the removal mutant of an assignment, with
// 0, which never runs, for a missing one.
func assignIDs(ms []mutant.Mutant) string {
	inv, rem := 0, 0
	for _, m := range ms {
		if m.Kind == mutant.RemoveSelfAssignments {
			rem = m.ID
		} else {
			inv = m.ID
		}
	}
	return strconv.Itoa(inv) + ", " + strconv.Itoa(rem)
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
