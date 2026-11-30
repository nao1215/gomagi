# gomagi

[![Go Reference](https://pkg.go.dev/badge/github.com/nao1215/gomagi.svg)](https://pkg.go.dev/github.com/nao1215/gomagi)
[![License](https://img.shields.io/github/license/nao1215/gomagi)](./LICENSE)
[![MultiPlatformUnitTest](https://github.com/nao1215/gomagi/actions/workflows/unit_test.yml/badge.svg)](https://github.com/nao1215/gomagi/actions/workflows/unit_test.yml)
[![reviewdog](https://github.com/nao1215/gomagi/actions/workflows/reviewdog.yml/badge.svg)](https://github.com/nao1215/gomagi/actions/workflows/reviewdog.yml)
[![Gosec](https://github.com/nao1215/gomagi/actions/workflows/gosec.yml/badge.svg)](https://github.com/nao1215/gomagi/actions/workflows/gosec.yml)
[![Trivy](https://github.com/nao1215/gomagi/actions/workflows/trivy.yml/badge.svg)](https://github.com/nao1215/gomagi/actions/workflows/trivy.yml)
[![govulncheck](https://github.com/nao1215/gomagi/actions/workflows/govulncheck.yml/badge.svg)](https://github.com/nao1215/gomagi/actions/workflows/govulncheck.yml)
![Coverage](https://raw.githubusercontent.com/nao1215/octocovs-central-repo/main/badges/nao1215/gomagi/coverage.svg)
[![tested with atago](https://img.shields.io/badge/tested%20with-atago-7c3aed?logo=data:image/svg%2Bxml;base64,PHN2ZyB4bWxucz0iaHR0cDovL3d3dy53My5vcmcvMjAwMC9zdmciIHZpZXdCb3g9IjAgMCAyNCAyNCI%2BPHBhdGggZmlsbD0iI2ZmZiIgZD0iTTMuNiA0LjIgMTEuOSAxMmwtOC4zIDcuOC0xLjktMi4yTDcuOSAxMiAxLjcgNi40eiIvPjxyZWN0IGZpbGw9IiNmZmYiIHg9IjEyLjYiIHk9IjE3LjIiIHdpZHRoPSI5LjciIGhlaWdodD0iMi44IiByeD0iMS40Ii8%2BPC9zdmc%2B&logoColor=white)](https://github.com/nao1215/atago)
[![OpenSSF Scorecard](https://api.scorecard.dev/projects/github.com/nao1215/gomagi/badge)](https://scorecard.dev/viewer/?uri=github.com/nao1215/gomagi)

gomagi runs mutation testing on Go packages: it changes one operator at a time (`<` to `<=`, `+` to `-`) and reports the changes your tests do not notice. It is built to be fast enough to run on every pull request.

| sqly `./shell`, 4 workers | Mutants run | Wall time | User CPU time |
|---|---|---|---|
| gremlins v0.6.0 | 1,034 | 20m35s | 9,994 s |
| gomagi | 970 | 3m06s | 795 s |
| gomagi `--confirm covering` | 970 | 46s | 162 s |

Measured on [sqly](https://github.com/nao1215/sqly) at c3d3a27 (982 mutants of gomagi, 454 tests) on an AMD Ryzen AI Max+ 395 with Go 1.26.11. On the 982 mutants both tools produce, gomagi agrees with every gremlins kill except 5 that it reports as timed out, and kills one mutant gremlins reports as lived. gremlins also counts 150 mutants gomagi does not make: string concatenations, which do not compile and which gremlins reports as killed, and a second, identical mutant for every binary minus. gomagi runs 83 mutants gremlins reports as not covered, because coverage profiles leave out `case` conditions and `for` post statements.

## Install

```sh
go install github.com/nao1215/gomagi/cmd/gomagi@latest
```

## Quick start

Run it from a module, with go package patterns as for `go test`:

```sh
gomagi run ./...
```

On the fixture module in [testdata/calc](testdata/calc):

```text
example.com/calc: 25 mutants (1 rebuilt one at a time), 9 tests, build 262ms, coverage 13ms
LIVED CONDITIONALS_BOUNDARY calc.go:13:7 < -> <=
LIVED CONDITIONALS_BOUNDARY calc.go:16:7 > -> >=

Killed: 21, Lived: 2, Not covered: 2
Timed out: 0, Not viable: 0
Test efficacy: 91.30%
Mutator coverage: 92.00%
Elapsed: 643ms
```

A lived mutant is a change no test noticed: here no test calls `Clamp` with a value equal to its bounds. Test efficacy is killed / (killed + lived), and mutator coverage is the share of mutants some test executes, as gremlins defines them.

## How it works

1. Every operator gomagi can switch at run time becomes a call to a small helper, spliced into a copy of the source with every line number kept. One test binary per package then holds all mutants, and the environment variable `GOMAGI_ACTIVE` selects one.
2. Each top-level test runs alone once, with coverage, to learn which mutants it reaches and how long it takes.
3. Each mutant runs only the tests that reach it, fastest first, stopping at the first failure. Its time limit comes from those tests' own durations.
4. A mutant those tests let live runs against the rest of the suite before it is reported as lived, so a test whose coverage was not recorded, such as one that starts a child process, can still kill it.

An operator that cannot be switched at run time, such as one in a constant declaration, is compiled one mutant at a time instead. `--verify N` compiles N switched mutants per package that way too and fails the run when an outcome differs.

## Command line

```text
gomagi run [flags] [packages]
```

| Flag | Default | Meaning |
|---|---|---|
| `--workers` | half the CPUs | test binaries run at the same time |
| `--confirm` | `suite` | `suite` runs the rest of the suite for a mutant the covering tests let live; `covering` trusts the covering tests |
| `--matrix` | false | run every covering test of a mutant, list all killing tests in the report, and print how many mutants each test kills and how many no other test kills |
| `--verify` | 0 | per package, compile this many switched mutants on their own and fail if an outcome differs |
| `--timeout-coefficient` | 10 | multiplier on the unmutated test time before a mutant counts as timed out |
| `--memory-limit` | 4096 | stop a test process whose resident memory passes this many MiB (Linux), 0 for no limit; the mutant counts as killed |
| `--diff` | | mutate only the lines changed since this git revision, such as `origin/main` |
| `--tags` | | comma-separated build tags |
| `--output` | | also write a JSON report to this file |
| `--threshold-efficacy` | 0 | exit 3 when test efficacy is below this percentage |

Exit codes: 0 success, 1 failure, 2 invalid command line, 3 below `--threshold-efficacy`.

The JSON report keeps the fields of the gremlins report with their meaning (`go_module`, `files[].mutations[].status`, `test_efficacy`, `mutants_total`, `mutator_statistics`), so scripts written for gremlins read it unchanged. File names are relative to the directory gomagi runs in. It adds `killed_by` (the tests that failed), `rebuilt`, `suite_only`, `out_of_memory` and per-package timings.

## Mutants

| Type | Change |
|---|---|
| `ARITHMETIC_BASE` | `+` and `-` swap, `*` and `/` swap, `%` becomes `*` (numbers only) |
| `CONDITIONALS_BOUNDARY` | `<` becomes `<=`, `>` becomes `>=`, and back |
| `CONDITIONALS_NEGATION` | `==` and `!=` swap, `<` becomes `>=`, `>` becomes `<=` |
| `INCREMENT_DECREMENT` | `++` and `--` swap |
| `INVERT_NEGATIVES` | `-x` becomes `+x` |

These are the operators gremlins enables by default. Generated files and files that import `C` are not mutated.

## Development

`make test` runs the unit tests, `make e2e` runs the [atago](https://github.com/nao1215/atago) specs in [e2e/atago](e2e/atago), and `make lint` runs golangci-lint, the architecture rules and `go tool harai`, which fails on a function no command reaches, on statements repeated elsewhere and on a test file named after no source file. See [AGENTS.md](AGENTS.md) for the rules of the code base.

## License

[MIT](./LICENSE)
