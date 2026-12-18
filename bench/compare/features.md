| Feature | gomagi | gomu 0.3.0 | gremlins 0.9.2 | go-mutesting 2.10.48 | ooze 0.2.0 | StrykerJS 10.1.1 | PIT 1.30.2 | cargo-mutants 27.1.0 | mutmut 3.8.0 |
|---|---|---|---|---|---|---|---|---|---|
| Builds once for all mutants instead of once per mutant | yes [^const] | no | no | no | no | yes | yes [^pit] | no | yes |
| Runs only the tests that reach the mutant | yes | no | partial [^optin] | yes | no | yes | yes | no | yes |
| Runs the tests that reach the mutant fastest first | yes | no | no | no | no | no | yes | no | yes |
| Checks a survivor against the whole suite | yes | no | no | no | no | no | no | no | no |
| Runs a survivor with the tests of the packages that import it | yes | no | partial [^optin] | partial [^recursive] | yes | yes | yes | partial [^workspace] | yes |
| Stops an endless loop by counting, not by a timeout | yes | no | no | no | no | yes | partial [^loop] | no | no |
| Mutates only the lines changed since a git revision | yes | partial [^gomufiles] | yes | yes | no | partial [^lines] | no | yes | no |
| Splits a run across CI jobs | yes | no | no | no | no | no | no | yes | no |
| HTML report | yes | yes | no | yes | no | yes | yes | no | no |
| JSON or XML report | yes | yes | yes | yes | no | yes | yes | yes | partial [^counts] |
| Names the tests that killed each mutant | yes | no | yes | no | no | yes | yes | no | no |
| Names the tests that make the run slow, flaky or one at a time | yes | no | no | no | no | no | partial [^slowest] | no | no |
| Excludes code with a source comment or attribute | yes | no | yes | yes | no | yes | yes | yes | yes |
| Fails below a mutation score | yes | yes | yes | yes | yes | yes | yes | partial [^missed] | no |
| Checks its mutant switching against separate builds | yes | no | no | no | no | no | no | no | no |
| Undoes files the mutants wrote into the project | yes [^guard] | no [^gomuoverlay] | no [^overlay] | no | partial [^copy] | partial [^copy] | no | partial [^copy] | partial [^copy] |
| Reuses the results of a previous run | yes [^cache] | partial [^gomuhistory] | partial [^verdicts] | no | no | yes | yes | yes | yes |
| Mutates string or number literals | yes [^changes] | yes | no | yes | partial [^literals] | partial [^literals] | partial [^literals] | no | yes |
| Reads its settings from a config file | no, by design [^noconfig] | no | yes | yes | partial [^code] | yes | yes | yes | yes |
| Lists the mutants without testing them | no, by design [^nolist] | yes | yes | partial [^dry] | no | no | yes | yes | no |
| Runs one chosen mutant on its own | no, by design [^noone] | no | yes | yes | no | partial [^range] | no | yes | yes |
| Removes statements, blocks or function bodies | yes [^calls] | yes | no | yes | no | yes | yes | yes | partial [^match] |
| Takes mutators the user writes | no, by design [^nocustom] | no | no | partial [^custom] | yes | no | yes | no | no |
| Runs a test command the user gives | no, by design [^nocommand] | no | no | yes | yes | yes | no | no | no |
| Fails only on survivors missing from a baseline file | no, by design [^nobaseline] | no | no | yes | no | no | no | no | no |

[^const]: gomagi builds a mutant of a constant declaration or an array length on its own.
[^cache]: Per package, with `--cache`; off by default.
[^verdicts]: gremlins with --cache-dir reuses the verdict of a survivor, and of a kill only when --confirm-kills ran it again; in integration mode or across packages with --cross-package it reuses nothing.
[^gomuhistory]: gomu skips a file whose source and tests are unchanged since its last run, and reports no outcome for the files it skipped.
[^gomufiles]: gomu with --base-sha or --base-branch takes the files changed since the revision, not the lines, and mutates all of each file.
[^guard]: In the package directory and its subdirectories that hold no other package, such as testdata.
[^pit]: PIT changes the bytecode of each mutant in memory and swaps it in; nothing is recompiled.
[^slowest]: PIT names the slowest test and counts those over two seconds; it does not report flaky tests or tests that collide.
[^loop]: PIT drops mutants of some loops that would likely never end, before running them.
[^lines]: StrykerJS takes line ranges written by hand, not a git revision.
[^counts]: mutmut exports summary counts, not each mutant.
[^missed]: cargo-mutants exits 2 when any mutant is missed; it has no score threshold.
[^optin]: gremlins does it with --test-selection and --cross-package, both off by default; --cross-package runs the tests of the importing packages for every mutant, not only the survivors.
[^recursive]: go-mutesting with --test-recursive adds the tests of the packages in the directories below the mutant's, not of the packages that import it elsewhere.
[^workspace]: cargo-mutants runs the tests of the mutant's own package unless --test-workspace=true.
[^overlay]: gremlins 0.9.2 runs the tests in the project itself through `go test -overlay`, as 0.8.0 did, where 0.7.0 ran them in a copy.
[^gomuoverlay]: gomu runs the tests in the project itself through `go test -overlay`, as gremlins does.
[^copy]: The tool runs in a copy of the project and deletes the copy, so files written outside the copy, or through a symlink of ooze, stay.
[^code]: ooze takes its options in Go code, in the test file that runs it.
[^dry]: go-mutesting --dry-run counts the mutants per file and mutator without listing them.
[^range]: StrykerJS narrows `mutate` to a range of lines and columns; it has no mutant id.
[^changes]: With `--include-mutators`, gomagi changes numbers (`change-numbers`) and strings (`change-strings`); they are off by default, as no test can kill many of them.
[^literals]: ooze changes numbers only, PIT numbers only with INLINE_CONSTS (off by default), and StrykerJS strings only.
[^calls]: With `--include-mutators`, gomagi removes a call statement (`remove-calls`) or an assignment or an increment (`remove-assignments`), empties the body of an `if`, an `else`, a loop or a case of a `switch` or a `select` (`remove-blocks`), and removes a `defer`, `go` or send statement (`remove-statements`); function bodies stay.
[^match]: mutmut drops a case of a match statement or an argument of a call, not a statement or a block.
[^custom]: go-mutesting takes a mutator registered in Go code only in a binary built from a clone of go-mutesting.
[^noconfig]: Flags in the CI workflow are enough.
[^nolist]: Each package line counts its mutants, and a run takes seconds.
[^noone]: Running the package again takes seconds, and `--cache-mutants` keeps the unchanged outcomes.
[^nocustom]: Each kind must keep line numbers and evaluation order, which gomagi tests kind by kind.
[^nocommand]: Choosing tests by coverage needs gomagi's own test binary.
[^nobaseline]: `--diff` with `--min-score` already fails a pull request only on its own lines.

Checked against each tool's documentation, CLI help or source at the version in the header, on 2026-11-30, gremlins again at 0.7.0 on 2026-12-05 and at 0.8.0 on 2026-12-10; the rows from the config file down on 2026-12-12; gomu at 15c32f9 of its main branch, gremlins at 0.9.2 and go-mutesting at 2.10.48 on 2026-12-18. go-mutesting is the jonbaldie fork, which continues avito-tech/go-mutesting.
