# Changelog

All notable changes to this project are documented in this file. The format is based on [Keep a Changelog](https://keepachangelog.com/en/1.1.0/), and this project adheres to [Semantic Versioning](https://semver.org/spec/v2.0.0.html).

## [Unreleased]

## [0.1.2] - 2026-12-01

### Fixed

- A constant shift or bitwise operation that takes a float type from its context, such as `1 << 10` in a `map[string]float64` in himorime, no longer makes the rewritten package fail to compile; it is compiled one mutant at a time.
- The JSON report writes `"files": []` and `"packages": []` instead of null when nothing was mutated, such as for a module without mutants, so readers of the gremlins layout can iterate over them.

## [0.1.1] - 2026-12-01

### Changed

- Mutants the covering tests let live run the whole suite in groups of up to eight, active together and each from a different function, when the suite takes a second or more; a group that fails splits until each mutant runs alone, so a kill is always one mutant's. robfig/cron went from 587 s to 352 s and shopspring/decimal from 478 s to 249 s (32 CPUs, `--workers 4`).
- A package with a test that collides with other test processes, such as one that listens on a fixed port, no longer runs every mutant one at a time: mutants run side by side without that test, and the ones the other tests let live run it afterwards.
- When the covering tests still to run take half as long as the whole suite, the suite runs in their place, so a mutant that lives runs its slow tests once.
- The progress names each rewritten line the compiler rejects; gomagi then compiles the mutants around it one at a time.

### Fixed

- A flaky test no longer stops a package or kills mutants by chance: the suite without a mutant and a test that fails alone run up to three times, and a kill made only by a flaky test, or by a test set apart as colliding, counts only when two more runs fail too.
- The collision check starts its second copy of the suite 50 ms later, so a test that ignores a failure to listen on a fixed port, as go-chi/chi's TestWrapWriterHTTP2 does, is found to collide instead of killing mutants of other runs.
- Test binaries carry the name go test gives them, such as cobra.test, so tests that read os.Args[0], as spf13/cobra's do, pass.
- Packages that declare a name the helper file imports, such as cmp in golang/snappy's tests, compile.
- The right side of && or || that starts on the next line compiles once rewritten, instead of moving its whole function to one-at-a-time builds.
- A constant whose type a local name hides at its site, as a range variable called index does in sergi/go-diff, and a continue in an endless loop with a labeled break of an inner loop, as in BurntSushi/toml, no longer make the rewritten package fail to compile.
- `--verify` runs a mutant whose shared and separate outcomes differ once more on each side, and reports a difference only when both sides repeat their outcome; a flaky test, such as one with a short deadline on a busy machine, is named in a note instead of failing the run.
- `gomagi --version` prints the version a `go install github.com/nao1215/gomagi/cmd/gomagi@v0.1.0` build records instead of `devel`.

## [0.1.0] - 2026-12-01

### Added

- `gomagi run` mutates the packages named by go package patterns with eleven kinds of mutant: arithmetic, conditional boundary and negation, increment/decrement, unary negation, logical, loop control, assignment, removed self-assignment, bitwise and bitwise assignment.
- One test binary per package holds every switchable mutant; each mutant runs only the tests whose coverage reaches it, fastest first, and a mutant those tests let live runs against the whole suite before it is reported as lived (`--covering-only` skips that step).
- Sites that cannot be switched at run time, such as constant declarations, are compiled one mutant at a time; `--verify N` compiles N switched mutants per package the same way and fails the run when an outcome differs.
- A memory limit per test process (`--memory-limit`), a time limit of ten times the unmutated duration of the tests a mutant runs, and `--min-score` for CI gates on the mutation score, killed / (killed + lived); a run with no killed or lived mutant, such as `--diff` on a change without Go code, passes the gate.
- A JSON report (`--output`) that keeps the gremlins field names and adds the killing tests, rebuilt mutants and memory-limit kills.
- `--output` writes a self-contained HTML page instead of JSON when the file name ends in `.html`: the totals, then each file with the lines that hold mutants, their source and the outcome of each mutant.
- A test that builds the package with the go command, such as one that runs the built command, builds the same mutant: the overlay reaches it through `GOFLAGS`.
- `--diff REV` mutates only the lines changed since a git revision.
- `--matrix` runs every covering test of a mutant and reports, per test, how many mutants it kills and how many no other test kills.
- A package that cannot be mutated, such as one whose tests already fail, is reported after the packages that finished instead of stopping the run.
- `--shard K/N` runs only the K-th of N equal parts of the mutants, so N CI jobs share one run; the parts follow import paths and source order, and together they hold every mutant once.
- On Linux, a process a test started that left the test's process group, such as the child of a timeout command a mutant keeps from ending, is found by its temporary directory and killed when the run ends.
- What mutants write into a package directory while they run, such as a file generated into the current directory instead of a temporary one, a rapid failure file under testdata or a fixture rewritten in place, is removed or restored after the package finishes and named in the progress; a changed Go source file is only reported.
- A `//gomagi:ignore` comment at the end of a line keeps gomagi from mutating that line, and in the doc comment of a function it keeps gomagi from mutating the function.
- `--cache` keeps the result of each package in the user cache directory and reuses it while the package's files, the files of the packages its tests build from the module or from a module replaced by a local directory, go.mod, go.sum, the go settings, the mutants selected, the flags that change outcomes and the gomagi executable stay the same. It is off by default.
- A mutant that runs far more often than its line runs without it stops its own test process as an endless loop, and one that holds more memory than `--memory-limit` stops it as killed, without waiting for the time limit.
