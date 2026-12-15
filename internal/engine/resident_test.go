package engine

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"math"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/nao1215/gomagi/internal/gotool"
	"github.com/nao1215/gomagi/internal/load"
	"github.com/nao1215/gomagi/internal/mutant"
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
		{"generated file", serveName, true, true},
		{"rewritten main", "main_test.go", true, true},
		// The compiler names the file the overlay put in place of main_test.go.
		{"rewritten main as compiled", "/tmp/gomagi-1/p0/src/serving_main_test.go", true, true},
		{"other file", "p.go", true, false},
		{"other serving_ file", "serving_other_test.go", true, false},
		{"not serving", serveName, false, false},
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

// residentProtocolToken is captured before gomagi's generated TestMain runs.
// Only the fixture child consumes GOMAGI_SERVE here: otherwise that TestMain
// would read its requests before TestResidentProtocolProcess can read them.
var residentProtocolToken = residentProtocolEnv()

func residentProtocolEnv() string {
	if os.Getenv("GOMAGI_RESIDENT_FIXTURE") != "1" {
		return ""
	}
	token := os.Getenv(schemata.EnvServe)
	if err := os.Unsetenv(schemata.EnvServe); err != nil {
		panic(fmt.Errorf("isolate the resident fixture protocol: %w", err))
	}
	return token
}

func TestResidentProtocolEnvironment(t *testing.T) {
	for _, c := range []struct {
		name, fixture, wantToken string
		wantServe                bool
	}{
		{"outer harness retains its token", "", "", true},
		{"fixture consumes its token", "1", "worker-token", false},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Setenv("GOMAGI_RESIDENT_FIXTURE", c.fixture)
			t.Setenv(schemata.EnvServe, "worker-token")
			if got := residentProtocolEnv(); got != c.wantToken {
				t.Errorf("fixture token = %q, want %q", got, c.wantToken)
			}
			serve, present := os.LookupEnv(schemata.EnvServe)
			if present != c.wantServe || (present && serve != "worker-token") {
				t.Errorf("outer serving token = %q, present = %t", serve, present)
			}
		})
	}
}

// TestResidentProtocolProcess is a child test binary that speaks the serving
// protocol. Its requests model passing, failing and interrupted tests without
// compiling a separate fixture for each case.
func TestResidentProtocolProcess(t *testing.T) {
	if os.Getenv("GOMAGI_RESIDENT_FIXTURE") != "1" {
		return
	}
	if residentProtocolToken == "" {
		t.Fatal("the fixture child has no serving token")
	}
	requests := os.NewFile(3, "requests")
	t.Cleanup(func() {
		if err := requests.Close(); err != nil {
			t.Error(err)
		}
	})
	decoder := json.NewDecoder(requests)
	for {
		var req gotool.WorkerRequest
		if err := decoder.Decode(&req); errors.Is(err, io.EOF) {
			return
		} else if err != nil {
			t.Fatal(err)
		}
		for _, kv := range req.Set {
			key, value, _ := strings.Cut(kv, "=")
			t.Setenv(key, value)
		}
		for _, key := range req.Unset {
			if err := os.Unsetenv(key); err != nil {
				t.Fatal(err)
			}
		}
		if req.Log != "" {
			f, err := os.OpenFile(req.Log, os.O_WRONLY|os.O_APPEND, 0o600)
			if err != nil {
				t.Fatal(err)
			}
			_, writeErr := f.WriteString("# test log\ngetenv GOMAGI_ACTIVE\n")
			if err := errors.Join(writeErr, f.Close()); err != nil {
				t.Fatal(err)
			}
		}
		code := 0
		switch req.Test {
		case "TestSlow":
			time.Sleep(100 * time.Millisecond)
		case "TestTimeout":
			time.Sleep(time.Minute)
		case "TestEndless":
			os.Exit(schemata.ExitEndless)
		case "TestPanic":
			if _, err := fmt.Fprintln(os.Stdout, "--- FAIL: TestPanic (0.00s)"); err != nil {
				t.Fatal(err)
			}
			os.Exit(2)
		case "TestMalformed":
			if _, err := fmt.Fprintln(os.Stdout, residentProtocolToken+" invalid"); err != nil {
				t.Fatal(err)
			}
			continue
		case "TestFails":
			if os.Getenv(schemata.EnvActive) != "0" {
				code = 1
			}
		case "TestAlwaysFails":
			code = 1
		}
		if code != 0 {
			if _, err := fmt.Fprintf(os.Stdout, "--- FAIL: %s (0.00s)\n", req.Test); err != nil {
				t.Fatal(err)
			}
		}
		if _, err := fmt.Fprintf(os.Stdout, "ran %s active=%s extra=%s\n%s %d 1\n", req.Test, os.Getenv(schemata.EnvActive), os.Getenv("GOMAGI_FIXTURE_EXTRA"), residentProtocolToken, code); err != nil {
			t.Fatal(err)
		}
	}
}

