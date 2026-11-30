package engine

import (
	"context"
	"fmt"
	"path/filepath"
	"testing"
)

func TestRunOnFixture(t *testing.T) {
	t.Parallel()
	dir, err := filepath.Abs(filepath.Join("..", "..", "testdata", "calc"))
	if err != nil {
		t.Fatal(err)
	}
	pkgs, err := Run(context.Background(), Options{Dir: dir, Patterns: []string{"."}, Workers: 2, Verify: 100, MemoryLimit: 1 << 30})
	if err != nil {
		t.Fatal(err)
	}
	if len(pkgs) != 1 {
		t.Fatalf("got %d packages, want 1", len(pkgs))
	}
	counts := map[Status]int{}
	byPlace := map[string]Mutant{}
	for _, m := range pkgs[0].Mutants {
		counts[m.Status]++
		byPlace[place(m)] = m
	}
	want := map[Status]int{Killed: 20, Lived: 2, NotCovered: 2, TimedOut: 1}
	for status, n := range want {
		if counts[status] != n {
			t.Errorf("%s: got %d, want %d (all: %v)", status, counts[status], n, counts)
		}
	}
	cases := []struct {
		name    string
		place   string
		status  Status
		rebuilt bool
	}{
		{"an unchecked boundary lives", "13:7 CONDITIONALS_BOUNDARY", Lived, false},
		{"a checked negation is killed", "13:7 CONDITIONALS_NEGATION", Killed, false},
		{"an endless loop is stopped by its own run count", "74:4 INCREMENT_DECREMENT", TimedOut, false},
		{"a constant declaration is rebuilt and reached by every test", "9:17 ARITHMETIC_BASE", Killed, true},
		{"a typed constant operand is switched", "56:31 ARITHMETIC_BASE", Killed, false},
		{"a function no test calls is not covered", "81:10 ARITHMETIC_BASE", NotCovered, false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			m, ok := byPlace[c.place]
			if !ok {
				t.Fatalf("no mutant at %s", c.place)
			}
			if m.Status != c.status || m.Rebuilt != c.rebuilt {
				t.Errorf("got %s rebuilt=%v, want %s rebuilt=%v", m.Status, m.Rebuilt, c.status, c.rebuilt)
			}
		})
	}
}

func place(m Mutant) string {
	return fmt.Sprintf("%d:%d %s", m.Line, m.Column, m.Kind)
}
