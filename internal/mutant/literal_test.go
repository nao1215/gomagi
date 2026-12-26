package mutant

import (
	"maps"
	"reflect"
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
			want:  []string{"CHANGE_NUMBERS 4:13 15 -> 15 + 1", "CHANGE_NUMBERS 4:13 15 -> 15 - 1", "CHANGE_NUMBERS 4:21 2.5 -> 2.5 + 1", "CHANGE_NUMBERS 4:21 2.5 -> 2.5 - 1", "CHANGE_NUMBERS 4:21 2.5 -> 0.0"},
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
			name:  "a string becomes empty and the empty string gomagi",
			src:   "package p\n\nimport \"fmt\"\n\ntype key string\n\ntype row struct {\n\tName string `json:\"name\"`\n}\n\nconst prefix = \"p\"\n\nfunc f(k key) (key, string) {\n\tfmt.Println(\"hi\", prefix+\"x\")\n\treturn k + \"!\", ``\n}\n\nvar doc = `a\nb`\n",
			kinds: []Kind{ChangeStrings},
			want:  []string{"CHANGE_STRINGS 14:14 \"hi\" -> \"\"", "CHANGE_STRINGS 15:13 \"!\" -> \"\"", "CHANGE_STRINGS 15:18 `` -> \"gomagi\""},
		},
		{
			name:  "a literal inside a constant len, of a type parameter, converted to one, or an index of a slice literal stays",
			src:   "package p\n\nvar p *int\n\nvar n = len([2]int{*p, 1})\n\nfunc v[T ~uint8]() T { return 255 }\n\nfunc c[T ~complex128]() T { return T(1) }\n\nvar names = []string{1: \"one\"}\n",
			kinds: []Kind{ChangeNumbers},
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

// TestFindChecksABooleanKeyAndAMakeArgument: a boolean key made equal to
// another, and a length made larger than a constant capacity, compile in
// no separate build.
func TestFindChecksABooleanKeyAndAMakeArgument(t *testing.T) {
	t.Parallel()
	src := "package p\n\nvar labels = map[bool]string{false: \"off\", true: \"on\"}\n\nfunc buffer() []byte { return make([]byte, 1, 4) }\n"
	found := 0
	for _, s := range findFiles(t, [][2]string{{"p.go", src}}, ChangeNumbers, InvertBooleans) {
		if s.Shape != ShapeNumber && s.Shape != ShapeForce {
			continue
		}
		found++
		if !s.CheckEach {
			t.Errorf("%s at %d:%d: CheckEach = false, want true", s.Text, s.Line, s.Column)
		}
	}
	if found != 4 {
		t.Errorf("found %d literal sites, want 4: two keys and two arguments of make", found)
	}
}

func TestApplyStringMutant(t *testing.T) {
	t.Parallel()
	src := "package p\n\nfunc f(s string) bool {\n\treturn s == \"yes\"\n}\n"
	want := "package p\n\nfunc f(s string) bool {\n\treturn s == \"\"\n}\n"
	for _, s := range findFiles(t, [][2]string{{"p.go", src}}, ChangeStrings) {
		for _, m := range s.Mutants {
			if m.Kind != ChangeStrings {
				continue
			}
			if got := string(Apply([]byte(src), &s, m)); got != want {
				t.Errorf("Apply:\n got %q\nwant %q", got, want)
			}
		}
	}
}

func TestUnwrapErrorsOnlyChangesTheFormat(t *testing.T) {
	t.Parallel()
	src := "package p\nimport \"fmt\"\nfunc f(format string) error { return fmt.Errorf(format, \"%w\") }"
	if got := optionalMutants(t, src, UnwrapErrors); len(got) != 0 {
		t.Errorf("mutated an argument of the format: %v", got)
	}
}

// TestUnwrapErrorsInAMethodExpression: E.Errorf(e, "%w") passes the receiver
// first, and a receiver of a string type is not the format.
func TestUnwrapErrorsInAMethodExpression(t *testing.T) {
	t.Parallel()
	src := "package p\nimport \"errors\"\ntype E string\nfunc (E) Errorf(format string) error { return errors.New(format) }\nfunc f(e E) error { return E.Errorf(e, \"%w\") }"
	if got := optionalMutants(t, src, UnwrapErrors); len(got) != 1 {
		t.Errorf("want one mutant of the format, got %v", got)
	}
}

func TestApplyLiteralMutants(t *testing.T) {
	t.Parallel()
	src := "package p\n\nfunc f(n int) (int, bool) {\n\treturn n + 15, true\n}\n"
	want := []string{
		"package p\n\nfunc f(n int) (int, bool) {\n\treturn n + (15 + 1), true\n}\n",
		"package p\n\nfunc f(n int) (int, bool) {\n\treturn n + (15 - 1), true\n}\n",
		"package p\n\nfunc f(n int) (int, bool) {\n\treturn n + 15, ((true) && (0 != 0))\n}\n",
	}
	checkApplied(t, src, want, ChangeNumbers, InvertBooleans)
}

// TestFindMakesAFloatOfOneZeroOnce: 1.0 less one is the zero the float
// also becomes, so the two were one mutant counted twice. A float32 that only rounds to
// one keeps both: less one, it is not zero.
func TestFindMakesAFloatOfOneZeroOnce(t *testing.T) {
	t.Parallel()
	src := `package p

func f() (float64, float64, float64) {
	return 1.0, 2.5, 1e0
}

func g() float32 { return 1.00000001 }
`
	got := map[string]int{}
	for _, s := range findFiles(t, [][2]string{{"p.go", src}}, ChangeNumbers) {
		got[s.Text] = len(s.Mutants)
	}
	if want := map[string]int{"1.0": 2, "2.5": 3, "1e0": 2, "1.00000001": 3}; !maps.Equal(got, want) {
		t.Errorf("got %v, want %v", got, want)
	}
}

// TestFindLeavesOutACaseMadeEqualToAnother: two equal constant cases of one
// switch do not compile, which gomagi found by a build of each mutant.
func TestFindLeavesOutACaseMadeEqualToAnother(t *testing.T) {
	t.Parallel()
	src := `package p

func f(s string, n int) int {
	switch s {
	case "", "=":
		return 0
	case ">":
		return 1
	}
	switch n {
	case 1:
		return 1
	case 2, 4:
		return 2
	}
	switch {
	case n == 3:
		return 3
	}
	return 9
}
`
	got := map[string][]string{}
	for _, s := range findFiles(t, [][2]string{{"p.go", src}}, ChangeNumbers, ChangeStrings) {
		if s.Shape != ShapeNumber && s.Shape != ShapeString {
			continue
		}
		key := s.Text + "@" + strconv.Itoa(s.Line)
		got[key] = []string{}
		for _, m := range s.Mutants {
			_, to := s.Change(m)
			got[key] = append(got[key], to)
		}
	}
	want := map[string][]string{
		// "=" and ">" would be the "" beside them; "" becomes "gomagi".
		`""@5`: {`"gomagi"`},
		"1@11": {"1 - 1"},
		"2@13": {"2 + 1"},
		"4@13": {"4 + 1", "4 - 1"},
		"3@17": {"3 + 1", "3 - 1"},
		"0@6":  {"0 + 1"},
		"1@8":  {"1 + 1", "1 - 1"},
		"1@12": {"1 + 1", "1 - 1"},
		"2@14": {"2 + 1", "2 - 1"},
		"3@18": {"3 + 1", "3 - 1"},
		"9@20": {"9 + 1", "9 - 1"},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got %v\nwant %v", got, want)
	}
}

// TestFindLeavesOutAKeyMadeEqualToAnother: two equal constant keys of one
// composite literal do not compile either.
func TestFindLeavesOutAKeyMadeEqualToAnother(t *testing.T) {
	t.Parallel()
	src := `package p

var units = map[string]int{
	"":   1,
	"kb": 1000,
}

var names = map[int]string{
	-3: "m",
	3:  "k",
	-6: "u",
	7:  "x",
}

var prefixes = map[float64]string{
	-3: "m",
	3:  "k",
}

var halves = map[float64]int{
	2.5: 1,
	0:   2,
}

var near = map[float32]int{
	1.00000001: 1,
	0:          2,
}

func f(z complex128) int {
	switch z {
	case 1.5:
		return 1
	case 0:
		return 2
	}
	return 0
}
`
	// What the key that starts each line becomes, by line.
	got := map[int][]string{}
	for _, s := range findFiles(t, [][2]string{{"p.go", src}}, ChangeNumbers, ChangeStrings) {
		// Only the keys, which start their lines, and the cases.
		if s.Column > 3 && s.Line != 32 && s.Line != 34 {
			continue
		}
		for _, m := range s.Mutants {
			_, to := s.Change(m)
			got[s.Line] = append(got[s.Line], to)
		}
	}
	want := map[int][]string{
		4: {`"gomagi"`},
		// "kb" would be the "" above it, and -3 the 3 below it.
		10: {"3 + 1", "3 - 1"},
		11: {"+"},
		12: {"7 + 1", "7 - 1"},
		// A key of a float type is an integer inside the minus sign.
		17: {"3 + 1", "3 - 1"},
		// 2.5 made zero would be the 0 below it.
		21: {"2.5 + 1", "2.5 - 1"},
		22: {"0 + 1"},
		// As a float32 the key is 1, and 1.00000001 - 1 is still no zero.
		// The 0 below it made 1 would be this key.
		26: {"1.00000001 + 1", "1.00000001 - 1"},
		// The compiler takes two equal complex cases.
		32: {"1.5 + 1", "1.5 - 1", "0.0"},
		34: {"0 + 1"},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got %v\nwant %v", got, want)
	}
}

// TestFindSwitchesTheCountOfAShift: a constant count of a shift is untyped,
// and uint holds every count, so the shared binary can switch it. A
// function with a variable of its own named uint cannot name the type, so
// its counts stay on the one-at-a-time path.
func TestFindSwitchesTheCountOfAShift(t *testing.T) {
	t.Parallel()
	src := `package p

func f(b []byte, n uint32) (uint32, int) {
	n <<= 3
	return uint32(b[0])<<16 | n, 1 << 4
}

func g(x uint32, uint int) uint32 {
	return x << 5
}
`
	want := map[string]struct {
		fallback bool
		typeArg  string
	}{"3": {false, "uint"}, "16": {false, "uint"}, "5": {true, ""}}
	seen := 0
	for _, s := range findFiles(t, [][2]string{{"p.go", src}}, ChangeNumbers) {
		w, ok := want[s.Text]
		if s.Shape == ShapeNumber && s.Text == "4" {
			t.Error("the count of a constant shift is a site of its own")
		}
		if s.Shape != ShapeNumber || !ok {
			continue
		}
		seen++
		if s.Fallback != w.fallback || s.TypeArg != w.typeArg {
			t.Errorf("count %s: fallback %t with type %q, want %t with %q", s.Text, s.Fallback, s.TypeArg, w.fallback, w.typeArg)
		}
	}
	if seen != len(want) {
		t.Errorf("found %d of the %d counts", seen, len(want))
	}
}

// TestFindLeavesOutAnIndexPastAnArray: a constant index of an array, of a
// pointer to one or of a constant string must lie below its length, and
// the bound of a slice of one may equal it. A mutant past that does not
// compile, and each cost a build of its own to find out.
func TestFindLeavesOutAnIndexPastAnArray(t *testing.T) {
	t.Parallel()
	src := `package p

type id [12]byte

const name = "abc"

func f(a id, p *[3]int, s []byte, m map[int]int) (byte, int, byte, int, []byte, byte, []int) {
	return a[11], p[2], s[11], m[2], a[:12], name[2], p[1:3]
}

func g(s []byte) []byte {
	return s[2:3.0]
}
`
	var got []string
	for _, s := range findFiles(t, [][2]string{{"p.go", src}}, ChangeNumbers) {
		if s.Shape != ShapeNumber || s.Line != 8 {
			continue
		}
		line := s.Text + ":"
		for _, m := range s.Mutants {
			_, to := s.Change(m)
			line += " " + to
		}
		got = append(got, line)
	}
	want := []string{
		"11: 11 - 1",        // a[11], the last element of the array
		"2: 2 - 1",          // p[2], through a pointer
		"11: 11 + 1 11 - 1", // s[11], a slice
		"2: 2 + 1 2 - 1",    // m[2], a map
		"12: 12 - 1",        // a[:12], the whole array
		"2: 2 - 1",          // name[2], a constant string
		"1: 1 + 1 1 - 1",    // p[1:3]
		"3: 3 - 1",          // p[1:3]
	}
	if !slices.Equal(got, want) {
		t.Errorf("got\n%q, want\n%q", got, want)
	}
	// A float bound made zero would lie below the bound before it.
	for _, s := range findFiles(t, [][2]string{{"p.go", src}}, ChangeNumbers) {
		if s.Shape != ShapeNumber || s.Text != "3.0" {
			continue
		}
		for _, m := range s.Mutants {
			if _, to := s.Change(m); to == "0.0" {
				t.Errorf("s[2:3.0] becomes s[2:0.0]")
			}
		}
	}
}

// TestFindKeepsCallsOutOfPlacesThatNeedAConstant: the index of an element
// of an array or slice literal must be a constant, a conversion to a type
// parameter takes an untyped constant where it would not take an int, and
// an element of a map has no address, whatever names the map's type, and
// a comparison that is a defined boolean type is no bool. The shared build
// cannot put a helper there, and found out by not compiling.
func TestFindKeepsCallsOutOfPlacesThatNeedAConstant(t *testing.T) {
	t.Parallel()
	src := `package p

const slot int = 3

var table = []string{slot + 2: "x", (slot - 1) * 1: "y"}

func one[T ~float64 | ~complex128]() T { return T(1 + 2) }

func bump[M ~map[string]int](m M) {
	m["x"]++
	m["y"] += 2
}

type flag bool

func less(a, b int) flag { return a < b }
`
	seen := 0
	for _, s := range find(t, src) {
		if s.Line != 5 && s.Line != 7 && s.Line != 10 && s.Line != 11 && s.Line != 16 {
			continue
		}
		seen++
		if !s.Fallback {
			t.Errorf("the site of %v at %d:%d is switched in the shared build", s.Op, s.Line, s.Column)
		}
	}
	if seen < 6 {
		t.Errorf("found %d sites, want at least 6", seen)
	}
}

// TestFindRebuildsWhereAHelperChangesWhatRuns: the compiler compares
// string(b) with a string without making the string, which a helper call
// needs, so a test that counts allocations failed with any mutant there. An
// element of a slice named by a type parameter is read before a helper's
// other operand runs, as that of a plain slice is.
func TestFindRebuildsWhereAHelperChangesWhatRuns(t *testing.T) {
	t.Parallel()
	src := `package p

func less(b []byte, key string) bool { return string(b) < key }

func plain(a, b string) bool { return a < b }

func sum[S ~[]int](s S, change func() int) int {
	return s[0]*2 + change()
}
`
	want := map[int]bool{3: true, 5: false, 8: true}
	seen := 0
	for _, s := range find(t, src) {
		fallback, ok := want[s.Line]
		if !ok {
			continue
		}
		seen++
		if s.Fallback != fallback {
			t.Errorf("the site of %v at %d:%d has Fallback %t, want %t", s.Op, s.Line, s.Column, s.Fallback, fallback)
		}
	}
	if seen != 4 {
		t.Errorf("found %d sites, want 4", seen)
	}
}

// TestFindKeepsCallsOutOfADefinedBoolInsideAnExpression: a comparison takes
// a defined boolean type from a field of a struct literal or a parameter
// of a call as it does from a return. Only an operand of && or || is
// converted with the expression around it.
func TestFindKeepsCallsOutOfADefinedBoolInsideAnExpression(t *testing.T) {
	t.Parallel()
	src := `package p

type flag bool

type result struct{ ok flag }

func take(flag) {}

func f(a, b int, c flag) flag {
	r := result{ok: a < b}
	take(a < b)
	_ = r
	return a < b && c
}
`
	want := map[int]bool{10: true, 11: true, 13: false}
	for _, s := range find(t, src) {
		if w, ok := want[s.Line]; ok && s.Shape == ShapeOrdered && s.Fallback != w {
			t.Errorf("the comparison on line %d has Fallback=%t, want %t", s.Line, s.Fallback, w)
		}
	}
}
