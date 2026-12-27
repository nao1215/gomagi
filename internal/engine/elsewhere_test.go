package engine

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/nao1215/gomagi/internal/coverage"
	"github.com/nao1215/gomagi/internal/gotool"
	"github.com/nao1215/gomagi/internal/load"
	"github.com/nao1215/gomagi/internal/mutant"
)

// runElsewhereFixture runs the elsewhere fixture, whose package limit has
// survivors that the tests of price, which imports it, kill, and returns
// limit's mutants by place and change with the package each was killed in.
func runElsewhereFixture(t *testing.T, skipSuite bool) (map[string]string, []string) {
	t.Helper()
	return runElsewhereIn(t, copyFixture(t, "elsewhere"), Options{SkipSuite: skipSuite})
}

// runElsewhereIn runs gomagi with o on the copy of the elsewhere fixture in
// dir, as runElsewhereFixture does.
func runElsewhereIn(t *testing.T, dir string, o Options) (map[string]string, []string) {
	t.Helper()
	defer slot()()
	var progress notes
	o.Dir, o.Patterns, o.Workers, o.MemoryLimit, o.Observer = dir, []string{"./..."}, 2, 1<<30, &progress
	pkgs, err := Run(context.Background(), o)
	if err != nil {
		t.Fatalf("%v\n%s", err, strings.Join(progress.lines, "\n"))
	}
	got := map[string]string{}
	for _, p := range pkgs {
		if p.ImportPath != "example.com/elsewhere/limit" {
			continue
		}
		for _, m := range p.Mutants {
			got[place(m)+" "+m.To] = strings.TrimSpace(string(m.Status) + " " + m.KilledIn + " " + strings.Join(m.KilledBy, ","))
		}
	}
	return got, progress.lines
}

// elsewhereWant is what runElsewhereFixture returns without --covering-only.
var elsewhereWant = map[string]string{
	// Sum(0, 0) is 0 with a subtraction too; price's tests add others.
	"8:11 ARITHMETIC_BASE -": "KILLED example.com/elsewhere/price TestDiscount",
	// No test of limit calls Floor; price's tests do, and a floor at
	// the same value gives the same price.
	"14:17 CONDITIONALS_BOUNDARY <=": "NOT COVERED",
	"14:17 CONDITIONALS_NEGATION >=": "KILLED example.com/elsewhere/price TestDiscount",
}

func TestRunKillsSurvivorsWithTheTestsOfAnImporter(t *testing.T) {
	t.Parallel()
	got, progress := runElsewhereFixture(t, false)
	if !maps.Equal(got, elsewhereWant) {
		t.Errorf("got %v, want %v", got, elsewhereWant)
	}
	note := "2 mutants that the tests of their own package let live or never reached were killed by the tests of another package"
	if !slices.Contains(progress, note) {
		t.Errorf("the progress lacks %q:\n%s", note, strings.Join(progress, "\n"))
	}
}

func TestImporterCanKillPackageInitializer(t *testing.T) {
	t.Parallel()
	dir := copyFixture(t, "elsewhere")
	for name, src := range map[string]string{
		"limit/initial.go": "package limit\nvar n = 2\nvar Price = n + 3\n",
		"price/price_test.go": `package price_test
import (
	"testing"
	"example.com/elsewhere/limit"
)
func TestInitialPrice(t *testing.T) {
	if limit.Price != 5 {
		t.Fatal(limit.Price)
	}
}
`,
	} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(src), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	include := func(file string, _ int) bool { return filepath.Base(file) == "initial.go" }
	for _, c := range []struct {
		coveringOnly bool
		want         string
	}{
		{false, "KILLED example.com/elsewhere/price TestInitialPrice"},
		{true, "LIVED"},
	} {
		got, _ := runElsewhereIn(t, dir, Options{Include: include, SkipSuite: c.coveringOnly})
		if len(got) != 1 || got["3:15 ARITHMETIC_BASE -"] != c.want {
			t.Errorf("covering-only %t: got %v, want %s", c.coveringOnly, got, c.want)
		}
	}
}

// TestImporterCanKillAMutantCompiledOnItsOwn: the element of a map takes
// no address, so the mutant of counts[k]++ is compiled alone and no shared
// binary switches it. The tests of an importer that reach it still run
// with it, in a binary of theirs compiled with that one mutant. A constant
// expression has no coverage to tell which tests reach it, and its mutant
// stays with the tests of its own package.
func TestImporterCanKillAMutantCompiledOnItsOwn(t *testing.T) {
	t.Parallel()
	dir := copyFixture(t, "elsewhere")
	for name, src := range map[string]string{
		"limit/rate.go": `package limit

// Rate is what a unit costs.
const Rate = 2 + 3

var counts = map[string]int{}

// Count adds one to the count of k and returns it.
func Count(k string) int {
	counts[k]++
	return counts[k]
}
`,
		"price/price_test.go": `package price_test
import (
	"testing"
	"example.com/elsewhere/limit"
)
func TestRate(t *testing.T) {
	if limit.Rate != 5 {
		t.Fatal(limit.Rate)
	}
}
func TestCount(t *testing.T) {
	if got := limit.Count("a"); got != 1 {
		t.Fatal(got)
	}
}
`,
	} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(src), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	include := func(file string, _ int) bool { return filepath.Base(file) == "rate.go" }
	for _, c := range []struct {
		coveringOnly bool
		want         map[string]string
	}{
		{false, map[string]string{"4:16 ARITHMETIC_BASE -": "LIVED", "10:11 INCREMENT_DECREMENT --": "KILLED example.com/elsewhere/price TestCount"}},
		{true, map[string]string{"4:16 ARITHMETIC_BASE -": "LIVED", "10:11 INCREMENT_DECREMENT --": "NOT COVERED"}},
	} {
		got, _ := runElsewhereIn(t, dir, Options{Include: include, SkipSuite: c.coveringOnly})
		if !maps.Equal(got, c.want) {
			t.Errorf("covering-only %t: got %v, want %v", c.coveringOnly, got, c.want)
		}
	}
}

