package mutant

import (
	"fmt"
	"go/token"
	"slices"
	"testing"
)

func TestFindConditionMutants(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name  string
		src   string
		kinds []Kind
		want  []string
	}{
		{
			name:  "the condition of an if and a case of a switch without a tag becomes true and false, and of a for false",
			src:   "package p\n\nfunc f(n int, ok bool) int {\n\tif ok {\n\t\tn++\n\t}\n\tfor n > 9 {\n\t\tn--\n\t}\n\tswitch {\n\tcase n < 0, ok:\n\t\treturn 0\n\t}\n\treturn n\n}\n",
			kinds: []Kind{ForceConditions},
			want: []string{
				"FORCE_CONDITIONS 4:5 ok -> true",
				"FORCE_CONDITIONS 4:5 ok -> false",
				// A loop whose condition is true would not end.
				"FORCE_CONDITIONS 7:6 n > 9 -> false",
				"FORCE_CONDITIONS 11:7 n < 0 -> true",
				"FORCE_CONDITIONS 11:7 n < 0 -> false",
				"FORCE_CONDITIONS 11:14 ok -> true",
				"FORCE_CONDITIONS 11:14 ok -> false",
			},
		},
		{
			name:  "a constant condition becomes only what it is not, and a case of a switch with a tag is no condition",
			src:   "package p\n\nconst debug = false\n\nfunc f(n int) int {\n\tif debug {\n\t\tn++\n\t}\n\tswitch n {\n\tcase 1:\n\t\treturn 0\n\t}\n\treturn n\n}\n",
			kinds: []Kind{ForceConditions},
			want:  []string{"FORCE_CONDITIONS 6:5 debug -> true"},
		},
		{
			name:  "each operand of && and || is dropped, so the other decides",
			src:   "package p\n\nfunc f(a, b, c bool) bool {\n\treturn a && b || c\n}\n",
			kinds: []Kind{RemoveOperands},
			want: []string{
				"REMOVE_OPERANDS 4:9 a && b || c -> c",
				"REMOVE_OPERANDS 4:9 a && b -> b",
				"REMOVE_OPERANDS 4:14 a && b -> a",
				"REMOVE_OPERANDS 4:19 a && b || c -> a && b",
			},
		},
		{
			name:  "the ! of a negation is dropped",
			src:   "package p\n\nfunc f(ok bool, m map[int]bool) bool {\n\treturn !ok || !m[1]\n}\n",
			kinds: []Kind{RemoveNot},
			want:  []string{"REMOVE_NOT 4:9 !ok -> ok", "REMOVE_NOT 4:16 !m[1] -> m[1]"},
		},
		{
			// The comparisons are of floats, which CONDITIONALS_NEGATION does not
			// negate into the same program.
			name:  "the condition of an if, a for and a case of a switch without a tag becomes its negation, unless it is a constant",
			src:   "package p\n\nconst debug = false\n\nfunc f(n float64, ok bool) float64 {\n\tif ok {\n\t\tn++\n\t}\n\tfor n > 9 {\n\t\tn--\n\t}\n\tswitch {\n\tcase n < 0:\n\t\treturn 0\n\t}\n\tif debug {\n\t\tn++\n\t}\n\treturn n\n}\n",
			kinds: []Kind{NegateConditions},
			want: []string{
				"NEGATE_CONDITIONS 6:5 ok -> !(ok)",
				"NEGATE_CONDITIONS 9:6 n > 9 -> !(n > 9)",
				"NEGATE_CONDITIONS 13:7 n < 0 -> !(n < 0)",
			},
		},
		{
			name:  "a returned boolean becomes true, unless it is true already or one of several results",
			src:   "package p\n\nfunc f(n int) bool {\n\treturn n > 0\n}\n\nfunc g() bool {\n\treturn true\n}\n\nfunc h(ok bool) (bool, error) {\n\treturn ok, nil\n}\n\nfunc i() int {\n\treturn 1\n}\n",
			kinds: []Kind{TrueReturns},
			want:  []string{"TRUE_RETURNS 4:9 n > 0 -> true"},
		},
		{
			name:  "a boolean returned as any stays, as does a case of a switch without a tag that compares a value of another type with true",
			src:   "package p\n\nfunc f(ok bool) any {\n\treturn ok\n}\n\nfunc g(x any) int {\n\tswitch {\n\tcase x:\n\t\treturn 1\n\t}\n\treturn 0\n}\n",
			kinds: []Kind{TrueReturns, NegateConditions},
			want:  nil,
		},
		{
			name:  "none is made unless asked",
			src:   "package p\n\nfunc f(a, b bool) bool {\n\tif !a && b {\n\t\treturn true\n\t}\n\treturn false\n}\n",
			kinds: []Kind{RemoveBlocks},
			want:  []string{"REMOVE_BLOCKS 5:3 if !a && b { … } -> if !a && b {}"},
		},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			if got := optionalMutants(t, c.src, c.kinds...); !slices.Equal(got, c.want) {
				t.Errorf("got %q, want %q", got, c.want)
			}
		})
	}
}

