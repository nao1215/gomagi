---
title: GitHub Actions
description: Run gomagi on pull requests with setup-gomagi, mutate only the changed lines, and split a full run across jobs.
toc: true
---

[setup-gomagi](https://github.com/nao1215/setup-gomagi) installs a gomagi release, checks it against `checksums.txt` and puts it on `PATH`. gomagi runs your tests with the `go` command, so set up Go first.

## Pull requests

Mutate only the lines a pull request changes and fail it when the score drops below a floor. `--diff` compares with the base branch, so the checkout needs history.

```yaml
name: Mutation
on:
  pull_request:
permissions:
  contents: read
jobs:
  mutation:
    runs-on: ubuntu-latest
    steps:
      - uses: actions/checkout@v7
        with:
          fetch-depth: 0
      - uses: actions/setup-go@v7
        with:
          go-version-file: go.mod
      - uses: nao1215/setup-gomagi@v0
      - run: gomagi run --diff "origin/${{ github.base_ref }}" --min-score 80 --output gomagi.html ./...
      - uses: actions/upload-artifact@v7
        if: always()
        with:
          name: gomagi-report
          path: gomagi.html
```

In a workflow, gomagi also writes each lived mutant as a warning on its line, which the pull request shows in its changed files, with the change and the tests that let it live. It reads `GITHUB_ACTIONS` and `GITHUB_WORKSPACE`, which every step has, so nothing needs to be set. GitHub shows the first ten warnings of a step. A test that may take most of the run gets a warning on the run as soon as gomagi has timed the tests, and the job summary and the comment repeat it under the verdict.

gomagi writes a short Markdown report to the summary of the job as well: one sentence with how many mutants lived and whether the score meets `--min-score`, then a line for each lived mutant with its place, linked to the line at the head of the pull request, the change and the first test that ran it. Mutants of the packages `--critical` names come first, and past twenty the rest fold away. `--output report.md` writes the same report to a file, for a later step to post as a pull request comment; it starts with `<!-- gomagi -->`, so that step can find and rewrite its earlier comment. The step outputs `score`, `coverage`, `killed`, `lived`, `not-covered`, `timed-out` and `not-viable` give the counts to later steps of a step with an `id`. A summary or output gomagi cannot write is noted and fails nothing; below `--min-score` the run still exits 3 after writing them.

Set the floor a little below the score of a full run of your module. Equivalent mutants cannot be killed, so 100 is rarely reachable.

How long the job takes depends on your tests more than on the number of mutants. Each mutant runs the tests that reach its line, and in a package whose tests start processes that run it, a mutant those tests let live runs the whole suite unless it never changes a value there. gomagi's own pull request #85 changed lines that held 188 mutants. Split across four jobs on ubuntu-latest with `--workers 4`, each job took 5 to 7 minutes, of which measuring the coverage of each test took 2 to 4: the 139 tests of internal/engine each build and run a fixture module. If one package has a suite that slow, leave it out of the pull request's patterns and mutate it in a scheduled full run.

## Comment on the pull request

`nao1215/setup-gomagi/comment` posts the report of `--output report.md` on the pull request and rewrites that comment on later runs. Give the job `pull-requests: write`, and run it with `if: always()` so the comment also comes when the score is below `--min-score`:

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

The comment action never fails the job. It posts nothing on a pull request from a fork, whose token cannot write, or for a commit that is no longer the head of the pull request.

## A full run split across jobs

`--shard K/N` gives each job of a matrix its share of the mutants; the shares together hold every mutant once.

```yaml
jobs:
  mutation:
    strategy:
      matrix:
        shard: [1, 2, 3, 4]
    runs-on: ubuntu-latest
    steps:
      - uses: actions/checkout@v7
      - uses: actions/setup-go@v7
        with:
          go-version-file: go.mod
      - uses: nao1215/setup-gomagi@v0
      - run: gomagi run --shard ${{ matrix.shard }}/4 --output gomagi-${{ matrix.shard }}.json ./...
```

## Reusing results between runs

`--cache` stores the result of each package in the user cache directory, `~/.cache/gomagi` on a Linux runner, and a later run reuses it while nothing the result depends on has changed: the package's files and testdata, where its symbolic links point, the files of the packages its tests build from the module or from a module that a replace directive points at a local directory, go.mod, go.sum, the go settings and the go.work of a workspace, the mutants selected, the flags that change outcomes and the gomagi binary itself. It also checks what the tests read in every run, with a mutant or without, which the test binary logs as it does for go test's cache: the environment variables they looked up, GODEBUG, and the files and directories inside the module they opened or looked at, by content rather than modification time, so a fresh checkout still hits. A test process that crashes, as one whose test panics because of a mutant, never writes its log; the mutant failed the tests by its own behavior, so its outcome is reused all the same. A run of only some of the tests without a mutant that crashes, as tests that depend on the order they run in do, keeps the package in the cache too, since the run of the whole suite without a mutant logged what its tests read. The runs of a package's survivors with the tests of another package come from the cache too, while the results of both packages do. It is off by default and works the same on a laptop and on a runner. Keep the directory between workflow runs with actions/cache:

```yaml
      - uses: actions/cache@v6
        with:
          path: ~/.cache/gomagi
          key: gomagi-${{ github.sha }}
          restore-keys: gomagi-
      - run: gomagi run --cache ./...
```

`--cache-mutants` goes one step further for a package that did change. Each mutant keeps its outcome while what it depends on is unchanged: its function and its place there, the declarations outside the package's functions that code can use, go.mod, the other files the build reads, what the tests read, and each test it rests on, by that test's function and the code it ran without a mutant, as its coverage shows. A kill rests on the tests that killed it alone, any other outcome on every test that ran for it. An edit to one function then runs again only the mutants in it and those whose tests run it, and a file no build reads, as a README, changes nothing. When every mutant runs again, a note says what changed. A mutant that sends a test into code the test never ran without it, and that changed since, can keep an outcome it would no longer have; a run with `--cache` alone checks that.

What the log does not show can still change an outcome without changing the result's key, as with go test's cache: files outside the module, a network service, the clock, an environment variable read while the package initializes, before the log starts, what a child process the test starts reads, what a mutant makes its tests read before it crashes their process or gomagi stops it, which never writes its log, and what a run of only some of the tests without a mutant reads before it crashes, when the run of the whole suite does not read it. Leave the cache off for packages whose tests depend on those.

## setup-gomagi inputs

| Input | Default | Meaning |
|---|---|---|
| `version` | `latest` | the release to install, such as `v1.2.3` or `1.2.3` |
| `github-token` | `github.token` | token for the GitHub API and downloads |
| `install-dir` | `$HOME/.gomagi/bin` | where the binary goes |
| `verify-checksum` | `true` | check the archive against `checksums.txt` |
| `verify-attestation` | `false` | verify the build provenance with `gh attestation verify` |
| `add-to-path` | `true` | add the install directory to `PATH` |

Its outputs are `version`, `bin-path` and `install-dir`.
