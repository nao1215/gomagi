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
[![OpenSSF Scorecard](https://api.scorecard.dev/projects/github.com/nao1215/gomagi/badge)](https://scorecard.dev/viewer/?uri=github.com/nao1215/gomagi)

<p align="center">
  <img src="doc/images/logo-small.png" alt="Go gopher holding goma-gi sticks over the gomagi title, with mutants marked killed and lived" width="320">
</p>

gomagi changes one operator of your Go code at a time, `<` to `<=` or `+` to `-`, runs your tests against each change, and reports the changes no test noticed. It compiles each package once for all its mutants and runs each mutant against only the tests that reach it, so a run fits in a pull request.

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
        opt those tests pass
            G->>B: run the rest of the suite
        end
    end
```

The rewritten sources reach the compiler through `-overlay`, so nothing in your module is copied. A mutant that loops far more often than its line runs without it stops itself, and files a mutant writes into the package directory are removed or restored after the run. [How it works](https://nao1215.github.io/gomagi/how-it-works/) has the details.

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

<!-- BEGIN GENERATED: features -->
| Feature | gomagi | gremlins 0.6.0 | go-mutesting 2.10.46 | ooze 0.2.0 | StrykerJS 10.1.1 | PIT 1.30.2 | cargo-mutants 27.1.0 | mutmut 3.8.0 |
|---|---|---|---|---|---|---|---|---|
| Builds once for all mutants instead of once per mutant | yes [^const] | no | no | no | yes | yes [^pit] | no | yes |
| Runs only the tests that reach the mutant | yes | no | yes | no | yes | yes | no | yes |
| Runs those tests fastest first | yes | no | no | no | no | yes | no | yes |
| Checks a survivor against the whole suite | yes | no | no | no | no | no | no | no |
| Stops an endless loop by counting, not by a timeout | yes | no | no | no | yes | partial [^loop] | no | no |
| Mutates only the lines changed since a git revision | yes | yes | yes | no | partial [^lines] | no | yes | no |
| Splits a run across CI jobs | yes | no | no | no | no | no | yes | no |
| HTML report | yes | no | yes | no | yes | yes | no | no |
| JSON or XML report | yes | yes | yes | no | yes | yes | yes | partial [^counts] |
| Names the tests that killed each mutant | yes | no | no | no | yes | yes | no | no |
| Excludes code with a source comment or attribute | yes | no | yes | no | yes | yes | yes | yes |
| Fails below a mutation score | yes | yes | yes | yes | yes | yes | partial [^missed] | no |
| Checks its mutant switching against separate builds | yes | no | no | no | no | no | no | no |
| Undoes files the mutants wrote into the project | yes [^guard] | partial [^copy] | no | partial [^copy] | partial [^copy] | no | partial [^copy] | partial [^copy] |
| Reuses the results of a previous run | no | no | no | no | yes | yes | yes | yes |

[^const]: gomagi builds a mutant of a constant declaration or an array length on its own.
[^guard]: In the package directory and its subdirectories that hold no other package, such as testdata.
[^pit]: PIT changes the bytecode of each mutant in memory and swaps it in; nothing is recompiled.
[^loop]: PIT drops mutants of some loops that would likely never end, before running them.
[^lines]: StrykerJS takes line ranges written by hand, not a git revision.
[^counts]: mutmut exports summary counts, not each mutant.
[^missed]: cargo-mutants exits 2 when any mutant is missed; it has no score threshold.
[^copy]: The tool runs in a copy of the project and deletes the copy, so files written outside the copy, or through a symlink of ooze, stay.

Checked against each tool's documentation, CLI help or source at the version in the header, on 2026-11-30. go-mutesting is the jonbaldie fork, which continues avito-tech/go-mutesting.
<!-- END GENERATED: features -->

## Testing

| Technique | Bug class caught here |
|---|---|
| [Unit tests](internal) | Wrong mutants, rewrites, coverage reading, reports and flags |
| [Differential testing against an independent evaluator](internal/schemata/schemata_integration_test.go) | A switched mutant that computes something other than the mutated source, including overflow and division by zero, on expressions generated with rapid |
| [Fuzzing](.github/workflows/fuzz.yml) | Crashes and lost data when reading coverage profiles, git diffs and command lines |
| [Golden files](internal/report/testdata) | Unintended changes to the HTML report |
| [CLI E2E with atago](e2e/atago) | Wrong behavior of the built command: exit codes, output, reports, sharding |
| [Engine tests on fixture modules](testdata) | Tests that collide, tests that run their own binary, files written by mutants, shards that miss or repeat a mutant |
| [Mutation testing with gomagi](.github/workflows/mutation.yml) | Logic no test of gomagi would notice going wrong |

[Development](https://nao1215.github.io/gomagi/development/) lists the commands.

## License

[MIT](./LICENSE)

The [Go gopher](https://go.dev/blog/gopher) was designed by [Renee French](https://reneefrench.blogspot.com/) and is licensed under [CC BY 4.0](https://creativecommons.org/licenses/by/4.0/). Artwork details are in [image attribution](doc/images/ATTRIBUTION.md).
