package mutant

import (
	"maps"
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
	// Two mutants of one line that are the same program as each other
	// are one mutant: of != and > for len(s) == 0, != stays.
	want := map[int]string{
		5:  "!= < >=",
		6:  "< == >=",
		7:  "< <= >=",
		8:  "< > >=",
		9:  "!= <= >",
		10: "<= == >",
		11: "<= > >=",
		12: "!= < >=",
		13: "< <= >=",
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

// TestFindLeavesOutComparisonsWithTheEmptyString: no string sorts before
// the empty one, so against it == is <= and != is >, as with a length
// against zero.
func TestFindLeavesOutComparisonsWithTheEmptyString(t *testing.T) {
	t.Parallel()
	src := `package p

type name string

const none = ""

func f[T ~string](s string, n name, v T, b []byte) []bool {
	return []bool{
		s == "",
		s != "",
		"" == s,
		"" != s,
		n == none,
		v != "",
		s > "",
		s == "-",
		string(b) == "",
		none == "",
	}
}
`
	want := map[int]string{
		9:  "!= < >=",
		10: "< == >=",
		11: "!= <= >",
		12: "<= == >",
		13: "!= < >=",
		// A type parameter gets == and != only.
		14: "==",
		15: "< <= >=",
		16: "!= < <= > >=",
		17: "!= < >=",
		// Two constants: the compiler folds the comparison, and whether a
		// mutant of it compiles is not for this rule to say.
		18: "!= < <= > >=",
	}
	got := lineMutants(t, src, ReplaceComparisons)
	for line, w := range want {
		if g := strings.Join(got[line], " "); g != w {
			t.Errorf("line %d: mutants to %q, want %q", line, g, w)
		}
	}
}

// TestFindKeepsTheComparisonOfAKindTheRunMakes: of two mutants that are the
// same program, the one of a kind the run leaves out is not the one to
// keep, as the caller drops it.
func TestFindKeepsTheComparisonOfAKindTheRunMakes(t *testing.T) {
	t.Parallel()
	src := `package p

func f(s []int) bool {
	return len(s) == 0
}
`
	kinds := map[string]Kind{}
	for _, s := range findWanted(t, [][2]string{{"p.go", src}}, Wanted{Optional: []Kind{ReplaceComparisons}, Disabled: []Kind{ConditionalsNegation}}) {
		for _, m := range s.Mutants {
			_, to := s.Change(m)
			kinds[to] = m.Kind
		}
	}
	want := map[string]Kind{"!=": ConditionalsNegation, ">": ReplaceComparisons, "<": ReplaceComparisons, ">=": ReplaceComparisons}
	if !maps.Equal(kinds, want) {
		t.Errorf("got %v, want %v", kinds, want)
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
	// x / 0 and x % 0 do not compile.
	if g := strings.Join(wide[6], " "); g != "*" {
		t.Errorf("x + 0 with replace-arithmetic: mutants to %q, want %q", g, "*")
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
		"func f(src []byte) ([1]byte, bool) {\n\tvar zero [1]byte\n\tcopy(zero[:], src)\n\treturn zero, false\n}\n": 1,
		// So does a slice of a type parameter, which may be an array.
		"func f[T ~[4]byte](src []byte) (T, bool) {\n\tvar zero T\n\tcopy(zero[:], src)\n\treturn zero, false\n}\n":                            1,
		"func f(src []byte) (struct{ b [1]byte }, bool) {\n\tvar zero struct{ b [1]byte }\n\tcopy(zero.b[0:], src)\n\treturn zero, false\n}\n": 1,
	}
	for body, want := range cases {
		got := optionalMutants(t, "package p\n\n"+body, ZeroReturns)
		if len(got) != want {
			t.Errorf("%d zero-returns mutants, want %d, in:\n%s%v", len(got), want, body, got)
		}
	}
}

// TestFindLeavesOutLoopControlAtTheEndOfALoopBody: a break in a switch or
// select leaves that statement, and when nothing follows it in the loop
// body the next iteration starts, as after a continue. Swapping the two
// there gives the same program.
func TestFindLeavesOutLoopControlAtTheEndOfALoopBody(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name string
		body string
		want int
	}{
		{"a break and a continue in the last switch", "for _, x := range xs {\n\t\tswitch {\n\t\tcase x > 0:\n\t\t\tn++\n\t\t\tbreak\n\t\tcase x < 0:\n\t\t\tcontinue\n\t\t}\n\t}", 0},
		{"a break under an if in a case", "for _, x := range xs {\n\t\tswitch {\n\t\tcase x > 0:\n\t\t\tif x == 3 {\n\t\t\t\tbreak\n\t\t\t}\n\t\t\tn++\n\t\t}\n\t}", 0},
		{"a statement after the switch", "for _, x := range xs {\n\t\tswitch {\n\t\tcase x > 0:\n\t\t\tcontinue\n\t\t}\n\t\tn++\n\t}", 1},
		{"the last select", "for range xs {\n\t\tselect {\n\t\tcase v := <-ch:\n\t\t\tn += v\n\t\t\tbreak\n\t\tdefault:\n\t\t\tcontinue\n\t\t}\n\t}", 0},
		{"a switch that ends an if that ends the body", "for _, x := range xs {\n\t\tn++\n\t\tif x > 0 {\n\t\t\tswitch x {\n\t\t\tcase 1:\n\t\t\t\tbreak\n\t\t\t}\n\t\t} else {\n\t\t\tswitch x {\n\t\t\tcase -1:\n\t\t\t\tcontinue\n\t\t\t}\n\t\t}\n\t}", 0},
		{"a statement after the if", "for _, x := range xs {\n\t\tif x > 0 {\n\t\t\tswitch x {\n\t\t\tcase 1:\n\t\t\t\tbreak\n\t\t\t}\n\t\t}\n\t\tn++\n\t}", 1},
		{"a switch that ends a case of the last switch", "for _, x := range xs {\n\t\tswitch {\n\t\tcase x > 0:\n\t\t\tswitch x {\n\t\t\tcase 1:\n\t\t\t\tcontinue\n\t\t\t}\n\t\tdefault:\n\t\t\tn++\n\t\t}\n\t}", 0},
		{"a statement after the inner switch", "for _, x := range xs {\n\t\tswitch {\n\t\tcase x > 0:\n\t\t\tswitch x {\n\t\t\tcase 1:\n\t\t\t\tcontinue\n\t\t\t}\n\t\t\tn++\n\t\t}\n\t}", 1},
		{"the last switch of an inner loop", "for range xs {\n\t\tfor _, x := range xs {\n\t\t\tswitch x {\n\t\t\tcase 1:\n\t\t\t\tbreak\n\t\t\t}\n\t\t}\n\t\tn++\n\t}", 0},
		{"a break of the loop itself", "for _, x := range xs {\n\t\tif x > 0 {\n\t\t\tn += x\n\t\t\tbreak\n\t\t}\n\t}", 1},
		{"a labeled switch", "for _, x := range xs {\n\tsw:\n\t\tswitch x {\n\t\tcase 1:\n\t\t\tbreak\n\t\tcase 2:\n\t\t\tbreak sw\n\t\t}\n\t}", 0},
		{"a switch in the post statement's loop", "for i := 0; i < len(xs); i++ {\n\t\tswitch xs[i] {\n\t\tcase 1:\n\t\t\tcontinue\n\t\t}\n\t}", 0},
		{"a switch in a function literal, not in its loop", "for range xs {\n\t\tfunc() {\n\t\t\tfor _, x := range xs {\n\t\t\t\tswitch x {\n\t\t\t\tcase 1:\n\t\t\t\t\tbreak\n\t\t\t\t}\n\t\t\t\tn++\n\t\t\t}\n\t\t}()\n\t}", 1},
	}
	for _, c := range cases {
		src := "package p\n\nfunc f(xs []int, ch chan int) int {\n\tn := 0\n\t" + c.body + "\n\treturn n\n}\n"
		got := 0
		for _, s := range find(t, src) {
			for _, m := range s.Mutants {
				if m.Kind == InvertLoopCtrl {
					got++
				}
			}
		}
		if got != c.want {
			t.Errorf("%s: %d INVERT_LOOPCTRL mutants, want %d, in:\n%s", c.name, got, c.want, src)
		}
	}
}

// TestFindLeavesOutComparisonsOfARangeIndex: the index a range statement
// declares over a slice, an array, a string or an integer is never below
// zero, so against zero > is != for it, as for a length. So is the counter
// of a for statement that starts at a constant not below zero and only
// grows by one while it is below a bound. Not so for the key of a map, for an
// index the loop body sets, or for one a closure holds.
func TestFindLeavesOutComparisonsOfARangeIndex(t *testing.T) {
	t.Parallel()
	src := `package p

func f(s []int, a *[4]int, str string, n int, m map[int]int, fs []func()) (r []bool) {
	for i := range s {
		r = append(r, i > 0)
	}
	for i := range a {
		r = append(r, i == 0)
	}
	for i := range str {
		r = append(r, 0 < i)
	}
	for i := range n {
		r = append(r, i != 0)
	}
	for k := range m {
		r = append(r, k > 0)
	}
	for i := range s {
		i -= 2
		r = append(r, i > 0)
	}
	for i := range s {
		fs = append(fs, func() { i-- })
		r = append(r, i > 0)
	}
	var j int
	for j = range s {
		r = append(r, j > 0)
	}
	return r
}

func g(n int, start int8) (r []bool) {
	for i := 0; i < n; i++ {
		r = append(r, i > 0)
	}
	for i := 2; n > i; i += 3 {
		r = append(r, i > 0)
	}
	for i := start; i < 9; i++ {
		r = append(r, i > 0)
	}
	for i := -1; i < n; i++ {
		r = append(r, i > 0)
	}
	for i := int8(0); i <= start; i++ {
		r = append(r, i > 0)
	}
	for i := 0; i < n; i-- {
		r = append(r, i > 0)
	}
	for i := 0; i < n; i++ {
		i -= n
		r = append(r, i > 0)
	}
	return r
}
`
	want := map[int]string{
		36: "< <= >=",
		39: "!= < <= == >=",
		42: "!= < <= == >=",
		45: "!= < <= == >=",
		48: "!= < <= == >=",
		51: "!= < <= == >=",
		55: "!= < <= == >=",
		5:  "< <= >=",
		8:  "!= < >=",
		11: "<= > >=",
		14: "< == >=",
		17: "!= < <= == >=",
		21: "!= < <= == >=",
		25: "!= < <= == >=",
		29: "!= < <= == >=",
	}
	got := lineMutants(t, src, ReplaceComparisons)
	for line, w := range want {
		if g := strings.Join(got[line], " "); g != w {
			t.Errorf("line %d: mutants to %q, want %q", line, g, w)
		}
	}
}

// TestFindLeavesOutTheBoundOfACountedLoop: a counter that starts at zero
// and grows by one reaches a length that does not change before it passes
// it, so i != len(s) stops the loop where i < len(s) does. Not so when the
// loop sets the counter or what it measures, or starts past the bound.
func TestFindLeavesOutTheBoundOfACountedLoop(t *testing.T) {
	t.Parallel()
	src := `package p

import . "os"

func f(s, cut []int, str string, m map[int]int, n int) (r int) {
	for i := 0; i < len(s); i++ {
		s[i] = i
	}
	for i := 0; len(str) > i; i++ {
		r++
	}
	for i := 2; i < 10; i++ {
		r++
	}
	for i := 0; i < len(cut); i++ {
		cut = cut[1:]
	}
	for i := 0; i < len(m); i++ {
		delete(m, i)
	}
	for i := 0; i < n; i++ {
		r++
	}
	for i := 3; i < len(s); i++ {
		r++
	}
	for i := 0; i < len(str); i++ {
		i += r
	}
	for i := 11; i < 10; i++ {
		r++
	}
	for i := 0; i <= len(str); i++ {
		r++
	}
	return r
}

func g(s []int) (r int) {
	grow := func() { s = append(s, 1) }
	for i := 0; i < len(s); i++ {
		grow()
	}
	return r
}

func args() (r int) {
	for i := 0; i < len(Args); i++ {
		r++
	}
	return r
}

func h(str string) (r int) {
	for i := uint8(0); i < 10; i++ {
		i += 2
	}
	for i := 0; i < len(str); i++ {
		if str[i] == '\\' {
			i++
		}
	}
	return r
}
`
	all := "!= <= == > >="
	want := map[int]string{
		6:  "<= == > >=",
		9:  "< <= == >=",
		12: "<= == > >=",
		15: all,
		18: all,
		21: all,
		24: all,
		27: all,
		30: all,
		33: "!= < == > >=",
		41: all,
		// Args is a variable of another package, which a call can set.
		48: all,
		// An unsigned counter and one that only grows are never below
		// zero, and the body still takes them past the bound.
		55: all,
		58: all,
	}
	got := lineMutants(t, src, ReplaceComparisons)
	for line, w := range want {
		// The i++ of the line gets a mutant too.
		tos := slices.DeleteFunc(got[line], func(to string) bool { return to == "--" })
		if g := strings.Join(tos, " "); g != w {
			t.Errorf("line %d: mutants to %q, want %q", line, g, w)
		}
	}
}

// TestFindLeavesOutComparisonsOfACounter: an int that starts at a constant
// not below zero, and that only i++ and i = c with such a constant set, is
// never below zero, as the count of the entries of a map a loop has seen. Not so for a narrower type, which
// i++ can take past its greatest value, or for one that another statement
// sets.
func TestFindLeavesOutComparisonsOfACounter(t *testing.T) {
	t.Parallel()
	src := `package p

func f(m map[string]int, n int) (r []bool) {
	i := 0
	for range m {
		r = append(r, i > 0)
		i++
	}
	var seen int64
	for range m {
		seen++
		r = append(r, seen == 0)
	}
	var small int8
	for range m {
		small++
		r = append(r, small > 0)
	}
	j := 0
	for range m {
		j++
		r = append(r, j > 0)
		j -= n
	}
	k := n
	for range m {
		k++
		r = append(r, k > 0)
	}
	l := 0
	for range m {
		l += 2
		r = append(r, l > 0)
	}
	run := 0
	for _, v := range m {
		if v == 0 {
			run = 0
			continue
		}
		run++
		r = append(r, run > 0)
	}
	back := 0
	for range m {
		back++
		r = append(r, back > 0)
		back = -1
	}
	last := int64(1<<63 - 1)
	last++
	r = append(r, last > 0)
	return r
}
`
	all := "!= < <= == >="
	want := map[int]string{
		6:  "< <= >=",
		12: "!= < >=",
		17: all,
		22: all,
		28: all,
		33: all,
		// Set back to a constant not below zero, and to one below it.
		42: "< <= >=",
		47: all,
		// One more than the greatest int64 is the least.
		52: all,
	}
	got := lineMutants(t, src, ReplaceComparisons)
	for line, w := range want {
		if g := strings.Join(got[line], " "); g != w {
			t.Errorf("line %d: mutants to %q, want %q", line, g, w)
		}
	}
}

// TestFindLeavesOutComparisonsOfAMaskedNumber: x&c with a constant c that
// is not negative lies between zero and c, so against c == is >= and
// against zero != is >.
func TestFindLeavesOutComparisonsOfAMaskedNumber(t *testing.T) {
	t.Parallel()
	src := `package p

const mask = 4

func f(x int, u uint8, y int) []bool {
	return []bool{
		x&1 == 1,
		x&mask != mask,
		x&mask != 0,
		0 == mask&x,
		u&2 == 2,
		mask == x&mask,
		x&y != 0,
		x&-2 == -2,
		x&3 == 1,
		x&^1 == 1,
		x|1 == 1,
	}
}
`
	got := lineMutants(t, src, ConditionalsNegation, ConditionalsBoundary, ReplaceComparisons)
	want := map[int]string{
		7: "!= <= >", 8: "<= == >", 9: "< == >=", 10: "!= <= >", 11: "!= <= >", 12: "!= < >=",
		13: "< <= == > >=", 14: "!= < <= > >=", 15: "!= < <= > >=", 16: "!= < <= > >=", 17: "!= < <= > >=",
	}
	for line, w := range want {
		// The mask and its number have mutants of their own.
		comparisons := slices.DeleteFunc(got[line], func(to string) bool { return !strings.ContainsAny(to, "<>=") })
		if g := strings.Join(comparisons, " "); g != w {
			t.Errorf("line %d: mutants %q, want %q", line, g, w)
		}
	}
}

// TestFindKeepsAContinueInsideASwitchOfAnEndlessLoop: in a for without
// condition that ends its function, a continue made a break would leave
// the function without a return, unless a switch stands between them. The
// break then leaves the switch, and the code after it runs.
func TestFindKeepsAContinueInsideASwitchOfAnEndlessLoop(t *testing.T) {
	t.Parallel()
	src := `package p

func f() int {
	n := 0
	for {
		n++
		switch n {
		case 1:
			continue
		}
		return n
	}
}

func g() int {
	n := 0
	for {
		n++
		if n == 1 {
			continue
		}
		return n
	}
}
`
	got := lineMutants(t, src, InvertLoopCtrl)
	if !slices.Contains(got[9], "break") {
		t.Errorf("line 9 has %v, want a break", got[9])
	}
	if slices.Contains(got[20], "break") {
		t.Errorf("line 20 has %v, and a break there leaves g without a return", got[20])
	}
}

// TestFindKeepsArithmeticWithIota: an expression with iota has a value
// for each constant that repeats it, so a 1 or a 0 it has for one of them
// says nothing about the others.
func TestFindKeepsArithmeticWithIota(t *testing.T) {
	t.Parallel()
	src := `package p

const (
	a = 6 * (2 - iota)
	b
)

const (
	c = 6 + (1 - iota)
	d
)
`
	got := lineMutants(t, src)
	if !slices.Contains(got[4], "/") {
		t.Errorf("line 4 has %v, want a /", got[4])
	}
	if !slices.Contains(got[9], "-") {
		t.Errorf("line 9 has %v, want a -", got[9])
	}
}

// TestFindLeavesOutADivisionByAConstantZero: an integer divided by a
// constant zero does not compile, so an operator beside one becomes
// neither / nor %. A float divided by zero compiles and keeps its /.
func TestFindLeavesOutADivisionByAConstantZero(t *testing.T) {
	t.Parallel()
	src := `package p

func f(i int, x float64) (int, int, float64) {
	i += 0
	j := i - 0
	k := i * 0
	y := x * 0
	return j, k, y
}
`
	got := lineMutants(t, src, ReplaceArithmetic, InvertAssignments, RemoveSelfAssignments)
	want := map[int][]string{
		4: {"*=", "="},
		5: {"*"},
		6: {"+", "-"},
		7: {"+", "-", "/"},
	}
	for line, w := range want {
		if !slices.Equal(got[line], w) {
			t.Errorf("line %d has %v, want %v", line, got[line], w)
		}
	}
}

// TestFindLeavesOutTheBoundaryWhereBothWaysGiveTheSame: < and <= part only
// when the two sides are equal, and there a clamp writes the value that is
// already in place, and a minimum returns either of two equal values. A
// float keeps its mutant, as -0 and 0 are equal and not the same, and so
// does a comparison whose two ways give other values than its sides.
func TestFindLeavesOutTheBoundaryWhereBothWaysGiveTheSame(t *testing.T) {
	t.Parallel()
	src := `package p

const limit = 10

func clamp(n int) int {
	if n > limit {
		n = limit
	}
	return n
}

func least(a, b string) string {
	if a < b {
		return a
	}
	return b
}

func most(a, b uint8) uint8 {
	if b >= a {
		return b
	} else {
		return a
	}
}

func capped(n int) int {
	if n > 10 {
		return 10
	}
	return n
}

func floats(a, b float64) float64 {
	if a < b {
		return a
	}
	return b
}

func other(n int) int {
	if n > 10 {
		return 11
	}
	return n
}

func boxed(n int64) any {
	if n > 10 {
		return 10
	}
	return n
}

func twice(v, lo, hi int) int {
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}

func counts(n, hits int) (int, int) {
	if n > 10 {
		hits++
		n = 10
	}
	return n, hits
}

var level int

func lower() {
	if level > limit {
		level = limit
	}
}

func room(n int, p []byte) int {
	if n > len(p) {
		n = len(p)
	}
	return n
}

func queued(n int, c chan int) int {
	if n > len(c) {
		n = len(c)
	}
	return n
}

func longer(a, b string) int {
	if len(a) > len(b) {
		return len(a)
	}
	return len(b)
}

func either(n int, p, q []byte) int {
	if n > len(p) {
		n = len(q)
	}
	return n
}

func short(s string, n int) string {
	if len(s) > n {
		s = s[:n]
	}
	return s
}

func head(p []byte) []byte {
	if 8 < len(p) {
		p = p[0:8]
	}
	return p
}

func spare(p []byte, n int) []byte {
	if cap(p) > n {
		p = p[:n]
	}
	return p
}

func tail(s string, n int) string {
	if len(s) > n {
		s = s[1:n]
	}
	return s
}

func full(p []byte, n int) []byte {
	if len(p) > n {
		p = p[:n:n]
	}
	return p
}

func copied(s, u string, n int) string {
	if len(s) > n {
		u = s[:n]
	}
	return u
}

func shared(n int) int {
	done := make(chan int)
	go func() { done <- n }()
	if n > 10 {
		n = 10
	}
	return <-done + n
}

func pointed(s string, n int) *string {
	p := &s
	if len(s) > n {
		s = s[:n]
	}
	return p
}
`
	want := map[int]string{
		6:  "<=",
		13: ">=",
		20: "<",
		28: "<=",
		35: "<= >=",
		42: "<= >=",
		49: "<= >=",
		// At v == lo > hi the original returns hi and the mutant lo.
		56: "<= >=",
		59: "<=",
		66: "<= >=",
		// Another goroutine may read level, and the race detector then
		// tells a write of the same value from none.
		76: "<= >=",
		82: "<=",
		// Another goroutine may send between the two readings of len(c).
		89:  "<= >=",
		96:  "<=",
		103: "<= >=",
		// A cut to the length it has already gives the same string or
		// slice. One to its capacity, from another start, with another
		// capacity or into another variable does not.
		110: "<=",
		117: ">=",
		124: "<= >=",
		131: "<= >=",
		138: "<= >=",
		145: "<= >=",
		// A function literal or a pointer lets another goroutine read
		// the variable, and the race detector then sees the write.
		154: "<= >=",
		162: "<= >=",
	}
	got := lineMutants(t, src, ConditionalsBoundary, ConditionalsNegation)
	for line, tos := range want {
		if g := strings.Join(got[line], " "); g != tos {
			t.Errorf("line %d: mutants to %q, want %q", line, g, tos)
		}
	}
}

// TestFindLeavesOutTheBreakAfterOnlySettingFlags: a range whose body is one
// if that writes constants and breaks gives the same with a continue, as
// every later match writes the same constants again. The condition must
// read values only: a call may do something, and a pointer, an index or an
// interface may panic on an element the break never reached.
func TestFindLeavesOutTheBreakAfterOnlySettingFlags(t *testing.T) {
	t.Parallel()
	src := `package p

type tool struct {
	ok   bool
	name string
}

type state struct{ ready bool }

func flags(s *state, tools []tool) (found bool) {
	for _, t := range tools {
		if !t.ok {
			s.ready = false
			break
		}
	}
	for _, t := range tools {
		if t.name == "x" && t.ok {
			found = true
			break
		}
	}
	return found
}

func kept(tools []*tool, names []string, any []interface{}, c chan tool) (n int, found bool) {
	for _, t := range tools {
		if !t.ok {
			found = true
			break
		}
	}
	for i := range names {
		if names[i] == "x" {
			found = true
			break
		}
	}
	for _, v := range any {
		if v == any[0] {
			found = true
			break
		}
	}
	for t := range c {
		if t.ok {
			found = true
			break
		}
	}
	for _, t := range tools {
		if t != nil {
			n++
			break
		}
	}
	for _, name := range names {
		if len(name) > 0 {
			found = true
			break
		}
		n = 1
	}
	for _, name := range names {
		if name == "x" {
			found = true
			break
		} else {
			n = 2
		}
	}
	for _, name := range names {
		if name == "x" {
			n = len(name)
			break
		}
	}
	return n, found
}

func marks(tools []*tool, names []string) int {
	for _, t := range tools {
		if names[0] == "x" || len(names) > 3 {
			break
		}
		_ = t
	}
	for _, t := range tools {
		if true {
			t.ok = true
			break
		}
	}
	var at int
	for at = range names {
		if at > 2 {
			break
		}
	}
	return at
}
`
	got := lineMutants(t, src, InvertLoopCtrl)
	for _, line := range []int{14, 20} {
		if len(got[line]) != 0 {
			t.Errorf("line %d: mutants to %v, want none", line, got[line])
		}
	}
	// Line 91 writes through the element of each match, and line 97
	// leaves the index of the first match in a variable of the function.
	for _, line := range []int{30, 36, 42, 48, 54, 60, 67, 75, 91, 97} {
		if !slices.Contains(got[line], "continue") {
			t.Errorf("line %d: mutants to %v, want a continue", line, got[line])
		}
	}
}

// TestFindLeavesOutTheBoundaryWhereTheSidesDiffer: < and <= part only when
// the two sides are equal, which a comparison right under if a != b, or
// right after an if a == b that returns, never sees. A statement or a call
// between the two may change a side, and other sides are another question.
func TestFindLeavesOutTheBoundaryWhereTheSidesDiffer(t *testing.T) {
	t.Parallel()
	src := `package p

type item struct {
	key, id int
	w       float64
}

func less(a, b item) bool {
	if a.key != b.key {
		return a.key < b.key
	}
	return a.id < b.id
}

func after(s []item, i, j int) bool {
	if s[i].w == s[j].w {
		return s[i].id > s[j].id
	}
	return s[i].w > s[j].w
}

func sign(a, b *item) int {
	if b.key != a.key {
		if a.key < b.key {
			return -1
		}
		return 1
	}
	return 0
}

func moved(a, b item) bool {
	if a.key != b.key {
		a.key++
		return a.key < b.key
	}
	return false
}

func other(a, b item) bool {
	if a.key != b.key {
		return a.id < b.id
	}
	return false
}

func called(a, b item, f func() int) bool {
	if a.key != f() {
		return a.key < f()
	}
	return false
}

func open(a, b item) bool {
	if a.key == b.key {
		a.id++
	}
	return a.key < b.key
}
`
	got := lineMutants(t, src)
	want := map[int][]string{
		10: {">="},
		12: {"<=", ">="},
		17: {"<=", ">="},
		19: {"<="},
		24: {">="},
		35: {"<=", ">="},
		42: {"<=", ">="},
		49: {"<=", ">="},
		58: {"<=", ">="},
	}
	for line, w := range want {
		if !slices.Equal(got[line], w) {
			t.Errorf("line %d has %v, want %v", line, got[line], w)
		}
	}
}

// TestFindLeavesOutComparisonsWithTheLeastIndexOfASearch: strings.Index
// and its kin return -1 or an index, so against -1 != is > and == is <=.
// The same holds for a variable that holds such a result and that nothing
// else sets. Any other number may be below -1.
func TestFindLeavesOutComparisonsWithTheLeastIndexOfASearch(t *testing.T) {
	t.Parallel()
	src := `package p

import (
	"bytes"
	"slices"
	"strings"
)

func f(s string, b []byte, xs []int, n int) int {
	if n != -1 {
		return 0
	}
	if n == -1 {
		return 0
	}
	if strings.IndexByte(s, '@') != -1 {
		return 1
	}
	if bytes.LastIndex(b, b) == -1 {
		return 2
	}
	if i := slices.Index(xs, n); i != -1 {
		return i
	}
	at := strings.Index(s, "x")
	if at == -1 {
		return 3
	}
	moved := strings.Index(s, "x")
	moved -= 2
	if moved != -1 {
		return 4
	}
	if strings.Compare(s, "x") != -1 {
		return 5
	}
	return at
}
`
	got := lineMutants(t, src, ReplaceComparisons)
	// Of two mutants that are the same program, as == and <= beside !=,
	// one stays.
	without := func(line int) []string {
		return slices.DeleteFunc(slices.Clone(got[line]), func(s string) bool { return s == ">" || s == "<=" })
	}
	if !slices.Contains(got[10], ">") || !slices.Contains(got[13], "<=") {
		t.Fatalf("a number against -1 has %v and %v, want > and <= among them", got[10], got[13])
	}
	want := map[int][]string{
		16: without(10),
		19: without(13),
		22: without(10),
		26: without(13),
		31: got[10],
		34: got[10],
	}
	for line, w := range want {
		if !slices.Equal(got[line], w) {
			t.Errorf("line %d has %v, want %v", line, got[line], w)
		}
	}
}

// TestFindLeavesOutTheFirstAdditionToAZeroVariable: right after var s
// string, s += x is s = x, and after n := 0 so are n += x, n |= x and
// n ^= x. A second addition is none, a float has -0, and a statement in
// between may have written the variable.
func TestFindLeavesOutTheFirstAdditionToAZeroVariable(t *testing.T) {
	t.Parallel()
	src := `package p

func f(name string, x int, y float64) (string, int, int, float64, int) {
	var s string
	s += "--" + name
	s += "!"
	var n int
	n += x
	m := 0
	m |= x
	var z float64
	z += y
	var k int
	x++
	k += x
	return s, n, m, z, k
}
`
	got := lineMutants(t, src, RemoveSelfAssignments, InvertAssignments, ReplaceBitwise)
	for line, same := range map[int]bool{5: true, 6: false, 8: true, 10: true, 12: false, 15: false} {
		if slices.Contains(got[line], "=") == same {
			t.Errorf("line %d has %v, and = is the same program there: %v", line, got[line], same)
		}
	}
	if !slices.Contains(got[8], "-=") {
		t.Errorf("line 8 has %v, want -= among them", got[8])
	}
	if slices.Contains(got[10], "^=") {
		t.Errorf("line 10 has %v, and ^= is the same program there", got[10])
	}
}

// TestFindLeavesOutOrAndXorOfBitsThatDoNotMeet: where no bit can be set on
// both sides, | and ^ give the same number, as when bytes are packed into
// a word. Sides that may share a bit keep the mutant.
func TestFindLeavesOutOrAndXorOfBitsThatDoNotMeet(t *testing.T) {
	t.Parallel()
	src := `package p

func f(b []byte, x, y int, u, v uint8, w int8) (uint16, int, int, uint32, uint8, uint16, uint32, int, int) {
	p := uint16(b[0])<<8 | uint16(b[1])
	q := int(b[0])<<8 | int(b[1])
	r := int(u>>4) | int(v)<<8 + y*0
	s := uint32(u)<<4 | uint32(v)
	t := u | v
	k := uint16(b[0])<<8 ^ uint16(b[1])
	l := uint32(u)<<24 | uint32(v)<<16 | uint32(b[0])<<8 | uint32(b[1])
	m := int(w) | int(u)<<8
	n := x<<8 | int(u)
	return p, q, r, s, t, k, l, m, n
}
`
	got := lineMutants(t, src, ReplaceBitwise)
	for line, same := range map[int]bool{4: true, 5: true, 6: true, 7: false, 8: false, 10: true, 11: false, 12: true} {
		if slices.Contains(got[line], "^") == same {
			t.Errorf("line %d has %v, and ^ is the same program there: %v", line, got[line], same)
		}
	}
	if slices.Contains(got[9], "|") {
		t.Errorf("line 9 has %v, and | is the same program there", got[9])
	}
}

// TestFindLeavesOutComparisonsWithTheLastIndexOfARange: the index of a
// range over xs is never above len(xs)-1, so against it != is < and == is
// >=. A slice that the loop replaces has another length by then, and the
// length of another slice says nothing.
func TestFindLeavesOutComparisonsWithTheLastIndexOfARange(t *testing.T) {
	t.Parallel()
	src := `package p

func f(xs, ys []string, s string, n int) int {
	if n != len(xs)-1 {
		n++
	}
	if n == len(xs)-1 {
		n++
	}
	for i := range xs {
		if i != len(xs)-1 {
			n++
		}
		if len(xs)-1 == i {
			n++
		}
		if i != len(ys)-1 {
			n++
		}
	}
	for i := range s {
		if i == len(s)-1 {
			n++
		}
	}
	for i := range ys {
		if i != len(ys)-1 {
			n++
		}
		ys = ys[:1]
	}
	return n
}
`
	got := lineMutants(t, src, ReplaceComparisons)
	// Of two mutants that are the same program, one stays.
	without := func(line int) []string {
		return slices.DeleteFunc(slices.Clone(got[line]), func(s string) bool { return s == "<" || s == ">=" })
	}
	if !slices.Contains(got[4], "<") || !slices.Contains(got[7], ">=") {
		t.Fatalf("a number against the last index has %v and %v, want < and >= among them", got[4], got[7])
	}
	// With the last index on the left, == is <= and != is >.
	left := slices.DeleteFunc(slices.Clone(got[7]), func(s string) bool { return s == "<=" || s == ">" })
	want := map[int][]string{11: without(4), 14: left, 17: got[4], 22: without(7), 27: got[4]}
	for line, w := range want {
		if !slices.Equal(got[line], w) {
			t.Errorf("line %d has %v, want %v", line, got[line], w)
		}
	}
}

// TestFindKeepsOrToXorInAConstantThatRepeats: a constant without a value
// repeats the expression of the one before it, and the names in it can
// then mean other constants. The type checker keeps the values of the last
// time it read the expression, so they say nothing of the first.
func TestFindKeepsOrToXorInAConstantThatRepeats(t *testing.T) {
	t.Parallel()
	src := `package p

const k = 0

func f() int {
	const (
		k = 1<<k | 3
		z
	)
	const one = 4 | 3
	return k + z + one
}
`
	got := lineMutants(t, src, ReplaceBitwise)
	if !slices.Contains(got[7], "^") {
		t.Errorf("the constant that repeats has %v, want ^ among them", got[7])
	}
	if slices.Contains(got[10], "^") {
		t.Errorf("the constant of its own has %v, want no ^", got[10])
	}
}

// TestFindKeepsACaseThatReturnsInsideALoop: a switch that ends the body of
// a loop is not what ends the function, so emptying a case that returns
// there still compiles and has a mutant.
func TestFindKeepsACaseThatReturnsInsideALoop(t *testing.T) {
	t.Parallel()
	src := `package p

func f(s string) int {
	n := 0
	for _, r := range s {
		n++
		switch r {
		case 'x':
			return 9
		}
	}
	for {
		switch n {
		case 1:
			return 3
		default:
			return 4
		}
	}
}

func g(n int) int {
	switch n {
	case 1:
		return 3
	default:
		return 4
	}
}
`
	got := lineMutants(t, src, RemoveBlocks)
	for _, line := range []int{9, 15, 17} {
		if !slices.ContainsFunc(got[line], func(to string) bool { return strings.HasPrefix(to, "case") || strings.HasPrefix(to, "default") }) {
			t.Errorf("line %d: got %q, want the mutant that empties the case", line, got[line])
		}
	}
	for _, line := range []int{26, 28} {
		if len(got[line]) != 0 {
			t.Errorf("line %d: got %q, want no mutant where the switch ends the function", line, got[line])
		}
	}
}

// TestFindLeavesOutZeroReturnsOfResultsNothingWrote: a return without
// values gives the named results, which hold their zero values while no
// statement of the function writes them and nothing takes their address.
func TestFindLeavesOutZeroReturnsOfResultsNothingWrote(t *testing.T) {
	t.Parallel()
	src := `package p

func f(s string) (n int, ok bool) {
	if s == "" {
		return
	}
	return len(s), true
}

func g(s string) (n int, err error) {
	n = len(s)
	if s == "" {
		return
	}
	return n, nil
}

func h(s string) (n int) {
	p := &n
	*p = 2
	return
}

func k(s string) (n int) {
	defer func() { n = 3 }()
	return
}
`
	got := lineMutants(t, src, ZeroReturns)
	want := map[int]bool{5: false, 7: true, 13: true, 15: true, 21: true, 26: true}
	for line, has := range want {
		if (len(got[line]) > 0) != has {
			t.Errorf("line %d: got %q, want a mutant: %v", line, got[line], has)
		}
	}
}

// TestFindLeavesOutRemovingABreakThatOnlySetsFlags: in a range whose body
// is one if that writes constants and breaks, every later element the
// condition holds for writes the same again, so the loop without the break
// is the same program.
func TestFindLeavesOutRemovingABreakThatOnlySetsFlags(t *testing.T) {
	t.Parallel()
	src := `package p

func f(s string) bool {
	found := false
	for _, r := range s {
		if r == 'x' {
			found = true
			break
		}
	}
	return found
}

func g(s string) int {
	n := 0
	for _, r := range s {
		if r == 'x' {
			n++
			break
		}
	}
	return n
}
`
	got := lineMutants(t, src, RemoveLoopCtrl)
	if len(got[8]) != 0 {
		t.Errorf("line 8: got %q, want no mutant", got[8])
	}
	if !slices.Contains(got[19], "removed") {
		t.Errorf("line 19: got %q, want the mutant that removes the break", got[18])
	}
}

// TestFindLeavesOutDividingATypeParameterByZero: x / 0 does not compile
// for a type parameter of integers either, so * to / has no mutant there.
func TestFindLeavesOutDividingATypeParameterByZero(t *testing.T) {
	t.Parallel()
	src := `package p

func f[T ~int](x T) T {
	return x * 0
}

func g[T ~int](x T) T {
	return x * 2
}
`
	got := lineMutants(t, src)
	if slices.Contains(got[4], "/") {
		t.Errorf("line 4: got %q, want no /", got[4])
	}
	if !slices.Contains(got[8], "/") {
		t.Errorf("line 8: got %q, want /", got[8])
	}
}

// TestFindLeavesOutComparisonsWithARemainderOfALength: the remainder of a
// number that is never below zero is never below zero either, and so are
// its quotient by a constant above zero and its shift to the right. Against
// zero == is <= and != is > there, as for the length itself.
func TestFindLeavesOutComparisonsWithARemainderOfALength(t *testing.T) {
	t.Parallel()
	src := `package p

func f(s []int, n, k int) []bool {
	return []bool{
		len(s)%3 != 0,
		len(s)%k == 0,
		len(s)/2 == 0,
		len(s)>>1 != 0,
		n%3 != 0,
		len(s)/k == 0,
		len(s)/-2 == 0,
	}
}
`
	want := map[int]string{
		5:  "< == >=",
		6:  "!= < >=",
		7:  "!= < >=",
		8:  "< == >=",
		9:  "< <= == > >=",
		10: "!= < <= > >=",
		11: "!= < <= > >=",
	}
	got := lineMutants(t, src, ReplaceComparisons)
	for line, w := range want {
		if g := strings.Join(comparisons(got[line]), " "); g != w {
			t.Errorf("line %d: mutants to %q, want %q", line, g, w)
		}
	}
}

// TestFindLeavesOutComparisonsWithTheEndsOfAType: no int64 is below
// math.MinInt64 and no uint8 above 255, so against the least value of a
// type == is <= and != is >, and against the greatest == is >= and != is <.
// An int has another least value where it has 32 bits, so it keeps every
// mutant.
func TestFindLeavesOutComparisonsWithTheEndsOfAType(t *testing.T) {
	t.Parallel()
	src := `package p

import "math"

func f(v int64, b uint8, w int16, n int, x int32) []bool {
	return []bool{
		v == math.MinInt64,
		v != math.MaxInt64,
		b == 255,
		math.MinInt16 == w,
		n == math.MinInt64,
		x == math.MaxInt32-1,
		b == 254,
	}
}
`
	want := map[int]string{
		7:  "!= < >=",
		8:  "<= == >",
		9:  "!= <= >",
		10: "!= <= >",
		11: "!= < <= > >=",
		12: "!= < <= > >=",
		13: "!= < <= > >=",
	}
	got := lineMutants(t, src, ReplaceComparisons)
	for line, w := range want {
		if g := strings.Join(comparisons(got[line]), " "); g != w {
			t.Errorf("line %d: mutants to %q, want %q", line, g, w)
		}
	}
}

// comparisons returns the comparison operators among tos, the mutants of
// one line.
func comparisons(tos []string) []string {
	return slices.DeleteFunc(slices.Clone(tos), func(to string) bool {
		return !slices.Contains([]string{"==", "!=", "<", "<=", ">", ">="}, to)
	})
}
