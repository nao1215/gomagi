---
title: Critical packages
description: Test the packages that must not break hardest, such as the checks that refuse a caller.
---

Some packages matter more than the rest: an authorization check, a tenant check, a signature or expiry check, a size limit. Code that refuses a caller is often tested only with the callers it lets through. Those tests pass and run most lines, so the mutation score looks fine, while a change that removes the refusal goes unnoticed. `--critical` names such packages, written as the packages of the command line are. In them gomagi makes every kind of mutant, says why survivors lived, lists each mutant no test runs, and counts them all on the last line of the summary.

```sh
gomagi run --critical ./internal/auth/... --critical ./middleware ./...
```

In [testdata/critical](https://github.com/nao1215/gomagi/tree/main/testdata/critical), the auth package refuses a caller of another tenant and a token from another issuer. One test tries only a caller of the same tenant; the other sends a wrong issuer but fails only on a wrong error, not on none. Without `--critical` the run reports a score of 80% and every mutant covered. With it:

```text
$ gomagi run --critical ./auth ./...
LIVED REMOVE_BLOCKS auth/auth.go:24:3 if got != want { … } -> if got != want {}, and ZERO_RETURNS return ErrWrongIssuer -> return nil: its package's tests ran it, and none failed (covered by TestIssuer)
LIVED CONDITIONALS_BOUNDARY calc/calc.go:7:7 < -> <= (covered by TestHalf)
NOT COVERED REMOVE_BLOCKS auth/auth.go:16:3 if caller != owner { … } -> if caller != owner {}, and ZERO_RETURNS return "", ErrForbidden -> return "", nil: the coverage of its package's tests did not record it
...
--critical mutants: 7 (killed 3, survived 2, not covered 2)
```

The calc package is not critical, so its survivor gets no reason and it gets no `REMOVE_BLOCKS` or `ZERO_RETURNS` mutant.

## What gomagi changes

In a package `--critical` names, gomagi makes the four kinds of statements `--include-mutators` otherwise asks for: it removes calls (`REMOVE_CALLS`) and assignments (`REMOVE_ASSIGNMENTS`), empties the body of each `if`, `else`, loop and `case` (`REMOVE_BLOCKS`), and makes each `return` return the zero values (`ZERO_RETURNS`). An emptied refusal, or an error turned into `nil`, lets the caller a check should stop go on. `--exclude-mutators` leaves a kind out in these packages too. Other packages get the same mutants as without `--critical`.

A survivor of a critical package gets a reason from one more build and one more run of the package's tests without a mutant. A mutant compiled on its own, such as one of `m[k] += n`, gets none, and `--covering-only` gives none. A pattern that names no package stops the run, so a mistyped one does not pass for a package tested hard.

## Reading the lines

A mutant of a critical package that survives gets a LIVED line like any other. Without `--critical`, gomagi lists no mutant that no test reaches; in these packages it does, with a NOT COVERED line after the survivors. A block that starts with a return, as in `if err != nil { return err }`, gets a `REMOVE_BLOCKS` and a `ZERO_RETURNS` mutant at the same place; when both end the same way on the same tests, one line names both, since they show one missing check.

| The line ends with | What happened | What to look at |
|---|---|---|
| `the coverage of its package's tests did not record it` | No test of the package ran this line as gomagi measured them. The tests of a package that imports it may still have run it without failing, and with `--covering-only` a test that reaches it only after another test ran is not measured. | Often no test sends a caller this check refuses, or an earlier check refuses that caller first. Add a test with a caller only this check refuses. |
| `its package's tests ran it, and none failed` | In one run of the package's tests without the mutant a test reached this line, and the tests gomagi then ran with the mutant all passed: those that reach the line, or the whole suite where gomagi runs it. | Often the test fails only on a wrong error and not on none, as `if err != nil && !errors.Is(err, want)` does. Make it fail when a caller it expects to be refused gets no error. |
| `its package's tests never made it change a value` or `it changed a value in its package's tests, and none failed` | As on any LIVED line. | [Fix a lived mutant](../getting-started/#fix-a-lived-mutant). |
| no reason | gomagi did not run its package's tests without the mutant to see, as with `--covering-only` or for a mutant compiled on its own. | The covering tests the line names. |

Not every mutant breaks a refusal. A return that lets a caller through, such as `return body, nil`, also returns zero values, and a LIVED line for it may need no new test. The last line counts by outcome the mutants of the critical packages that this run made, all those packages together. A critical package that the run's own patterns, `--diff`, `--exclude` or `--shard` leave out adds nothing to it, and the count shows 0 only when every one is left out. `--min-score` judges the whole run, and a mutant no test reaches does not count in the score, so check the NOT COVERED lines and this count too.

## Limits

- A package with no LIVED or NOT COVERED line is not proven secure. Mutation testing shows only whether the tests notice when existing code breaks. It does not find a check that is missing or wrong, and it says nothing about code outside the packages `--critical` names.
- Name only the packages that must not break. Every kind of mutant in a large package adds many mutants, and the lines about refusals get lost among the others.
- With `--diff`, only the mutants on changed lines run. A change to the condition of an `if` leaves the mutants that empty its body or zero its `return`, on the next line, out of the run.