func residentFixture(t *testing.T) *unit {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("serving requires an inherited file descriptor")
	}
	bin, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	u := &unit{residents: residents{longest: time.Second, start: gotool.Run{Bin: bin, Args: []string{"-test.run=^TestResidentProtocolProcess$"}, Env: []string{"GOMAGI_RESIDENT_FIXTURE=1"}}}}
	t.Cleanup(func() {
		if err := u.residents.close(); err != nil {
			t.Error(err)
		}
	})
	return u
}

func TestSurvivorResidentOutcomes(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		name, test                                           string
		provisional, passed, decided, marked, ended, wantErr bool
		tried                                                int
	}{
		{name: "pass needs a fresh process", test: "TestPass", passed: true, tried: 1},
		{name: "provisional pass", test: "TestPass", provisional: true, passed: true, decided: true, marked: true, tried: 1},
		{name: "confirmed kill", test: "TestFails", decided: true, tried: 1},
		{name: "failure is not a provisional pass", test: "TestFails", provisional: true, decided: true, tried: 1},
		{name: "broken process cannot decide", test: "TestAlwaysFails", tried: 1},
		{name: "panic requires fresh process", test: "TestPanic", ended: true, tried: 1},
		{name: "endless mutant", test: "TestEndless", decided: true, tried: 1},
		{name: "timeout", test: "TestTimeout", decided: true, tried: 1},
		{name: "protocol error is not charged", test: "TestMalformed", provisional: true, wantErr: true},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			u := residentFixture(t)
			ctx, mark := t.Context(), false
			if c.provisional {
				ctx = provisionally(ctx, &mark)
			}
			res, decided, err := u.residentRun(ctx, gotool.Run{Resident: []string{c.test}, Env: []string{schemata.EnvActive + "=7"}, Timeout: 2 * time.Second}, 7)
			if (err != nil) != c.wantErr || decided != c.decided || res.Passed != c.passed || mark != c.marked {
				t.Fatalf("result=%+v decided=%t mark=%t err=%v", res, decided, mark, err)
			}
			if u.residents.tried != c.tried || u.residents.endedOne(7) != c.ended {
				t.Errorf("tried=%d ended=%t", u.residents.tried, u.residents.endedOne(7))
			}
			if c.ended && !reflect.DeepEqual(u.residents.takeFailed(7), []string{"TestPanic"}) {
				t.Error("lost the failed test from the interrupted process")
			}
		})
	}
}

func TestSurvivorResidentRunsEveryPassingTest(t *testing.T) {
	t.Parallel()
	u := residentFixture(t)
	run := gotool.Run{Resident: []string{"TestSlow", "TestPass"}, Env: []string{schemata.EnvActive + "=9", "GOMAGI_FIXTURE_EXTRA=old"}, Timeout: 5 * time.Second}
	res, decided, err := u.residentRun(t.Context(), run, 9)
	if err != nil || decided || !res.Passed || res.Elapsed < 100*time.Millisecond || !strings.Contains(string(res.Output), "ran TestSlow") || !strings.Contains(string(res.Output), "ran TestPass") {
		t.Fatalf("result=%+v decided=%t err=%v", res, decided, err)
	}
	run.Resident, run.Env = []string{"TestPass"}, []string{schemata.EnvActive + "=10"}
	res, _, err = u.residentRun(t.Context(), run, 10)
	if err != nil || !res.Passed || !strings.Contains(string(res.Output), "active=10 extra=\n") {
		t.Fatalf("reused process retained old environment: %+v, %v", res, err)
	}
}

func TestSurvivorResidentEligibility(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		name        string
		duration    time.Duration
		ended, want bool
	}{
		{"at limit", time.Second, false, true}, {"over limit", time.Second + 1, false, false}, {"previously ended", 0, true, false},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			u := residentFixture(t)
			u.tests, u.duration = []string{"TestPass"}, []time.Duration{c.duration}
			if c.ended {
				u.residents.noteEnder(3, nil)
			}
			res, _, err := u.residentRun(t.Context(), gotool.Run{Resident: []string{"TestPass"}, Timeout: 5 * time.Second}, 3)
			if err != nil || res.Passed != c.want || (u.residents.tried == 1) != c.want {
				t.Fatalf("result=%+v tried=%d err=%v", res, u.residents.tried, err)
			}
		})
	}
}

