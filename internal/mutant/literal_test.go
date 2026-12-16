package mutant

import (
	"slices"
	"strconv"
	"testing"
)

func TestFindLiteralMutants(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name  string
		src   string
		kinds []Kind
		want  []string
	}{
		{
			name:  "true and false swap",
			src:   "package p\n\nfunc f(n int) (bool, bool) {\n\treturn n > 0, false\n}\n\nvar ready = true\n",
			kinds: []Kind{InvertBooleans},
			want:  []string{"INVERT_BOOLEANS 4:16 false -> true", "INVERT_BOOLEANS 7:13 true -> false"},
		},
		{
			name:  "a number becomes one more and one less",
			src:   "package p\n\nfunc f(n int, x float64) (int, float64) {\n\treturn n + 15, x * 2.5\n}\n",
			kinds: []Kind{ChangeNumbers},
			want:  []string{"CHANGE_NUMBERS 4:13 15 -> 15 + 1", "CHANGE_NUMBERS 4:13 15 -> 15 - 1", "CHANGE_NUMBERS 4:21 2.5 -> 2.5 + 1", "CHANGE_NUMBERS 4:21 2.5 -> 2.5 - 1"},
		},
		{
			name:  "a zero only grows, a divisor 1 only grows, and a value its type cannot hold is left out",
			src:   "package p\n\nfunc f(s []int, n int, b uint8) (int, int, uint8) {\n\treturn s[0], n / 1, b & 255\n}\n",
			kinds: []Kind{ChangeNumbers},
			want:  []string{"CHANGE_NUMBERS 4:11 0 -> 0 + 1", "CHANGE_NUMBERS 4:19 1 -> 1 + 1", "CHANGE_NUMBERS 4:26 255 -> 255 - 1"},
		},
		{
			name:  "a constant declaration, an array length and a constant expression stay",
			src:   "package p\n\nconst limit = 10\n\nvar table [4]int\n\nfunc f(n int) int {\n\treturn n * (60 * 60)\n}\n",
			kinds: []Kind{ChangeNumbers, InvertBooleans},
		},
		{
			name:  "a true shadowed by a variable is no literal",
			src:   "package p\n\nfunc f() bool {\n\ttrue := 1 > 2\n\treturn true\n}\n",
			kinds: []Kind{InvertBooleans},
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

// TestFindChecksANumberWhoseChangeCanClash: a case or a key made equal to
// another, or an index made out of range, compiles in no separate build.
func TestFindChecksANumberWhoseChangeCanClash(t *testing.T) {
	t.Parallel()
	src := "package p\n\nfunc f(n int, a [2]int) (string, int, map[int]bool) {\n\tswitch n {\n\tcase 1:\n\t\treturn \"one\", a[1], nil\n\t}\n\treturn \"\", n + 3, map[int]bool{1: true, 2: false}\n}\n"
	got := map[string]bool{}
	for _, s := range findFiles(t, [][2]string{{"p.go", src}}, ChangeNumbers) {
		if s.Shape == ShapeNumber {
			got[s.Text+"@"+strconv.Itoa(s.Line)] = s.CheckEach
		}
	}
	want := map[string]bool{"1@5": true, "1@6": true, "3@8": false, "1@8": true, "2@8": true}
	for k, w := range want {
		if g, ok := got[k]; !ok || g != w {
			t.Errorf("%s: CheckEach = %t (found %t), want %t; all %v", k, g, ok, w, got)
		}
	}
}

func TestApplyLiteralMutants(t *testing.T) {
	t.Parallel()
	src := "package p\n\nfunc f(n int) (int, bool) {\n\treturn n + 15, true\n}\n"
	want := []string{
		"package p\n\nfunc f(n int) (int, bool) {\n\treturn n + (15 + 1), true\n}\n",
		"package p\n\nfunc f(n int) (int, bool) {\n\treturn n + (15 - 1), true\n}\n",
		"package p\n\nfunc f(n int) (int, bool) {\n\treturn n + 15, ((true) && false)\n}\n",
	}
	var got []string
	for _, s := range findFiles(t, [][2]string{{"p.go", src}}, ChangeNumbers, InvertBooleans) {
		for _, m := range s.Mutants {
			if m.Kind == ChangeNumbers || m.Kind == InvertBooleans {
				got = append(got, string(Apply([]byte(src), &s, m)))
			}
		}
	}
	if !slices.Equal(got, want) {
		t.Errorf("Apply:\n got %q\nwant %q", got, want)
	}
}
