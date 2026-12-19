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
<!-- ALL-CONTRIBUTORS-BADGE:START - Do not remove or modify this section -->
[![All Contributors](https://img.shields.io/badge/all_contributors-2-orange.svg?style=flat-square)](#contributors-)
<!-- ALL-CONTRIBUTORS-BADGE:END -->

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

gomagi is also in Homebrew, Scoop and the aqua standard registry (`aqua g -i nao1215/gomagi`). The [Install](https://nao1215.github.io/gomagi/install/) page has the commands for each.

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

A run makes 11 kinds of mutant. `gomagi run --include-mutators all ./...` makes all 42.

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

Wall time of each tool over the same modules, each making every kind of mutant it has. gomagi ran twice: with the 11 kinds gremlins makes too, and with all 42, more mutants than gomu, gremlins or go-mutesting makes.

![Wall time of each tool on a first run over each module](doc/images/speed-first.png)

![Wall time of each tool on a second run with the cache of the first](doc/images/speed-cached.png)

<!-- BEGIN GENERATED: speed-table -->
First run over the module: wall time (mutants).

| Module | gomagi, 11 kinds | gomagi, 42 kinds | gomu main, 22 kinds | gremlins 0.9.2, 11 kinds | go-mutesting 2.10.48, 21 kinds |
|---|---:|---:|---:|---:|---:|
| cobra | 7.5s (607) | 41.2s (5448) | 14m22s (4185) | 4m52s (609) | 8m04s (2885) |
| pflag | 3.0s (415) | 13.6s (4933) | 10m29s (3764) | 16.1s (415) | 5m32s (2394) |
| logrus | 8.1s (194) | 33.3s (2065) | 12m24s (1684) | 26.6s (193) | 3m23s (1099) |
| mux | 3.4s (246) | 8.2s (2013) | 7m35s (1465) | 34.3s (246) | 1m53s (1013) |
| toml | 15.8s (842) | 1m30s (7600) | 24m13s (5838) | 1m37s (844) | 4m01s (1988) |
| uuid | 10.3s (205) | 2m08s (2053) | 10m41s (1821) | 24.5s (205) | 1m28s (800) |

Second run, nothing changed: wall time (mutants).

| Module | gomagi, 11 kinds | gomagi, 42 kinds | gomu main, 22 kinds | gremlins 0.9.2, 11 kinds | go-mutesting 2.10.48, 21 kinds |
|---|---:|---:|---:|---:|---:|
| cobra | 0.1s (607) | 0.3s (5448) | 0.8s (no outcomes reported) | 2m41s (609) | no cache: repeats the first run |
| pflag | 0.1s (415) | 0.3s (4933) | 0.1s (wrote no report) | 16.2s (415) | no cache: repeats the first run |
| logrus | 0.1s (194) | 0.2s (2065) | 0.3s (no outcomes reported) | 19.4s (193) | no cache: repeats the first run |
| mux | 0.1s (246) | 0.1s (2013) | 0.3s (no outcomes reported) | 19.0s (246) | no cache: repeats the first run |
| toml | 0.1s (842) | 0.3s (7600) | 1.0s (no outcomes reported) | 42.8s (844) | no cache: repeats the first run |
| uuid | 0.1s (205) | 0.1s (2053) | 0.5s (no outcomes reported) | 20.2s (205) | no cache: repeats the first run |

gomagi with its 11 default kinds took the least time of every tool on all 6 modules. With the same 11 kinds it was 2.4x to 39x faster than gremlins on a first run, and with all 42 kinds 5.0x to 56x faster than gomu. On a second run gomagi took 0.1s with 11 kinds and 0.1s to 0.3s with 42. gremlins took 16.2s to 2m41s, since it tests every killed mutant again, and go-mutesting, which has no cache, took as long as its first run.

Measured on an AMD Ryzen AI MAX+ 395 with Ubuntu 26.04 and go1.26.11, each run pinned to CPUs 0-7 with four workers, one at a time and for at most 60 minutes. [Compare](https://nao1215.github.io/gomagi/compare/#speed) gives the versions, flags and limits.
<!-- END GENERATED: speed-table -->

## Compared with the other Go tools

The first rows are what only gomagi does in full, the last rows what another Go tool does and gomagi does not, most by design. [Compare](https://nao1215.github.io/gomagi/compare/#features) has every row, the tools for other languages and a note on each partial or by-design cell.

<!-- BEGIN GENERATED: features-brief -->
| Feature | gomagi | gomu 0.3.0 | gremlins 0.9.2 | go-mutesting 2.10.48 |
|---|---|---|---|---|
| Builds once for all mutants instead of once per mutant | yes | no | no | no |
| Runs the tests that reach the mutant fastest first | yes | no | no | no |
| Checks a survivor against the whole suite | yes | no | no | no |
| Runs a survivor with the tests of the packages that import it | yes | no | partial | partial |
| Stops an endless loop by counting, not by a timeout | yes | no | no | no |
| Splits a run across CI jobs | yes | no | no | no |
| Names the tests that make the run slow, flaky or one at a time | yes | no | no | no |
| Checks its mutant switching against separate builds | yes | no | no | no |
| Undoes files the mutants wrote into the project | yes | no | no | no |
| Reuses the results of a previous run | yes | partial | partial | no |
| Reads its settings from a config file | no, by design | no | yes | yes |
| Lists the mutants without testing them | no, by design | yes | yes | partial |
| Runs one chosen mutant on its own | no, by design | no | yes | yes |
| Runs a test command the user gives | no, by design | no | no | yes |
| Fails only on survivors missing from a baseline file | no, by design | no | no | yes |
<!-- END GENERATED: features-brief -->

## Kinds of mutant

gomagi makes 42 kinds of mutant: every kind that gomu, gremlins, go-mutesting and ooze make, and eight more that none of them makes, apart from gomu turning a literal `return false` into `return true`. Every run makes the first 11, with the same names as in gremlins; `--include-mutators all` makes all 42, and `--include-mutators remove-calls,zero-returns` adds only the kinds it names. "opt-in" means the tool makes the kind only when a flag or its configuration asks for it. [Mutants](https://nao1215.github.io/gomagi/mutants/) gives the rules of each kind.

<!-- BEGIN GENERATED: kinds-brief -->
| Tool | Kinds it makes in full | Kinds it makes in part |
|---|---:|---:|
| gomagi | 42 | 0 |
| gomu 0.3.0 | 22 | 5 |
| gremlins 0.9.2 | 11 | 0 |
| go-mutesting 2.10.48 | 21 | 7 |

| Change | gomagi | gomu 0.3.0 | gremlins 0.9.2 | go-mutesting 2.10.48 |
|---|---|---|---|---|
| `+` and `-`, `*` and `/` swap (`ARITHMETIC_BASE`) | yes | yes | yes | yes |
| `<` becomes `<=` and back (`CONDITIONALS_BOUNDARY`) | yes | yes | yes | yes |
| `<` becomes `>=`, `==` becomes `!=` (`CONDITIONALS_NEGATION`) | yes | yes | yes | yes |
| `++` and `--` swap (`INCREMENT_DECREMENT`) | yes | yes | yes | no |
| `-x` becomes `+x` (`INVERT_NEGATIVES`) | yes | yes | yes | yes |
| `&&` and `\|\|` swap (`INVERT_LOGICAL`) | yes | yes | yes | yes |
| `break` and `continue` swap (`INVERT_LOOPCTRL`) | yes | yes | opt-in | yes |
| `+=` and `-=` swap (`INVERT_ASSIGNMENTS`) | yes | yes | yes | yes |
| `x += y` becomes `x = y` (`REMOVE_SELF_ASSIGNMENTS`) | yes | yes | yes | yes |
| `&` and `\|` swap, `<<` and `>>` swap (`INVERT_BITWISE`) | yes | yes | opt-in | yes |
| `&=` and `\|=` swap (`INVERT_BITWISE_ASSIGNMENTS`) | yes | yes | yes | yes |
| A call statement is removed (`REMOVE_CALLS`) | opt-in | yes | no | yes |
| A `return` gives the zero values (`ZERO_RETURNS`) | opt-in | partial: a literal result | no | partial: one result at a time |
| The body of an `if`, an `else`, a loop or a `case` is emptied (`REMOVE_BLOCKS`) | opt-in | yes | no | partial: no loop |
| An assignment is removed (`REMOVE_ASSIGNMENTS`) | opt-in | yes | no | yes |
| `a && b` becomes `a` and `b` (`REMOVE_OPERANDS`) | opt-in | no | no | yes |
| A condition becomes `true` and `false` (`FORCE_CONDITIONS`) | opt-in | partial: no `switch` case | no | partial: a loop's `false`, an `err` check's |
| A loop condition becomes `true` (`FORCE_LOOPS`) | opt-in | yes | no | no |
| `!x` becomes `x` (`REMOVE_NOT`) | opt-in | yes | no | partial: in `if`, `for`, `&&` and `\|\|` |
| `true` and `false` swap (`INVERT_BOOLEANS`) | opt-in | partial: in a `return` | no | partial: assigned values and call arguments |
| A number literal changes by one, a float becomes `0.0` (`CHANGE_NUMBERS`) | opt-in | partial: integers by one | no | yes |
| A string literal becomes `""` and back (`CHANGE_STRINGS`) | opt-in | yes | no | partial: `""` in `==` and `!=` |
| `+` becomes `*`, `/` and the others, and `+=` the same (`REPLACE_ARITHMETIC`) | opt-in | yes | no | no |
| `<` becomes `>`, `==` and the others (`REPLACE_COMPARISONS`) | opt-in | yes | no | no |
| `&` becomes `^`, `&^` and the others, and `&=` the same (`REPLACE_BITWISE`) | opt-in | yes | no | no |
| A `defer`, `go` or channel send is removed (`REMOVE_STATEMENTS`) | opt-in | yes | no | no |
| `defer f()` and `go f()` call `f` at once (`RUN_NOW`) | opt-in | no | no | yes |
| A returned `err` becomes `nil` (`NIL_ERRORS`) | opt-in | yes | no | partial: as a zeroed result |
| A field of a struct or map literal becomes zero (`ZERO_FIELDS`) | opt-in | no | no | yes |
| A `context.Context` argument becomes `nil` (`NIL_CONTEXTS`) | opt-in | no | no | yes |
| `%w` becomes `%v` in `Errorf` (`UNWRAP_ERRORS`) | opt-in | no | no | yes |
| `recover()` panics again (`IGNORE_RECOVERS`) | opt-in | no | no | yes |
| A `select` case or default is removed (`REMOVE_SELECT_CASES`) | opt-in | no | no | yes |
| A `range` loop breaks first (`BREAK_RANGES`) | opt-in | no | no | yes |
| A condition becomes its negation (`NEGATE_CONDITIONS`) | opt-in | no | no | no |
| A returned `bool` becomes `true` (`TRUE_RETURNS`) | opt-in | partial: a literal `false` | no | no |
| A `context.Context` argument becomes `context.Background()` (`DETACH_CONTEXTS`) | opt-in | no | no | no |
| A `break` or `continue` of a loop is removed (`REMOVE_LOOPCTRL`) | opt-in | no | no | no |
| `min` and `max` swap (`SWAP_MIN_MAX`) | opt-in | no | no | no |
| A call of the standard library calls another of the same signature (`SWAP_CALLS`) | opt-in | no | no | no |
| An unbuffered channel gets a buffer of one (`BUFFER_CHANNELS`) | opt-in | no | no | no |
| A returned slice or map becomes empty, not `nil` (`EMPTY_RETURNS`) | opt-in | no | no | no |
<!-- END GENERATED: kinds-brief -->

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

[setup-gomagi](https://github.com/nao1215/setup-gomagi) installs a release, and its comment action posts the report on the pull request. On a pull request, mutate only the changed lines, fail below a score and comment with the survivors:

```yaml
permissions:
  contents: read
  pull-requests: write
steps:
  - uses: actions/checkout@v7
    with:
      fetch-depth: 0
  - uses: actions/setup-go@v7
    with:
      go-version-file: go.mod
  - uses: nao1215/setup-gomagi@v0
  - run: gomagi run --diff "origin/${{ github.base_ref }}" --min-score 80 --output report.md ./...
  - uses: nao1215/setup-gomagi/comment@v0
    if: always()
```

Each lived mutant then shows as a warning on its line of the pull request, and the summary of the job lists them under the score. `--output report.md` writes the same list for the comment, which later runs rewrite instead of adding another. `--shard K/N` splits a full run across jobs, and `--output report.html` writes a page with the source of every mutated line. [Command line](https://nao1215.github.io/gomagi/command-line/) lists every flag.

What each tool gives a CI job, checked against each tool's source at the versions measured above:

| In CI | gomagi | gomu main | gremlins 0.9.2 | go-mutesting 2.10.48 |
|---|---|---|---|---|
| Mutates only what a pull request changed | yes, the lines | whole changed files | yes, the lines | yes, the lines |
| Reuses the last run's outcomes | yes | skips unchanged files and reports nothing for them | survivors only; kills run again | no |
| Splits a run across jobs | yes | no | no | no |
| Fails below a score | yes | yes | yes | yes |
| Warns on the line of each survivor | yes | no | no | yes, with --logger-github |
| Writes the job summary | yes | no | no | no |
| Writes step outputs | yes | no | yes, with --ci-output | no |
| Comments on the pull request | yes, with setup-gomagi/comment | yes | no | no |

## How it works and how it is tested

[How it works](https://nao1215.github.io/gomagi/how-it-works/) explains the switched build, the coverage per test and the endless-loop guard. [Development](https://nao1215.github.io/gomagi/development/) lists the testing techniques, including mutation testing gomagi with itself and runs on pinned third-party modules.

## License

[MIT](./LICENSE)

The [Go gopher](https://go.dev/blog/gopher) was designed by [Renee French](https://reneefrench.blogspot.com/) and is licensed under [CC BY 4.0](https://creativecommons.org/licenses/by/4.0/). Artwork details are in [image attribution](doc/images/ATTRIBUTION.md).

## Contributors ✨

Thanks goes to these wonderful people ([emoji key](https://allcontributors.org/docs/en/emoji-key)):

<!-- ALL-CONTRIBUTORS-LIST:START - Do not remove or modify this section -->
<!-- prettier-ignore-start -->
<!-- markdownlint-disable -->
<table>
  <tbody>
    <tr>
      <td align="center" valign="top" width="14.28%"><a href="https://debimate.jp/"><img src="https://avatars.githubusercontent.com/u/22737008?v=4?s=75" width="75px;" alt="CHIKAMATSU Naohiro"/><br /><sub><b>CHIKAMATSU Naohiro</b></sub></a><br /><a href="https://github.com/nao1215/gomagi/commits?author=nao1215" title="Code">💻</a> <a href="https://github.com/nao1215/gomagi/commits?author=nao1215" title="Documentation">📖</a></td>
      <td align="center" valign="top" width="14.28%"><a href="https://github.com/frozenbonito"><img src="https://avatars.githubusercontent.com/u/26363256?v=4?s=75" width="75px;" alt="frozenbonito"/><br /><sub><b>frozenbonito</b></sub></a><br /><a href="#platform-frozenbonito" title="Packaging/porting to new platform">📦</a></td>
    </tr>
  </tbody>
</table>

<!-- markdownlint-restore -->
<!-- prettier-ignore-end -->

<!-- ALL-CONTRIBUTORS-LIST:END -->
