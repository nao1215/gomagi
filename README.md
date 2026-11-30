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
