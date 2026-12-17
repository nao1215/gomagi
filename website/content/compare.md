---
title: Compare
description: How gomagi compares with gremlins, go-mutesting, gomu, ooze, StrykerJS, PIT, cargo-mutants and mutmut in speed and features.
toc: true
---

## Speed

Wall time of each tool over the same modules, each making every kind of mutant it has. gomagi ran twice: with the 11 kinds gremlins makes too, and with all 42, more mutants than gomu, gremlins or go-mutesting makes. [bench/compare/speed_report.py](https://github.com/nao1215/gomagi/blob/main/bench/compare/speed_report.py) draws the charts and writes the table.

![Wall time of each tool on a first run over each module](doc/images/speed-first.png)

![Wall time of each tool on a second run with the cache of the first](doc/images/speed-cached.png)

<!-- BEGIN GENERATED: speed-table -->
First run over the module: wall time (mutants).

| Module | gomagi, 11 kinds | gomagi, 34 kinds | gomu main, 22 kinds | gremlins 0.9.2, 11 kinds | go-mutesting 2.10.48, 21 kinds |
|---|---:|---:|---:|---:|---:|
| cobra | 7.5s (607) | 36.2s (4846) | 14m22s (4185) | 4m52s (609) | 8m04s (2885) |
| pflag | 3.0s (415) | 12.7s (4527) | 10m29s (3764) | 16.1s (415) | 5m32s (2394) |
| logrus | 8.1s (194) | 34.0s (1857) | 15m23s (1684) | 26.6s (193) | 3m23s (1099) |
| mux | 3.4s (246) | 7.6s (1751) | 7m35s (1465) | 34.3s (246) | 1m53s (1013) |
| toml | 15.8s (842) | 1m24s (6917) | 24m13s (5838) | 1m37s (844) | 4m01s (1988) |
| uuid | 10.3s (205) | 2m11s (1970) | 10m41s (1821) | 24.5s (205) | 1m28s (800) |

Second run, nothing changed: wall time (mutants).

| Module | gomagi, 11 kinds | gomagi, 34 kinds | gomu main, 22 kinds | gremlins 0.9.2, 11 kinds | go-mutesting 2.10.48, 21 kinds |
|---|---:|---:|---:|---:|---:|
| cobra | 0.1s (607) | 0.3s (4846) | 0.8s (no outcomes reported) | 2m41s (609) | no cache: repeats the first run |
| pflag | 0.1s (415) | 0.3s (4527) | 0.2s (wrote no report) | 16.2s (415) | no cache: repeats the first run |
| logrus | 0.1s (194) | 0.2s (1857) | 0.8s (no outcomes reported) | 19.4s (193) | no cache: repeats the first run |
| mux | 0.1s (246) | 0.1s (1751) | 0.3s (no outcomes reported) | 19.0s (246) | no cache: repeats the first run |
| toml | 0.1s (842) | 0.3s (6917) | 1.0s (no outcomes reported) | 42.8s (844) | no cache: repeats the first run |
| uuid | 0.1s (205) | 0.1s (1970) | 0.5s (no outcomes reported) | 20.2s (205) | no cache: repeats the first run |

gomagi with its 11 default kinds took the least time of every tool on all 6 modules. With the same 11 kinds it was 2.4x to 39x faster than gremlins on a first run, and with all 34 kinds 4.9x to 60x faster than gomu. On a second run gomagi took 0.1s with 11 kinds and 0.1s to 0.3s with 34. gremlins took 16.2s to 2m41s, since it tests every killed mutant again, and go-mutesting, which has no cache, took as long as its first run.

Measured on an AMD Ryzen AI MAX+ 395 with Ubuntu 26.04 and go1.26.11, each run pinned to CPUs 0-7 with four workers, one at a time and for at most 60 minutes. [Compare](https://nao1215.github.io/gomagi/compare/#speed) gives the versions, flags and limits.
<!-- END GENERATED: speed-table -->

<!-- BEGIN GENERATED: speed-conditions -->
Conditions of the speed comparison:

- Kinds: the kinds of mutant a tool makes in full, as Kinds of mutant counts them; gomu also makes 4 kinds and go-mutesting 7 kinds only in some places. gomu's mutants leave out those the compiler rejects, as the other tools do.
- Machine: AMD Ryzen AI MAX+ 395 with 64 GB of memory, Ubuntu 26.04.1 LTS, Linux 7.0, go1.26.11.
- Every run: pinned to CPUs 0-7 with taskset, four workers, one run at a time once the load average fell below 1.5, at most 60 minutes, 8 GiB of virtual memory per process and 15 GiB per run.
- gomagi with 11 kinds: d16e994, the code of v0.8.0 (cobra with 56bfa6b, which differs only in progress notes). gomagi with all 34 kinds (`--include-mutators all`): fb6293b, and 61a3cb5 for gin.
- gomu: 15c32f9 of its main branch, every kind, --incremental=false on the first run. gremlins: 0.9.2 with all 11 kinds and --cache-dir for the second run. go-mutesting: 2.10.48 with its defaults, and --timeout-coefficient 10 where the suite outlasts its ten-second limit.
- Modules: the commits named in bench/compare/gomu.sh. gin ran with `COMPARE_TMP=/tmp/gb`, as its TestUnixSocket needs a short temporary directory.
<!-- END GENERATED: speed-conditions -->

## The runs of gomagi and gomu in detail

<!-- BEGIN GENERATED: gomu -->
Measured on 2026-12-17 and 2026-12-18 with [bench/compare/gomu.sh](https://github.com/nao1215/gomagi/blob/main/bench/compare/gomu.sh): AMD RYZEN AI MAX+ 395 w/ Radeon 8060S, go1.26.11, both tools pinned to CPUs 0-7 with four workers, one run at a time, each run limited to 60 minutes, 8 GiB of virtual memory per process and 15 GiB per run. gomu is [sivchari/gomu](https://github.com/sivchari/gomu) at 15c32f9 on its main branch, 19 commits after its last release, 0.3.0. gomagi is fb6293b, and 61a3cb5 for gin. gomagi runs with `--include-mutators all`, or in the second row with only the kinds gomu also makes.

gomagi was 4.9x to 127x faster than gomu on a first run over a module, and 2.7x to 5.0x faster on a second run where gomu wrote a report. On chi gomu stopped at 60 minutes and gomagi took 49m43s; on gin gomu did not finish, as [Why gomu did not finish gin](#why-gomu-did-not-finish-gin) says.

The four situations:

- first run over the module: no cache, every package of the module.
- only the kinds both tools make: the same, gomagi making only the kinds of mutant gomu makes too.
- second run, nothing changed: a run with the cache the previous run wrote. gomu's second run tests no mutant and reports none of the first run's outcomes; gomagi reports every outcome from its cache.
- the last commit as a pull request: the changes since the parent of the last commit that changed Go code other than tests. gomu tests every mutant of a changed file, gomagi only those on changed lines, so the counts differ.

### chi

| Situation | gomagi | gomu main | gomagi is faster by |
|---|---|---|---|
| first run over the module | 49m43s (3945 mutants, 2585 killed) | over 60m (stopped) | - |
| only the kinds both tools make | 45m56s (3656 mutants, 2400 killed) | over 60m (stopped) | - |
| second run, nothing changed | 0.2s (3945 mutants, 2585 killed) | over 60m (stopped) | - |
| the last commit as a pull request | 53.0s (16 mutants, 11 killed) | 15m32s (159 mutants, 102 killed) | 18x |

### cobra

| Situation | gomagi | gomu main | gomagi is faster by |
|---|---|---|---|
| first run over the module | 36.2s (4846 mutants, 3039 killed) | 14m22s (4784 mutants, 2789 killed) | 24x |
| only the kinds both tools make | 34.7s (4475 mutants, 2804 killed) | 14m22s (4784 mutants, 2789 killed) | 25x |
| second run, nothing changed | 0.3s (4846 mutants, 3039 killed) | 0.8s (0 mutants, 0 killed) | 2.7x |
| the last commit as a pull request | 0.9s (8 mutants, 8 killed) | 14.7s (122 mutants, 85 killed) | 16x |

### gin

| Situation | gomagi | gomu main | gomagi is faster by |
|---|---|---|---|
| first run over the module | 5m20s (6748 mutants, 5273 killed) | did not finish (/tmp full) | - |
| only the kinds both tools make | 5m22s (6260 mutants, 4910 killed) | did not finish (/tmp full) | - |
| second run, nothing changed | 0.4s (6748 mutants, 5273 killed) | not run | - |
| the last commit as a pull request | 1.8s (1 mutants, 1 killed) | not run | - |

### logrus

| Situation | gomagi | gomu main | gomagi is faster by |
|---|---|---|---|
| first run over the module | 34.0s (1857 mutants, 1196 killed) | 15m23s (1989 mutants, 947 killed) | 27x |
| only the kinds both tools make | 32.0s (1716 mutants, 1098 killed) | 15m23s (1989 mutants, 947 killed) | 29x |
| second run, nothing changed | 0.2s (1857 mutants, 1195 killed) | 0.8s (0 mutants, 0 killed) | 4.0x |
| the last commit as a pull request | 6.1s (1 mutants, 0 killed) | 2m37s (218 mutants, 84 killed) | 26x |

### mux

| Situation | gomagi | gomu main | gomagi is faster by |
|---|---|---|---|
| first run over the module | 7.6s (1751 mutants, 1314 killed) | 7m35s (1682 mutants, 1102 killed) | 60x |
| only the kinds both tools make | 7.4s (1673 mutants, 1246 killed) | 7m35s (1682 mutants, 1102 killed) | 61x |
| second run, nothing changed | 0.1s (1751 mutants, 1314 killed) | 0.3s (0 mutants, 0 killed) | 3.0x |
| the last commit as a pull request | 0.5s (2 mutants, 1 killed) | 1m28s (458 mutants, 284 killed) | 175x |

### pflag

| Situation | gomagi | gomu main | gomagi is faster by |
|---|---|---|---|
| first run over the module | 12.7s (4527 mutants, 2757 killed) | 26m51s (4574 mutants, 2258 killed) | 127x |
| only the kinds both tools make | 14.0s (4350 mutants, 2639 killed) | 26m51s (4574 mutants, 2258 killed) | 115x |
| second run, nothing changed | 0.3s (4527 mutants, 2757 killed) | 0.2s (no report) | 0.7x |
| the last commit as a pull request | 0.6s (6 mutants, 5 killed) | 8.3s (68 mutants, 32 killed) | 14x |

### toml

| Situation | gomagi | gomu main | gomagi is faster by |
|---|---|---|---|
| first run over the module | 1m25s (6917 mutants, 4757 killed) | 24m13s (6600 mutants, 3500 killed) | 17x |
| only the kinds both tools make | 1m19s (6426 mutants, 4430 killed) | 24m13s (6600 mutants, 3500 killed) | 18x |
| second run, nothing changed | 0.3s (6917 mutants, 4757 killed) | 1.0s (0 mutants, 0 killed) | 3.3x |
| the last commit as a pull request | 0.9s (49 mutants, 40 killed) | 6m18s (1781 mutants, 1255 killed) | 420x |

### uuid

| Situation | gomagi | gomu main | gomagi is faster by |
|---|---|---|---|
| first run over the module | 2m11s (1970 mutants, 1232 killed) | 10m41s (2213 mutants, 1135 killed) | 4.9x |
| only the kinds both tools make | 1m58s (1927 mutants, 1208 killed) | 10m41s (2213 mutants, 1135 killed) | 5.4x |
| second run, nothing changed | 0.1s (1970 mutants, 1231 killed) | 0.5s (0 mutants, 0 killed) | 5.0x |
| the last commit as a pull request | 2.6s (18 mutants, 11 killed) | 1m34s (338 mutants, 218 killed) | 36x |

### zap

| Situation | gomagi | gomu main | gomagi is faster by |
|---|---|---|---|
| first run over the module | 1m15s (4176 mutants, 3342 killed) | 29m49s (4301 mutants, 2752 killed) | 24x |
| only the kinds both tools make | 1m10s (3763 mutants, 3016 killed) | 29m49s (4301 mutants, 2752 killed) | 26x |
| second run, nothing changed | 0.3s (4176 mutants, 3341 killed) | 0.8s (0 mutants, 0 killed) | 2.7x |
| the last commit as a pull request | 1.8s (6 mutants, 6 killed) | 41.8s (125 mutants, 69 killed) | 23x |

### pflag, second run

gomu's second run over pflag took 0.2s and wrote no report: it opened one file, command_notwin.go, found no mutant in it and stopped. gomagi's took 0.3s and reported the 4527 outcomes of the first run.

### Why gomu did not finish gin

gomu did not finish gin. Three runs on 2026-12-17 under the same conditions as the other modules (CPUs 0-7, four workers, TMPDIR on the tmpfs /tmp, a 60-minute limit) ended this way:

1. The first run, on a machine other runs were loading, stopped at the 60-minute limit.
2. The second run went through 53 files in 47 minutes, then failed with `disk quota exceeded` while it wrote the report.
3. The third run, with a job that removed unused build directories every minute, failed the same way after 47 minutes. Free space on /tmp fell from 19GB to 6.2GB in the three minutes before it stopped.

When a mutant's tests hit gomu's time limit, gomu stops the go command it started, but not the test binary that go test started. That gin.test keeps running until its own `-test.timeout` of ten minutes and keeps writing its test log; one log reached 4.3GB. A file a process still holds open frees no space when it is removed, so cleaning up during the run did not keep up. The build directories of those go test runs stayed behind as well: 128 directories (4.5GB) at one cleanup and 894 (13GB) at another. Stray mux.test and zap.test processes from earlier gomu runs kept running for hours at about 60% of a CPU each, which is why the script now stops what a run leaves behind before the next one starts.

gomagi's gin runs used `COMPARE_TMP=/tmp/gb`. gin's TestUnixSocket creates a Unix socket in the temporary directory, a socket path on Linux holds at most 107 bytes, and gomagi adds two directories to TMPDIR, so under the long default WORKDIR/tmp the test failed before any mutant ran. The directory is the only difference from the other runs.
<!-- END GENERATED: gomu -->

## Features

The rows from "Reads its settings from a config file" down are what other tools do and gomagi does not.

<!-- BEGIN GENERATED: features -->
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
<!-- END GENERATED: features -->

## Kinds of mutant

Every run of gomagi makes the first eleven kinds, which have the same names as in gremlins. `--include-mutators` adds the others, and `--include-mutators all` adds all of them. "opt-in" means the tool makes the kind only when a flag or its configuration asks for it. [Mutants](../mutants/) gives the rules of each kind.

<!-- BEGIN GENERATED: kinds -->
| Change | gomagi | gomu 0.3.0 | gremlins 0.9.2 | go-mutesting 2.10.48 | ooze 0.2.0 |
|---|---|---|---|---|---|
| `+` and `-`, `*` and `/` swap (`ARITHMETIC_BASE`) | yes | yes | yes | yes | yes |
| `<` becomes `<=` and back (`CONDITIONALS_BOUNDARY`) | yes | yes | yes | yes | yes |
| `<` becomes `>=`, `==` becomes `!=` (`CONDITIONALS_NEGATION`) | yes | yes | yes | yes | yes |
| `++` and `--` swap (`INCREMENT_DECREMENT`) | yes | yes | yes | no | no |
| `-x` becomes `+x` (`INVERT_NEGATIVES`) | yes | yes | yes | yes | no |
| `&&` and `\|\|` swap (`INVERT_LOGICAL`) | yes | yes | yes | yes | no |
| `break` and `continue` swap (`INVERT_LOOPCTRL`) | yes | yes | opt-in | yes | yes |
| `+=` and `-=` swap (`INVERT_ASSIGNMENTS`) | yes | yes | yes | yes | yes |
| `x += y` becomes `x = y` (`REMOVE_SELF_ASSIGNMENTS`) | yes | yes | yes | yes | yes |
| `&` and `\|` swap, `<<` and `>>` swap (`INVERT_BITWISE`) | yes | yes | opt-in | yes | yes |
| `&=` and `\|=` swap (`INVERT_BITWISE_ASSIGNMENTS`) | yes | yes | yes | yes | no |
| A call statement is removed (`REMOVE_CALLS`) | opt-in | yes | no | yes | no |
| A `return` gives the zero values (`ZERO_RETURNS`) | opt-in | partial: a literal result | no | partial: one result at a time | no |
| The body of an `if`, an `else`, a loop or a `case` is emptied (`REMOVE_BLOCKS`) | opt-in | yes | no | partial: no loop | no |
| An assignment is removed (`REMOVE_ASSIGNMENTS`) | opt-in | yes | no | yes | no |
| `a && b` becomes `a` and `b` (`REMOVE_OPERANDS`) | opt-in | no | no | yes | yes |
| A condition becomes `true` and `false` (`FORCE_CONDITIONS`) | opt-in | partial: no `switch` case | no | partial: a loop's `false`, an `err` check's | partial: a loop's `false` |
| A loop condition becomes `true` (`FORCE_LOOPS`) | opt-in | yes | no | no | no |
| `!x` becomes `x` (`REMOVE_NOT`) | opt-in | yes | no | partial: in `if`, `for`, `&&` and `\|\|` | no |
| `true` and `false` swap (`INVERT_BOOLEANS`) | opt-in | partial: in a `return` | no | partial: assigned values and call arguments | no |
| A number literal changes by one, a float becomes `0.0` (`CHANGE_NUMBERS`) | opt-in | partial: integers by one | no | yes | partial: no float to `0.0` |
| A string literal becomes `""` and back (`CHANGE_STRINGS`) | opt-in | yes | no | partial: `""` in `==` and `!=` | no |
| `+` becomes `*`, `/` and the others, and `+=` the same (`REPLACE_ARITHMETIC`) | opt-in | yes | no | no | no |
| `<` becomes `>`, `==` and the others (`REPLACE_COMPARISONS`) | opt-in | yes | no | no | no |
| `&` becomes `^`, `&^` and the others, and `&=` the same (`REPLACE_BITWISE`) | opt-in | yes | no | no | no |
| A `defer`, `go` or channel send is removed (`REMOVE_STATEMENTS`) | opt-in | yes | no | no | no |
| `defer f()` and `go f()` call `f` at once (`RUN_NOW`) | opt-in | no | no | yes | no |
| A returned `err` becomes `nil` (`NIL_ERRORS`) | opt-in | yes | no | partial: as a zeroed result | no |
| A field of a struct or map literal becomes zero (`ZERO_FIELDS`) | opt-in | no | no | yes | no |
| A `context.Context` argument becomes `nil` (`NIL_CONTEXTS`) | opt-in | no | no | yes | no |
| `%w` becomes `%v` in `Errorf` (`UNWRAP_ERRORS`) | opt-in | no | no | yes | no |
| `recover()` panics again (`IGNORE_RECOVERS`) | opt-in | no | no | yes | no |
| A `select` case or default is removed (`REMOVE_SELECT_CASES`) | opt-in | no | no | yes | no |
| A `range` loop breaks first (`BREAK_RANGES`) | opt-in | no | no | yes | yes |
| A condition becomes its negation (`NEGATE_CONDITIONS`) | opt-in | no | no | no | no |
| A returned `bool` becomes `true` (`TRUE_RETURNS`) | opt-in | partial: a literal `false` | no | no | no |
| A `context.Context` argument becomes `context.Background()` (`DETACH_CONTEXTS`) | opt-in | no | no | no | no |
| A `break` or `continue` of a loop is removed (`REMOVE_LOOPCTRL`) | opt-in | no | no | no | no |
| `min` and `max` swap (`SWAP_MIN_MAX`) | opt-in | no | no | no | no |
| A call of the standard library calls another of the same signature (`SWAP_CALLS`) | opt-in | no | no | no | no |
| An unbuffered channel gets a buffer of one (`BUFFER_CHANNELS`) | opt-in | no | no | no | no |
| A returned slice or map becomes empty, not `nil` (`EMPTY_RETURNS`) | opt-in | no | no | no | no |
<!-- END GENERATED: kinds -->

ooze 0.3.0 and 0.3.1 are retracted, so `go install` takes 0.2.0. gomu has made no release after 0.3.0; its main branch at [15c32f9](https://github.com/sivchari/gomu/tree/15c32f98ab6fe873e34471a5e2165d3343106eed) makes the same kinds.
