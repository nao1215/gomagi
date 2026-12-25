package mutant

import (
	"maps"
	"regexp"
	"strings"
	"testing"
)

// TestFindMarksTheFunctionsThatWritePackageVariables: each function holds
// one a + b, whose site says whether a serving process may run it.
func TestFindMarksTheFunctionsThatWritePackageVariables(t *testing.T) {
	t.Parallel()
	const src = `package p

import "os"

var (
	total int
	cache = map[string]int{}
	conf  struct{ depth int }
	list  []int
	ptr   = new(int)
)

type box[T any] struct{ v T }

func (b *box[T]) store(a, c int) int { total = a; return a + c }

type local struct{ n int }

func (l *local) set(a, b int) int { l.n = a; return a + b }

func assigns(a, b int) int   { total = 0; return a + b }
func adds(a, b int) int      { total += a; return a + b }
func counts(a, b int) int    { total++; return a + b }
func keys(a, b int) int      { cache["k"] = a; return a + b }
func fields(a, b int) int    { conf.depth = a; return a + b }
func elements(a, b int) int  { list[0] = a; return a + b }
func derefs(a, b int) int    { *ptr = a; return a + b }
func clears(a, b int) int    { clear(cache); return a + b }
func deletes(a, b int) int   { delete(cache, "k"); return a + b }
func others(a, b int) int    { os.Args = nil; return a + b }
func inLiteral(a, b int) int { f := func() { total = 1 }; f(); return a + b }
func calls(a, b int) int     { return assigns(a, b) + a }
func callsDeep(a, b int) int { return calls(a, b) + a }
func callsMethod(a, b int) int {
	var x box[string]
	return x.store(a, b) + a
}
func callsGeneric(a, b int) int { return generic[int](a) + b }
func generic[T any](v T) T      { total = 2; return v }

func ranges(a, b int) int {
	for total = range list {
	}
	return a + b
}
func slices(a, b int) int { clear(list[:]); return a + b }
func copies(a, b int) int { copy(list[1:], list); return a + b }

var inVar = func(a, b int) int { total = 3; return a + b }

var plainVar = func(a, b int) int { return a + b }

func callsVar(a, b int) int { return inVar(a, b) + a }

func rangesLocal(a, b int) int {
	for total := range list {
		_ = total
	}
	return a + b
}

func reads(a, b int) int   { return total + a + b - total }
func locals(a, b int) int  { total := a; total++; return total + b }
func defines(a, b int) int { cache := map[string]int{}; cache["k"] = a; return a + b }
func params(l *local, a, b int) int {
	l.n = a
	return l.set(a, b) + a
}
func shadows(a, b int) int {
	var conf struct{ depth int }
	conf.depth = a
	return a + b
}
`
	want := map[string]bool{
		"store": true, "assigns": true, "adds": true, "counts": true, "keys": true, "fields": true,
		"elements": true, "derefs": true, "clears": true, "deletes": true, "others": true,
		"inLiteral": true, "calls": true, "callsDeep": true, "callsMethod": true, "callsGeneric": true,
		"ranges": true, "slices": true, "copies": true, "inVar": true, "callsVar": true,
		"plainVar": false, "rangesLocal": false,
		"set": false, "reads": false, "locals": false, "defines": false, "params": false, "shadows": false,
	}
	name := regexp.MustCompile(`^(?:func (?:\([^)]*\) )?|var )(\w+)(?:\(|\[| = func)`)
	lines := strings.Split(src, "\n")
	got := map[string]bool{}
	for _, s := range find(t, src) {
		for l := s.Line - 1; l >= 0; l-- {
			if m := name.FindStringSubmatch(lines[l]); m != nil {
				got[m[1]] = got[m[1]] || s.State
				break
			}
		}
	}
	if !maps.Equal(got, want) {
		for name, w := range want {
			if g, ok := got[name]; !ok || g != w {
				t.Errorf("%s: State = %v (found %v), want %v", name, g, ok, w)
			}
		}
	}
}
