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

Wall time of every tool with its defaults and four workers, one run at a time on the same machine; the last column is how many times as long the other tools took, in column order. [Compare](https://nao1215.github.io/gomagi/compare/) has the counts and scores of each run and other settings of each tool.

<!-- BEGIN GENERATED: speed-brief -->
| Package | gomagi v0.5.1 | gremlins 0.7.0 | go-mutesting 2.10.46 | gomagi is faster by |
|---|---:|---:|---:|---|
| [spf13/cobra/...](https://github.com/spf13/cobra/tree/adbc8813901bba65827259daa8e22ff94ec1f30e) | 5.8s | 1m54s | 4m37s | 20x / 48x |
| [spf13/pflag/...](https://github.com/spf13/pflag/tree/45c23e5380f6004325d018c001c548012bec00aa) | 2.9s | 1m08s | 1m33s | 23x / 32x |
| [sirupsen/logrus/...](https://github.com/sirupsen/logrus/tree/954b418844d9dd2b6321f3fa09f8aad97e3015de) | 6.9s | 33.3s | 1m34s | 4.8x / 14x |
| [go-chi/chi/...](https://github.com/go-chi/chi/tree/c64ed7d6635f33a8b2feaff7dcfa55677023ac7d) | 5m08s | 17m53s | >1h † | 3.5x / >12x |
| [gorilla/mux/...](https://github.com/gorilla/mux/tree/db9d1d0073d27a0a2d9a8c1bc52aa0af4374d265) | 3.3s | 33.2s | 1m07s | 10x / 20x |
| [BurntSushi/toml/...](https://github.com/BurntSushi/toml/tree/d733fc535e4a9f3c454e421a87b90ade5d49bf31) | 4.8s | 1m47s | 1m39s | 22x / 21x |
| [google/uuid/...](https://github.com/google/uuid/tree/2d3c2a9cc518326daf99a383f07c4d3c44317e4d) | 10.4s | 25.1s | 40.3s | 2.4x / 3.9x |
| [uber-go/zap/...](https://github.com/uber-go/zap/tree/4892335e05f14bce8a98a69a577fcf3844a42623) | 13.4s | 1m47s | 9m59s | 8.0x / 45x |
| [gin-gonic/gin/...](https://github.com/gin-gonic/gin/tree/eb4d4b52e5a0cf794e915ac2a62f0b0e3c631fa8) | 43.0s | 4m55s | 13m31s | 6.9x / 19x |

† The tool stops before any mutant with its defaults, as the suite takes longer than its ten-second limit; with its --timeout-coefficient 10 it ran until the one-hour limit of the measurement stopped it.
<!-- END GENERATED: speed-brief -->

## Compared with the other Go tools

The first rows are what only gomagi does in full, the last rows what another Go tool does and gomagi does not. [Compare](https://nao1215.github.io/gomagi/compare/#features) has every row, the tools for other languages and the notes on each partial.

<!-- BEGIN GENERATED: features-brief -->
| Feature | gomagi | gremlins 0.8.0 | go-mutesting 2.10.46 | ooze 0.2.0 |
|---|---|---|---|---|
| Builds once for all mutants instead of once per mutant | yes | no | no | no |
| Runs the tests that reach the mutant fastest first | yes | no | no | no |
| Checks a survivor against the whole suite | yes | no | no | no |
| Stops an endless loop by counting, not by a timeout | yes | no | no | no |
| Splits a run across CI jobs | yes | no | no | no |
| Names the tests that killed each mutant | yes | no | no | no |
| Names the tests that make the run slow, flaky or one at a time | yes | no | no | no |
| Checks its mutant switching against separate builds | yes | no | no | no |
| Undoes files the mutants wrote into the project | yes | no | no | partial |
| Reuses the results of a previous run | yes | no | no | no |
| Reads its settings from a config file | no | yes | yes | partial |
| Lists the mutants without testing them | no | yes | partial | no |
| Runs one chosen mutant on its own | no | yes | yes | no |
| Mutates string or number literals | no | no | yes | partial |
| Removes statements, blocks or function bodies | partial | no | yes | no |
| Takes mutators the user writes | no | no | partial | yes |
| Runs a test command the user gives | no | no | yes | yes |
| Fails only on survivors missing from a baseline file | no | no | yes | no |
<!-- END GENERATED: features-brief -->

## Quick start

```sh
go install github.com/nao1215/gomagi/cmd/gomagi@latest
gomagi run ./...
```

A dot is a mutant a test killed, `L` one that lived and `T` one that ran past its time limit. Each lived mutant is listed afterwards with its file, line and change, and the summary gives the mutation score, killed / (killed + lived). A lived mutant means a missing test, or a change no caller can observe; [Getting started](https://nao1215.github.io/gomagi/getting-started/) shows how to tell them apart and how to mark the second kind with `//gomagi:ignore`. `HINT` lines before the summary name the tests that slow the run down or fail without a mutant; [Read the hints](https://nao1215.github.io/gomagi/getting-started/#read-the-hints) says what to change.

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

Each lived mutant then shows as a warning on its line of the pull request. `--shard K/N` splits a full run across jobs, and `--output report.html` writes a page with the source of every mutated line. [Command line](https://nao1215.github.io/gomagi/command-line/) lists every flag.

## How it works and how it is tested

[How it works](https://nao1215.github.io/gomagi/how-it-works/) explains the switched build, the coverage per test and the endless-loop guard. [Development](https://nao1215.github.io/gomagi/development/) lists the testing techniques, including mutation testing gomagi with itself and runs on pinned third-party modules.

## License

[MIT](./LICENSE)

The [Go gopher](https://go.dev/blog/gopher) was designed by [Renee French](https://reneefrench.blogspot.com/) and is licensed under [CC BY 4.0](https://creativecommons.org/licenses/by/4.0/). Artwork details are in [image attribution](doc/images/ATTRIBUTION.md).
