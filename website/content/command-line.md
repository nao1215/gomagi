---
title: Command line
description: The flags of gomagi run, its exit codes, its progress output and its text, JSON and HTML reports.
toc: true
---

```text
gomagi run [flags] [packages]
gomagi --version
gomagi --help
```

Packages are go package patterns such as `./...`, the default, or `./shell`. Flags take two dashes and may come before, between or after the packages; `--` ends them.

## Flags

<!-- BEGIN GENERATED: flags -->
| Flag | Meaning |
|---|---|
| `--workers N` | test binaries run at the same time (default: half the CPUs); on Linux, ones whose tests mostly wait count as a part of one, up to 8 per worker |
| `--covering-only` | report a mutant the covering tests let live as lived without running the whole suite, even in a package whose tests start processes that run it, or the tests of other packages; faster, but misses kills by those |
| `--whole-suite` | run the whole suite for every mutant the covering tests let live; by default only a package whose tests start processes that run it, whose coverage the profile may miss, does |
| `--diff REV` | mutate only the lines changed since the git revision REV, such as origin/main |
| `--exclude REGEXP` | leave out the files whose path relative to this directory, with slashes and symbolic links resolved, the regular expression matches, such as '_gen\.go$' or '^cmd/'; may repeat |
| `--critical PATTERN` | test the packages PATTERN names, such as ./internal/auth/..., hardest: make there the first four kinds --include-mutators names as well, say why survivors lived, list each mutant no test runs, and count them all by outcome; may repeat |
| `--exclude-mutators LIST` | leave out the kinds of mutant LIST names, comma separated, each as the report names it in lower case with dashes, such as invert-bitwise; may repeat |
| `--include-mutators LIST` | make more mutants: all for every kind gomagi has, or a comma-separated list of the kinds runs leave out by default: remove-calls, zero-returns, remove-blocks, remove-assignments, remove-operands, force-conditions, remove-not, invert-booleans, change-numbers, change-strings, remove-statements, nil-errors, replace-arithmetic, replace-comparisons, replace-bitwise, force-loops, run-now, break-ranges, zero-fields, nil-contexts, unwrap-errors, ignore-recovers, remove-select-cases, negate-conditions, true-returns, detach-contexts, remove-loopctrl, swap-min-max, swap-calls, buffer-channels, empty-returns; may repeat |
| `--tags TAG,...` | build tags |
| `--output FILE` | also write a report to FILE: HTML when FILE ends in .html, Markdown when it ends in .md, JSON otherwise |
| `--matrix` | run every covering test of a mutant and report which tests kill which mutants |
| `--shard K/N` | run only the K-th of N equal parts of the mutants, for N parallel CI jobs |
| `--verify N` | per package, compile N switched mutants on their own and fail when an outcome differs |
| `--cache` | reuse the result of a package whose code, tests, go.mod and flags have not changed since a run with --cache, kept in the user cache directory |
| `--cache-mutants` | --cache, and in a package that changed, reuse the outcome of each mutant whose function, test files and the code its tests ran have not changed |
| `--min-score P` | exit 3 when the mutation score, killed / (killed + lived), is below P percent; with P > 0, a run with mutants but none killed or lived also exits 3 |
| `--min-coverage P` | exit 3 when the share of mutants some test reaches, killed, lived or timed out, is below P percent |
| `--memory-limit MIB` | stop a test process that holds more than MIB MiB, 0 for no limit; the mutant counts as killed (default 4096; on Linux, the memory of the machine or the container split among the workers when that is less, at least 512) |
| `--version` | print the version |
| `--help` | print this help |
<!-- END GENERATED: flags -->

### --covering-only and --whole-suite

The coverage of a test misses what a process it starts does, such as its own binary run again or a command it builds with `go build`. Each such process leaves a note as it starts, so gomagi knows the tests that start one, and a mutant the tests covering its line let live runs those tests before it is reported as lived. Only in a package whose suite starts such a process that no test starts alone, or with a test that fails or skips when it runs alone, does a survivor run against the whole suite of its package, in the usual order, first.

