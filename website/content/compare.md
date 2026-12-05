---
title: Compare
description: How gomagi compares with gremlins, go-mutesting, ooze, StrykerJS, PIT, cargo-mutants and mutmut in speed and features.
toc: true
---

## Speed

<!-- BEGIN GENERATED: speed -->
Measured on 2026-12-06 with [bench/compare/compare.sh](https://github.com/nao1215/gomagi/blob/main/bench/compare/compare.sh): AMD RYZEN AI MAX+ 395 w/ Radeon 8060S, 32 threads, go1.26.4, power profile performance, four workers per tool, one run at a time.

On these packages gomagi was 1.9x to 30x faster than gremlins and 3.1x to 46x faster than go-mutesting, each in its fastest configuration measured.

[github.com/spf13/cobra/...](https://github.com/spf13/cobra/tree/adbc8813901bba65827259daa8e22ff94ec1f30e) at adbc881

| Tool | Wall time | Mutants | Per mutant | Killed | Lived | Timed out | Not covered | Score | Left running |
|---|---:|---:|---:|---:|---:|---:|---:|---:|---:|
| gomagi v0.5.0 | 6.4s | 607 | 11 ms | 440 | 121 | 1 | 45 | 78.4% | 0 |
| gomagi v0.5.0 `--covering-only` | 6.1s | 607 | 10 ms | 439 | 121 | 2 | 45 | 78.4% | 0 |
| gremlins 0.7.0 | 1m54s | 758 | 150 ms | 537 | 125 | 1 | 95 | 81.1% | 0 |
| gremlins 0.7.0 with --timeout-coefficient 10 | 1m59s | 758 | 156 ms | 536 | 126 | 1 | 95 | 81.0% | 0 |
| go-mutesting 2.10.46 | 4m37s | 2885 | 96 ms | 1918 | 962 | 0 | 0 | 66.6% | 0 |
| go-mutesting 2.10.46 with --per-test | 1m50s | 2885 | 38 ms | 1829 | 654 | 0 | 399 | 73.7% | 0 |

[github.com/spf13/pflag/...](https://github.com/spf13/pflag/tree/45c23e5380f6004325d018c001c548012bec00aa) at 45c23e5

| Tool | Wall time | Mutants | Per mutant | Killed | Lived | Timed out | Not covered | Score | Left running |
|---|---:|---:|---:|---:|---:|---:|---:|---:|---:|
| gomagi v0.5.0 | 2.9s | 415 | 7 ms | 338 | 59 | 2 | 16 | 85.1% | 0 |
| gomagi v0.5.0 `--covering-only` | 2.9s | 415 | 7 ms | 338 | 59 | 2 | 16 | 85.1% | 0 |
| gremlins 0.7.0 | 1m08s | 574 | 119 ms | 438 | 60 | 2 | 74 | 88.0% | 0 |
| gremlins 0.7.0 with --timeout-coefficient 10 | 1m11s | 574 | 124 ms | 438 | 60 | 2 | 74 | 88.0% | 0 |
| go-mutesting 2.10.46 | 1m33s | 2394 | 39 ms | 1441 | 949 | 0 | 0 | 60.3% | 0 |
| go-mutesting 2.10.46 with --per-test | 1m15s | 2394 | 31 ms | 1441 | 388 | 0 | 562 | 78.8% | 0 |

[github.com/sirupsen/logrus/...](https://github.com/sirupsen/logrus/tree/954b418844d9dd2b6321f3fa09f8aad97e3015de) at 954b418

| Tool | Wall time | Mutants | Per mutant | Killed | Lived | Timed out | Not covered | Score | Left running |
|---|---:|---:|---:|---:|---:|---:|---:|---:|---:|
| gomagi v0.5.0 | 7.0s | 194 | 36 ms | 147 | 35 | 1 | 10 | 80.8% | 0 |
| gomagi v0.5.0 `--covering-only` | 4.2s | 194 | 22 ms | 147 | 35 | 1 | 10 | 80.8% | 0 |
| gremlins 0.7.0 | 33.3s | 246 | 135 ms | 179 | 37 | 1 | 29 | 82.9% | 0 |
| gremlins 0.7.0 with --timeout-coefficient 10 | 34.8s | 246 | 141 ms | 179 | 37 | 1 | 29 | 82.9% | 0 |
| go-mutesting 2.10.46 | 1m34s | 1099 | 85 ms | 690 | 406 | 0 | 0 | 63.0% | 0 |
| go-mutesting 2.10.46 with --per-test | 1m22s | 1099 | 75 ms | 680 | 225 | 0 | 191 | 75.1% | 0 |

[github.com/go-chi/chi/...](https://github.com/go-chi/chi/tree/c64ed7d6635f33a8b2feaff7dcfa55677023ac7d) at c64ed7d

| Tool | Wall time | Mutants | Per mutant | Killed | Lived | Timed out | Not covered | Score | Left running |
|---|---:|---:|---:|---:|---:|---:|---:|---:|---:|
| gomagi v0.5.0 | 5m09s | 530 | 582 ms | 398 | 109 | 8 | 14 | 78.5% | 0 |
| gomagi v0.5.0 `--covering-only` | 5m08s | 530 | 582 ms | 398 | 109 | 8 | 14 | 78.5% | 0 |
| gremlins 0.7.0 | 17m53s | 685 | 1566 ms | 466 | 101 | 10 | 108 | 82.2% | 0 |
| gremlins 0.7.0 with --timeout-coefficient 10 | 25m50s | 685 | 2263 ms | 463 | 103 | 11 | 108 | 81.8% | 0 |
| go-mutesting 2.10.46 | 10.4s | no report (exit=3) | | | | | | | |
| go-mutesting 2.10.46 with --timeout-coefficient 10 | >1h | stopped at the limit | | | | | | | |
| go-mutesting 2.10.46 with --per-test | 10.4s | no report (exit=3) | | | | | | | |

[github.com/gorilla/mux/...](https://github.com/gorilla/mux/tree/db9d1d0073d27a0a2d9a8c1bc52aa0af4374d265) at db9d1d0

| Tool | Wall time | Mutants | Per mutant | Killed | Lived | Timed out | Not covered | Score | Left running |
|---|---:|---:|---:|---:|---:|---:|---:|---:|---:|
| gomagi v0.5.0 | 11.8s | 246 | 48 ms | 212 | 26 | 4 | 4 | 89.1% | 0 |
| gomagi v0.5.0 `--covering-only` | 3.3s | 246 | 13 ms | 212 | 26 | 4 | 4 | 89.1% | 0 |
| gremlins 0.7.0 | 33.2s | 285 | 116 ms | 250 | 26 | 4 | 5 | 90.6% | 0 |
| gremlins 0.7.0 with --timeout-coefficient 10 | 40.7s | 285 | 143 ms | 250 | 26 | 4 | 5 | 90.6% | 0 |
| go-mutesting 2.10.46 | 1m07s | 1013 | 66 ms | 754 | 250 | 0 | 0 | 75.1% | 0 |
| go-mutesting 2.10.46 with --per-test | 1m03s | 1013 | 62 ms | 752 | 133 | 0 | 119 | 85.0% | 0 |

[github.com/BurntSushi/toml/...](https://github.com/BurntSushi/toml/tree/d733fc535e4a9f3c454e421a87b90ade5d49bf31) at d733fc5

| Tool | Wall time | Mutants | Per mutant | Killed | Lived | Timed out | Not covered | Score | Left running |
|---|---:|---:|---:|---:|---:|---:|---:|---:|---:|
| gomagi v0.5.0 | 4.2s | 842 | 5 ms | 607 | 59 | 9 | 167 | 91.1% | 0 |
| gomagi v0.5.0 `--covering-only` | 4.2s | 842 | 5 ms | 607 | 59 | 9 | 167 | 91.1% | 0 |
| gremlins 0.7.0 | 1m47s | 993 | 108 ms | 668 | 58 | 11 | 256 | 92.0% | 0 |
| gremlins 0.7.0 with --timeout-coefficient 10 | 2m04s | 993 | 125 ms | 668 | 58 | 11 | 256 | 92.0% | 0 |
| go-mutesting 2.10.46 | 1m39s | 1988 | 50 ms | 1676 | 293 | 0 | 0 | 85.1% | 0 |
| go-mutesting 2.10.46 with --per-test | 1m31s | 1988 | 46 ms | 1668 | 209 | 0 | 93 | 88.9% | 0 |

[github.com/google/uuid/...](https://github.com/google/uuid/tree/2d3c2a9cc518326daf99a383f07c4d3c44317e4d) at 2d3c2a9

| Tool | Wall time | Mutants | Per mutant | Killed | Lived | Timed out | Not covered | Score | Left running |
|---|---:|---:|---:|---:|---:|---:|---:|---:|---:|
| gomagi v0.5.0 | 12.9s | 205 | 63 ms | 157 | 32 | 6 | 10 | 83.1% | 0 |
| gomagi v0.5.0 `--covering-only` | 13.4s | 205 | 65 ms | 155 | 34 | 6 | 10 | 82.0% | 0 |
| gremlins 0.7.0 | 25.1s | 217 | 116 ms | 158 | 35 | 5 | 19 | 81.9% | 0 |
| gremlins 0.7.0 with --timeout-coefficient 10 | 30.6s | 217 | 141 ms | 160 | 33 | 5 | 19 | 82.9% | 0 |
| go-mutesting 2.10.46 | 40.3s | 800 | 50 ms | 597 | 195 | 0 | 0 | 75.4% | 0 |
| go-mutesting 2.10.46 with --per-test | 40.0s | 800 | 50 ms | 597 | 117 | 0 | 78 | 83.6% | 0 |

[github.com/uber-go/zap/...](https://github.com/uber-go/zap/tree/4892335e05f14bce8a98a69a577fcf3844a42623) at 4892335

| Tool | Wall time | Mutants | Per mutant | Killed | Lived | Timed out | Not covered | Score | Left running |
|---|---:|---:|---:|---:|---:|---:|---:|---:|---:|
| gomagi v0.5.0 | 12.9s | 428 | 30 ms | 353 | 26 | 11 | 36 | 93.1% | 0 |
| gomagi v0.5.0 `--covering-only` | 15.7s | 428 | 37 ms | 349 | 32 | 9 | 36 | 91.6% | 0 |
| gremlins 0.7.0 | 1m47s | 543 | 197 ms | 415 | 32 | 9 | 87 | 92.8% | 0 |
| gremlins 0.7.0 with --timeout-coefficient 10 | 1m57s | 543 | 215 ms | 415 | 32 | 9 | 87 | 92.8% | 0 |
| go-mutesting 2.10.46 | 9m59s | 2612 | 229 ms | 2229 | 374 | 0 | 0 | 85.6% | 0 |
| go-mutesting 2.10.46 with --per-test | 4m35s | 2612 | 105 ms | 2221 | 329 | 0 | 53 | 87.1% | 0 |

[github.com/gin-gonic/gin/...](https://github.com/gin-gonic/gin/tree/eb4d4b52e5a0cf794e915ac2a62f0b0e3c631fa8) at eb4d4b5

| Tool | Wall time | Mutants | Per mutant | Killed | Lived | Timed out | Not covered | Score | Left running |
|---|---:|---:|---:|---:|---:|---:|---:|---:|---:|
| gomagi v0.5.0 | 42.3s | 939 | 45 ms | 768 | 143 | 18 | 7 | 84.3% | 0 |
| gomagi v0.5.0 `--covering-only` | 24.9s | 939 | 27 ms | 769 | 139 | 17 | 11 | 84.7% | 0 |
| gremlins 0.7.0 | 4m55s | 1132 | 261 ms | 954 | 104 | 17 | 57 | 90.2% | 0 |
| gremlins 0.7.0 with --timeout-coefficient 10 | 5m11s | 1132 | 275 ms | 964 | 95 | 16 | 57 | 91.0% | 0 |
| go-mutesting 2.10.46 | 13m31s | 3645 | 222 ms | 3155 | 437 | 0 | 0 | 87.8% | 0 |
| go-mutesting 2.10.46 with --per-test | 10m51s | 3645 | 178 ms | 2951 | 604 | 0 | 37 | 83.0% | 0 |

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
| Names the tests that make the run slow, flaky or one at a time | yes | no | no | no | no | partial [^slowest] | no | no |
| Excludes code with a source comment or attribute | yes | yes | yes | no | yes | yes | yes | yes |
| Fails below a mutation score | yes | yes | yes | yes | yes | yes | partial [^missed] | no |
| Checks its mutant switching against separate builds | yes | no | no | no | no | no | no | no |
| Undoes files the mutants wrote into the project | yes [^guard] | partial [^copy] | no | partial [^copy] | partial [^copy] | no | partial [^copy] | partial [^copy] |
| Reuses the results of a previous run | yes [^cache] | no | no | no | yes | yes | yes | yes |

[^const]: gomagi builds a mutant of a constant declaration or an array length on its own.
[^cache]: Per package, with `--cache`; off by default.
[^guard]: In the package directory and its subdirectories that hold no other package, such as testdata.
[^pit]: PIT changes the bytecode of each mutant in memory and swaps it in; nothing is recompiled.
[^slowest]: PIT names the slowest test and counts those over two seconds; it does not report flaky tests or tests that collide.
[^loop]: PIT drops mutants of some loops that would likely never end, before running them.
[^lines]: StrykerJS takes line ranges written by hand, not a git revision.
[^counts]: mutmut exports summary counts, not each mutant.
[^missed]: cargo-mutants exits 2 when any mutant is missed; it has no score threshold.
[^copy]: The tool runs in a copy of the project and deletes the copy, so files written outside the copy, or through a symlink of ooze, stay.

Checked against each tool's documentation, CLI help or source at the version in the header, on 2026-11-30, and gremlins again at 0.7.0 on 2026-12-05. go-mutesting is the jonbaldie fork, which continues avito-tech/go-mutesting.
<!-- END GENERATED: features -->
