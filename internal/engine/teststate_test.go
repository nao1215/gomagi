package engine

import (
	"maps"
	"os"
	"path/filepath"
	"slices"
	"testing"
)

func TestStateLeavers(t *testing.T) {
	t.Parallel()
	source := `package p

var total int
var conf struct{ Name string }
var cache = map[string]int{}
var list []int
var ptr *int
`
	cases := []struct {
		name string
		test string
		want []string
	}{
		{
			name: "a test that appends to a variable of the test file",
			test: `package p
var seen []int
func TestA(t *testing.T) { seen = append(seen, 1) }
func TestB(t *testing.T) { _ = len(seen) }`,
			want: []string{"TestA"},
		},
		{
			name: "writes that add to, count or reach into a variable",
			test: `package p
func TestAdd(t *testing.T) { total += 1 }
func TestInc(t *testing.T) { total++ }
func TestKey(t *testing.T) { cache["k"] = 1 }
func TestSlice(t *testing.T) { list[0] = 1 }
func TestPtr(t *testing.T) { *ptr = 1 }
func TestDelete(t *testing.T) { delete(cache, "k") }
func TestClear(t *testing.T) { clear(cache) }
func TestCopy(t *testing.T) { copy(list, []int{1}) }
func TestRange(t *testing.T) { for total = range 3 {} }`,
			want: []string{"TestAdd", "TestClear", "TestCopy", "TestDelete", "TestInc", "TestKey", "TestPtr", "TestRange", "TestSlice"},
		},
		{
			name: "an assignment that is put back is not left",
			test: `package p
func TestSwap(t *testing.T) {
	old := total
	total = 5
	defer func() { total = old }()
}
func TestField(t *testing.T) {
	old := conf.Name
	conf.Name = "x"
	t.Cleanup(func() { conf.Name = old })
}
func TestVar(t *testing.T) {
	var old = total
	total = 5
	total = old
}`,
		},
		{
			name: "an assignment that is not put back is left",
			test: `package p
func TestSet(t *testing.T) { total = 5 }
func TestOther(t *testing.T) {
	old := conf.Name
	total = 5
	defer func() { conf.Name = old }()
}
func TestElement(t *testing.T) {
	old := cache
	cache["k"] = 1
	cache = old
}`,
			want: []string{"TestElement", "TestOther", "TestSet"},
		},
		{
			name: "a variable of an imported package",
			test: `package p
import (
	"os"
	alias "flag"
)
func TestArgs(t *testing.T) { os.Args = []string{"x"} }
func TestSaved(t *testing.T) {
	old := os.Stdout
	os.Stdout = nil
	defer func() { os.Stdout = old }()
}
func TestAlias(t *testing.T) { alias.CommandLine = nil }
func TestCall(t *testing.T) { os.Setenv("K", "v") }`,
			want: []string{"TestAlias", "TestArgs"},
		},
		{
			name: "a local of the same name is not the variable",
			test: `package p
func TestLocal(t *testing.T) {
	total := 1
	total++
	cache := map[string]int{}
	cache["k"] = total
}
func TestParam(t *testing.T) {
	func(list []int) { list[0] = 1 }(nil)
}
func helper(conf *struct{ Name string }) { conf.Name = "x" }
func TestHelper(t *testing.T) { helper(nil) }`,
		},
		{
			name: "a value put back where that may not run, or changed first",
			test: `package p
func TestCounter(t *testing.T) {
	n := total
	n++
	total = n
}
func TestBranch(t *testing.T) {
	old := total
	total = old + 1
	if testing.Short() {
		total = old
	}
}
func TestEarly(t *testing.T) {
	old := total
	total = 5
	if testing.Short() {
		return
	}
	total = old
}
func TestNotCalled(t *testing.T) {
	old := total
	total = 5
	_ = func() { total = old }
}
func TestLate(t *testing.T) {
	old := total
	total = 5
	total = old
	if testing.Short() {
		return
	}
}`,
			want: []string{"TestBranch", "TestCounter", "TestEarly", "TestNotCalled"},
		},
		{
			name: "a name of an inner scope does not hide the variable outside it",
			test: `package p
import yaml "example.com/yaml.v3"
import "example.com/go-conf"
func TestInner(t *testing.T) {
	func(total int) {}(1)
	total++
}
func TestBlock(t *testing.T) {
	if cache := 1; cache > 0 {
		list := []int{cache}
		_ = list
	}
	cache["k"] = 1
}
func TestAfter(t *testing.T) {
	list = append(list, 1)
	list := 1
	_ = list
}
func TestNamed(t *testing.T) { conf.Default = nil }
func TestYAML(t *testing.T) { yaml.Strict = true }`,
			want: []string{"TestAfter", "TestBlock", "TestInner", "TestNamed", "TestYAML"},
		},
		{
			name: "a test that names a function that leaves a variable",
			test: `package p
type fake struct{}
func (fake) bump() { total++ }
func deep() { fake{}.bump() }
var reset = func() { total = 0 }
func TestDeep(t *testing.T) { deep() }
func TestValue(t *testing.T) { t.Run("sub", sub) }
func sub(t *testing.T) { reset() }
func TestClean(t *testing.T) { _ = total }`,
			want: []string{"TestDeep", "TestValue", "bump", "deep", "reset", "sub"},
		},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			dir := t.TempDir()
			write := func(name, src string) {
				if err := os.WriteFile(filepath.Join(dir, name), []byte(src), 0o600); err != nil {
					t.Fatal(err)
				}
			}
			write("p.go", source)
			write("p_test.go", c.test)
			write("broken_test.go", "package p\nfunc TestBroken(")
			got := slices.Sorted(maps.Keys(stateLeavers(dir)))
			if !slices.Equal(got, c.want) {
				t.Errorf("got  %v\nwant %v", got, c.want)
			}
		})
	}
}

func TestResidentsLeaves(t *testing.T) {
	t.Parallel()
	rs := &residents{leavers: map[string]bool{"TestA": true}}
	cases := []struct {
		tests []string
		want  bool
	}{
		{nil, false},
		{[]string{"TestB"}, false},
		{[]string{"TestB", "TestA"}, true},
		{[]string{"TestA/sub"}, true},
		{[]string{"TestAB"}, false},
	}
	for _, c := range cases {
		if got := rs.leaves(c.tests); got != c.want {
			t.Errorf("leaves(%v) = %t, want %t", c.tests, got, c.want)
		}
	}
}