func TestSurvivorResidentLogs(t *testing.T) {
	t.Parallel()
	for _, name := range []string{"TestPass", "TestEndless", "TestTimeout", "TestMalformed", "TestPanic"} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			u := residentFixture(t)
			rs := &u.residents
			rs.logs = t.TempDir()
			var logs []string
			rs.logged = func(log string, mutant int) {
				if mutant != 6 {
					t.Errorf("logged mutant %d", mutant)
				}
				logs = append(logs, log)
			}
			p := rs.take(t.Context())
			if p == nil {
				t.Fatal("worker did not start")
			}
			defer rs.put(p, false)
			res, alive, err := rs.runLogged(t.Context(), p, name, nil, 2*time.Second, 6)
			interrupted := name == "TestEndless" || name == "TestTimeout"
			if (err != nil) != (name == "TestMalformed") || alive != (name == "TestPass") || (len(logs) == 1) != !interrupted {
				t.Fatalf("result=%+v alive=%t logs=%v err=%v", res, alive, logs, err)
			}
			if interrupted {
				if _, err := os.Stat(filepath.Join(rs.logs, "testlog-served-1")); !errors.Is(err, os.ErrNotExist) {
					t.Fatalf("interrupted log: %v", err)
				}
				return
			}
			if name == "TestPass" {
				if _, _, err := rs.runLogged(t.Context(), p, name, nil, time.Second, 6); err != nil {
					t.Fatal(err)
				}
				if len(logs) != 2 || logs[0] == logs[1] {
					t.Fatalf("logs overwritten: %v", logs)
				}
			}
			for _, log := range logs {
				b, err := os.ReadFile(log) // #nosec G304 -- runLogged created this file under t.TempDir.
				if err != nil || string(b) != "# test log\ngetenv GOMAGI_ACTIVE\n" {
					t.Fatalf("log %q: %q, %v", log, b, err)
				}
			}
		})
	}
}

func TestSurvivorResidentZeroTimeoutAndLogFailure(t *testing.T) {
	t.Parallel()
	p := &resident{}
	res, alive, err := p.run(t.Context(), "TestPass", nil, 0, "")
	if err != nil || alive || !res.TimedOut {
		t.Fatalf("zero budget: %+v %t %v", res, alive, err)
	}
	rs := &residents{logs: filepath.Join(t.TempDir(), "missing")}
	if _, _, err := rs.runLogged(t.Context(), p, "TestPass", nil, time.Second, 1); err == nil {
		t.Fatal("missing log directory accepted")
	}
}

func TestSurvivorResidentRecycling(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		name                 string
		runs                 int
		keep, stop, retained bool
	}{
		{"before limit", residentRuns - 1, true, false, true},
		{"at limit", residentRuns, true, false, false},
		{"discard", 1, false, false, false},
		{"serving stopped", 1, true, true, false},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			u := residentFixture(t)
			rs := &u.residents
			p := rs.take(t.Context())
			if p == nil {
				t.Fatal("worker did not start")
			}
			for range c.runs {
				if res, alive, err := p.run(t.Context(), "TestPass", nil, 5*time.Second, ""); err != nil || !alive || !res.Passed {
					rs.put(p, false)
					t.Fatalf("run: %+v %t %v", res, alive, err)
				}
			}
			if c.stop {
				rs.stop(nil)
			}
			rs.put(p, c.keep)
			if (len(rs.idle) == 1) != c.retained {
				t.Errorf("retained %d workers", len(rs.idle))
			}
		})
	}
}

func TestSurvivorServeOverlayWithTestMain(t *testing.T) {
	t.Parallel()
	if runtime.GOOS == "windows" {
		t.Skip("serving requires an inherited file descriptor")
	}
	const main = "package p\nimport \"testing\"\nfunc TestMain(m *testing.M) { m.Run() }\n"
	for _, c := range []struct {
		name                                   string
		ownMain, disabled, broken, empty, want bool
	}{
		{name: "generated main", want: true},
		{name: "existing main", ownMain: true, want: true},
		{name: "disabled", disabled: true},
		{name: "broken build", broken: true},
		{name: "no rewrites", empty: true},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			dir, work := t.TempDir(), t.TempDir()
			write(t, filepath.Join(dir, "a_test.go"), "package p\n")
			mainPath := filepath.Join(dir, "z_test.go")
			if c.ownMain {
				write(t, mainPath, main)
			}
			if err := os.Mkdir(filepath.Join(work, "src"), 0o700); err != nil {
				t.Fatal(err)
			}
			file := filepath.Join(dir, "p.go")
			u := &unit{pkg: &load.Package{Dir: dir, Sources: map[string][]byte{file: []byte("package p\n")}}, work: work, serveBroken: c.broken}
			overlay := gotool.Overlay{}
			if !c.empty {
				overlay[file] = "rewritten.go"
			}
			if err := newRunner(Options{noServe: c.disabled}, "", 1).addServe(u, overlay); err != nil {
				t.Fatal(err)
			}
			if u.serving != c.want {
				t.Fatalf("serving=%t", u.serving)
			}
			if !c.want {
				if overlay[filepath.Join(dir, serveName)] != "" {
					t.Fatal("disabled serving changed overlay")
				}
				return
			}
			generated, err := os.ReadFile(overlay[filepath.Join(dir, serveName)])
			if err != nil {
				t.Fatal(err)
			}
			if strings.Contains(string(generated), "func TestMain(") == c.ownMain {
				t.Fatal("generated main conflicts with package main")
			}
			if c.ownMain {
				rewritten, err := os.ReadFile(overlay[mainPath])
				if err != nil || !strings.Contains(string(rewritten), "_gomagiServeRun(m)") || u.serveMain != "z_test.go" {
					t.Fatalf("main=%s name=%q err=%v", rewritten, u.serveMain, err)
				}
				original, err := os.ReadFile(mainPath) // #nosec G304 -- mainPath is a fixed filename under t.TempDir.
				if err != nil || string(original) != main {
					t.Fatal("original TestMain changed")
				}
			}
		})
	}
	dir := t.TempDir()
	write(t, filepath.Join(dir, "a_test.go"), main)
	write(t, filepath.Join(dir, "b_test.go"), main)
	if _, ok := canServe(dir); ok {
		t.Fatal("two TestMain declarations accepted")
	}
}

