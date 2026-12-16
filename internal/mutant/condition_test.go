package mutant

import (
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
	var got []string
	for _, s := range findFiles(t, [][2]string{{"p.go", src}}, RemoveOperands, ForceConditions, RemoveNot) {
		for _, m := range s.Mutants {
			if slices.Contains([]Kind{RemoveOperands, ForceConditions, RemoveNot}, m.Kind) {
				got = append(got, string(Apply([]byte(src), &s, m)))
			}
		}
	}
	if !slices.Equal(got, want) {
		t.Errorf("Apply:\n got %q\nwant %q", got, want)
	}
}
