---
title: How it works
description: How gomagi compiles every mutant of a package into one test binary and runs each mutant against only the tests that reach it.
toc: true
---

## One package, step by step

```mermaid
sequenceDiagram
    autonumber
    participant G as gomagi
    participant C as go test -c
    participant B as test binary
    G->>C: rewrite every operator into a switch, compile once (overlay)
    C-->>G: shared binary
    G->>C: compile the original package with coverage
    C-->>G: coverage binary
    G->>B: run the whole suite without a mutant
    B-->>G: pass, and its duration
    loop each top-level test, in parallel
        G->>B: run the test alone with coverage
        B-->>G: lines it reaches, how often, and its duration
    end
    loop each mutant, in parallel
        G->>B: GOMAGI_ACTIVE=id, the covering tests, fastest first
        B-->>G: first failure: killed
        opt every covering test passed
            G->>B: once per package, the whole suite with a recorder
            B-->>G: the mutants that would change a value
        end
        opt every covering test passed and the mutant would change a value
            G->>B: the whole suite
            B-->>G: killed, or lived
        end
    end
    G->>G: undo what the tests wrote into the package directory
```

1. gomagi replaces each operator it can mutate with a call to a small helper, keeping every line number and evaluating every operand once and in order. The rewritten files reach the compiler through `-overlay`, so nothing in your module changes. With no mutant selected the helpers do what the operator did, and the compiler inlines them all. Each function keeps its body as written beside the switched copy, which runs only when one of that function's mutants is active, so the rest of the package runs at its usual speed; a `//line` directive keeps the copy's positions those of the original. A test that builds the package with `go build` gets the same overlay through `GOFLAGS`.
2. Each top-level test runs alone with coverage, child processes of its own binary included. The lines it reaches decide which mutants it can kill, and its duration orders the tests.
3. Each mutant runs only the tests that reach its line, fastest first, and stops at the first failure. A test that killed another mutant of the line, or of the function, runs first when it is faster than the tests it skips, and the first mutant of every line runs before the second of any.
4. The profiles miss what a process a test starts runs, such as its own binary run again or a command it builds, so every process that holds the rewritten package notes its parent as it starts. When the first run of the suite shows such a process, each test runs alone once more, and a mutant those tests let live then runs the tests that start one before it counts as lived. Elsewhere it counts as lived at once. Only a package whose suite starts such a process that no test starts alone, or one with a test that fails or skips alone, runs the whole suite in its usual order for a survivor. `--whole-suite` runs it for every survivor, which also catches a later test that reads what a covering test left behind, and `--covering-only` never does.

   A process that a test starts with an environment of its own, as with `cmd.Env = []string{"HELPER=1"}`, inherits no variable that names the mutant. The test process writes those variables to a file under its process ID in the user cache directory, and a process started without them reads the file of its parent, so it runs the mutant and leaves its note. Its environment stays as the test made it. Coverage is not written for such a process, so a mutant on a line that only it runs stays NOT COVERED.
5. When the first survivor of a package reaches step 4, the switched sources compile once more with a recorder in place of the helpers, and the whole suite runs once with it and no mutant; a package whose mutants all die never pays for it. Each helper of the recorder computes the original operator and also its mutants, and notes a mutant whose operator would have given another value, or would have changed what runs, as `&&` turned into `||` does. Until that first different value a mutant runs exactly as the original does, so a survivor the recorder never noted passes the whole suite as it passed without a mutant, and step 4 is left out for it. A mutant compiled on its own, or one whose suite run leaves out colliding tests, still runs step 4.

Every run has exactly one mutant active: two active mutants can hide each other.

## Test binaries kept running

A test that takes a few milliseconds spends most of its run starting the process and initializing the package. When three empty starts of the shared binary cost at least 30% of a test's median run, the binary gets one more test file whose `TestMain` keeps it running and runs one top-level test per request, so the covering tests of a mutant run without a start. A package with a `TestMain` of its own keeps it: each `m.Run()` in it serves the requests, and the setup and teardown around it run once. A function that takes `m`, as `goleak.VerifyTestMain(m)` does, gets a value whose `Run` serves and then ends the process, so the leak check runs only in fresh processes. A `TestMain` that uses `m` otherwise, or one in the external test package, keeps a process for every run, and so does Windows.

- A run is decided there only when a test fails. The failing test then runs once more in the same process without the mutant; when it fails again, an earlier run left the process broken, and the run starts a fresh process.
- A batch whose tests all pass there runs again in a fresh process once every batch has passed, so a test that passed on state an earlier run left behind, such as a `sync.Once` that ran without the mutant, never lets a mutant live. A mutant a later batch kills skips that run.
- A process that ends decides the run only by the mutant's endless loop or the time running out. A panic or an exit may come from a goroutine an earlier run left behind.
- The tests of a run go one at a time in source order, the order `-test.run` runs them in a process of its own.
- A run that takes longer than twice a test's median run starts a process of its own, and a package stops keeping binaries running once a hundred runs show that it costs more time than it saves.
- A test that leaves a package variable changed starts a process for every run, since in a kept one it would meet what its earlier runs left. gomagi reads the test files for a function that adds to such a variable, writes an element of it, or assigns it without putting back the value it saved first, and for the tests that call one. It reads them without types, so it does not see a write through a local pointer or by a method.