func TestSurvivorServeStartupEconomics(t *testing.T) {
	t.Parallel()
	if runtime.GOOS == "windows" {
		t.Skip("shell fixture")
	}
	bin := writeScript(t, "exit 0")
	// The coverage build writes an empty profile for the run of no test
	// that finds the mutants the package reaches as it initializes.
	cover := writeScript(t, `while [ $# -gt 0 ]; do [ "$1" = -test.coverprofile ] && echo "mode: count" > "$2"; shift; done; exit 0`)
	broken := writeScript(t, failing("init"))
	for _, c := range []struct {
		name            string
		median          time.Duration
		always, enabled bool
		longest         time.Duration
		coverBin        string
	}{
		{"startup dominates", time.Nanosecond, false, true, 2 * time.Nanosecond, cover},
		{"tests dominate", time.Hour, false, false, 2 * time.Hour, cover},
		{"no timed tests", 0, false, false, 0, cover},
		{"forced", time.Hour, true, true, time.Duration(math.MaxInt64), cover},
		{"initialization fails with coverage", time.Nanosecond, false, false, 2 * time.Nanosecond, broken},
		// A TestMain may return before m.Run() when no test is selected,
		// and then no profile tells what initialization reaches.
		{"no profile", time.Nanosecond, false, false, 2 * time.Nanosecond, bin},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			u := scriptUnit(bin, []string{"TestA"})
			u.coverBin, u.work = c.coverBin, t.TempDir()
			u.duration[0] = c.median
			u.residents.start = gotool.Run{Bin: bin}
			if err := newRunner(Options{serveAlways: c.always}, "", 1).decideServe(t.Context(), u); err != nil {
				t.Fatal(err)
			}
			if (u.residents.start.Bin != "") != c.enabled || u.residents.empty <= 0 || u.residents.longest != c.longest {
				t.Errorf("enabled=%t empty=%v longest=%v", u.residents.start.Bin != "", u.residents.empty, u.residents.longest)
			}
		})
	}
	if got := medianRun([]time.Duration{0, 1, 2}, []bool{false, false, false}); got != 2 {
		t.Errorf("median including unmeasured tests=%v", got)
	}
}

// TestFindInitKeepsInitializersFromServing: coverage records no block for
// an expression of a package variable's initializer, as in var t = a + b,
// so the mutants of such a site never run served even with an empty
// profile; the mutants of a site no profile reaches do.
func TestFindInitKeepsInitializersFromServing(t *testing.T) {
	t.Parallel()
	if runtime.GOOS == "windows" {
		t.Skip("shell fixture")
	}
	bin := writeScript(t, "exit 0")
	cover := writeScript(t, `while [ $# -gt 0 ]; do [ "$1" = -test.coverprofile ] && echo "mode: count" > "$2"; shift; done; exit 0`)
	u := scriptUnit(bin, []string{"TestA"}, []int{0}, []int{0})
	u.coverBin, u.work = cover, t.TempDir()
	u.sites[0] = mutant.Site{Init: true, Mutants: []mutant.Mutant{{ID: 1}, {ID: 2}}}
	u.sites[1] = mutant.Site{Mutants: []mutant.Mutant{{ID: 3}}}
	u.residents.start = gotool.Run{Bin: bin}
	if err := newRunner(Options{serveAlways: true}, "", 1).decideServe(t.Context(), u); err != nil {
		t.Fatal(err)
	}
	if want := map[int]bool{1: true, 2: true}; !maps.Equal(u.residents.init, want) {
		t.Errorf("mutants kept from serving %v, want %v", u.residents.init, want)
	}
}