// Both audit and price kill Sum, but only price kills a mutant of Floor.
// Count the actual mutants price sees, including when audit stops killing
// Sum and the cached result of price must no longer leave it out.
func TestRunSkipsSurvivorsKilledByAnEarlierImporter(t *testing.T) {
	t.Parallel()
	dir := copyFixture(t, "elsewhere")
	audit := filepath.Join(dir, "audit")
	if err := os.Mkdir(audit, 0o750); err != nil {
		t.Fatal(err)
	}
	check := func(b int) {
		t.Helper()
		src := fmt.Sprintf(`package audit

import (
	"testing"
	"example.com/elsewhere/limit"
)

func TestSum(t *testing.T) {
	if limit.Sum(1, %d) != %d {
		t.Error("wrong sum")
	}
}
`, b, 1+b)
		if err := os.WriteFile(filepath.Join(audit, "audit_test.go"), []byte(src), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	check(2)
	log := t.TempDir()
	src := fmt.Sprintf(`package price

import (
	"os"
	"path/filepath"
	"testing"

	"example.com/elsewhere/limit"
)

func TestCount(t *testing.T) {
	_ = limit.Floor(limit.Sum(10, -3), 0)
	if id := os.Getenv("GOMAGI_ACTIVE"); id != "" {
		if err := os.WriteFile(filepath.Join(%q, id), nil, 0o600); err != nil {
			t.Fatal(err)
		}
	}
}
`, log)
	if err := os.WriteFile(filepath.Join(dir, "price", "count_test.go"), []byte(src), 0o600); err != nil {
		t.Fatal(err)
	}
	run := func(opts Options, want int) map[string]string {
		t.Helper()
		got, progress := runElsewhereIn(t, dir, opts)
		files, err := os.ReadDir(log)
		if err != nil {
			t.Fatal(err)
		}
		if len(files) != want {
			t.Errorf("price ran %d distinct mutants, want %d\n%s", len(files), want, strings.Join(progress, "\n"))
		}
		for _, f := range files {
			if err := os.Remove(filepath.Join(log, f.Name())); err != nil {
				t.Fatal(err)
			}
		}
		return got
	}
	want := maps.Clone(elsewhereWant)
	want["8:11 ARITHMETIC_BASE -"] = "KILLED example.com/elsewhere/audit TestSum"
	slow := run(Options{allTesters: true}, 3)
	if !maps.Equal(slow, want) {
		t.Fatalf("all testers: got %v, want %v", slow, want)
	}
	if fast := run(Options{}, 2); !maps.Equal(fast, slow) {
		t.Errorf("got %v, all testers gave %v", fast, slow)
	}
	cached := Options{CacheDir: t.TempDir()}
	for _, n := range []int{2, 0} {
		if fast := run(cached, n); !maps.Equal(fast, slow) {
			t.Errorf("with cache: got %v, all testers gave %v", fast, slow)
		}
	}
	check(0)
	if again := run(cached, 1); !maps.Equal(again, elsewhereWant) {
		t.Errorf("after audit changed: got %v, want %v", again, elsewhereWant)
	}
}

// A tester that could not guard its directory still has to let the next
// tester proceed. A canceled run need not wait for a tester that never ran.
func TestRunPairWithMissingTester(t *testing.T) {
	t.Parallel()
	r := &runner{}
	pairs := map[string][]elsewherePair{}
	r.addPairs(pairs, 0, []gotool.TestDeps{{ImportPath: "a"}, {ImportPath: "b"}, {ImportPath: "c"}})
	pr := &pairs["b"][0]
	pr.err = errors.New("cannot guard b")
	pairs["a"][0].after <- map[int]bool{7: true}
	r.runPair(t.Context(), Package{}, pr)
	select {
	case killed := <-pairs["c"][0].before:
		if !maps.Equal(killed, map[int]bool{7: true}) {
			t.Errorf("c received %v, want a's kill", killed)
		}
	default:
		t.Fatal("b did not pass the kills on to c")
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	done := make(chan struct{})
	go func() {
		defer close(done)
		r.runPair(ctx, Package{}, &pairs["c"][0])
	}()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("a canceled run waited for an earlier tester")
	}
}

// TestRunKillsElsewhereAlikeFromTheCache: price's result comes from the
// cache the second time, so its tests are not measured then; the survivors
// of limit still run only the tests of price that reach them. TestAudit
// reaches nothing of limit and fails with any mutant, so a run of it would
// kill all three.
func TestRunKillsElsewhereAlikeFromTheCache(t *testing.T) {
	t.Parallel()
	dir, cache := copyFixture(t, "elsewhere"), t.TempDir()
	for _, run := range []string{"first", "cached"} {
		got, progress := runElsewhereIn(t, dir, Options{CacheDir: cache})
		if !maps.Equal(got, elsewhereWant) {
			t.Errorf("%s run: got %v, want %v\n%s", run, got, elsewhereWant, strings.Join(progress, "\n"))
		}
	}
}

// TestRunReadsTheRunsOfSurvivorsElsewhereFromTheCache: with both results
// read back from the cache, the outcome of running limit's survivors with
// price's tests is read back too, so an emptied entry leaves them as they
// were; once what those runs read or price's code changes, they run again.
func TestRunReadsTheRunsOfSurvivorsElsewhereFromTheCache(t *testing.T) {
	t.Parallel()
	dir, cache := copyFixture(t, "elsewhere"), t.TempDir()
	runElsewhereIn(t, dir, Options{CacheDir: cache})
	stored, err := filepath.Glob(filepath.Join(cache, "elsewhere-*.json"))
	if err != nil || len(stored) != 1 {
		t.Fatalf("stored runs elsewhere: %v %v", stored, err)
	}
	b, err := os.ReadFile(stored[0])
	if err != nil {
		t.Fatal(err)
	}
	var e elsewhereEntry
	if err := json.Unmarshal(b, &e); err != nil || e.InputsHash == "" {
		t.Fatalf("stored entry %s: %v", b, err)
	}
	killed := slices.Sorted(maps.Keys(e.Kills))
	if len(killed) != 2 {
		t.Fatalf("stored kills %v, want two", e.Kills)
	}
	e.Kills = map[int][]string{}
	if b, err = json.Marshal(e); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(stored[0], b, 0o600); err != nil {
		t.Fatal(err)
	}
	unkilled := map[string]string{"8:11 ARITHMETIC_BASE -": "LIVED", "14:17 CONDITIONALS_BOUNDARY <=": "NOT COVERED", "14:17 CONDITIONALS_NEGATION >=": "NOT COVERED"}
	got, progress := runElsewhereIn(t, dir, Options{CacheDir: cache})
	if !maps.Equal(got, unkilled) {
		t.Errorf("cached run: got %v, want %v\n%s", got, unkilled, strings.Join(progress, "\n"))
	}
	// One mutant to run again runs, and only it: the other stays as stored.
	e.Again = killed[:1]
	if b, err = json.Marshal(e); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(stored[0], b, 0o600); err != nil {
		t.Fatal(err)
	}
	got, progress = runElsewhereIn(t, dir, Options{CacheDir: cache})
	if n := countValues(got, "KILLED example.com/elsewhere/price TestDiscount"); n != 1 {
		t.Errorf("one to run again: %d killed by price, want 1: %v\n%s", n, got, strings.Join(progress, "\n"))
	}
	if b, err = os.ReadFile(stored[0]); err != nil {
		t.Fatal(err)
	}
	var again elsewhereEntry
	if err := json.Unmarshal(b, &again); err != nil || len(again.Again) != 0 || len(again.Kills) != 1 {
		t.Errorf("entry after running again: %s %v", b, err)
	}
	// What the runs read differs from what is stored: they run again.
	e.InputsHash = "stale"
	if b, err = json.Marshal(e); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(stored[0], b, 0o600); err != nil {
		t.Fatal(err)
	}
	if got, progress := runElsewhereIn(t, dir, Options{CacheDir: cache}); !maps.Equal(got, elsewhereWant) {
		t.Errorf("changed inputs: got %v, want %v\n%s", got, elsewhereWant, strings.Join(progress, "\n"))
	}
	f := filepath.Join(dir, "price", "price.go")
	src, err := os.ReadFile(f) // #nosec G304 -- a file of the fixture copy
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(f, append(src, "\n// changed\n"...), 0o600); err != nil { // #nosec G703 -- a file of the fixture copy
		t.Fatal(err)
	}
	if got, progress := runElsewhereIn(t, dir, Options{CacheDir: cache}); !maps.Equal(got, elsewhereWant) {
		t.Errorf("after a change: got %v, want %v\n%s", got, elsewhereWant, strings.Join(progress, "\n"))
	}
}

// TestRunRunsSurvivorsElsewhereAgainAfterThePackagesReadOtherInputs: a
// stored outcome made when the tests of either package read other inputs
// than their results read back from the cache now is not read, though its
// own runs' inputs are unchanged. It stands for an outcome left from before
// the inputs changed, by a run whose refresh of it then failed.
func TestRunRunsSurvivorsElsewhereAgainAfterThePackagesReadOtherInputs(t *testing.T) {
	t.Parallel()
	dir, cache := copyFixture(t, "elsewhere"), t.TempDir()
	runElsewhereIn(t, dir, Options{CacheDir: cache})
	stored, err := filepath.Glob(filepath.Join(cache, "elsewhere-*.json"))
	if err != nil || len(stored) != 1 {
		t.Fatalf("stored runs elsewhere: %v %v", stored, err)
	}
	b, err := os.ReadFile(stored[0])
	if err != nil {
		t.Fatal(err)
	}
	var e elsewhereEntry
	if err := json.Unmarshal(b, &e); err != nil || e.Results == "" {
		t.Fatalf("stored entry %s: %v", b, err)
	}
	e.Kills, e.Results = map[int][]string{}, "other inputs"
	if b, err = json.Marshal(e); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(stored[0], b, 0o600); err != nil {
		t.Fatal(err)
	}
	if got, progress := runElsewhereIn(t, dir, Options{CacheDir: cache}); !maps.Equal(got, elsewhereWant) {
		t.Errorf("got %v, want %v\n%s", got, elsewhereWant, strings.Join(progress, "\n"))
	}
}

// TestRunKillsElsewhereAlikeWhenTheCacheLacksASite: the first run leaves
// out Floor, so what the cache keeps of price's tests names no site of it.
// price's result still comes from the cache the second time, and its tests
// are measured again for the survivors of Floor.
func TestRunKillsElsewhereAlikeWhenTheCacheLacksASite(t *testing.T) {
	t.Parallel()
	dir, cache := copyFixture(t, "elsewhere"), t.TempDir()
	notFloor := func(file string, line int) bool { return !strings.HasSuffix(file, "limit.go") || line < 12 }
	runElsewhereIn(t, dir, Options{CacheDir: cache, Include: notFloor})
	got, progress := runElsewhereIn(t, dir, Options{CacheDir: cache})
	if !slices.Contains(progress, "example.com/elsewhere/price: 1 mutants from the cache") {
		t.Errorf("price did not come from the cache:\n%s", strings.Join(progress, "\n"))
	}
	if !maps.Equal(got, elsewhereWant) {
		t.Errorf("got %v, want %v\n%s", got, elsewhereWant, strings.Join(progress, "\n"))
	}
}

// TestRunKillsElsewhereAlikeWhenTheImporterHasNoMutants: with price's
// files left out, as --exclude, --diff or --shard leave a package with no
// mutant, its tests do not run for mutants of their own, and the survivors
// of limit still run only those that reach them.
func TestRunKillsElsewhereAlikeWhenTheImporterHasNoMutants(t *testing.T) {
	t.Parallel()
	notPrice := func(file string, _ int) bool { return !strings.Contains(filepath.ToSlash(file), "/price/") }
	got, progress := runElsewhereIn(t, copyFixture(t, "elsewhere"), Options{Include: notPrice})
	if !maps.Equal(got, elsewhereWant) {
		t.Errorf("got %v, want %v\n%s", got, elsewhereWant, strings.Join(progress, "\n"))
	}
}

// TestRunUndoesWhatTheUnmeasuredTestsOfAnImporterWrite: price has no
// mutants, so its tests are not measured one by one, and the whole suite
// runs once to see what it reaches of limit before the survivors run with
// it. The file a test of price writes then goes too.
func TestRunUndoesWhatTheUnmeasuredTestsOfAnImporterWrite(t *testing.T) {
	t.Parallel()
	dir := copyFixture(t, "elsewhere")
	save := "package price\n\nimport (\n\t\"os\"\n\t\"testing\"\n)\n\nfunc TestSave(t *testing.T) {\n\tif err := os.WriteFile(\"saved\", []byte(\"saved\"), 0o600); err != nil {\n\t\tt.Fatal(err)\n\t}\n}\n"
	if err := os.WriteFile(filepath.Join(dir, "price", "save_test.go"), []byte(save), 0o600); err != nil {
		t.Fatal(err)
	}
	notPrice := func(file string, _ int) bool { return !strings.Contains(filepath.ToSlash(file), "/price/") }
	got, progress := runElsewhereIn(t, dir, Options{Include: notPrice})
	if !maps.Equal(got, elsewhereWant) {
		t.Errorf("got %v, want %v\n%s", got, elsewhereWant, strings.Join(progress, "\n"))
	}
	if _, err := os.Stat(filepath.Join(dir, "price", "saved")); !os.IsNotExist(err) {
		t.Errorf("the file price's tests saved is still there: %v\n%s", err, strings.Join(progress, "\n"))
	}
}

// TestRunKillsElsewhereAlikeAcrossShards: the shards together report what
// one run reports, whichever shard price's mutant falls in.
func TestRunKillsElsewhereAlikeAcrossShards(t *testing.T) {
	t.Parallel()
	got := map[string]string{}
	for k := 1; k <= 2; k++ {
		part, progress := runElsewhereIn(t, copyFixture(t, "elsewhere"), Options{Shard: Shard{Index: k, Count: 2}})
		for place, outcome := range part {
			if _, dup := got[place]; dup {
				t.Errorf("%s in two shards\n%s", place, strings.Join(progress, "\n"))
			}
			got[place] = outcome
		}
	}
	if !maps.Equal(got, elsewhereWant) {
		t.Errorf("got %v, want %v", got, elsewhereWant)
	}
}

// flakyTest is a test of price that reaches both functions of limit and
// fails the first time it runs with a given mutant of a given binary,
// passing from then on, as a flaky test fails at random.
const flakyTest = `package price

import (
	"os"
	"path/filepath"
	"testing"
)

func TestFlaky(t *testing.T) {
	_ = Discount(10, 15)
	active := os.Getenv("GOMAGI_ACTIVE")
	if active == "" || active == "0" {
		return
	}
	mark := filepath.Join(filepath.Dir(os.Args[0]), "flaked-"+active)
	if _, err := os.Stat(mark); err == nil {
		return
	}
	if err := os.WriteFile(mark, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	t.Fatal("failed by chance")
}
`

// TestRunKillsElsewhereOnlyWhenTheFailureRepeats: TestFlaky fails once
// with each mutant, so a survivor of limit counts as killed in price only
// when a test fails with it again, as a kill in its own package does.
func TestRunKillsElsewhereOnlyWhenTheFailureRepeats(t *testing.T) {
	t.Parallel()
	dir := copyFixture(t, "elsewhere")
	if err := os.WriteFile(filepath.Join(dir, "price", "flaky_test.go"), []byte(flakyTest), 0o600); err != nil {
		t.Fatal(err)
	}
	got, progress := runElsewhereIn(t, dir, Options{})
	if !maps.Equal(got, elsewhereWant) {
		t.Errorf("got %v, want %v\n%s", got, elsewhereWant, strings.Join(progress, "\n"))
	}
}

func TestRunLeavesOtherPackagesOutWithCoveringOnly(t *testing.T) {
	t.Parallel()
	got, _ := runElsewhereFixture(t, true)
	want := map[string]string{
		"8:11 ARITHMETIC_BASE -":         "LIVED",
		"14:17 CONDITIONALS_BOUNDARY <=": "NOT COVERED",
		"14:17 CONDITIONALS_NEGATION >=": "NOT COVERED",
	}
	if !maps.Equal(got, want) {
		t.Errorf("got %v, want %v", got, want)
	}
}

func TestSurvivors(t *testing.T) {
	t.Parallel()
	res := Package{Mutants: []Mutant{
		{ID: 1, Status: Lived},
		{ID: 2, Status: Killed},
		{ID: 3, Status: NotCovered},
		{ID: 4, Status: Lived, Rebuilt: true},
		{ID: 5, Status: TimedOut},
		{ID: 6, Status: NotViable},
	}}
	if got, want := survivors(res, nil), []int{1, 3}; !slices.Equal(got, want) {
		t.Errorf("survivors = %v, want %v", got, want)
	}
	// A mutant compiled alone counts where coverage tells which tests reach
	// it: not in a constant expression or the initializer of a variable.
	res.Mutants = append(res.Mutants, Mutant{ID: 7, Status: Lived, Rebuilt: true}, Mutant{ID: 8, Status: NotCovered, Rebuilt: true}, Mutant{ID: 9, Status: NotViable, Rebuilt: true})
	p := &load.Package{Sites: []mutant.Site{
		{Fallback: true, Mutants: []mutant.Mutant{{ID: 4}}},
		{Fallback: true, Constant: true, Mutants: []mutant.Mutant{{ID: 7}}},
		{Fallback: true, Init: true, Mutants: []mutant.Mutant{{ID: 8}}},
		{Fallback: true, Mutants: []mutant.Mutant{{ID: 9}}},
	}}
	if got, want := survivors(res, p), []int{1, 3, 4}; !slices.Equal(got, want) {
		t.Errorf("survivors with the sites = %v, want %v", got, want)
	}
}

func TestSurvivorSites(t *testing.T) {
	t.Parallel()
	sites := []mutant.Site{
		{Line: 1, Fallback: true, Mutants: []mutant.Mutant{{ID: 1}, {ID: 2}}},
		{Line: 2, Mutants: []mutant.Mutant{{ID: 3}}},
		{Line: 3, Mutants: []mutant.Mutant{{ID: 4}, {ID: 5}}},
	}
	got := survivorSites(sites, []int{2, 5}, nil)
	want := []mutant.Site{
		{Line: 1, Mutants: []mutant.Mutant{{ID: 2}}},
		{Line: 3, Mutants: []mutant.Mutant{{ID: 5}}},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("survivorSites = %+v, want %+v", got, want)
	}
	if len(sites[0].Mutants) != 2 {
		t.Errorf("survivorSites changed its input: %+v", sites[0])
	}
	if got := survivorSites(sites, []int{2, 5}, map[int]bool{2: true}); !got[0].Fallback || got[1].Fallback {
		t.Errorf("survivorSites keeps %+v out of the shared binary, want only the first", got)
	}
}

func TestLinking(t *testing.T) {
	t.Parallel()
	p := &load.Package{ImportPath: "m/p", ModuleDir: "/m"}
	testers := []gotool.TestDeps{
		{ImportPath: "m/z", ModuleDir: "/m", Deps: []string{"m/p"}},
		{ImportPath: "m/p", ModuleDir: "/m", Deps: []string{"m/p"}},
		{ImportPath: "m/q", ModuleDir: "/m", Deps: []string{"fmt"}},
		{ImportPath: "o/a", ModuleDir: "/o", Deps: []string{"m/p"}},
		{ImportPath: "m/a", ModuleDir: "/m", Deps: []string{"fmt", "m/p"}},
	}
	var got []string
	for _, t := range linking(testers, p) {
		got = append(got, t.ImportPath)
	}
	if want := []string{"m/a", "m/z"}; !slices.Equal(got, want) {
		t.Errorf("linking = %v, want %v", got, want)
	}
}

func TestLinkedTo(t *testing.T) {
	t.Parallel()
	pkgs := []load.Package{
		{ImportPath: "m/p", ModuleDir: "/m"},
		{ImportPath: "m/q", ModuleDir: "/m"},
		{ImportPath: "m/r", ModuleDir: "/m"},
		{ImportPath: "o/s", ModuleDir: "/o"},
	}
	l := &testerList{done: make(chan struct{}), testers: []gotool.TestDeps{
		{ImportPath: "m/p", ModuleDir: "/m", Deps: []string{"fmt", "m/r", "m/p", "o/s", "m/q", "m/x"}},
		{ImportPath: "m/q", ModuleDir: "/m", Deps: []string{"fmt"}},
	}}
	close(l.done)
	r := &runner{testers: l, byPath: map[string]*load.Package{}}
	for i := range pkgs {
		r.byPath[pkgs[i].ImportPath] = &pkgs[i]
	}
	// Itself, a package without mutants and one of another module are left
	// out.
	if got, want := r.linkedTo(t.Context(), &pkgs[0]), []string{"m/q", "m/r"}; !slices.Equal(got, want) {
		t.Errorf("linkedTo(m/p) = %v, want %v", got, want)
	}
	if got := r.linkedTo(t.Context(), &pkgs[1]); len(got) != 0 {
		t.Errorf("linkedTo(m/q) = %v, want none", got)
	}
	if got := (&runner{}).linkedTo(t.Context(), &pkgs[0]); len(got) != 0 {
		t.Errorf("linkedTo without go list = %v, want none", got)
	}
}

func TestReachedNeedsTheTestsOfEverySite(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		name        string
		started     bool
		suiteFailed bool
		want        bool
	}{
		{name: "measured", want: true},
		{name: "started a process", started: true},
		{name: "suite failed with coverage", suiteFailed: true},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			r := &runner{}
			u := &unit{pkg: &load.Package{ImportPath: "m/q"}, linked: []string{"m/p"}, tests: []string{"TestA"}, duration: make([]time.Duration, 1), started: c.started}
			if c.suiteFailed {
				r.addSuiteReach(u, nil, false)
			}
			r.finishReach(u)
			if got := r.reached("m/q") != nil; got != c.want {
				t.Errorf("reached = %v, want %v", got, c.want)
			}
		})
	}
	if (&runner{}).reached("m/q") != nil {
		t.Error("reached a package whose tests never ran")
	}
}

