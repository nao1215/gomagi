# Changelog

All notable changes to this project are documented in this file. The format is based on [Keep a Changelog](https://keepachangelog.com/en/1.1.0/), and this project adheres to [Semantic Versioning](https://semver.org/spec/v2.0.0.html).

## [Unreleased]

### Added

- `gomagi run` mutates the packages named by go package patterns with the gremlins default operators: arithmetic, conditional boundary, conditional negation, increment/decrement and unary negation.
- One test binary per package holds every switchable mutant; each mutant runs only the tests whose coverage reaches it, fastest first, and a mutant those tests let live runs against the rest of the suite before it is reported as lived (`--confirm covering` skips that step).
- Sites that cannot be switched at run time, such as constant declarations, are compiled one mutant at a time; `--verify N` compiles N switched mutants per package the same way and fails the run when an outcome differs.
- A memory limit per test process (`--memory-limit`), a time limit of ten times the unmutated duration of the tests a mutant runs, and `--threshold-efficacy` for CI gates.
- A JSON report (`--output`) that keeps the gremlins field names and adds the killing tests, rebuilt mutants and memory-limit kills.
- `--output` writes a self-contained HTML page instead of JSON when the file name ends in `.html`: the totals, then each file with the lines that hold mutants, their source and the outcome of each mutant.
- `--diff REV` mutates only the lines changed since a git revision.
- `--matrix` runs every covering test of a mutant and reports, per test, how many mutants it kills and how many no other test kills.
- A package that cannot be mutated, such as one whose tests already fail, is reported after the packages that finished instead of stopping the run.
- `--operators all` adds the other six gremlins kinds: logical, loop-control, assignment, removed self-assignment, bitwise and bitwise-assignment mutants.
- `--shard K/N` runs only the K-th of N equal parts of the mutants, so N CI jobs share one run; the parts follow import paths and source order, and together they hold every mutant once.
- A `//gomagi:ignore` comment at the end of a line keeps gomagi from mutating that line, and in the doc comment of a function it keeps gomagi from mutating the function.
- A mutant that runs far more often than its line runs without it stops its own test process as an endless loop, and one that holds more memory than `--memory-limit` stops it as killed, without waiting for the time limit.
