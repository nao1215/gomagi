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

gomagi is a mutation testing tool for Go: it changes one operator at a time, `<` to `<=` or `+` to `-`, and reports the changes your tests did not notice. It builds each package once and runs every mutant against only the tests that reach it.

![gomagi on nao1215/jose](doc/images/demo.gif)

Documentation: https://nao1215.github.io/gomagi/

## Speed

Wall time with four workers on the same machine, one run at a time. [Compare](https://nao1215.github.io/gomagi/compare/) has the mutant counts and scores of each run, the faster settings of the other tools, such as `--per-test` of go-mutesting, and how they were measured.

<!-- BEGIN GENERATED: speed-brief -->
With every tool's defaults, gomagi was 18x to 46x faster than gremlins 0.7.0 and 84x to 151x faster than go-mutesting 2.10.46.

| Package | gomagi v0.4.1 | vs gremlins 0.7.0 | vs go-mutesting 2.10.46 |
|---|---:|---:|---:|
| [nao1215/imaging](https://github.com/nao1215/imaging/tree/ef8bef5f1a49010be465d109964dbef5de37fc68) | 11.3s | 30x faster (5m38s) | 84x faster (15m53s) |
| [nao1215/jose/internal/cmd](https://github.com/nao1215/jose/tree/3cc5388acfa992235102c282af1498c00fd9a22d/internal/cmd) | 5.6s | 18x faster (1m40s) | 100x faster (9m20s) |
| [nao1215/sqly/shell](https://github.com/nao1215/sqly/tree/ff4b9622dd4e9c84f0e2c0df37ac35cbff916981/shell) | 20.2s | 46x faster (15m31s) | 151x faster (50m47s) |
<!-- END GENERATED: speed-brief -->

## What the other Go tools do not do

<!-- BEGIN GENERATED: features-brief -->
| Feature | gomagi | gremlins 0.7.0 | go-mutesting 2.10.46 | ooze 0.2.0 |
|---|---|---|---|---|
| Builds once for all mutants instead of once per mutant | yes | no | no | no |
| Runs the tests that reach the mutant fastest first | yes | no | no | no |
| Checks a survivor against the whole suite | yes | no | no | no |
| Stops an endless loop by counting, not by a timeout | yes | no | no | no |
| Splits a run across CI jobs | yes | no | no | no |
| Names the tests that killed each mutant | yes | no | no | no |
| Checks its mutant switching against separate builds | yes | no | no | no |
| Undoes files the mutants wrote into the project | yes | partial | no | partial |
| Reuses the results of a previous run | yes | no | no | no |
<!-- END GENERATED: features-brief -->

## Quick start

```sh
go install github.com/nao1215/gomagi/cmd/gomagi@latest
gomagi run ./...
```

A dot is a mutant a test killed, `L` one that lived and `T` one that ran past its time limit. Each lived mutant is listed afterwards with its file, line and change, and the summary gives the mutation score, killed / (killed + lived). A lived mutant means a missing test, or a change no caller can observe; [Getting started](https://nao1215.github.io/gomagi/getting-started/) shows how to tell them apart and how to mark the second kind with `//gomagi:ignore`.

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

## How it works and how it is tested

[How it works](https://nao1215.github.io/gomagi/how-it-works/) explains the switched build, the coverage per test and the endless-loop guard. [Development](https://nao1215.github.io/gomagi/development/) lists the testing techniques, including mutation testing gomagi with itself and runs on pinned third-party modules.

## License

[MIT](./LICENSE)

The [Go gopher](https://go.dev/blog/gopher) was designed by [Renee French](https://reneefrench.blogspot.com/) and is licensed under [CC BY 4.0](https://creativecommons.org/licenses/by/4.0/). Artwork details are in [image attribution](doc/images/ATTRIBUTION.md).
