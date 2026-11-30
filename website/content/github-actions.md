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

Pick the floor from a full run of your module rather than a round number: some mutants are equivalent and cannot be killed, so 100 is rarely reachable.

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
