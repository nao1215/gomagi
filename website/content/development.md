---
title: Development
description: How gomagi is tested and how to work on it.
toc: true
---

## Commands

| Command | What it does |
|---|---|
| `make test` | unit tests |
| `make e2e` | builds gomagi and runs the [atago](https://github.com/nao1215/atago) specs in `e2e/atago` |
| `make lint` | golangci-lint, complexity limits, architecture rules, `go mod tidy -diff` and `go tool harai` |
| `make coverage` | coverage of the unit tests and the E2E specs together |
| `make mutation` | gomagi on its own packages |
| `make demo` | records the demo GIF with vhs |
| `make website` | builds this site with Hugo |

`go tool harai` fails on a function no command reaches, on statements repeated elsewhere and on a test file named after no source file. [AGENTS.md](https://github.com/nao1215/gomagi/blob/main/AGENTS.md) holds the rules of the code base.

## Testing

| Technique | Bug class caught here |
|---|---|
| Unit tests with table cases | wrong mutants, rewrites, coverage reading, reports and flags |
| Differential testing against an independent evaluator | a switched mutant that computes something else than the mutated source, including overflow and division by zero |
| Generated properties | rewrites that break with operators nested in ways no hand-written case covers |
| Fuzzing | crashes and lost data when reading coverage profiles, git diffs and command lines |
| Golden files | unintended changes to the HTML report |
| CLI E2E with atago | wrong behavior of the built command: exit codes, output, reports, sharding |
| `--verify` on real modules | a shared binary whose outcome differs from a separate build of the same mutant |
| Mutation testing with gomagi | logic no test of gomagi would notice going wrong |