func TestCoveringJobs(t *testing.T) {
	t.Parallel()
	p := &load.Package{ImportPath: "m/p", Sites: []mutant.Site{
		{Line: 1, Mutants: []mutant.Mutant{{ID: 1}}},
		{Line: 2, Mutants: []mutant.Mutant{{ID: 2}, {ID: 3}}},
		{Line: 3, Mutants: []mutant.Mutant{{ID: 4}}},
	}}
	reach := &testerReach{
		tests:    []string{"TestSlow", "TestQuick", "TestNone"},
		duration: []time.Duration{3 * time.Second, time.Second, time.Second},
		sites: map[string][][]testRun{"m/p": {
			{{test: 0, runs: 1}},
			{{test: 0, runs: 2, loops: 5}, {test: 1, runs: 3, loops: 7}},
			nil,
		}},
	}
	// The survivors are 3 and 4: the site of 4 no test of q ran.
	u := &unit{pkg: p, sites: survivorSites(p.Sites, []int{3, 4}, nil)}
	got := coveringJobs(u, p, reach)
	want := []elsewhereJob{{
		site: 0, id: 3, only: []string{"TestQuick", "TestSlow"}, runs: 5, loops: 12,
		timeout: 4*time.Second*timeoutFactor + freshSlack,
	}}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("coveringJobs = %+v, want %+v", got, want)
	}
	// The whole suite reached the site of 4: it runs the whole suite.
	reach.full = 9 * time.Second
	reach.suite = map[string][]testRun{"m/p": {{}, {}, {runs: 4, loops: 2}}}
	got = coveringJobs(u, p, reach)
	want = append(want, elsewhereJob{site: 1, id: 4, runs: 4, loops: 2, timeout: 9*time.Second*timeoutFactor + freshSlack})
	if !reflect.DeepEqual(got, want) {
		t.Errorf("coveringJobs with the suite = %+v, want %+v", got, want)
	}
}

