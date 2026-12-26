---
title: Getting started
description: Run gomagi on a module, read what lived, add the missing test, and keep it from coming back in CI.
toc: true
---

## Run it

Run gomagi from a module with go package patterns, as for `go test`. With no pattern it runs `./...`.

```sh
gomagi run ./...
```

On a terminal gomagi draws a row per package with one mark per mutant. Written to a pipe or a CI log, it prints a line per package instead. On the fixture module [testdata/calc](https://github.com/nao1215/gomagi/tree/main/testdata/calc):

<!-- output: testdata/calc -->
```text
example.com/calc: 26 mutants (1 rebuilt one at a time), 9 tests, build 271ms, coverage 85ms
1 runs stopped as endless loops ran again with a 10 times higher run count; 0 of them then finished
LIVED CONDITIONALS_BOUNDARY calc.go:13:7 < -> <= (covered by TestClamp)

Killed: 22, Lived: 1, Not covered: 2
Timed out: 1, Not viable: 0
Mutation score: 95.65%
Mutant coverage: 92.31%
Elapsed: 801ms
```

## Read the result

| Outcome | Meaning |
|---|---|
| Killed | a test failed with the mutant active |
| Lived | every test passed with the mutant active |
| Not covered | no test runs the mutated line |
| Timed out | the tests ran until their time limit, or looped far past what the line runs without the mutant |
| Not viable | the mutated code does not compile |

The mutation score is killed / (killed + lived): of the mutants some test reaches, the share a test catches. Mutant coverage is the share of the mutants that compile that some test reaches. A NOT VIABLE mutant counts toward neither number.

## Read the hints

Before the totals, `HINT` lines name what a change to the tests would improve, and nothing when nothing stands out:

| Hint | What to look at |
|---|---|
| `TestX: 13 runs of 10s, 40% of the mutants' time` | The test sleeps or waits; a shorter wait speeds up the tests and gomagi |
| `throttle.go:70:16: mutants blocked until the time limit` | No test stops waiting sooner, as a test with a deadline would |
| `TestX: fails beside a second copy of the suite` | It shares a port, a file or an environment variable with itself |
| `TestX: failed without a mutant, then passed` | It is flaky |
| `TestX: failed without a mutant after other tests` | It depends on what an earlier test leaves behind |

Before any mutant runs, gomagi warns of a test that may take most of the run:

```text
warning: example.com/m/middleware: TestThrottle takes 10s and may run for 691 mutants, about 1.9h. Speed it up, or pass --diff origin/main to mutate only changed lines.
```

The time assumes the test runs at its usual speed for every one of those mutants. Faster tests often kill a mutant first, and a mutant that makes the test hang costs more.

`--output report.json` lists the same hints under `hints`, each with its kind, tests, mutant ids and the milliseconds it accounts for, for a program or an assistant to act on.

## Fix a lived mutant

A lived mutant means one of two things: a test is missing, or the change cannot be observed.

When gomagi runs the recorder for a package, a LIVED line also says what it saw the mutant do in one run of the package's tests without it. That run costs one more build and one more run of the tests, so gomagi does it only with `--whole-suite`, in a package whose tests it runs as a whole anyway, and with `--critical` in a critical package where a mutant lives:

| Reason | What to look at |
|---|---|
| `its package's tests never made it change a value` | No test of the package gives the line a value where the mutant computes something else, such as the boundary of a comparison. Add that input, or the mutant may be equivalent. Tests of other packages are not counted |
| `it changed a value in its package's tests, and none failed` | The value changed where the mutant is, and the tests gomagi ran with the mutant passed. Find where that value goes and whether a test checks it |
| `its package's tests ran it, and none failed` | For a removed call, block or assignment, a zeroed return, a changed `break` or `continue`, or `&&` and `\|\|`: the tests reached it, and the tests gomagi ran with the mutant passed |

A missing test is the usual case. Take a discount that starts at 100:

```go
func Discount(total int) int {
	if total >= 100 {
		return total - 10
	}
	return total
}
```

Tests with totals of 50 and 200 pass whether the condition is `>= 100` or `> 100`, so gomagi reports `LIVED CONDITIONALS_BOUNDARY ... >= -> >`. A test with a total of exactly 100 kills it.

Some mutants change nothing a caller can observe. gomagi makes none where the `if` alone shows it, such as `>=` in `if v > hi { return hi }` before `return v`. The lived mutant of `Clamp` above is one it cannot tell:

```go
func Clamp(v, lo, hi int) int {
	if v < lo {
		return lo
	}
```

`v < lo` and `v <= lo` differ only when `v == lo`, and then `Clamp` returns `lo`, which is `v` unless `lo` is above `hi`. No test of a range in order can kill such a mutant. Mark the line, or the doc comment of a function, with `//gomagi:ignore` and a reason, and gomagi leaves it alone:

```go
	if v < lo { //gomagi:ignore returning lo or v is the same when they are equal
```

## Make more mutants

A run makes 11 kinds of mutant, which change operators. `--include-mutators all` makes all 42, which also remove calls and blocks, force conditions and change literals:

```sh
gomagi run --include-mutators all ./...
```

A run then takes longer, as it makes several times the mutants. `--include-mutators remove-calls,zero-returns` adds only the kinds it names to the 11. [Mutants](../mutants/) gives the rules of each kind.

## See every mutant

`--output report.html` writes a page with each file's lines that hold mutants, their source and what happened to each mutant. `--output report.json` writes the same results as JSON in the report schema of Stryker, which other mutation testing tools also write. [Command line](../command-line/) describes both.

## Gate pull requests

On a pull request, mutate only the lines it changes and fail when the score drops:

```sh
gomagi run --diff origin/main --min-score 80 ./...
```

`--diff` needs the base revision in the clone, so check out with history (`fetch-depth: 0`). [GitHub Actions](../github-actions/) has a complete workflow.
