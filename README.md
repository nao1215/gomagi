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

gomagi is a mutation testing tool for Go. It makes small changes to your code, such as `<` to `<=` or `+` to `-`, and reports the changes your tests did not notice. It builds each package once and runs every change against only the tests that reach it.

![gomagi on nao1215/jose](doc/images/demo.gif)

Documentation: https://nao1215.github.io/gomagi/

## Quick start

```sh
go install github.com/nao1215/gomagi/cmd/gomagi@latest
gomagi run ./...
```

On the fixture module [testdata/calc](https://github.com/nao1215/gomagi/tree/main/testdata/calc), written to a pipe:

<!-- output: testdata/calc -->
```text
example.com/calc: 27 mutants (1 rebuilt one at a time), 9 tests, build 267ms, coverage 99ms
1 runs stopped as endless loops ran again with a 10 times higher run count; 0 of them then finished
LIVED CONDITIONALS_BOUNDARY calc.go:13:7 < -> <= (covered by TestClamp)
LIVED CONDITIONALS_BOUNDARY calc.go:16:7 > -> >= (covered by TestClamp)

Killed: 22, Lived: 2, Not covered: 2
Timed out: 1, Not viable: 0
Mutation score: 91.67%
Mutant coverage: 92.59%
Elapsed: 1.021s
```

Each LIVED line is a change no test noticed, with the tests that ran it. The score is killed / (killed + lived). A lived mutant means a missing test, or a change no caller can observe; [Getting started](https://nao1215.github.io/gomagi/getting-started/) shows how to tell them apart, how to mark the second kind with `//gomagi:ignore` and how to read the `HINT` lines.

A run makes 11 kinds of mutant. `gomagi run --include-mutators all ./...` makes all 34.

## Common options

| Goal | Command |
|---|---|
| Test one package and the packages under it | `gomagi run ./internal/auth/...` |
| Mutate only the lines a pull request changed | `gomagi run --diff origin/main ./...` |
| Fail CI below a mutation score | `gomagi run --min-score 80 ./...` |
| Make more mutants: every kind gomagi has | `gomagi run --include-mutators all ./...` |
| Make more mutants: only some kinds | `gomagi run --include-mutators remove-operands,force-conditions ./...` |
| Leave a kind out | `gomagi run --exclude-mutators invert-bitwise ./...` |
| Test a package that refuses callers hardest | `gomagi run --critical ./internal/auth/... ./...` |
| Split a run across 4 CI jobs, this job the first | `gomagi run --shard 1/4 ./...` |
| Skip the packages that did not change since the last run | `gomagi run --cache ./...` |
| Write an HTML report | `gomagi run --output report.html ./...` |

[Command line](https://nao1215.github.io/gomagi/command-line/) lists every flag.

## Speed

Wall time of every tool with its defaults and four workers, one run at a time on the same machine; the last column is how many times as long the other tools took, in column order. [Compare](https://nao1215.github.io/gomagi/compare/) has the counts and scores of each run and other settings of each tool.

<!-- BEGIN GENERATED: speed-brief -->
| Package | gomagi v0.6.1 | gremlins 0.8.0 | go-mutesting 2.10.46 | gomagi is faster by |
|---|---:|---:|---:|---|
| [spf13/cobra/...](https://github.com/spf13/cobra/tree/adbc8813901bba65827259daa8e22ff94ec1f30e) | 5.5s | 5m23s | 4m37s | 59x / 50x |
| [spf13/pflag/...](https://github.com/spf13/pflag/tree/45c23e5380f6004325d018c001c548012bec00aa) | 2.8s | 1m05s | 1m33s | 23x / 33x |
| [sirupsen/logrus/...](https://github.com/sirupsen/logrus/tree/954b418844d9dd2b6321f3fa09f8aad97e3015de) | 7.7s | 20.4s | 1m34s | 2.6x / 12x |
| [go-chi/chi/...](https://github.com/go-chi/chi/tree/c64ed7d6635f33a8b2feaff7dcfa55677023ac7d) | 1m39s | 16m52s | >1h † | 10x / >36x |
| [gorilla/mux/...](https://github.com/gorilla/mux/tree/db9d1d0073d27a0a2d9a8c1bc52aa0af4374d265) | 3.2s | 31.6s | 1m07s | 9.9x / 21x |
| [BurntSushi/toml/...](https://github.com/BurntSushi/toml/tree/d733fc535e4a9f3c454e421a87b90ade5d49bf31) | 15.2s | 1m43s | 1m39s | 6.8x / 6.5x |
| [google/uuid/...](https://github.com/google/uuid/tree/2d3c2a9cc518326daf99a383f07c4d3c44317e4d) | 10.8s | 24.5s | 40.3s | 2.3x / 3.7x |
| [uber-go/zap/...](https://github.com/uber-go/zap/tree/4892335e05f14bce8a98a69a577fcf3844a42623) | 19.8s | 5m22s | 9m59s | 16x / 30x |
| [gin-gonic/gin/...](https://github.com/gin-gonic/gin/tree/eb4d4b52e5a0cf794e915ac2a62f0b0e3c631fa8) | 38.0s | 16m28s | 13m31s | 26x / 21x |

† The tool stops before any mutant with its defaults, as the suite takes longer than its ten-second limit; with its --timeout-coefficient 10 it ran until the one-hour limit of the measurement stopped it.
<!-- END GENERATED: speed-brief -->

## Compared with the other Go tools

The first rows are what only gomagi does in full, the last rows what another Go tool does and gomagi does not, most by design. [Compare](https://nao1215.github.io/gomagi/compare/#features) has every row, the tools for other languages and a note on each partial or by-design cell.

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
| Reads its settings from a config file | no, by design | yes | yes | partial |
| Lists the mutants without testing them | no, by design | yes | partial | no |
| Runs one chosen mutant on its own | no, by design | yes | yes | no |
| Mutates string or number literals | no, by design | no | yes | partial |
| Takes mutators the user writes | no, by design | no | partial | yes |
| Runs a test command the user gives | no, by design | no | yes | yes |
| Fails only on survivors missing from a baseline file | no, by design | no | yes | no |
<!-- END GENERATED: features-brief -->

## Kinds of mutant

Every run makes the first eleven kinds, which have the same names as in gremlins. `--include-mutators` adds the others, and `--include-mutators all` adds all of them. "opt-in" means the tool makes the kind only when a flag or its configuration asks for it. [Mutants](https://nao1215.github.io/gomagi/mutants/) gives the rules of each kind.

| Change | gomagi | gremlins 0.9.1 | go-mutesting 2.10.48 | ooze 0.2.0 | gomu 0.3.0 |
|---|---|---|---|---|---|
| `+` and `-`, `*` and `/` swap (`ARITHMETIC_BASE`) | yes | yes | yes | yes | yes |
| `<` becomes `<=` and back (`CONDITIONALS_BOUNDARY`) | yes | yes | yes | yes | yes |
| `<` becomes `>=`, `==` becomes `!=` (`CONDITIONALS_NEGATION`) | yes | yes | yes | yes | yes |
| `++` and `--` swap (`INCREMENT_DECREMENT`) | yes | yes | no | no | yes |
| `-x` becomes `+x` (`INVERT_NEGATIVES`) | yes | yes | yes | no | yes |
| `&&` and `\|\|` swap (`INVERT_LOGICAL`) | yes | yes | yes | no | yes |
| `break` and `continue` swap (`INVERT_LOOPCTRL`) | yes | opt-in | yes | yes | yes |
| `+=` and `-=` swap (`INVERT_ASSIGNMENTS`) | yes | yes | yes | yes | yes |
| `x += y` becomes `x = y` (`REMOVE_SELF_ASSIGNMENTS`) | yes | yes | yes | yes | yes |
| `&` and `\|` swap, `<<` and `>>` swap (`INVERT_BITWISE`) | yes | opt-in | yes | yes | yes |
| `&=` and `\|=` swap (`INVERT_BITWISE_ASSIGNMENTS`) | yes | yes | yes | no | yes |
| A call statement is removed (`REMOVE_CALLS`) | opt-in | no | yes | no | yes |
| A `return` gives the zero values (`ZERO_RETURNS`) | opt-in | no | partial: one result at a time | no | partial: a literal result |
| The body of an `if`, an `else`, a loop or a `case` is emptied (`REMOVE_BLOCKS`) | opt-in | no | partial: no loop | no | yes |
| An assignment is removed (`REMOVE_ASSIGNMENTS`) | opt-in | no | yes | no | yes |
| `a && b` becomes `a` and `b` (`REMOVE_OPERANDS`) | opt-in | no | yes | yes | no |
| A condition becomes `true` and `false` (`FORCE_CONDITIONS`) | opt-in | no | partial: a loop's `false`, an `err` check's | partial: a loop's `false` | partial: no `switch` case |
| A loop condition becomes `true` (`FORCE_LOOPS`) | opt-in | no | no | no | yes |
| `!x` becomes `x` (`REMOVE_NOT`) | opt-in | no | partial: in `if`, `for`, `&&` and `\|\|` | no | yes |
| `true` and `false` swap (`INVERT_BOOLEANS`) | opt-in | no | partial: assigned values and call arguments | no | partial: in a `return` |
| A number literal changes by one, a float becomes `0.0` (`CHANGE_NUMBERS`) | opt-in | no | yes | partial: no float to `0.0` | partial: integers by one |
| A string literal becomes `""` and back (`CHANGE_STRINGS`) | opt-in | no | partial: `""` in `==` and `!=` | no | yes |
| `+` becomes `*`, `/` and the others, and `+=` the same (`REPLACE_ARITHMETIC`) | opt-in | no | no | no | yes |
| `<` becomes `>`, `==` and the others (`REPLACE_COMPARISONS`) | opt-in | no | no | no | yes |
| `&` becomes `^`, `&^` and the others, and `&=` the same (`REPLACE_BITWISE`) | opt-in | no | no | no | yes |
| A `defer`, `go` or channel send is removed (`REMOVE_STATEMENTS`) | opt-in | no | no | no | yes |
| `defer f()` and `go f()` call `f` at once (`RUN_NOW`) | opt-in | no | yes | no | no |
| A returned `err` becomes `nil` (`NIL_ERRORS`) | opt-in | no | partial: as a zeroed result | no | yes |
| A field of a struct or map literal becomes zero (`ZERO_FIELDS`) | opt-in | no | yes | no | no |
| A `context.Context` argument becomes `nil` (`NIL_CONTEXTS`) | opt-in | no | yes | no | no |
| `%w` becomes `%v` in `Errorf` (`UNWRAP_ERRORS`) | opt-in | no | yes | no | no |
| `recover()` panics again (`IGNORE_RECOVERS`) | opt-in | no | yes | no | no |
| A `select` case or default is removed (`REMOVE_SELECT_CASES`) | opt-in | no | yes | no | no |
| A `range` loop breaks first (`BREAK_RANGES`) | opt-in | no | yes | yes | no |

ooze 0.3.0 and 0.3.1 are retracted, so `go install` takes 0.2.0. gomu has made no release after 0.3.0; its main branch at [15c32f9](https://github.com/sivchari/gomu/tree/15c32f98ab6fe873e34471a5e2165d3343106eed) makes the same kinds.

## Critical packages

`--critical` names the packages that must not break, such as an authorization or token check. There gomagi also removes calls, assignments and blocks and returns zero values, lists the mutants no test reaches, and says why a survivor lived:

```text
$ gomagi run --critical ./auth ./...
LIVED REMOVE_BLOCKS auth/auth.go:24:3 if got != want { … } -> if got != want {}, and ZERO_RETURNS return ErrWrongIssuer -> return nil: its package's tests ran it, and none failed (covered by TestIssuer)
NOT COVERED REMOVE_BLOCKS auth/auth.go:16:3 if caller != owner { … } -> if caller != owner {}, and ZERO_RETURNS return "", ErrForbidden -> return "", nil: the coverage of its package's tests did not record it
--critical mutants: 7 (killed 3, survived 2, not covered 2)
```

In this fixture no test fails when the issuer check lets every issuer through, and no test sends a caller of another tenant. [Critical packages](https://nao1215.github.io/gomagi/critical/) explains each line and what a clean result does not prove. `--include-mutators` makes the same kinds everywhere.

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

Each lived mutant then shows as a warning on its line of the pull request, and the summary of the job lists them under the score. `--output report.md` writes that list to a file to post as a comment, `--shard K/N` splits a full run across jobs, and `--output report.html` writes a page with the source of every mutated line. [Command line](https://nao1215.github.io/gomagi/command-line/) lists every flag.

## How it works and how it is tested

[How it works](https://nao1215.github.io/gomagi/how-it-works/) explains the switched build, the coverage per test and the endless-loop guard. [Development](https://nao1215.github.io/gomagi/development/) lists the testing techniques, including mutation testing gomagi with itself and runs on pinned third-party modules.

## License

[MIT](./LICENSE)

The [Go gopher](https://go.dev/blog/gopher) was designed by [Renee French](https://reneefrench.blogspot.com/) and is licensed under [CC BY 4.0](https://creativecommons.org/licenses/by/4.0/). Artwork details are in [image attribution](doc/images/ATTRIBUTION.md).
