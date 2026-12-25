package mutant

import (
	"slices"
	"strings"
	"testing"
)

// lineMutants returns, by line, the operators that the mutants of src turn
// the operator of that line into, with every kind of kinds made.
func lineMutants(t *testing.T, src string, kinds ...Kind) map[int][]string {
	t.Helper()
	got := map[int][]string{}
	for _, s := range findFiles(t, [][2]string{{"p.go", src}}, kinds...) {
		for _, m := range s.Mutants {
			_, to := s.Change(m)
			got[s.Line] = append(got[s.Line], to)
		}
	}
	for _, tos := range got {
		slices.Sort(tos)
	}
	return got
}

// TestFindLeavesOutComparisonsThatAreTheSameProgram: a length and an
// unsigned number are never below zero, so against zero == is <= and != is
// >. A mutant from one to the other is the program it came from, and no
// test can kill it.
func TestFindLeavesOutComparisonsThatAreTheSameProgram(t *testing.T) {
	t.Parallel()
	src := `package p

func f(s []int, u uint8, n int, m map[int]int) []bool {
	return []bool{
		len(s) == 0,
		len(s) != 0,
		len(s) > 0,
		len(s) <= 0,
		0 == cap(s),
		0 != len(m),
		0 < len(s),
		u == 0,
		u > 0,
		n == 0,
		n > 0,
		len(s) == 1,
	}
}
`
	want := map[int]string{
		5:  "!= < > >=",
		6:  "< <= == >=",
		7:  "< <= == >=",
		8:  "!= < > >=",
		9:  "!= < <= >",
		10: "<= == > >=",
		11: "<= == > >=",
		12: "!= < > >=",
		13: "< <= == >=",
		14: "!= < <= > >=",
		15: "!= < <= == >=",
		16: "!= < <= > >=",
	}
	got := lineMutants(t, src, ReplaceComparisons)
	for line, w := range want {
		if g := strings.Join(got[line], " "); g != w {
			t.Errorf("line %d: mutants to %q, want %q", line, g, w)
		}
	}
}

// TestFindLeavesOutArithmeticThatIsTheSameProgram: x - 0 is x + 0 and
// x / 1 is x * 1 for an integer; for a float only the second holds, as
// -0.0 + 0 is 0 and -0.0 - 0 is -0.0.
func TestFindLeavesOutArithmeticThatIsTheSameProgram(t *testing.T) {
	t.Parallel()
	src := `package p

const none = 0

func f(x, y int, z float64) (int, float64) {
	a := x + 0
	a = a - none
	a = a * 1
	a = a / 1
	a = a + y
	a = a * 2
	a += 0
	a *= 1
	a += y
	w := z + 0
	w = w * 1
	return a, w
}
`
	want := map[int]string{6: "", 7: "", 8: "", 9: "", 10: "-", 11: "/", 12: "=", 13: "=", 14: "-= =", 15: "-", 16: ""}
	got := lineMutants(t, src)
	for line, w := range want {
		if g := strings.Join(got[line], " "); g != w {
			t.Errorf("line %d: mutants to %q, want %q", line, g, w)
		}
	}
	// A complex zero keeps its sign through * 1 and loses it through / 1.
	complexes := lineMutants(t, "package p\n\nfunc f[T ~complex64 | ~float64](z complex128, v T) (complex128, T) {\n\tz = z * 1\n\tv = v / 1\n\treturn z, v\n}\n")
	for line, w := range map[int]string{4: "/", 5: "*"} {
		if g := strings.Join(complexes[line], " "); g != w {
			t.Errorf("complex line %d: mutants to %q, want %q", line, g, w)
		}
	}
	wide := lineMutants(t, src, ReplaceArithmetic)
	if g := strings.Join(wide[6], " "); g != "% * /" {
		t.Errorf("x + 0 with replace-arithmetic: mutants to %q, want %q", g, "% * /")
	}
}

// TestFindLeavesOutTheZeroReturnOfAZeroVariable: var zero T that nothing
// writes is the zero value, so return zero, false returns the zero values
// already.
func TestFindLeavesOutTheZeroReturnOfAZeroVariable(t *testing.T) {
	t.Parallel()
	cases := map[string]int{
		"func f[T any](ok bool) (T, bool) {\n\tvar zero T\n\treturn zero, false\n}\n":                                0,
		"func f() (int, error) {\n\tvar n int\n\tvar err error\n\treturn n, err\n}\n":                                0,
		"func f[T any](v T) (T, bool) {\n\tvar zero T\n\tzero = v\n\treturn zero, false\n}\n":                        1,
		"func f(v int) (int, bool) {\n\tvar zero int\n\tzero++\n\treturn zero, false\n}\n":                           1,
		"func g(*int) {}\n\nfunc f() (int, bool) {\n\tvar zero int\n\tg(&zero)\n\treturn zero, false\n}\n":           1,
		"func f() ([2]int, bool) {\n\tvar zero [2]int\n\tzero[0] = 1\n\treturn zero, false\n}\n":                     1,
		"func f() (int, bool) {\n\tvar zero int\n\tfunc() { zero = 2 }()\n\treturn zero, false\n}\n":                 1,
		"func f() (int, bool) {\n\tvar zero = 3\n\treturn zero, false\n}\n":                                          1,
		"func f(xs []int) (int, bool) {\n\tvar last int\n\tfor _, last = range xs {\n\t}\n\treturn last, false\n}\n": 1,
		"func f() (any, bool) {\n\tvar zero int\n\treturn zero, false\n}\n":                                          1,
		// A slice of an array writes through to it.
		"func f(src []byte) ([1]byte, bool) {\n\tvar zero [1]byte\n\tcopy(zero[:], src)\n\treturn zero, false\n}\n":                            1,
		"func f(src []byte) (struct{ b [1]byte }, bool) {\n\tvar zero struct{ b [1]byte }\n\tcopy(zero.b[0:], src)\n\treturn zero, false\n}\n": 1,
	}
	for body, want := range cases {
		got := optionalMutants(t, "package p\n\n"+body, ZeroReturns)
		if len(got) != want {
			t.Errorf("%d zero-returns mutants, want %d, in:\n%s%v", len(got), want, body, got)
		}
	}
}
