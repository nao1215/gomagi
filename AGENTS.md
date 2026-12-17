# gomagi

gomagi runs mutation testing on Go packages. It exists to make mutation testing fast enough to run in every pull request: one test binary per package holds every mutant behind a run-time switch, each mutant runs only the tests whose coverage reaches it, and in a package whose tests start processes that run it, whose coverage the profiles miss, a mutant those tests let live is run against the whole suite before it is reported. Mutants that cannot be switched at run time are compiled one at a time, the way gremlins does it, and `--verify` compiles a sample of switched mutants that way too to prove the shared binary gives the same outcome.

## Architecture

Each package owns one job, and dependencies point downward in this list. `.go-arch-lint.yml` enforces it.

- `cmd/gomagi` parses nothing itself; it calls `internal/cli`.
- `internal/cli` owns flags, exit codes and diagnostics.
- `internal/report` owns the text summary, the HTML report and the JSON report in the mutation-testing-report-schema of Stryker.
- `internal/engine` orchestrates one run: build, coverage, mutation, verification.
- `internal/load` loads packages with types; `internal/mutant` finds sites and mutants; `internal/schemata` rewrites sources so one binary holds every mutant.
- `internal/gotool` runs the go command and test binaries; `internal/coverage` reads coverage profiles; `internal/diff` reads which lines changed since a git revision.
- Test binaries run in the package directory, as under `go test`: the rewritten sources reach the compiler through an overlay, so nothing in the module is copied or changed. What the tests write there, with a mutant or without one, is undone by the guard in `engine/guard.go`.
- `internal/dev/harai` and `cmd/internal/harai` are maintainer checks, never imported by the command; `internal/dev/docgen` and `cmd/internal/docgen` generate the parts of the README and the website that restate the code and check the rest against it.

Go-specific knowledge lives in `load`, `mutant`, `schemata`, `gotool` and `coverage`. Keep it there: support for another language would add sibling packages, not branches inside `engine`, `report` or `cli`.

The rewriting splices text into the original source and must keep every line number, every operand evaluated once and in the original order, and the behavior with no mutant active identical. A change to `schemata` needs a test in `schemata_test.go` that shows the rewritten text and a test that the rewritten source type-checks.

## Development commands

- `make test` runs the unit tests; `make e2e` builds gomagi and runs the atago specs in `e2e/atago`; `make thirdparty` runs gomagi on the pinned third-party modules of `e2e/thirdparty`, which a workflow also runs on main and weekly. Add only MIT, BSD or Apache-2.0 modules, pin a commit, keep none of their code here, and fix what they reveal in gomagi without reporting upstream.
- `make lint` runs golangci-lint, the complexity limits, the architecture rules, `go mod tidy -diff` and `go tool harai`.
- `make coverage` writes `cover.out` from the unit tests and the E2E specs combined.
- `make mutation` runs gomagi on its own packages.
- After editing a workflow, `python3 scripts/lock_actions.py` regenerates `.github/workflows/actions.lock` (needs `gh extension install github/gh-actions-lock`); CI fails when it is stale.

## Rules

- Write code comments and documentation in English. Keep Markdown paragraphs on one line and avoid bold and emoji. Use English Conventional Commits without agent trailers.
- Follow Effective Go. Check every returned error, including writes to stdout and stderr; wrap errors with context and compare them with `errors.Is` and `errors.AsType`.
- Every package has a package comment; every exported identifier has a comment that states its behavior and limits.
- Do not leave dead code, duplicated statements or compatibility wrappers. `go tool harai` fails on a function no command reaches, on statements repeated elsewhere up to names, and on a test file named after no source file.
- Name a test file after the source file it tests (`engine.go` and `engine_test.go`). Tests that span files go in `*_integration_test.go`.
- A bug fix starts with a failing test. Prefer readable table cases with explicit inputs and outputs, and use `t.Parallel` when tests are independent.
- A change for speed starts with a failing test too: a fast path can be wrong, or go unused, while every outcome still looks right. Compare it with the slow path on the fixtures (the metamorphic tests and `--verify` do this for the switched binary, test selection and the cache), and check that it was taken: `checkSwitched` fails on a mutant rebuilt alone that the shared binary could hold. A new kind of mutant goes into a fixture whose tests kill it and into the third-party scenarios, which make every kind.
- Command-line behavior is tested with atago scenarios in `e2e/atago`, against the fixture modules in `testdata`.
- A claim about speed or accuracy in the README needs a measurement that can be repeated: name the command, the package, the machine and the gremlins version it was compared with.
- The README states only what exists today. `make docs` regenerates the flag table, the mutant table and the example outputs; `make lint` fails when the README or the website names a flag gomagi does not have or a generated part drifts.
