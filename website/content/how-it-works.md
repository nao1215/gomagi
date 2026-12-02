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
            G->>B: the whole suite
            B-->>G: killed, or lived
        end
    end
    G->>G: undo what the mutants wrote into the package directory
```

1. gomagi type-checks the package, finds each operator it can mutate and splices a call to a small helper in its place, keeping every line number and evaluating every operand once and in the original order. The rewritten files reach the compiler through `-overlay`; nothing in your module is copied or changed. With no mutant selected the helpers do what the operator did, and the compiler inlines every one of them, so an operator costs a comparison with the selected mutant rather than a function call; with calls, the byte scans of buger/jsonparser ran nineteen times slower than the original. The tests get the overlay in `GOFLAGS` too, so a test that builds the package with `go build` or `go run` builds the same mutant.
2. Each top-level test runs alone once with a coverage profile, which includes what the child processes it starts from its own binary executed. Its lines tell which mutants it can reach; its duration orders the tests. When a test fails or skips alone, the whole suite runs once more with coverage, and a mutant only that run reaches goes straight to the whole suite instead of counting as not covered.
3. Each mutant runs only the tests that reach its line, fastest first, in batches whose time roughly doubles, and stops at the first failure. A mutant a fast test kills never waits for a slow one. Tests that pass alone can still fail together, when one leaves state another rejects; the first time a batch kills a mutant, it also runs without one, and a batch that fails then runs its tests one at a time.
4. A mutant those tests let live runs against the whole suite, in its usual order, before it counts as lived, unless `--covering-only` is set. A test that reads what a covering test left behind sees the mutant only after that test ran. Each mutant runs the suite on its own: with two mutants active at once, one can hide the other's effect, such as one that stores a value one too high and one that reads it back one too low, and a passing run would let both live.

## Packages side by side

Several packages are in progress at once: one compiles and measures its coverage while another's mutants run, and a package waiting for its last mutant leaves its idle workers to the next. The test processes and builds of all of them together stay within `--workers`, where on Linux a process whose tests used little processor time without a mutant, such as tests that sleep or wait for a server, counts as a part of a worker in proportion to the time they used, at least an eighth; with `--workers 1` every process still runs alone. The package with the most mutants starts first and gets a free worker before the packages after it, and the progress still comes package by package in import path order. A run that must have the machine to itself, such as two copies of a suite checked for collisions or a run that includes a colliding test, waits until every other test process has ended and holds the others back until it ends.

## Time and memory

A mutant that turns `n--` into `n++` can loop forever. Coverage counts how often each line runs without a mutant, and a loop condition counts the iterations of its body; inside the test binary, a mutant that runs 100 times as often, and at least a million times, ends its process without waiting for a clock. That run goes once more with ten times the count, and only a run that reaches it too counts as timed out: a mutant can make its line run far more often and still end, as a `break` turned into `continue` in tidwall/pretty's backslash scan runs eleven million times over the suite and ends in a quarter of a second. The run ends with a note of how many runs took that second chance. A process that holds more memory than `--memory-limit` ends as killed: on Linux gomagi watches the resident memory of the process, elsewhere the test binary checks its Go heap after every garbage collection. The time limit, ten times what the selected tests took without the mutant, stays for a mutant that blocks; a run that hits it runs once more with four times as long before it counts as timed out, since the limit was measured on a machine the mutants were not yet sharing. The run ends with a note of how many runs took that second chance and how many of them then finished.

## Flaky tests

The suite runs without a mutant before anything is mutated, while the tests are measured one by one. When it fails, it runs again with the machine to itself, three times at most; a test that failed and then passed is flaky. So is a test that fails alone while its coverage is measured and passes on one of two more tries; one that fails all three is used only in whole-suite runs. A test set apart as colliding is treated the same, since a test that fails beside other processes may as well fail by chance. So is a test that never reached the mutant's line when it ran alone and fails in a whole-suite run: it can fail because the mutant changed what an earlier test left behind, which happens again on every run, or by chance on a busy machine, as the proxy tests of gorilla/websocket did. Any run that its tests fail with a mutant runs once more, and the failure counts only when it repeats: a test that fails without a mutant one run in thirty, as some of gorilla/websocket's do, would otherwise kill mutants it cannot detect, and one that then passes is flaky from then on. The repeat runs only the tests that failed, each of which passed alone without a mutant; when they pass alone, the run's tests all run again, since a test can fail only after an earlier one left behind what the mutant changed. A run with a mutant that only flaky or colliding tests failed runs twice more, and the mutant counts as killed only when every run fails, so a test that fails by chance one time in two, independently of its other runs, kills a living mutant one time in eight rather than one in two.

## Mutants compiled one at a time

An operator that cannot be switched at run time, such as one in a constant declaration or an array length, is compiled into a binary of its own for each mutant, the way gremlins builds every mutant. `--verify N` compiles N switched mutants per package the same way and compares the outcomes, which checks the rewriting on your code.

## Running in your package directory

Test binaries run in the package directory, as under `go test`, so tests find their `testdata` and the repository around them. Two things keep parallel runs apart, and a third keeps property tests short and repeatable:

- Each test process gets its own temporary directory through `TMPDIR`, and `TMP` and `TEMP` on Windows, so tests that write a fixed name under `os.TempDir` do not meet another copy of themselves.
- A test that fails or skips while coverage is measured beside other processes, but passes alone, collides with them, for example by starting a server on a fixed port. So does a test that fails when two copies of the whole suite run at once, which gomagi tries once coverage is measured, since mutants run the same test side by side. Mutants then run side by side without such tests, and a mutant the other tests let live runs the whole suite again afterwards, one mutant at a time and with those tests in it, so a colliding test still sees what earlier tests left behind. When every test of the package collides, or the suite fails without the colliding tests because another test needs what they do, every run that includes them runs alone. A collision neither check reveals still needs `--workers 1`.
- pgregory.net/rapid properties run with `RAPID_SHRINKTIME` zero, a fixed `RAPID_SEED` unless your environment sets one, and `RAPID_NOFAILFILE`. A property that a mutant fails reports the input as it found it instead of spending up to thirty seconds making it smaller, which changes nothing gomagi reports; on github.com/nao1215/imaging, whose mutants many property tests kill, a run takes a fifth less time. With the seed fixed, a property draws the same inputs in every run, so a mutant that only some inputs reveal gets the same verdict on every run, as one in sqly's shell package that its state-machine property found in one run of three now lives every time. No fail file under `testdata` carries one mutant's failing input into the runs of the next.

A mutant can write where the original code would not: a man page generated into the current directory because a temporary path came out empty, a failure file of a property test under `testdata`, a fixture rewritten in place. Before the mutants of a package run, gomagi records the files of its directory and its non-package subdirectories, such as `testdata`, and keeps copies of the small ones. Afterwards it removes what appeared, restores what changed or vanished, and names both in the progress. That happens once per package, after its last mutant: a file one mutant writes is still there while later mutants of the same package run, and a test that fails because of it kills them. A Go source file that changed is only reported, since you may be editing it; any other file you add or change in those directories while their mutants run is removed or restored the same way, so leave them alone until the package finishes.
