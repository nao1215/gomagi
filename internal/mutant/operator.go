package mutant

import (
	"go/ast"
	"go/token"
	"go/types"
	"slices"
)

// The operators each family's helper switches between, in the order the
// helpers number them.
var (
	ArithmeticOps = []token.Token{token.ADD, token.SUB, token.MUL, token.QUO, token.REM}
	CompareOps    = []token.Token{token.LSS, token.LEQ, token.GTR, token.GEQ, token.EQL, token.NEQ}
	BitwiseOps    = []token.Token{token.AND, token.OR, token.XOR, token.AND_NOT}
)

// WideKinds lists the kinds that replace an operator with every other one
// of its family, beyond the replacement the default kinds make.
var WideKinds = []Kind{ReplaceArithmetic, ReplaceComparisons, ReplaceBitwise}

// Wide reports whether s holds a mutant of one of the WideKinds.
func (s *Site) Wide() bool {
	return slices.ContainsFunc(s.Mutants, func(m Mutant) bool { return slices.Contains(WideKinds, m.Kind) })
}

// widen adds to s a mutant of kind k for each operator of ops that s does
// not make yet, with to giving the token a mutant writes for an operator:
// the operator itself, or its assignment form.
func widen(s *Site, k Kind, from token.Token, ops []token.Token, to func(token.Token) token.Token) {
	for _, op := range ops {
		t := to(op)
		if t == from || slices.ContainsFunc(s.Mutants, func(m Mutant) bool { return m.To == t }) {
			continue
		}
		s.Mutants = append(s.Mutants, Mutant{Kind: k, From: from, To: t})
	}
}

func same(t token.Token) token.Token { return t }

// assignOf is the assignment form of op, such as += for +.
func assignOf(op token.Token) token.Token {
	return map[token.Token]token.Token{
		token.ADD: token.ADD_ASSIGN, token.SUB: token.SUB_ASSIGN, token.MUL: token.MUL_ASSIGN, token.QUO: token.QUO_ASSIGN, token.REM: token.REM_ASSIGN,
		token.AND: token.AND_ASSIGN, token.OR: token.OR_ASSIGN, token.XOR: token.XOR_ASSIGN, token.AND_NOT: token.AND_NOT_ASSIGN,
	}[op]
}

// OperatorOf is the operator of the assignment tok, such as + for +=, or
// tok itself when it is no assignment.
func OperatorOf(tok token.Token) token.Token {
	for _, op := range slices.Concat(ArithmeticOps, BitwiseOps) {
		if assignOf(op) == tok {
			return op
		}
	}
	return tok
}

// arithmeticFamily is the arithmetic operators a value of type t allows:
// all of them for an integer, all but % otherwise.
func arithmeticFamily(t types.Type) []token.Token {
	if integer(t) {
		return ArithmeticOps
	}
	return ArithmeticOps[:4]
}

// ordered reports whether values of type t, a basic type, compare with <.
func ordered(t types.Type) bool {
	b, ok := types.Unalias(t).Underlying().(*types.Basic)
	return ok && b.Info()&types.IsOrdered != 0 && b.Kind() != types.UntypedNil
}

// wideAssign adds to ms a mutant of kind k for the assignment form of each
// operator of ops that ms does not make yet.
func wideAssign(ms []Mutant, k Kind, tok token.Token, ops []token.Token) []Mutant {
	s := Site{Mutants: ms}
	widen(&s, k, tok, ops, assignOf)
	return s.Mutants
}

// widenBinary adds to s, the site of the binary expression n, the mutants
// of the WideKinds f makes for its operator.
func (f *finder) widenBinary(s *Site, n *ast.BinaryExpr) {
	switch {
	case slices.Contains(ArithmeticOps, n.Op) && s.Shape == ShapeArithmetic && slices.Contains(f.optional, ReplaceArithmetic):
		widen(s, ReplaceArithmetic, n.Op, arithmeticFamily(f.info.TypeOf(n)), same)
	case slices.Contains(CompareOps, n.Op) && s.Shape == ShapeOrdered && slices.Contains(f.optional, ReplaceComparisons):
		widen(s, ReplaceComparisons, n.Op, CompareOps, same)
	case slices.Contains(BitwiseOps, n.Op) && slices.Contains(f.optional, ReplaceBitwise):
		widen(s, ReplaceBitwise, n.Op, BitwiseOps, same)
	}
}

// widenAssign adds to ms, the mutants of an assignment with the operator
// tok to a value of type t, those of the WideKinds f makes.
func (f *finder) widenAssign(ms []Mutant, tok token.Token, t types.Type) []Mutant {
	op := OperatorOf(tok)
	switch {
	case stringType(t):
	case slices.Contains(ArithmeticOps, op) && slices.Contains(f.optional, ReplaceArithmetic):
		return wideAssign(ms, ReplaceArithmetic, tok, arithmeticFamily(t))
	case slices.Contains(BitwiseOps, op) && slices.Contains(f.optional, ReplaceBitwise):
		return wideAssign(ms, ReplaceBitwise, tok, BitwiseOps)
	}
	return ms
}

// orderedEquality reports whether f replaces the comparisons of n, an ==
// or a != between values that < compares, with the other comparisons.
func (f *finder) orderedEquality(n *ast.BinaryExpr) bool {
	return slices.Contains(f.optional, ReplaceComparisons) && ordered(f.info.TypeOf(n.X)) && ordered(f.info.TypeOf(n.Y))
}