func TestAddSuiteReachKeepsOnlySitesNoTestRanAlone(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	file := filepath.Join(dir, "p.go")
	p := &load.Package{ImportPath: "m/p", Dir: dir, Sites: []mutant.Site{
		{File: file, Line: 2, Column: 1, AnchorLine: 2, AnchorColumn: 1, Mutants: []mutant.Mutant{{ID: 1}}},
		{File: file, Line: 3, Column: 1, AnchorLine: 3, AnchorColumn: 1, Mutants: []mutant.Mutant{{ID: 2}}},
		{File: file, Line: 4, Column: 1, AnchorLine: 4, AnchorColumn: 1, Mutants: []mutant.Mutant{{ID: 3}}},
	}}
	r := &runner{byPath: map[string]*load.Package{"m/p": p}}
	u := &unit{pkg: &load.Package{ImportPath: "m/q"}, linked: []string{"m/p"}}
	alone, err := coverage.ParseEach([]byte("mode: count\nm/p/p.go:2.1,2.9 1 3\n"), map[string]string{"m/p": dir})
	if err != nil {
		t.Fatal(err)
	}
	r.addReach(u, 0, alone)
	suite, err := coverage.ParseEach([]byte("mode: count\nm/p/p.go:2.1,2.9 1 5\nm/p/p.go:3.1,3.9 1 7\n"), map[string]string{"m/p": dir})
	if err != nil {
		t.Fatal(err)
	}
	r.addSuiteReach(u, suite, true)
	got := r.reach["m/q"]
	if want := [][]testRun{{{test: 0, runs: 3}}, nil, nil}; !reflect.DeepEqual(got.sites["m/p"], want) {
		t.Errorf("sites = %+v, want %+v", got.sites["m/p"], want)
	}
	if want := []testRun{{}, {runs: 7}, {}}; !reflect.DeepEqual(got.suite["m/p"], want) {
		t.Errorf("suite = %+v, want %+v", got.suite["m/p"], want)
	}
}

