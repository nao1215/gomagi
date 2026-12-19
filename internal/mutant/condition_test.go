package mutant

import (
	"fmt"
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
		"package p\n\nfunc f(a, b bool) bool {\n\tif v := a; ((!v && b) || true) {\n\t\treturn true\n\t}\n\treturn false\n}\n",
		"package p\n\nfunc f(a, b bool) bool {\n\tif v := a; ((!v && b) && false) {\n\t\treturn true\n\t}\n\treturn false\n}\n",
		"package p\n\nfunc f(a, b bool) bool {\n\tif v := a;  v && b {\n\t\treturn true\n\t}\n\treturn false\n}\n",
		"package p\n\nfunc f(a, b bool) bool {\n\tif v := a; ((!v) || true) && b {\n\t\treturn true\n\t}\n\treturn false\n}\n",
		"package p\n\nfunc f(a, b bool) bool {\n\tif v := a; !v && ((b) || true) {\n\t\treturn true\n\t}\n\treturn false\n}\n",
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
		"package p\n\nfunc f(n float64) bool {\n\tif n > 0 {\n\t\treturn ((n == 1) || true)\n\t}\n\treturn false\n}\n",
		"package p\n\nfunc f(n float64) bool {\n\tif n > 0 {\n\t\treturn n == 1\n\t}\n\treturn ((false) || true)\n}\n",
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
