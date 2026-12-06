package engine

import (
	"errors"
	"reflect"
	"testing"
	"time"

	"github.com/nao1215/gomagi/internal/gotool"
	"github.com/nao1215/gomagi/internal/schemata"
)

func TestResidentAccountingAtTheTrialBoundary(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name                string
		tried               int
		saved, alone, spent time.Duration
		decided, stop       bool
		want                time.Duration
	}{
		{"before trial", 98, 0, 10, 20, true, false, -10},
		{"loss at trial", 99, 0, 10, 20, true, true, -10},
		{"break even", 99, 10, 10, 20, true, false, 0},
		{"profitable", 100, 0, 20, 10, true, false, 10},
		{"undecided costs its whole time", 99, 10, 100, 20, false, true, -10},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			rs := residents{start: gotool.Run{Bin: "p.test"}, tried: c.tried, saved: c.saved}
			rs.account(c.alone, c.spent, c.decided)
			if (rs.start.Bin == "") != c.stop || rs.saved != c.want || rs.tried != c.tried+1 {
				t.Errorf("account = bin %q, saved %v, tried %d", rs.start.Bin, rs.saved, rs.tried)
			}
		})
	}
}

func TestAloneChargesOneStartAndEachTestsWork(t *testing.T) {
	t.Parallel()
	u := &unit{tests: []string{"TestFast", "TestA", "TestB"}, duration: []time.Duration{time.Millisecond, 10 * time.Millisecond, 20 * time.Millisecond}, residents: residents{empty: 5 * time.Millisecond}}
	for _, c := range []struct {
		names []string
		want  time.Duration
	}{
		{nil, 5 * time.Millisecond}, {[]string{"TestA"}, 10 * time.Millisecond}, {[]string{"TestA", "TestB"}, 25 * time.Millisecond}, {[]string{"TestFast", "TestB", "Unknown"}, 20 * time.Millisecond},
	} {
		if got := u.alone(c.names); got != c.want {
			t.Errorf("alone(%v)=%v, want %v", c.names, got, c.want)
		}
	}
}

func TestDropServeOnlyForServingCompileErrors(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		name, file    string
		serving, want bool
	}{
		{"generated file", serveName, true, true}, {"rewritten main", "main_test.go", true, true}, {"other file", "p.go", true, false}, {"not serving", serveName, false, false},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			u := &unit{serving: c.serving, serveMain: "main_test.go"}
			got := dropServe(u, []gotool.CompileError{{File: c.file}})
			if got != c.want || u.serveBroken != c.want || u.serving != (c.serving && !c.want) {
				t.Errorf("dropServe=%t, serving=%t, broken=%t", got, u.serving, u.serveBroken)
			}
		})
	}
}

func TestResidentSelectionAndActiveEnvironment(t *testing.T) {
	t.Parallel()
	u := &unit{tests: []string{"TestA", "TestB", "TestC"}, duration: make([]time.Duration, 3)}
	groups := []int{2, 0}
	if got := residentTests(false, u, groups); !reflect.DeepEqual(got, []string{"TestA", "TestC"}) {
		t.Errorf("resident tests=%v", got)
	}
	if got := residentTests(true, u, groups); got != nil {
		t.Errorf("matrix resident tests=%v", got)
	}
	if !reflect.DeepEqual(groups, []int{2, 0}) {
		t.Errorf("selection changed input=%v", groups)
	}
	env := []string{"OTHER=1", schemata.EnvActive + "=3", schemata.EnvActive + "_EXTRA=4", schemata.EnvActive + "=5"}
	want := []string{"OTHER=1", schemata.EnvActive + "_EXTRA=4", schemata.EnvActive + "=7"}
	if got := withActive(env, 7); !reflect.DeepEqual(got, want) {
		t.Errorf("environment=%v, want %v", got, want)
	}
	if env[1] != schemata.EnvActive+"=3" {
		t.Errorf("input environment changed=%v", env)
	}
}

func TestResidentsRetainErrorsAndFailures(t *testing.T) {
	t.Parallel()
	rs := &residents{start: gotool.Run{Bin: "p.test"}}
	rs.noteEnder(2, []string{"TestA"})
	rs.noteEnder(3, nil)
	if !rs.endedOne(2) || !rs.endedOne(3) || rs.endedOne(4) {
		t.Error("ended mutant IDs not retained independently")
	}
	if got := rs.takeFailed(2); !reflect.DeepEqual(got, []string{"TestA"}) {
		t.Errorf("failed=%v", got)
	}
	if rs.takeFailed(2) != nil || rs.takeFailed(3) != nil || !rs.endedOne(2) {
		t.Error("failures must be consumed once while ended ID remains")
	}
	first, second := errors.New("first"), errors.New("second")
	rs.stop(first)
	rs.stop(nil)
	rs.stop(second)
	err := rs.close()
	if !errors.Is(err, first) || !errors.Is(err, second) || rs.start.Bin != "" {
		t.Errorf("close=%v, start=%q", err, rs.start.Bin)
	}
}