func TestMarkKillsCountsAMutantOnce(t *testing.T) {
	t.Parallel()
	res := &Package{ImportPath: "m/p", Mutants: []Mutant{{ID: 1, Status: Lived}, {ID: 2, Status: NotCovered}}}
	var progress notes
	r := &runner{opts: Options{Observer: &progress}}
	first := elsewherePair{t: gotool.TestDeps{ImportPath: "m/a"}, kills: map[int][]string{1: {"TestA"}}}
	second := elsewherePair{t: gotool.TestDeps{ImportPath: "m/b"}, kills: map[int][]string{1: {"TestB"}, 2: {"TestB"}}, err: errors.New("boom")}
	if n := r.markKills(res, first) + r.markKills(res, second); n != 2 {
		t.Errorf("marked %d, want 2", n)
	}
	want := []Mutant{
		{ID: 1, Status: Killed, KilledBy: []string{"TestA"}, KilledIn: "m/a"},
		{ID: 2, Status: Killed, KilledBy: []string{"TestB"}, KilledIn: "m/b"},
	}
	if !reflect.DeepEqual(res.Mutants, want) {
		t.Errorf("mutants = %+v, want %+v", res.Mutants, want)
	}
	if note := "m/p: the survivors did not run with the tests of m/b: boom"; !slices.Contains(progress.lines, note) {
		t.Errorf("the progress lacks %q: %v", note, progress.lines)
	}
}

// TestRunElsewhereOnceRunsASlowedRunAgain: a run of a survivor with the
// tests of another package that a busy machine slowed past its limit runs
// again with a longer one, as a run of its own package's tests does; one
// that hits that too is counted, so the run notes it.
func TestRunElsewhereOnceRunsASlowedRunAgain(t *testing.T) {
	t.Parallel()
	if runtime.GOOS == "windows" {
		t.Skip("the script needs a POSIX shell")
	}
	cases := []struct {
		name     string
		script   string
		timedOut bool
		counted  int64
	}{
		{"a run that ends within the longer limit stands", "if [ -e once ]; then sleep 0.6; exit 1; fi; : > once; exec sleep 5", false, 0},
		{"a run that hits the longer limit too is counted", "exec sleep 5", true, 1},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			r := newRunner(Options{}, "", 1)
			r.slowedByLoad = func(gotool.Result, time.Duration) bool { return true }
			run := gotool.Run{Bin: "/bin/sh", Dir: t.TempDir(), Args: []string{"-c", c.script}, Timeout: 300 * time.Millisecond}
			res, _, err := r.runElsewhereOnce(context.Background(), &unit{pool: r.pool}, run, 0)
			if err != nil {
				t.Fatal(err)
			}
			if res.TimedOut != c.timedOut || r.elsewhereTimedOut.Load() != c.counted {
				t.Errorf("timed out %t, counted %d; want %t and %d", res.TimedOut, r.elsewhereTimedOut.Load(), c.timedOut, c.counted)
			}
		})
	}
}

// TestRunElsewhereMarksATimedOutMutantToRunAgain: a survivor whose run with
// the tests of another package hits its time limit kills nothing and is
// named to run again, so a stored outcome does not keep it.
func TestRunElsewhereMarksATimedOutMutantToRunAgain(t *testing.T) {
	t.Parallel()
	if runtime.GOOS == "windows" {
		t.Skip("the script needs a POSIX shell")
	}
	bin := filepath.Join(t.TempDir(), "slow.test")
	if err := os.WriteFile(bin, []byte("#!/bin/sh\nexec sleep 5\n"), 0o700); err != nil { // #nosec G306 -- a script the test runs
		t.Fatal(err)
	}
	cases := []struct {
		name   string
		slowed bool
		want   []int
	}{
		{"a run a busy machine may have slowed runs again", true, []int{7}},
		{"a run that blocked does not run again", false, nil},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			r := newRunner(Options{}, "", 1)
			r.slowedByLoad = func(gotool.Result, time.Duration) bool { return c.slowed }
			u := &unit{pool: r.pool, sites: []mutant.Site{{}}}
			kills, err := r.runElsewhere(context.Background(), u, gotool.TestDeps{Dir: t.TempDir()}, bin, elsewhereJob{id: 7, timeout: 100 * time.Millisecond})
			if err != nil || kills != nil {
				t.Fatalf("runElsewhere = %v, %v; want no kills", kills, err)
			}
			if !slices.Equal(u.again, c.want) {
				t.Errorf("again = %v, want %v", u.again, c.want)
			}
		})
	}
}

// countValues returns how many values of m are v.
func countValues(m map[string]string, v string) int {
	n := 0
	for _, x := range m {
		if x == v {
			n++
		}
	}
	return n
}