`--whole-suite` runs the whole suite for every survivor in every package. It also catches a kill by a test that reads state a covering test left behind, which no package measured for [Compare](../compare/) had, at the cost of one suite run per survivor. `--covering-only` never runs it, not even where tests start processes, and leaves out the run of each survivor with the tests of other packages that [How it works](../how-it-works/#tests-of-other-packages) describes.

### --shard

The parts follow the import paths of the packages and the source order of the mutants, so every job of a matrix selects the same split, and the parts together hold every mutant once. A package with no mutant in a part is not built by that job.

### --verify

Most mutants run inside one shared test binary. `--verify N` compiles N of them per package as separate binaries, the way a tool without a shared binary would, and fails the run when an outcome differs and each side repeats it in every one of up to four more runs. It checks gomagi's rewriting on your code; a difference that does not repeat comes from a flaky test and is only named in a note.

## Exit status

| Code | Meaning |
|---|---|
| 0 | the run finished and passed the configured thresholds |
| 1 | the run failed, for example a package whose tests fail without any mutant, or `--verify` found a difference |
| 2 | the command line is invalid |
| 3 | the score is below `--min-score`, coverage is below `--min-coverage`, or a positive `--min-score` was set and the run had mutants but none was killed or lived |

A package that cannot be mutated is reported after the others finish; its failure sets exit code 1.

## Progress

On a terminal gomagi writes a row per package, named within its module, with one mark per mutant as it finishes: `.` killed, `L` lived, `T` timed out, `x` not viable. Killed marks are green, lived marks red and timed-out marks yellow, and the summary colors the same counts, unless `NO_COLOR` is set. The width follows `COLUMNS`, or 80. Written to a pipe or a file, as in CI, the progress is one line per package and per note. Packages appear in the order they start, the one with the most mutants first, so the first is reported while it runs.

Notes include a package that stopped, as soon as it stops, tests that fail when run alone, packages whose tests collide with each other, and files the tests wrote into the package directory that gomagi removed or restored, and Go files the mutants wrote there that gomagi moved, with where it moved them. When no mutant finishes for a minute, a note names what is still running, such as a build or the tests of a mutant, and for how long, so a CI job stopped for its time shows where the run was. [How it works](../how-it-works/) explains each of them.

## Reports

The summary goes to standard output: the lived mutants, then the totals.

`--output report.json` writes the results in the [mutation-testing-report-schema](https://github.com/stryker-mutator/mutation-testing-elements/tree/master/packages/report-schema) of Stryker, version 2, which the mutation-testing-elements viewer and the Stryker dashboard read. `files` maps each path, relative to the directory gomagi runs in, to its `source` and its `mutants`, each with an `id`, its kind as `mutatorName`, the `replacement`, its `location` and a `status`: `Killed`, `Survived` (LIVED in the text summary), `NoCoverage`, `Timeout` or `CompileError` (NOT VIABLE). `killedBy` lists the tests that failed, `coveredBy` the tests whose coverage reaches the mutant's line, and `statusReason` says when the tests ran out of memory and, for a survivor `--whole-suite` or `--critical` explained, why it lived, as on its LIVED line. gomagi adds `rebuilt`, for a mutant compiled on its own, and `suiteOnly`, for one only the whole suite killed. `performance` holds the build, coverage and mutation milliseconds summed over the packages, and `framework` the gomagi version. Columns count UTF-16 code units, as the viewer does.

`--output report.html` writes one self-contained page: the totals, then each file with the lines that hold mutants, their source and the outcome and killing tests of each mutant. Files with a lived mutant start expanded.

`--matrix` adds, per package, the number of mutants each test kills and the number no other test kills. A test that kills nothing alone adds no detection the rest of the suite lacks.
