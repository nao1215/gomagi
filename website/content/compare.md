---
title: Compare
description: How gomagi compares with gremlins, go-mutesting, ooze, StrykerJS, PIT, cargo-mutants and mutmut in speed and features.
toc: true
---

## Speed

<!-- BEGIN GENERATED: speed -->
Measured on 2026-12-05 with [bench/compare/compare.sh](https://github.com/nao1215/gomagi/blob/main/bench/compare/compare.sh): AMD RYZEN AI MAX+ 395 w/ Radeon 8060S, 32 threads, go1.26.4, power profile performance, four workers per tool, one run at a time.

On these packages gomagi ran 17 to 46 times as fast as gremlins and 23 to 151 times as fast as go-mutesting.

[github.com/nao1215/imaging](https://github.com/nao1215/imaging/tree/ef8bef5f1a49010be465d109964dbef5de37fc68) at ef8bef5

| Tool | Wall time | Mutants | Per mutant | Killed | Lived | Timed out | Not covered | Score | Left running |
|---|---:|---:|---:|---:|---:|---:|---:|---:|---:|
| gomagi v0.4.1 | 11.3s | 1493 | 8 ms | 1354 | 130 | 9 | 0 | 91.2% | 0 |
| gomagi v0.4.1 `--covering-only` | 10.5s | 1493 | 7 ms | 1357 | 130 | 6 | 0 | 91.3% | 0 |
| gremlins 0.7.0 | 5m38s | 1680 | 201 ms | 1535 | 134 | 11 | 0 | 92.0% | 0 |
| gremlins 0.7.0 with --timeout-coefficient 10 | 6m08s | 1680 | 219 ms | 1535 | 133 | 12 | 0 | 92.0% | 0 |
| go-mutesting 2.10.46 | 15m53s | 4844 | 197 ms | 4169 | 631 | 0 | 0 | 86.9% | 0 |
| go-mutesting 2.10.46 with --per-test | 4m23s | 4844 | 54 ms | 4168 | 624 | 0 | 8 | 87.0% | 0 |

[github.com/nao1215/jose/internal/cmd](https://github.com/nao1215/jose/tree/3cc5388acfa992235102c282af1498c00fd9a22d/internal/cmd) at 3cc5388

| Tool | Wall time | Mutants | Per mutant | Killed | Lived | Timed out | Not covered | Score | Left running |
|---|---:|---:|---:|---:|---:|---:|---:|---:|---:|
| gomagi v0.4.1 | 5.6s | 301 | 19 ms | 276 | 23 | 0 | 2 | 92.3% | 0 |
| gomagi v0.4.1 `--covering-only` | 5.1s | 301 | 17 ms | 276 | 23 | 0 | 2 | 92.3% | 0 |
| gremlins 0.7.0 | 1m40s | 359 | 278 ms | 331 | 22 | 0 | 6 | 93.8% | 0 |
| gremlins 0.7.0 with --timeout-coefficient 10 | 1m39s | 359 | 276 ms | 331 | 22 | 0 | 6 | 93.8% | 0 |
| go-mutesting 2.10.46 | 9m20s | 1248 | 449 ms | 947 | 291 | 0 | 0 | 76.5% | 0 |
| go-mutesting 2.10.46 with --per-test | 6m31s | 1248 | 313 ms | 948 | 176 | 0 | 114 | 84.3% | 0 |

[github.com/nao1215/sqly/shell](https://github.com/nao1215/sqly/tree/ff4b9622dd4e9c84f0e2c0df37ac35cbff916981/shell) at ff4b962

| Tool | Wall time | Mutants | Per mutant | Killed | Lived | Timed out | Not covered | Score | Left running |
|---|---:|---:|---:|---:|---:|---:|---:|---:|---:|
| gomagi v0.4.1 | 20.2s | 1245 | 16 ms | 1023 | 187 | 10 | 25 | 84.5% | 0 |
| gomagi v0.4.1 `--covering-only` | 20.1s | 1245 | 16 ms | 1023 | 188 | 9 | 25 | 84.5% | 0 |
| gremlins 0.7.0 | 15m31s | 1543 | 603 ms | 1282 | 187 | 9 | 65 | 87.3% | 0 |
| gremlins 0.7.0 with --timeout-coefficient 10 | 15m39s | 1543 | 608 ms | 1283 | 188 | 7 | 65 | 87.2% | 0 |
| go-mutesting 2.10.46 | 50m47s | 3847 | 792 ms | 2691 | 1129 | 0 | 0 | 70.4% | 0 |
| go-mutesting 2.10.46 with --per-test | 16m48s | 3847 | 262 ms | 2688 | 808 | 0 | 328 | 76.9% | 0 |

<!-- END GENERATED: speed -->

Each tool ran the mutation testing of one package once, with four parallel workers: gomagi with its 11 kinds of mutant, gremlins with all 11 of its kinds turned on (5 are on by default), and go-mutesting with its default mutators. The tools make different numbers of mutants from the same code, so the time per mutant compares them better than the total. Score is killed / (killed + lived) for every tool, computed from each tool's own report. A timed-out mutant counts toward no score, so a tool whose mutants mostly time out, as gremlins does on imaging and jose, scores only the few that finished. Left running counts the processes a run left behind. gomagi checks every mutant the covering tests let live against the whole suite unless `--covering-only` is given; the rows with that flag show what the check costs.

## Features

<!-- BEGIN GENERATED: features -->
| Feature | gomagi | gremlins 0.7.0 | go-mutesting 2.10.46 | ooze 0.2.0 | StrykerJS 10.1.1 | PIT 1.30.2 | cargo-mutants 27.1.0 | mutmut 3.8.0 |
|---|---|---|---|---|---|---|---|---|
| Builds once for all mutants instead of once per mutant | yes [^const] | no | no | no | yes | yes [^pit] | no | yes |
| Runs only the tests that reach the mutant | yes | no | yes | no | yes | yes | no | yes |
| Runs the tests that reach the mutant fastest first | yes | no | no | no | no | yes | no | yes |
| Checks a survivor against the whole suite | yes | no | no | no | no | no | no | no |
| Stops an endless loop by counting, not by a timeout | yes | no | no | no | yes | partial [^loop] | no | no |
| Mutates only the lines changed since a git revision | yes | yes | yes | no | partial [^lines] | no | yes | no |
| Splits a run across CI jobs | yes | no | no | no | no | no | yes | no |
| HTML report | yes | no | yes | no | yes | yes | no | no |
| JSON or XML report | yes | yes | yes | no | yes | yes | yes | partial [^counts] |
| Names the tests that killed each mutant | yes | no | no | no | yes | yes | no | no |
| Excludes code with a source comment or attribute | yes | yes | yes | no | yes | yes | yes | yes |
| Fails below a mutation score | yes | yes | yes | yes | yes | yes | partial [^missed] | no |
| Checks its mutant switching against separate builds | yes | no | no | no | no | no | no | no |
| Undoes files the mutants wrote into the project | yes [^guard] | partial [^copy] | no | partial [^copy] | partial [^copy] | no | partial [^copy] | partial [^copy] |
| Reuses the results of a previous run | yes [^cache] | no | no | no | yes | yes | yes | yes |

[^const]: gomagi builds a mutant of a constant declaration or an array length on its own.
[^cache]: Per package, with `--cache`; off by default.
[^guard]: In the package directory and its subdirectories that hold no other package, such as testdata.
[^pit]: PIT changes the bytecode of each mutant in memory and swaps it in; nothing is recompiled.
[^loop]: PIT drops mutants of some loops that would likely never end, before running them.
[^lines]: StrykerJS takes line ranges written by hand, not a git revision.
[^counts]: mutmut exports summary counts, not each mutant.
[^missed]: cargo-mutants exits 2 when any mutant is missed; it has no score threshold.
[^copy]: The tool runs in a copy of the project and deletes the copy, so files written outside the copy, or through a symlink of ooze, stay.

Checked against each tool's documentation, CLI help or source at the version in the header, on 2026-11-30, and gremlins again at 0.7.0 on 2026-12-05. go-mutesting is the jonbaldie fork, which continues avito-tech/go-mutesting.
<!-- END GENERATED: features -->