// TestRunElsewhereRunsACollidingTestAlone: a test that fails beside a copy
// of itself, as one that serves on a fixed port does, also fails beside a
// copy that runs for another mutant. Such a failure repeats while the
// other copy runs and is gone without the mutant once it ended, which
// counted as a kill. The script stands for the test: it fails when the
// directory it makes is there already.
func TestRunElsewhereRunsACollidingTestAlone(t *testing.T) {
	t.Parallel()
	if runtime.GOOS == "windows" {
		t.Skip("the script needs a POSIX shell")
	}
	cases := []struct {
		name     string
		only     []string
		collided bool
	}{
		{"a test that collides runs alone", []string{"TestLock/sub"}, false},
		{"every test of a package with one that collides runs alone", nil, false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			dir := t.TempDir()
			bin := filepath.Join(dir, "lock.test")
			script := "#!/bin/sh\nif ! mkdir " + dir + "/lock 2>/dev/null; then touch " + dir + "/collided; exit 1; fi\nsleep 0.2\nrmdir " + dir + "/lock\n"
			if err := os.WriteFile(bin, []byte(script), 0o700); err != nil { // #nosec G306 -- a script the test runs
				t.Fatal(err)
			}
			r := newRunner(Options{Workers: 4}, "", 1)
			r.noteColliding("example.com/p", []string{"TestLock"}, true)
			u := &unit{pool: r.pool, sites: []mutant.Site{{}}}
			var wg sync.WaitGroup
			for range 4 {
				wg.Go(func() {
					job := elsewhereJob{id: 7, only: c.only, timeout: 10 * time.Second}
					if _, err := r.runElsewhere(context.Background(), u, gotool.TestDeps{ImportPath: "example.com/p", Dir: dir}, bin, job); err != nil {
						t.Error(err)
					}
				})
			}
			wg.Wait()
			_, err := os.Stat(filepath.Join(dir, "collided"))
			if collided := err == nil; collided != c.collided {
				t.Errorf("the copies collided: %t, want %t", collided, c.collided)
			}
		})
	}
}

// TestRunElsewhereSetsOnlyTheCollidingTestsApart: a run that names a
// colliding test and others runs the others beside the other runs and only
// the colliding test alone, so the workers do not wait for tests that need
// no waiting. The script stands for the tests: it notes a run that names
// both sorts, copies of the colliding test that meet, and copies of the
// other tests that meet.
func TestRunElsewhereSetsOnlyTheCollidingTestsApart(t *testing.T) {
	t.Parallel()
	if runtime.GOOS == "windows" {
		t.Skip("the script needs a POSIX shell")
	}
	dir := t.TempDir()
	bin := filepath.Join(dir, "lock.test")
	script := `#!/bin/sh
cd ` + dir + `
case "$*" in
*TestLock*TestOther*|*TestOther*TestLock*) touch together ;;
*TestLock*)
	if ! mkdir lock 2>/dev/null; then touch collided; exit 1; fi
	sleep 0.2
	rmdir lock ;;
*)
	# Stay until another run of the other tests is here too, or 10s. A
	# run that gives up takes its mark with it, so a later run cannot
	# take it for one that is still here.
	touch here.$$
	n=0
	while [ "$(ls here.* | wc -l)" -lt 2 ] && [ $n -lt 100 ]; do sleep 0.1; n=$((n+1)); done
	if [ "$(ls here.* | wc -l)" -ge 2 ]; then touch overlapped; else rm here.$$; touch gaveup; fi ;;
esac
`
	if err := os.WriteFile(bin, []byte(script), 0o700); err != nil { // #nosec G306 -- a script the test runs
		t.Fatal(err)
	}
	r := newRunner(Options{Workers: 4}, "", 1)
	r.noteColliding("example.com/p", []string{"TestLock"}, true)
	u := &unit{pool: r.pool, sites: []mutant.Site{{}}}
	var wg sync.WaitGroup
	for range 4 {
		wg.Go(func() {
			job := elsewhereJob{id: 7, only: []string{"TestOther", "TestLock", "TestThird"}, timeout: 10 * time.Second}
			if _, err := r.runElsewhere(context.Background(), u, gotool.TestDeps{ImportPath: "example.com/p", Dir: dir}, bin, job); err != nil {
				t.Error(err)
			}
		})
	}
	wg.Wait()
	for name, want := range map[string]bool{"together": false, "collided": false, "overlapped": true, "gaveup": false} {
		_, err := os.Stat(filepath.Join(dir, name))
		if got := err == nil; got != want {
			t.Errorf("%s: %t, want %t", name, got, want)
		}
	}
}

// TestCollidingTestsSplit: which tests of a run for another package's
// mutants wait for the other runs.
func TestCollidingTestsSplit(t *testing.T) {
	t.Parallel()
	separable := &collidingTests{names: []string{"TestLock"}, separable: true}
	whole := &collidingTests{names: []string{"TestLock"}}
	cases := []struct {
		name          string
		c             *collidingTests
		only          []string
		shared, alone []string
		hasShared     bool
		hasAlone      bool
	}{
		{"nothing collides", nil, []string{"TestA", "TestLock"}, []string{"TestA", "TestLock"}, nil, true, false},
		{"nothing collides, the whole suite", nil, nil, nil, nil, true, false},
		{"the colliding test waits", separable, []string{"TestA", "TestLock/sub", "TestB"}, []string{"TestA", "TestB"}, []string{"TestLock/sub"}, true, true},
		{"only the colliding test", separable, []string{"TestLock"}, nil, []string{"TestLock"}, false, true},
		{"no colliding test named", separable, []string{"TestA"}, []string{"TestA"}, nil, true, false},
		{"the whole suite stays whole", separable, nil, nil, nil, false, true},
		// Another test needs what the colliding one does, as TestDouble
		// of the apartdep fixture needs the cleanup of TestOpen.
		{"tests that cannot be left out keep the run whole", whole, []string{"TestA", "TestLock"}, nil, []string{"TestA", "TestLock"}, false, true},
		{"a run without them waits too when they cannot be left out", whole, []string{"TestA"}, nil, []string{"TestA"}, false, true},
	}
	for _, c := range cases {
		shared, alone, hasShared, hasAlone := c.c.split(c.only)
		if !slices.Equal(shared, c.shared) || !slices.Equal(alone, c.alone) || hasShared != c.hasShared || hasAlone != c.hasAlone {
			t.Errorf("%s: split = %v, %v, %t, %t; want %v, %v, %t, %t", c.name, shared, alone, hasShared, hasAlone, c.shared, c.alone, c.hasShared, c.hasAlone)
		}
	}
}

// TestImporterKillsWithTestsThatFailOnlyTogether: a test of the importing
// package that fails on what another one left behind passes alone, so the
// run of the failed test alone says nothing, and the two fail together
// again. The tests of the package itself count such a kill.
func TestImporterKillsWithTestsThatFailOnlyTogether(t *testing.T) {
	t.Parallel()
	dir := copyFixture(t, "elsewhere")
	src := `package price

import (
	"testing"

	"example.com/elsewhere/limit"
)

var delta int

func TestStore(t *testing.T) {
	delta = limit.Sum(1, 1) - 2
}

func TestRead(t *testing.T) {
	_ = limit.Sum(0, 0)
	if delta != 0 {
		t.Fatal(delta)
	}
}
`
	if err := os.WriteFile(filepath.Join(dir, "price", "price_test.go"), []byte(src), 0o600); err != nil {
		t.Fatal(err)
	}
	got, _ := runElsewhereIn(t, dir, Options{})
	sum := "8:11 ARITHMETIC_BASE -"
	if want := "KILLED example.com/elsewhere/price TestRead"; got[sum] != want {
		t.Errorf("the sum is %q, want %q", got[sum], want)
	}
}

// TestMatrixNamesEveryImportingTestThatKills: --matrix reports which tests
// kill which mutants, so the tests of an importing package all run, as the
// covering tests of the package do, and do not stop at the first failure.
func TestMatrixNamesEveryImportingTestThatKills(t *testing.T) {
	t.Parallel()
	dir := copyFixture(t, "elsewhere")
	path := filepath.Join(dir, "price", "price_test.go")
	src, err := os.ReadFile(path) // #nosec G304 -- a file of the test's own directory
	if err != nil {
		t.Fatal(err)
	}
	src = append(src, "\nfunc TestDiscountAgain(t *testing.T) { TestDiscount(t) }\n"...)
	if err := os.WriteFile(path, src, 0o600); err != nil { // #nosec G703 -- a file of the test's own directory
		t.Fatal(err)
	}
	got, _ := runElsewhereIn(t, dir, Options{Matrix: true})
	sum := "8:11 ARITHMETIC_BASE -"
	if want := "KILLED example.com/elsewhere/price TestDiscount,TestDiscountAgain"; got[sum] != want {
		t.Errorf("the sum is %q, want %q", got[sum], want)
	}
}

