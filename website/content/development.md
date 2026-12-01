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

The [README](https://github.com/nao1215/gomagi#testing) lists the testing techniques and the bugs each one catches, with links to the tests.
