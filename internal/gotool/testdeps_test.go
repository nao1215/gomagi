package gotool

import (
	"reflect"
	"testing"
)

func TestParseTestDeps(t *testing.T) {
	t.Parallel()
	out := []byte("example.com/m/p\t/m/p\t/m\tfmt,example.com/m/q\n" +
		"example.com/m/q.test\t/m/q\t/m\tfmt,example.com/m/p,example.com/m/q [example.com/m/q.test]\n" +
		"garbage\n")
	want := []TestDeps{{ImportPath: "example.com/m/q", Dir: "/m/q", ModuleDir: "/m", Deps: []string{"fmt", "example.com/m/p", "example.com/m/q"}}}
	if got := parseTestDeps(out); !reflect.DeepEqual(got, want) {
		t.Errorf("parseTestDeps = %+v, want %+v", got, want)
	}
}