// TestMatrixKeepsAKillWhenALaterTestWaitsForever: with --matrix one test
// fails by the mutant and a later one then waits until the clock ends the
// process. The test that failed had ended, so it runs alone, fails again
// and kills the mutant.
func TestMatrixKeepsAKillWhenALaterTestWaitsForever(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	write(t, filepath.Join(dir, "go.mod"), "module example.com/elsewhere\n\ngo 1.26\n")
	write(t, filepath.Join(dir, "limit", "limit.go"), "package limit\n\nfunc Next(n int) int { return n + 1 }\n")
	write(t, filepath.Join(dir, "limit", "limit_test.go"), `package limit

import (
	"testing"
	"time"
)

func TestNext(t *testing.T) {
	if Next(1) != 2 {
		t.Fatal("wrong")
	}
}

func TestWait(t *testing.T) {
	if Next(1) != 2 {
		time.Sleep(time.Hour)
	}
}
`)
	got, _ := runElsewhereIn(t, dir, Options{Matrix: true})
	want := map[string]string{"3:33 ARITHMETIC_BASE -": "KILLED  TestNext"}
	if !maps.Equal(got, want) {
		t.Errorf("got %v, want %v", got, want)
	}
}

// TestMatrixKeepsAKillWhenALaterTestLoopsForever: --matrix runs the covering
// tests in one process and does not stop at the first that fails. One test
// fails by the mutant, and a later one then loops until the guard of
// endless loops ends the process. The failure repeats alone, so the mutant
// is killed, as it is without --matrix.
func TestMatrixKeepsAKillWhenALaterTestLoopsForever(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	write(t, filepath.Join(dir, "go.mod"), "module example.com/elsewhere\n\ngo 1.26\n")
	write(t, filepath.Join(dir, "limit", "limit.go"), "package limit\n\nfunc Next(n int) int { return n + 1 }\n")
	write(t, filepath.Join(dir, "limit", "limit_test.go"), `package limit

import (
	"testing"
	"time"
)

func TestNext(t *testing.T) {
	if Next(1) != 2 {
		t.Fatal("wrong")
	}
}

func TestNextAgain(t *testing.T) { TestNext(t) }

func TestWalk(t *testing.T) {
	time.Sleep(200 * time.Millisecond)
	for i := 0; i < 3; i = Next(i) {
	}
}

func TestWalkBeside(t *testing.T) {
	time.Sleep(200 * time.Millisecond)
	done := make(chan struct{})
	go func() {
		for i := 0; i < 3; i = Next(i) {
		}
		close(done)
	}()
	<-done
}
`)
	// Without --matrix the run stops at the first test that fails, the
	// quicker of the two by the clock. The tests that loop wait first, so
	// that they are the slower ones on every machine and run last.
	for o, killers := range map[*Options][]string{{}: {"TestNext", "TestNextAgain"}, {Matrix: true}: {"TestNext,TestNextAgain"}} {
		got, _ := runElsewhereIn(t, dir, *o)
		killer, killed := strings.CutPrefix(got["3:33 ARITHMETIC_BASE -"], "KILLED  ")
		if len(got) != 1 || !killed || !slices.Contains(killers, killer) {
			t.Errorf("matrix %v: got %v, want a kill by one of %v", o.Matrix, got, killers)
		}
	}
}

// TestRunKillsWithACommandAnotherPackageBuilds: limit has no test, and
// only the command that the test of cmd runs with the go command calls it.
// The second measurement of that test, the one that sees into the command,
// kept what the command ran of cmd alone, so limit's mutant was NOT COVERED
// though the test fails with it.
func TestRunKillsWithACommandAnotherPackageBuilds(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	write(t, filepath.Join(dir, "go.mod"), "module example.com/elsewhere\n\ngo 1.26\n")
	write(t, filepath.Join(dir, "limit", "limit.go"), "package limit\n\nfunc Inc(n int) int { return n + 1 }\n")
	write(t, filepath.Join(dir, "cmd", "main.go"), `package main

import (
	"fmt"

	"example.com/elsewhere/limit"
)

func main() { fmt.Println(limit.Inc(1) + 1) }
`)
	write(t, filepath.Join(dir, "cmd", "main_test.go"), `package main

import (
	"os/exec"
	"testing"
)

func TestCLI(t *testing.T) {
	out, err := exec.Command("go", "run", ".").Output()
	if err != nil || string(out) != "3\n" {
		t.Fatal(string(out), err)
	}
}
`)
	got, _ := runElsewhereIn(t, dir, Options{})
	want := map[string]string{"3:32 ARITHMETIC_BASE -": "KILLED example.com/elsewhere/cmd TestCLI"}
	if !maps.Equal(got, want) {
		t.Errorf("got %v, want %v", got, want)
	}
}

// TestRunKillsWithACommandOfAPackageLeftOut: --diff, --exclude and --shard
// can leave the package of the command without a mutant in the run. Its
// tests are then measured only for the survivors of others, and that
// measure has to see what the command they build runs, as the package's
// own run does.
func TestRunKillsWithACommandOfAPackageLeftOut(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	write(t, filepath.Join(dir, "go.mod"), "module example.com/elsewhere\n\ngo 1.26\n")
	write(t, filepath.Join(dir, "limit", "limit.go"), "package limit\n\nfunc Inc(n int) int { return n + 1 }\n")
	write(t, filepath.Join(dir, "cmd", "main.go"), `package main

import (
	"fmt"

	"example.com/elsewhere/limit"
)

func main() { fmt.Println(limit.Inc(1) + 1) }
`)
	write(t, filepath.Join(dir, "cmd", "main_test.go"), `package main

import (
	"os/exec"
	"testing"
)

func TestCLI(t *testing.T) {
	out, err := exec.Command("go", "run", ".").Output()
	if err != nil || string(out) != "3\n" {
		t.Fatal(string(out), err)
	}
}
`)
	limit := filepath.Join(dir, "limit", "limit.go")
	only := Options{Include: func(file string, _ int) bool { return file == limit }}
	got, _ := runElsewhereIn(t, dir, only)
	want := map[string]string{"3:32 ARITHMETIC_BASE -": "KILLED example.com/elsewhere/cmd TestCLI"}
	if !maps.Equal(got, want) {
		t.Errorf("got %v, want %v", got, want)
	}

	// A test that skips alone runs the command only in the whole suite.
	write(t, filepath.Join(dir, "cmd", "main_test.go"), `package main

import (
	"os/exec"
	"testing"
)

var ready bool

func TestPrepare(t *testing.T) { ready = true }

func TestCLI(t *testing.T) {
	if !ready {
		t.Skip("needs TestPrepare")
	}
	out, err := exec.Command("go", "run", ".").Output()
	if err != nil || string(out) != "3\n" {
		t.Fatal(string(out), err)
	}
}
`)
	got, _ = runElsewhereIn(t, dir, only)
	if !maps.Equal(got, want) {
		t.Errorf("with a test that skips alone: got %v, want %v", got, want)
	}
}