With `--workers 4`, the median of three runs over the whole module, nao1215/imaging, a fork of disintegration/imaging whose tests take a few milliseconds each, went from 20.6s to 16.7s. On mvdan.cc/gofumpt and on the nine modules of the speed table it made no difference of more than half a second.

## Packages side by side

Packages overlap: one compiles while another's mutants run, and all their test processes share `--workers`. On Linux a process whose tests mostly wait, such as tests that sleep, takes only part of a worker. A run that must be alone, such as one with a colliding test, waits for every other test process.

## Tests of other packages

A package's tests are not the only ones that run its code: the tests of a package that imports it do too, as a command's tests run the library under it. Once every package has run, each mutant its own tests let live or never reached runs with the tests of every other package the patterns name whose test binary links it from the same module. A mutant compiled on its own runs there too, in a binary of those tests compiled with it alone, unless it is in a constant expression or the initializer of a package variable. Coverage has no block for those, so nothing tells which tests reach them. The coverage build of those tests instruments the packages they link as well, so the runs that measure them one by one tell which of them reach each line of these packages, and a mutant runs only the tests that reach its line, the quickest first. A line that only the whole suite reaches, as when a test skips something alone, runs the whole suite. A result from `--cache` keeps what its package's tests reach, and when their package did not run, as when `--diff`, `--exclude` or `--shard` leaves it no mutant, its tests are measured one by one once a survivor needs them, so the outcome does not depend on those flags. When those runs cannot name the tests that reach every line, as when the whole suite fails with coverage, the tests run once without a mutant with the package instrumented, and a mutant whose line they reach runs the whole suite. The packages whose tests run go side by side. It counts as killed when a test fails with it, fails with it again when run alone, and passes without it; a test that fails once and then passes is taken for flaky, and the tests run once more before the mutant keeps its status, and the JSON report then names that package in `killedIn`; a run that ends by a time or memory limit leaves the mutant as it was. A mutant these tests reach and do not kill keeps its status, so a mutant no test of its own package reaches stays not covered. `--covering-only` leaves this out.

## Time and memory

- Inside the test binary, a mutant that runs 100 times as often as its line runs without it in the tests of that run, and at least a million times, stops its process as an endless loop. So does a mutant whose function's loops run, all together, 100 times as often as without it, and at least a million times: a mutant can make another loop of its function endless while its own line runs once per pass. The run goes once more with ten times the count before it counts as timed out, since some mutants run far more often and still end.
- A run gets ten times as long as its tests took without the mutant, and once more four times as long before it counts as timed out.
- A process over `--memory-limit` counts as killed. On Linux gomagi watches its resident memory; elsewhere the test binary checks its heap after each garbage collection.

## Flaky tests

- The suite runs without a mutant first, up to three times. A test that fails and then passes is flaky.
- A kill counts only when the failure repeats. The repeat runs only the failing tests, and the whole selection when they pass alone.
- A kill by a flaky test, a colliding test or a test that never reached the mutant's line must repeat twice more.
- Such a kill then runs the failing tests once more without the mutant. When they fail without it too, the machine failed them, as a test does that cannot open a local port while other suites hold them all: the mutant runs again after 5 seconds, then 20, then a minute, and gomagi stops the package with an error when they still fail.

## Mutants compiled one at a time

An operator that cannot be switched at run time, such as one in a constant declaration or an array length, gets a binary of its own per mutant, as gremlins does for every mutant. `--verify N` builds N switched mutants per package that way and compares the outcomes.

## Running in your package directory

Test binaries run in the package directory, as under `go test`.

- Each test process gets its own `TMPDIR`, and `TMP` and `TEMP` on Windows. These directories are in a tree apart from the test binaries, so a test that removes a directory above its own, as a mutant of a cleanup path can make it do, does not remove the binaries. A test that removes the system's temporary directory still removes them, and then the run fails and says that gomagi's work directory was removed.
- Each test is measured alone, so a line that a test reaches only after another test ran, as the second call of a function that keeps its result does, is NOT COVERED. The whole suite is measured too when a test fails or skips alone, and a mutant of a line only the suite reaches then runs the whole suite. Measuring it for every package would cost each a run of its suite.
- A test that fails beside other processes but passes alone collides, for example by taking a fixed port. Mutants run without such tests, and a survivor then runs the whole suite alone with them. gomagi finds them by starting a copy of the suite 50ms after its first run without a mutant, so it can miss one: a colliding test shorter than that gap, or a copy that starts late on a busy machine, as when other jobs share a CI runner. A test it misses can fail beside a mutant's run and count as a kill. With `--workers 1` no two runs of a package overlap, so no test collides.
- pgregory.net/rapid properties run with `RAPID_SHRINKTIME=0s`, `RAPID_SEED=1` unless you set one, and `RAPID_NOFAILFILE=true`, so they stay short and draw the same inputs in every run.

Before a package's tests first run, gomagi records the files of its directory and of its non-package subdirectories such as `testdata`. After the last mutant it removes what appeared, restores what changed and names both, whether a mutant or the tests without one wrote it, so the next run with `--cache` finds the files it hashed. The directory of a package whose tests run the survivors of another package is recorded the same way before those tests first run for it, and what they wrote there goes when they are done. A new Go file, which may be yours, is moved instead to `gomagi/moved` in your cache directory, and one in the package directory itself is moved before the next build, since the package would not compile with it. A changed Go source file is only reported. Leave those directories alone until the package finishes.
