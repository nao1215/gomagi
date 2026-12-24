# Contributing to gomagi

Thank you for helping with gomagi. Bug reports, fixes, tests and reviews are all welcome.

## Before you write code

- To report a bug, use the bug report template. Include the gomagi version (`gomagi --version`), your OS, the command you ran, and what you expected and got.
- To propose a feature, open an issue first so we can agree on the direction.
- To report a vulnerability, follow [SECURITY.md](./SECURITY.md) instead of opening a public issue.

## Checks to run before a pull request

```shell
make test
make e2e
make lint
```

`make e2e` needs [atago](https://github.com/nao1215/atago) on your PATH. `make lint` also runs the architecture rules, the complexity limits and `go tool harai`. The [Development](https://nao1215.github.io/gomagi/development/) page lists every target.

When you change a mutant kind, a flag or anything else the docs restate, run `make docs` and commit the result. `make lint` fails while README.md or website/content drift from the code.

## What a change needs

- A bug fix comes with a test that fails without the fix.
- A new mutant kind or a speed change comes with a test that compares the result against the slow, plain path.
- gomagi runs on Linux, macOS and Windows. CI checks all three.
- A change users would notice gets a line under `## [Unreleased]` in CHANGELOG.md.

## Other ways to help

- Star the repository.
- Run gomagi on your module and report what went wrong.
- Review pull requests.
- Sponsor the project.

## AI assistants

You may use an LLM to write a contribution. Do not add a `Co-authored-by:` trailer or a "Generated with" line for an AI tool. A pull request that has one is closed, because it shows this file was not read.