// TestRunCountsTheRunsOfACommandTheTestsBuild: the command runs the line
// of the mutant more than a million times. Measured with the go command's
// default coverage, which only says that a line ran, gomagi took it for one
// run, and the guard of endless loops then stopped the command and failed
// its test: a kill of a mutant that changes nothing.
func TestRunCountsTheRunsOfACommandTheTestsBuild(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	write(t, filepath.Join(dir, "go.mod"), "module example.com/elsewhere\n\ngo 1.26\n")
	write(t, filepath.Join(dir, "limit", "limit.go"), "package limit\n\nfunc Add(x, y int) int { return x + y }\n")
	write(t, filepath.Join(dir, "cmd", "main.go"), `package main

import (
	"fmt"

	"example.com/elsewhere/limit"
)

func main() {
	n := 2
	for range 1_000_001 {
		n = limit.Add(n, 0)
	}
	fmt.Println(n)
}
`)
	write(t, filepath.Join(dir, "cmd", "main_test.go"), `package main

import (
	"os/exec"
	"testing"
)

func TestCLI(t *testing.T) {
	out, err := exec.Command("go", "run", ".").Output()
	if err != nil || string(out) != "2\n" {
		t.Fatal(string(out), err)
	}
}
`)
	limit := filepath.Join(dir, "limit", "limit.go")
	for _, o := range []Options{{}, {Include: func(file string, _ int) bool { return file == limit }}} {
		got, _ := runElsewhereIn(t, dir, o)
		if status := got["3:35 ARITHMETIC_BASE -"]; strings.HasPrefix(status, "KILLED") || status == "" {
			t.Errorf("narrowed %v: got %v, want a mutant that is not killed", o.Include != nil, got)
		}
	}
}

// TestRunKillsElsewhereByACrashThatNamesNoTest: a test of an importer that
// checks the result in a goroutine of its own panics there, which ends the
// test binary without a line that names the test. The crash repeats with
// the mutant and the tests pass without it, so it kills as a failed test
// does.
func TestRunKillsElsewhereByACrashThatNamesNoTest(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	files := map[string]string{
		"go.mod":      "module example.com/crash\n\ngo 1.24\n",
		"p/p.go":      "package p\n\nfunc Next(n int) int { return n + 1 }\n",
		"p/p_test.go": "package p\n\nimport \"testing\"\n\nfunc TestSmoke(t *testing.T) { _ = Next(3) }\n",
		"q/q.go":      "package q\n",
		"q/q_test.go": `package q

import (
	"sync"
	"testing"

	"example.com/crash/p"
)

func TestWorker(t *testing.T) {
	var wg sync.WaitGroup
	wg.Add(1)
	go func() {
		// A deferred Done would let the test end while the panic unwinds.
		if p.Next(3) != 4 {
			panic("wrong result")
		}
		wg.Done()
	}()
	wg.Wait()
}
`,
	}
	for name, content := range files {
		path := filepath.Join(dir, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(path), 0o750); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	pkgs, err := Run(context.Background(), Options{Dir: dir, Patterns: []string{"./..."}, Workers: 2, MemoryLimit: 1 << 30})
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, p := range pkgs {
		for _, m := range p.Mutants {
			found = true
			if m.Status != Killed || m.KilledIn != "example.com/crash/q" || !slices.Equal(m.KilledBy, []string{"TestWorker"}) {
				t.Errorf("%s:%d %s is %s by %v in %q, want killed by TestWorker of q", filepath.Base(m.File), m.Line, m.To, m.Status, m.KilledBy, m.KilledIn)
			}
		}
	}
	if !found {
		t.Error("no mutant")
	}
}

// TestCrashKills: after a crash that names no test, a test kills when it
// ends the process, or fails, twice alone with the mutant. One that failed
// once says nothing of the mutant. When no test does alone, the crash of
// them all repeating kills by them all. Each needs the tests to pass
// without the mutant.
func TestCrashKills(t *testing.T) {
	t.Parallel()
	crash, fail, pass := gotool.Result{ExitCode: 2}, gotool.Result{ExitCode: 1, Failed: []string{"TestB"}}, gotool.Result{Passed: true}
	only := []string{"TestA", "TestB"}
	tests := []struct {
		name string
		// alone holds the results of each test alone with the mutant, in
		// the order of its runs.
		alone   map[string][]gotool.Result
		all     gotool.Result
		without gotool.Result
		want    []string
	}{
		{"a test that crashes twice alone", map[string][]gotool.Result{"TestA": {crash, crash}, "TestB": {pass}}, crash, pass, []string{"TestA"}},
		{"a test that failed once alone", map[string][]gotool.Result{"TestA": {pass}, "TestB": {fail, pass}}, pass, pass, nil},
		{"tests that crash only together", map[string][]gotool.Result{"TestA": {pass}, "TestB": {pass}}, crash, pass, only},
		{"a crash that does not repeat", map[string][]gotool.Result{"TestA": {pass}, "TestB": {pass}}, pass, pass, nil},
		{"tests that fail without the mutant", map[string][]gotool.Result{"TestA": {crash, crash}, "TestB": {pass}}, crash, fail, nil},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			runs := map[string]int{}
			run := func(names []string, mutant int) (gotool.Result, error) {
				if mutant == 0 {
					return tt.without, nil
				}
				name := names[0]
				runs[name]++
				return tt.alone[name][runs[name]-1], nil
			}
			got, err := crashKills(only, func() (gotool.Result, error) { return tt.all, nil }, run, 7)
			if err != nil || !slices.Equal(got, tt.want) {
				t.Errorf("crashKills = %v, %v, want %v", got, err, tt.want)
			}
		})
	}
}

// TestRunKillsWithTheCommandATestStarts: what a command runs counts for
// the test that starts it when the test names the file to run, as
// go run main.go, and when a subtest beside the command skips.
func TestRunKillsWithTheCommandATestStarts(t *testing.T) {
	t.Parallel()
	cases := map[string]string{
		"the command is built from a named file": `func TestCLI(t *testing.T) {
	out, err := exec.Command("go", "run", "main.go").Output()
	if err != nil || string(out) != "2\n" {
		t.Fatal(string(out), err)
	}
}
`,
		"a subtest skips": `func TestCLI(t *testing.T) {
	out, err := exec.Command("go", "run", ".").Output()
	if err != nil || string(out) != "2\n" {
		t.Fatal(string(out), err)
	}
	t.Run("optional", func(t *testing.T) { t.Skip("not here") })
}
`,
	}
	for name, test := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			dir := t.TempDir()
			write(t, filepath.Join(dir, "go.mod"), "module example.com/cli\n\ngo 1.26\n")
			// The go command keeps what it built of a file by its content
			// and with it the path the file had then, so the file differs
			// from run to run.
			write(t, filepath.Join(dir, "main.go"), "package main\n\nimport (\n\t\"fmt\"\n\t\"os\"\n)\n\nfunc main() { fmt.Println(len(os.Args) + 1) }\n\n// "+filepath.ToSlash(dir)+"\n")
			write(t, filepath.Join(dir, "main_test.go"), "package main\n\nimport (\n\t\"os/exec\"\n\t\"testing\"\n)\n\n"+test)
			pkgs, err := Run(context.Background(), Options{Dir: dir, Patterns: []string{"."}, Workers: 2, MemoryLimit: 1 << 30})
			if err != nil {
				t.Fatal(err)
			}
			if len(pkgs) != 1 || len(pkgs[0].Mutants) == 0 {
				t.Fatalf("got %+v, want one package with mutants", pkgs)
			}
			for _, m := range pkgs[0].Mutants {
				if m.Status != Killed {
					t.Errorf("%s is %s, want it killed", place(m), m.Status)
				}
			}
		})
	}
}