// TestFindCompilesAConditionOfItsOwnTypeAlone: the helpers take and return
// bool, which a boolean type of its own does not match, and a constant
// declaration takes no call.
func TestFindCompilesAConditionOfItsOwnTypeAlone(t *testing.T) {
	t.Parallel()
	src := "package p\n\ntype flag bool\n\nconst both = true && false\n\nfunc f(a, b flag) flag {\n\tif a {\n\t\treturn !b\n\t}\n\treturn a || b\n}\n"
	sites := findFiles(t, [][2]string{{"p.go", src}}, RemoveOperands, ForceConditions, RemoveNot)
	var fallback []string
	for _, s := range sites {
		if s.Shape != ShapeForce && s.Shape != ShapeNot {
			continue
		}
		if !s.Fallback {
			t.Errorf("%d:%d %s is switched, want it compiled alone", s.Line, s.Column, s.Text)
		}
		if s.Constant {
			fallback = append(fallback, s.Text)
		}
	}
	if want := []string{"true && false", "true && false"}; !slices.Equal(fallback, want) {
		t.Errorf("constant sites %q, want %q", fallback, want)
	}
}

func TestApplyConditionMutants(t *testing.T) {
	t.Parallel()
	src := "package p\n\nfunc f(a, b bool) bool {\n\tif v := a; !v && b {\n\t\treturn true\n\t}\n\treturn false\n}\n"
	want := []string{
		// The condition still runs and v stays used.
		"package p\n\nfunc f(a, b bool) bool {\n\tif v := a; ((!v && b) || (0 == 0)) {\n\t\treturn true\n\t}\n\treturn false\n}\n",
		"package p\n\nfunc f(a, b bool) bool {\n\tif v := a; ((!v && b) && (0 != 0)) {\n\t\treturn true\n\t}\n\treturn false\n}\n",
		"package p\n\nfunc f(a, b bool) bool {\n\tif v := a;  v && b {\n\t\treturn true\n\t}\n\treturn false\n}\n",
		"package p\n\nfunc f(a, b bool) bool {\n\tif v := a; ((!v) || (0 == 0)) && b {\n\t\treturn true\n\t}\n\treturn false\n}\n",
		"package p\n\nfunc f(a, b bool) bool {\n\tif v := a; !v && ((b) || (0 == 0)) {\n\t\treturn true\n\t}\n\treturn false\n}\n",
	}
	checkApplied(t, src, want, RemoveOperands, ForceConditions, RemoveNot)
}

