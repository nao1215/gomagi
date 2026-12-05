# gomagi

[![CI](https://github.com/nao1215/gomagi/actions/workflows/unit_test.yml/badge.svg)](https://github.com/nao1215/gomagi/actions/workflows/unit_test.yml)
![Coverage](https://raw.githubusercontent.com/nao1215/octocovs-central-repo/main/badges/nao1215/gomagi/coverage.svg)
[![Gitleaks](https://github.com/nao1215/gomagi/actions/workflows/gitleaks.yml/badge.svg)](https://github.com/nao1215/gomagi/actions/workflows/gitleaks.yml)
[![Trivy](https://github.com/nao1215/gomagi/actions/workflows/trivy.yml/badge.svg)](https://github.com/nao1215/gomagi/actions/workflows/trivy.yml)
[![govulncheck](https://github.com/nao1215/gomagi/actions/workflows/govulncheck.yml/badge.svg)](https://github.com/nao1215/gomagi/actions/workflows/govulncheck.yml)
[![Gosec](https://github.com/nao1215/gomagi/actions/workflows/gosec.yml/badge.svg)](https://github.com/nao1215/gomagi/actions/workflows/gosec.yml)
[![reviewdog](https://github.com/nao1215/gomagi/actions/workflows/reviewdog.yml/badge.svg)](https://github.com/nao1215/gomagi/actions/workflows/reviewdog.yml)
[![tested with atago](https://img.shields.io/badge/tested%20with-atago-7c3aed?logo=data:image/svg%2Bxml;base64,PHN2ZyB4bWxucz0iaHR0cDovL3d3dy53My5vcmcvMjAwMC9zdmciIHZpZXdCb3g9IjAgMCAyNCAyNCI%2BPHBhdGggZmlsbD0iI2ZmZiIgZD0iTTMuNiA0LjIgMTEuOSAxMmwtOC4zIDcuOC0xLjktMi4yTDcuOSAxMiAxLjcgNi40eiIvPjxyZWN0IGZpbGw9IiNmZmYiIHg9IjEyLjYiIHk9IjE3LjIiIHdpZHRoPSI5LjciIGhlaWdodD0iMi44IiByeD0iMS40Ii8%2BPC9zdmc%2B&logoColor=white)](https://github.com/nao1215/atago)
[![License](https://img.shields.io/github/license/nao1215/gomagi)](./LICENSE)
[![GitHub Downloads (all assets, all releases)](https://img.shields.io/github/downloads/nao1215/gomagi/total)](https://github.com/nao1215/gomagi/releases)
[![OpenSSF Scorecard](https://api.scorecard.dev/projects/github.com/nao1215/gomagi/badge)](https://scorecard.dev/viewer/?uri=github.com/nao1215/gomagi)

<p align="center">
  <img src="doc/images/logo-small.png" alt="Go gopher holding goma-gi sticks over the gomagi title, with mutants marked killed and lived" width="320">
</p>

gomagi changes one operator of your Go code at a time, `<` to `<=` or `+` to `-`, runs your tests against each change, and reports the changes no test noticed. It compiles one test binary per package that holds all its mutants and runs each mutant against only the tests that reach it, so a run takes about as long as those tests do; [GitHub Actions](https://nao1215.github.io/gomagi/github-actions/) shows the timing on gomagi itself, whose tests are slow.

![gomagi on nao1215/jose](doc/images/demo.gif)

Documentation: https://nao1215.github.io/gomagi/

## Quick start

```sh
go install github.com/nao1215/gomagi/cmd/gomagi@latest
gomagi run ./...
```

A dot is a mutant a test killed, `L` one that lived and `T` one that ran past its time limit. Each lived mutant is listed afterwards with its file, line and change, and the summary gives the mutation score, killed / (killed + lived). A lived mutant means a missing test, or a change no caller can observe; [Getting started](https://nao1215.github.io/gomagi/getting-started/) shows how to tell them apart and how to mark the second kind with `//gomagi:ignore`.

## How it works

```mermaid
sequenceDiagram
    participant G as gomagi
    participant B as test binary
    G->>B: compile the package once, every operator behind a switch
    G->>B: run each test alone with coverage
    B-->>G: the lines each test reaches, and how long it takes
    loop each mutant
        G->>B: switch the mutant on, run the tests that reach it, fastest first
        B-->>G: killed at the first failure
        opt those tests pass, a test starts the package in a process, and the mutant changes a value in the suite
            G->>B: run the whole suite
        end
    end
```

The rewritten sources reach the compiler through `-overlay`, so nothing in your module is copied. A mutant that loops far more often than its line runs without it stops itself, and files a mutant writes into the package directory are removed, restored or, for Go files, moved out of the module. [How it works](https://nao1215.github.io/gomagi/how-it-works/) has the details.

## GitHub Actions

[setup-gomagi](https://github.com/nao1215/setup-gomagi) installs a release. On a pull request, mutate only the changed lines and fail below a score:

```yaml
- uses: actions/checkout@v7
  with:
    fetch-depth: 0
- uses: actions/setup-go@v7
  with:
    go-version-file: go.mod
- uses: nao1215/setup-gomagi@v0
- run: gomagi run --diff "origin/${{ github.base_ref }}" --min-score 80 ./...
```

`--shard K/N` splits a full run across jobs, and `--output report.html` writes a page with the source of every mutated line. [Command line](https://nao1215.github.io/gomagi/command-line/) lists every flag.

## Compared with other tools

[Compare](https://nao1215.github.io/gomagi/compare/) describes how each table was made.

### Speed

<!-- BEGIN GENERATED: speed-brief -->
On these packages gomagi ran 14 to 32 times as fast as gremlins and 13 to 105 times as fast as go-mutesting.

[github.com/nao1215/imaging](https://github.com/nao1215/imaging/tree/ef8bef5f1a49010be465d109964dbef5de37fc68) at ef8bef5

| Tool | Wall time | Mutants | Per mutant | Killed | Lived | Timed out | Not covered | Score | Left running |
|---|---:|---:|---:|---:|---:|---:|---:|---:|---:|
| gomagi v0.4.0 | 19.6s | 1493 | 13 ms | 1358 | 130 | 5 | 0 | 91.3% | 0 |
| gomagi v0.4.0 `--covering-only` | 18.0s | 1493 | 12 ms | 1357 | 130 | 6 | 0 | 91.3% | 0 |
| gremlins 0.7.0 | 5m38s | 1680 | 201 ms | 1535 | 134 | 11 | 0 | 92.0% | 0 |
| gremlins 0.7.0 with --timeout-coefficient 10 | 6m08s | 1680 | 219 ms | 1535 | 133 | 12 | 0 | 92.0% | 0 |
| go-mutesting 2.10.46 | 15m53s | 4844 | 197 ms | 4169 | 631 | 0 | 0 | 86.9% | 0 |
| go-mutesting 2.10.46 with --per-test | 4m23s | 4844 | 54 ms | 4168 | 624 | 0 | 8 | 87.0% | 0 |

[github.com/nao1215/jose/internal/cmd](https://github.com/nao1215/jose/tree/3cc5388acfa992235102c282af1498c00fd9a22d/internal/cmd) at 3cc5388

| Tool | Wall time | Mutants | Per mutant | Killed | Lived | Timed out | Not covered | Score | Left running |
|---|---:|---:|---:|---:|---:|---:|---:|---:|---:|
| gomagi v0.4.0 | 6.7s | 301 | 22 ms | 276 | 23 | 0 | 2 | 92.3% | 0 |
| gomagi v0.4.0 `--covering-only` | 6.3s | 301 | 21 ms | 276 | 23 | 0 | 2 | 92.3% | 0 |
| gremlins 0.7.0 | 1m40s | 359 | 278 ms | 331 | 22 | 0 | 6 | 93.8% | 0 |
| gremlins 0.7.0 with --timeout-coefficient 10 | 1m39s | 359 | 276 ms | 331 | 22 | 0 | 6 | 93.8% | 0 |
| go-mutesting 2.10.46 | 9m20s | 1248 | 449 ms | 947 | 291 | 0 | 0 | 76.5% | 0 |
| go-mutesting 2.10.46 with --per-test | 6m31s | 1248 | 313 ms | 948 | 176 | 0 | 114 | 84.3% | 0 |

[github.com/nao1215/sqly/shell](https://github.com/nao1215/sqly/tree/ff4b9622dd4e9c84f0e2c0df37ac35cbff916981/shell) at ff4b962

| Tool | Wall time | Mutants | Per mutant | Killed | Lived | Timed out | Not covered | Score | Left running |
|---|---:|---:|---:|---:|---:|---:|---:|---:|---:|
| gomagi v0.4.0 | 29.0s | 1245 | 23 ms | 1023 | 188 | 9 | 25 | 84.5% | 0 |
| gomagi v0.4.0 `--covering-only` | 27.8s | 1245 | 22 ms | 1023 | 187 | 10 | 25 | 84.5% | 0 |
| gremlins 0.7.0 | 15m31s | 1543 | 603 ms | 1282 | 187 | 9 | 65 | 87.3% | 0 |
| gremlins 0.7.0 with --timeout-coefficient 10 | 15m39s | 1543 | 608 ms | 1283 | 188 | 7 | 65 | 87.2% | 0 |
| go-mutesting 2.10.46 | 50m47s | 3847 | 792 ms | 2691 | 1129 | 0 | 0 | 70.4% | 0 |
| go-mutesting 2.10.46 with --per-test | 16m48s | 3847 | 262 ms | 2688 | 808 | 0 | 328 | 76.9% | 0 |

<!-- END GENERATED: speed-brief -->

### Features

<!-- BEGIN GENERATED: features-brief -->
| Feature | gomagi | gremlins 0.7.0 | go-mutesting 2.10.46 | ooze 0.2.0 | StrykerJS 10.1.1 | PIT 1.30.2 | cargo-mutants 27.1.0 | mutmut 3.8.0 |
|---|---|---|---|---|---|---|---|---|
| Builds once for all mutants instead of once per mutant | yes | no | no | no | yes | yes | no | yes |
| Runs only the tests that reach the mutant | yes | no | yes | no | yes | yes | no | yes |
| Runs those tests fastest first | yes | no | no | no | no | yes | no | yes |
| Checks a survivor against the whole suite | yes | no | no | no | no | no | no | no |
| Stops an endless loop by counting, not by a timeout | yes | no | no | no | yes | partial | no | no |
| Mutates only the lines changed since a git revision | yes | yes | yes | no | partial | no | yes | no |
| Splits a run across CI jobs | yes | no | no | no | no | no | yes | no |
| HTML report | yes | no | yes | no | yes | yes | no | no |
| JSON or XML report | yes | yes | yes | no | yes | yes | yes | partial |
| Names the tests that killed each mutant | yes | no | no | no | yes | yes | no | no |
| Excludes code with a source comment or attribute | yes | yes | yes | no | yes | yes | yes | yes |
| Fails below a mutation score | yes | yes | yes | yes | yes | yes | partial | no |
| Checks its mutant switching against separate builds | yes | no | no | no | no | no | no | no |
| Undoes files the mutants wrote into the project | yes | partial | no | partial | partial | no | partial | partial |
| Reuses the results of a previous run | yes | no | no | no | yes | yes | yes | yes |
<!-- END GENERATED: features-brief -->

## Testing

| Technique | Bug class caught here |
|---|---|
| [Unit tests](internal) | Wrong mutants, rewrites, coverage reading, reports and flags |
| [Differential testing against an independent evaluator](internal/schemata/schemata_integration_test.go) | A switched mutant that computes something other than the mutated source, including overflow and division by zero, on expressions generated with rapid |
| [Fuzzing](.github/workflows/fuzz.yml) | Crashes and lost data when reading coverage profiles, git diffs and command lines; rewritten sources that do not compile or move a line |
| [Metamorphic relations between runs](internal/engine/engine_integration_test.go) | Outcomes that change with `--workers`, a second run, `--covering-only` or the lines `--diff` selects |
| [Property-based tests](internal/report/report_test.go) | A JSON report whose totals disagree with the mutants it lists |
| [Work bounds on fixtures](internal/engine/engine_integration_test.go) | A change that compiles more test binaries or starts more test processes, counted instead of timed so any machine gives the same answer |
| [Golden files](internal/report/testdata) | Unintended changes to the HTML and JSON reports |
| [CLI E2E with atago](e2e/atago) | Wrong behavior of the built command: exit codes, output, reports, sharding |
| [Engine tests on fixture modules](testdata) | Tests that collide, tests that run their own binary, files written by mutants, shards that miss or repeat a mutant |
| [Third-party modules](https://nao1215.github.io/gomagi/development/#third-party-modules) | Wrong outcomes, mismatches with separate builds, files left changed and processes left running, on 17 pinned modules, most also on macOS and Windows |
| [Mutation testing with gomagi](.github/workflows/mutation.yml) | Logic no test of gomagi would notice going wrong |

[Development](https://nao1215.github.io/gomagi/development/) lists the commands.

## License

[MIT](./LICENSE)

The [Go gopher](https://go.dev/blog/gopher) was designed by [Renee French](https://reneefrench.blogspot.com/) and is licensed under [CC BY 4.0](https://creativecommons.org/licenses/by/4.0/). Artwork details are in [image attribution](doc/images/ATTRIBUTION.md).