// TestApplyNegatedAndTrueMutants: a negated condition and a forced return
// still run what they replace, once. n is a float, so the negation is not
// the one CONDITIONALS_NEGATION makes.
func TestApplyNegatedAndTrueMutants(t *testing.T) {
	t.Parallel()
	src := "package p\n\nfunc f(n float64) bool {\n\tif n > 0 {\n\t\treturn n == 1\n\t}\n\treturn false\n}\n"
	want := []string{
		"package p\n\nfunc f(n float64) bool {\n\tif (!(n > 0)) {\n\t\treturn n == 1\n\t}\n\treturn false\n}\n",
		"package p\n\nfunc f(n float64) bool {\n\tif n > 0 {\n\t\treturn ((n == 1) || (0 == 0))\n\t}\n\treturn false\n}\n",
		"package p\n\nfunc f(n float64) bool {\n\tif n > 0 {\n\t\treturn n == 1\n\t}\n\treturn ((false) || (0 == 0))\n}\n",
	}
	checkApplied(t, src, want, NegateConditions, TrueReturns)
}

// TestFindNoNegatedConditionThatConditionalsNegationMakes: !(err == nil)
// is the program CONDITIONALS_NEGATION makes of err == nil, and the same
// holds for an ordered comparison of integers. NEGATE_CONDITIONS leaves
// such a condition to it, unless a run leaves CONDITIONALS_NEGATION out. A
// comparison of floats keeps both: !(a < b) holds for NaN, a >= b does not.
// So does a comparison whose operator is on another line than its start:
// --diff can keep one of the two sites and drop the other.
func TestFindNoNegatedConditionThatConditionalsNegationMakes(t *testing.T) {
	t.Parallel()
	src := `package p

func f(err error, n int, x float64, ok bool) int {
	if err == nil {
		return 1
	}
	if n < 3 {
		return 2
	}
	if x < 0.5 {
		return 3
	}
	if ok && n > 1 {
		return 4
	}
	if n+
		1 == 7 {
		return 5
	}
	return 0
}
`
	negated := func(want Wanted) []string {
		var got []string
		for _, s := range findWanted(t, [][2]string{{"p.go", src}}, want) {
			for _, m := range s.Mutants {
				if m.Kind == NegateConditions {
					got = append(got, fmt.Sprintf("%d:%d %s", s.Line, s.Column, s.Text))
				}
			}
		}
		return got
	}
	if got, want := negated(Wanted{Optional: []Kind{NegateConditions}}), []string{"10:5 x < 0.5", "13:5 ok && n > 1", "16:5 n+ 1 == 7"}; !slices.Equal(got, want) {
		t.Errorf("got %q, want %q", got, want)
	}
	all := []string{"4:5 err == nil", "7:5 n < 3", "10:5 x < 0.5", "13:5 ok && n > 1", "16:5 n+ 1 == 7"}
	if got := negated(Wanted{Optional: []Kind{NegateConditions}, Disabled: []Kind{ConditionalsNegation}}); !slices.Equal(got, all) {
		t.Errorf("without CONDITIONALS_NEGATION got %q, want %q", got, all)
	}
}

// TestFindNegatesANegatedConditionOnce: !(!ready) is the ready that
// REMOVE_NOT makes of !ready, so NEGATE_CONDITIONS leaves the condition to
// it, unless the run makes no REMOVE_NOT mutant.
func TestFindNegatesANegatedConditionOnce(t *testing.T) {
	t.Parallel()
	src := "package p\n\nfunc f(ready bool) int {\n\tif !ready {\n\t\treturn 1\n\t}\n\treturn 0\n}\n"
	count := func(want Wanted) (negated, dropped int) {
		for _, s := range findWanted(t, [][2]string{{"p.go", src}}, want) {
			for _, m := range s.Mutants {
				if m.Kind == NegateConditions {
					negated++
				}
				if m.Kind == RemoveNot {
					dropped++
				}
			}
		}
		return negated, dropped
	}
	if n, d := count(Wanted{Optional: []Kind{NegateConditions, RemoveNot}}); n != 0 || d != 1 {
		t.Errorf("with both kinds: %d negated and %d dropped, want 0 and 1", n, d)
	}
	if n, _ := count(Wanted{Optional: []Kind{NegateConditions}}); n != 1 {
		t.Errorf("with negate-conditions alone: %d negated, want 1", n)
	}
	if n, _ := count(Wanted{Optional: []Kind{NegateConditions, RemoveNot}, Disabled: []Kind{RemoveNot}}); n != 1 {
		t.Errorf("with remove-not left out: %d negated, want 1", n)
	}
}

// TestFindChecksADivisionByAConstantZero: x / 0 does not compile, so x * 0
// has no mutant to it, and the mutants left of x *= 0 are type checked one
// by one.
func TestFindChecksADivisionByAConstantZero(t *testing.T) {
	t.Parallel()
	src := "package p\n\nfunc f(x, y int) int {\n\tx *= 0\n\treturn x*0 + x*y\n}\n"
	checked := map[string]bool{}
	for _, s := range find(t, src) {
		if s.Op == token.MUL || s.Op == token.MUL_ASSIGN {
			checked[fmt.Sprint(s.Op, s.Column)] = s.CheckEach
		}
	}
	n := 0
	for _, c := range checked {
		if c {
			n++
		}
	}
	if len(checked) != 2 || n != 1 {
		t.Errorf("%d of %d multiplications are checked, want 1 of 2: %v", n, len(checked), checked)
	}
}

// TestFindSendsANestedConstantThatLeavesItsTypeToASeparateBuild: the
// compiler computes (200 - 100) / 2 exactly, so with + its uint8 is 150.
// A helper would add in uint8 and wrap at 300.
func TestFindSendsANestedConstantThatLeavesItsTypeToASeparateBuild(t *testing.T) {
	t.Parallel()
	// On line 7 the 60 of the + fits and its product with 5, 300, does
	// not: the helper's result is multiplied at run time, in uint8.
	src := "package p\n\nfunc f() uint8 { return (200 - 100) / 2 }\n\nfunc g() uint8 { return (20 - 10) / 2 }\n\nfunc h() uint8 { return ((50 - 10) * 5) / 5 }\n\nfunc i() uint8 { return ((30 - 10) * 5) / 5 }\n"
	wantFallback(t, src, token.SUB, map[int]bool{3: true, 5: false, 7: true, 9: false})
	// The type check still sees each mutant of a site sent away: one whose
	// whole expression leaves the type does not compile.
	for _, s := range find(t, src) {
		if s.Op == token.SUB && s.Fallback && !s.CheckEach {
			t.Errorf("the - on line %d is not checked mutant by mutant", s.Line)
		}
	}
}

// TestFindFollowsAConstantMutantThroughOtherOperators: a minus sign that
// goes is followed as an operator that changes is, on line 3, where the 150
// on the way leaves int8. A divisor written as a float divides exactly in
// the source and as an integer in the helper's type, on line 7. And the
// complement of an unsigned value stays in its type, on line 9.
func TestFindFollowsAConstantMutantThroughOtherOperators(t *testing.T) {
	t.Parallel()
	src := "package p\n\nfunc f() int8 { return ((10 + -5) * 10) / 10 }\n\nfunc g() int8 { return ((10 + -1) * 10) / 10 }\n\nfunc h() uint8 { return ((5 - 1) / 4.0) * 4 }\n\nfunc i() uint8 { return ^(uint8(4) - uint8(1)) }\n"
	wantFallback(t, src, token.SUB, map[int]bool{3: true, 5: false, 7: true, 9: false})
}

// TestFindChecksTheSignOfALeastValue: -128 is an int8 and +128 is none, so
// the mutant of the minus sign does not compile. The type check must see
// it, or an uncovered one is reported as not covered.
func TestFindChecksTheSignOfALeastValue(t *testing.T) {
	t.Parallel()
	src := "package p\n\nfunc f(n int) int8 {\n\tif n < 0 {\n\t\treturn -128\n\t}\n\treturn 0\n}\n"
	for _, s := range find(t, src) {
		if s.Shape == ShapeNegation && !s.CheckEach {
			t.Errorf("the minus sign on line %d is not checked mutant by mutant", s.Line)
		}
	}
}
