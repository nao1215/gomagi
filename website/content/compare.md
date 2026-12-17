---
title: Compare
description: How gomagi compares with gremlins, go-mutesting, gomu, ooze, StrykerJS, PIT, cargo-mutants and mutmut in speed and features.
toc: true
---

## Speed

<!-- BEGIN GENERATED: speed -->
Measured on 2026-12-11 with [bench/compare/compare.sh](https://github.com/nao1215/gomagi/blob/main/bench/compare/compare.sh): AMD RYZEN AI MAX+ 395 w/ Radeon 8060S, 32 threads, go1.26.4, power profile performance, four workers per tool, one run at a time.

On these packages gomagi was 1.6x to 59x faster than gremlins and 3.7x to 50x faster than go-mutesting, each in its fastest configuration measured.

[github.com/spf13/cobra/...](https://github.com/spf13/cobra/tree/adbc8813901bba65827259daa8e22ff94ec1f30e) at adbc881

| Tool | Wall time | Mutants | Per mutant | Killed | Lived | Timed out | Not covered | Score | Left running |
|---|---:|---:|---:|---:|---:|---:|---:|---:|---:|
| gomagi v0.6.1 | 5.5s | 607 | 9 ms | 441 | 119 | 2 | 45 | 78.8% | 0 |
| gomagi v0.6.1 `--covering-only` | 5.3s | 607 | 9 ms | 439 | 122 | 1 | 45 | 78.3% | 0 |
| gremlins 0.8.0 | 5m23s | 717 | 450 ms | 438 | 124 | 1 | 76 | 77.9% | 0 |
| gremlins 0.8.0 with --test-selection | 3m06s | 717 | 260 ms | 439 | 123 | 1 | 76 | 78.1% | 0 |
| go-mutesting 2.10.46 | 4m37s | 2885 | 96 ms | 1918 | 962 | 0 | 0 | 66.6% | 0 |
| go-mutesting 2.10.46 with --per-test | 1m50s | 2885 | 38 ms | 1829 | 654 | 0 | 399 | 73.7% | 0 |

[github.com/spf13/pflag/...](https://github.com/spf13/pflag/tree/45c23e5380f6004325d018c001c548012bec00aa) at 45c23e5

| Tool | Wall time | Mutants | Per mutant | Killed | Lived | Timed out | Not covered | Score | Left running |
|---|---:|---:|---:|---:|---:|---:|---:|---:|---:|
| gomagi v0.6.1 | 2.8s | 415 | 7 ms | 338 | 59 | 2 | 16 | 85.1% | 0 |
| gomagi v0.6.1 `--covering-only` | 2.8s | 415 | 7 ms | 338 | 59 | 2 | 16 | 85.1% | 0 |
| gremlins 0.8.0 | 1m05s | 479 | 135 ms | 335 | 59 | 2 | 18 | 85.0% | 0 |
| gremlins 0.8.0 with --test-selection | 18.1s | 479 | 38 ms | 335 | 59 | 2 | 18 | 85.0% | 0 |
| go-mutesting 2.10.46 | 1m33s | 2394 | 39 ms | 1441 | 949 | 0 | 0 | 60.3% | 0 |
| go-mutesting 2.10.46 with --per-test | 1m15s | 2394 | 31 ms | 1441 | 388 | 0 | 562 | 78.8% | 0 |

[github.com/sirupsen/logrus/...](https://github.com/sirupsen/logrus/tree/954b418844d9dd2b6321f3fa09f8aad97e3015de) at 954b418

| Tool | Wall time | Mutants | Per mutant | Killed | Lived | Timed out | Not covered | Score | Left running |
|---|---:|---:|---:|---:|---:|---:|---:|---:|---:|
| gomagi v0.6.1 | 7.7s | 194 | 40 ms | 148 | 34 | 1 | 10 | 81.3% | 0 |
| gomagi v0.6.1 `--covering-only` | 4.3s | 194 | 22 ms | 147 | 35 | 1 | 10 | 80.8% | 0 |
| gremlins 0.8.0 | 20.4s | 217 | 94 ms | 144 | 35 | 1 | 21 | 80.4% | 0 |
| gremlins 0.8.0 with --test-selection | 15.6s | 217 | 72 ms | 144 | 35 | 1 | 21 | 80.4% | 0 |
| go-mutesting 2.10.46 | 1m34s | 1099 | 85 ms | 690 | 406 | 0 | 0 | 63.0% | 0 |
| go-mutesting 2.10.46 with --per-test | 1m22s | 1099 | 75 ms | 680 | 225 | 0 | 191 | 75.1% | 0 |

[github.com/go-chi/chi/...](https://github.com/go-chi/chi/tree/c64ed7d6635f33a8b2feaff7dcfa55677023ac7d) at c64ed7d

| Tool | Wall time | Mutants | Per mutant | Killed | Lived | Timed out | Not covered | Score | Left running |
|---|---:|---:|---:|---:|---:|---:|---:|---:|---:|
| gomagi v0.6.1 | 1m39s | 530 | 187 ms | 401 | 106 | 8 | 14 | 79.1% | 0 |
| gomagi v0.6.1 `--covering-only` | 5m08s | 530 | 581 ms | 398 | 109 | 8 | 14 | 78.5% | 0 |
| gremlins 0.8.0 | 16m52s | 600 | 1686 ms | 394 | 99 | 9 | 78 | 79.9% | 0 |
| gremlins 0.8.0 with --test-selection | 8m03s | 600 | 804 ms | 396 | 97 | 9 | 78 | 80.3% | 0 |
| go-mutesting 2.10.46 | 10.4s | no report (exit=3) | | | | | | | |
| go-mutesting 2.10.46 with --timeout-coefficient 10 | >1h | stopped at the limit | | | | | | | |
| go-mutesting 2.10.46 with --per-test | 10.4s | no report (exit=3) | | | | | | | |

[github.com/gorilla/mux/...](https://github.com/gorilla/mux/tree/db9d1d0073d27a0a2d9a8c1bc52aa0af4374d265) at db9d1d0

| Tool | Wall time | Mutants | Per mutant | Killed | Lived | Timed out | Not covered | Score | Left running |
|---|---:|---:|---:|---:|---:|---:|---:|---:|---:|
| gomagi v0.6.1 | 3.2s | 246 | 13 ms | 212 | 26 | 4 | 4 | 89.1% | 0 |
| gomagi v0.6.1 `--covering-only` | 3.2s | 246 | 13 ms | 212 | 26 | 4 | 4 | 89.1% | 0 |
| gremlins 0.8.0 | 31.6s | 264 | 120 ms | 211 | 26 | 4 | 5 | 89.0% | 0 |
| gremlins 0.8.0 with --test-selection | 19.5s | 264 | 74 ms | 211 | 26 | 4 | 5 | 89.0% | 0 |
| go-mutesting 2.10.46 | 1m07s | 1013 | 66 ms | 754 | 250 | 0 | 0 | 75.1% | 0 |
| go-mutesting 2.10.46 with --per-test | 1m03s | 1013 | 62 ms | 752 | 133 | 0 | 119 | 85.0% | 0 |

[github.com/BurntSushi/toml/...](https://github.com/BurntSushi/toml/tree/d733fc535e4a9f3c454e421a87b90ade5d49bf31) at d733fc5

| Tool | Wall time | Mutants | Per mutant | Killed | Lived | Timed out | Not covered | Score | Left running |
|---|---:|---:|---:|---:|---:|---:|---:|---:|---:|
| gomagi v0.6.1 | 15.2s | 842 | 18 ms | 665 | 59 | 8 | 110 | 91.9% | 0 |
| gomagi v0.6.1 `--covering-only` | 4.3s | 842 | 5 ms | 607 | 59 | 9 | 167 | 91.1% | 0 |
| gremlins 0.8.0 | 1m43s | 916 | 112 ms | 591 | 55 | 11 | 222 | 91.5% | 0 |
| gremlins 0.8.0 with --test-selection | 44.6s | 916 | 49 ms | 591 | 55 | 11 | 222 | 91.5% | 0 |
| go-mutesting 2.10.46 | 1m39s | 1988 | 50 ms | 1676 | 293 | 0 | 0 | 85.1% | 0 |
| go-mutesting 2.10.46 with --per-test | 1m31s | 1988 | 46 ms | 1668 | 209 | 0 | 93 | 88.9% | 0 |

[github.com/google/uuid/...](https://github.com/google/uuid/tree/2d3c2a9cc518326daf99a383f07c4d3c44317e4d) at 2d3c2a9

| Tool | Wall time | Mutants | Per mutant | Killed | Lived | Timed out | Not covered | Score | Left running |
|---|---:|---:|---:|---:|---:|---:|---:|---:|---:|
| gomagi v0.6.1 | 10.8s | 205 | 53 ms | 159 | 32 | 4 | 10 | 83.2% | 0 |
| gomagi v0.6.1 `--covering-only` | 15.4s | 205 | 75 ms | 154 | 34 | 7 | 10 | 81.9% | 0 |
| gremlins 0.8.0 | 24.5s | 208 | 118 ms | 153 | 33 | 5 | 17 | 82.3% | 0 |
| gremlins 0.8.0 with --test-selection | 17.3s | 208 | 83 ms | 150 | 36 | 5 | 17 | 80.6% | 0 |
| go-mutesting 2.10.46 | 40.3s | 800 | 50 ms | 597 | 195 | 0 | 0 | 75.4% | 0 |
| go-mutesting 2.10.46 with --per-test | 40.0s | 800 | 50 ms | 597 | 117 | 0 | 78 | 83.6% | 0 |

[github.com/uber-go/zap/...](https://github.com/uber-go/zap/tree/4892335e05f14bce8a98a69a577fcf3844a42623) at 4892335

| Tool | Wall time | Mutants | Per mutant | Killed | Lived | Timed out | Not covered | Score | Left running |
|---|---:|---:|---:|---:|---:|---:|---:|---:|---:|
| gomagi v0.6.1 | 19.8s | 428 | 46 ms | 357 | 30 | 10 | 29 | 92.2% | 0 |
| gomagi v0.6.1 `--covering-only` | 14.9s | 428 | 35 ms | 348 | 32 | 10 | 36 | 91.6% | 0 |
| gremlins 0.8.0 | 5m22s | 462 | 696 ms | 340 | 31 | 11 | 75 | 91.6% | 0 |
| gremlins 0.8.0 with --test-selection | 2m33s | 462 | 332 ms | 339 | 31 | 12 | 75 | 91.6% | 0 |
| go-mutesting 2.10.46 | 9m59s | 2612 | 229 ms | 2229 | 374 | 0 | 0 | 85.6% | 0 |
| go-mutesting 2.10.46 with --per-test | 4m35s | 2612 | 105 ms | 2221 | 329 | 0 | 53 | 87.1% | 0 |

[github.com/gin-gonic/gin/...](https://github.com/gin-gonic/gin/tree/eb4d4b52e5a0cf794e915ac2a62f0b0e3c631fa8) at eb4d4b5

| Tool | Wall time | Mutants | Per mutant | Killed | Lived | Timed out | Not covered | Score | Left running |
|---|---:|---:|---:|---:|---:|---:|---:|---:|---:|
| gomagi v0.6.1 | 38.0s | 939 | 40 ms | 774 | 139 | 16 | 7 | 84.8% | 0 |
| gomagi v0.6.1 `--covering-only` | 24.2s | 939 | 26 ms | 768 | 139 | 18 | 11 | 84.7% | 0 |
| gremlins 0.8.0 | 16m28s | 1016 | 972 ms | 757 | 135 | 23 | 20 | 84.9% | 0 |
| gremlins 0.8.0 with --test-selection | 9m49s | 1016 | 579 ms | 757 | 135 | 23 | 20 | 84.9% | 0 |
| go-mutesting 2.10.46 | 13m31s | 3645 | 222 ms | 3155 | 437 | 0 | 0 | 87.8% | 0 |
| go-mutesting 2.10.46 with --per-test | 10m51s | 3645 | 178 ms | 2951 | 604 | 0 | 37 | 83.0% | 0 |

<!-- END GENERATED: speed -->

Each tool ran the mutation testing of one package once, with four parallel workers: gomagi with its 11 kinds of mutant, gremlins with all 11 of its kinds turned on (5 are on by default), and go-mutesting with its default mutators. The tools make different numbers of mutants from the same code, so the time per mutant compares them better than the total. Score is killed / (killed + lived) for every tool, computed from each tool's own report. A timed-out mutant counts toward no score, so a tool whose mutants mostly time out, as gremlins does on imaging and jose, scores only the few that finished. Left running counts the processes a run left behind. gomagi checks every mutant the covering tests let live against the whole suite unless `--covering-only` is given; the rows with that flag show what the check costs.

## Speed against gomu

![Wall time of gomagi and gomu on nine modules, on a first run and on a second run with nothing changed](doc/images/speed-gomu.png)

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
| Feature | gomagi | gremlins 0.8.0 | go-mutesting 2.10.46 | ooze 0.2.0 | StrykerJS 10.1.1 | PIT 1.30.2 | cargo-mutants 27.1.0 | mutmut 3.8.0 |
|---|---|---|---|---|---|---|---|---|
| Builds once for all mutants instead of once per mutant | yes [^const] | no | no | no | yes | yes [^pit] | no | yes |
| Runs only the tests that reach the mutant | yes | partial [^optin] | yes | no | yes | yes | no | yes |
| Runs the tests that reach the mutant fastest first | yes | no | no | no | no | yes | no | yes |
| Checks a survivor against the whole suite | yes | no | no | no | no | no | no | no |
| Runs a survivor with the tests of the packages that import it | yes | partial [^optin] | partial [^recursive] | yes | yes | yes | partial [^workspace] | yes |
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
| Undoes files the mutants wrote into the project | yes [^guard] | no [^overlay] | no | partial [^copy] | partial [^copy] | no | partial [^copy] | partial [^copy] |
| Reuses the results of a previous run | yes [^cache] | no | no | no | yes | yes | yes | yes |
| Mutates string or number literals | yes [^changes] | no | yes | partial [^literals] | partial [^literals] | partial [^literals] | no | yes |
| Reads its settings from a config file | no, by design [^noconfig] | yes | yes | partial [^code] | yes | yes | yes | yes |
| Lists the mutants without testing them | no, by design [^nolist] | yes | partial [^dry] | no | no | yes | yes | no |
| Runs one chosen mutant on its own | no, by design [^noone] | yes | yes | no | partial [^range] | no | yes | yes |
| Removes statements, blocks or function bodies | yes [^calls] | no | yes | no | yes | yes | yes | partial [^match] |
| Takes mutators the user writes | no, by design [^nocustom] | no | partial [^custom] | yes | no | yes | no | no |
| Runs a test command the user gives | no, by design [^nocommand] | no | yes | yes | yes | no | no | no |
| Fails only on survivors missing from a baseline file | no, by design [^nobaseline] | no | yes | no | no | no | no | no |

[^const]: gomagi builds a mutant of a constant declaration or an array length on its own.
[^cache]: Per package, with `--cache`; off by default.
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
[^overlay]: gremlins 0.8.0 runs the tests in the project itself through `go test -overlay`, where 0.7.0 ran them in a copy.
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

Checked against each tool's documentation, CLI help or source at the version in the header, on 2026-11-30, gremlins again at 0.7.0 on 2026-12-05 and at 0.8.0 on 2026-12-10; the rows from the config file down on 2026-12-12. go-mutesting is the jonbaldie fork, which continues avito-tech/go-mutesting.
<!-- END GENERATED: features -->

## Kinds of mutant

Every run of gomagi makes the first eleven kinds, which have the same names as in gremlins. `--include-mutators` adds the others, and `--include-mutators all` adds all of them. "opt-in" means the tool makes the kind only when a flag or its configuration asks for it. [Mutants](../mutants/) gives the rules of each kind.

| Change | gomagi | gremlins 0.9.1 | go-mutesting 2.10.48 | ooze 0.2.0 | gomu 0.3.0 |
|---|---|---|---|---|---|
| `+` and `-`, `*` and `/` swap (`ARITHMETIC_BASE`) | yes | yes | yes | yes | yes |
| `<` becomes `<=` and back (`CONDITIONALS_BOUNDARY`) | yes | yes | yes | yes | yes |
| `<` becomes `>=`, `==` becomes `!=` (`CONDITIONALS_NEGATION`) | yes | yes | yes | yes | yes |
| `++` and `--` swap (`INCREMENT_DECREMENT`) | yes | yes | no | no | yes |
| `-x` becomes `+x` (`INVERT_NEGATIVES`) | yes | yes | yes | no | yes |
| `&&` and `\|\|` swap (`INVERT_LOGICAL`) | yes | yes | yes | no | yes |
| `break` and `continue` swap (`INVERT_LOOPCTRL`) | yes | opt-in | yes | yes | yes |
| `+=` and `-=` swap (`INVERT_ASSIGNMENTS`) | yes | yes | yes | yes | yes |
| `x += y` becomes `x = y` (`REMOVE_SELF_ASSIGNMENTS`) | yes | yes | yes | yes | yes |
| `&` and `\|` swap, `<<` and `>>` swap (`INVERT_BITWISE`) | yes | opt-in | yes | yes | yes |
| `&=` and `\|=` swap (`INVERT_BITWISE_ASSIGNMENTS`) | yes | yes | yes | no | yes |
| A call statement is removed (`REMOVE_CALLS`) | opt-in | no | yes | no | yes |
| A `return` gives the zero values (`ZERO_RETURNS`) | opt-in | no | partial: one result at a time | no | partial: a literal result |
| The body of an `if`, an `else`, a loop or a `case` is emptied (`REMOVE_BLOCKS`) | opt-in | no | partial: no loop | no | yes |
| An assignment is removed (`REMOVE_ASSIGNMENTS`) | opt-in | no | yes | no | yes |
| `a && b` becomes `a` and `b` (`REMOVE_OPERANDS`) | opt-in | no | yes | yes | no |
| A condition becomes `true` and `false` (`FORCE_CONDITIONS`) | opt-in | no | partial: a loop's `false`, an `err` check's | partial: a loop's `false` | partial: no `switch` case |
| A loop condition becomes `true` (`FORCE_LOOPS`) | opt-in | no | no | no | yes |
| `!x` becomes `x` (`REMOVE_NOT`) | opt-in | no | partial: in `if`, `for`, `&&` and `\|\|` | no | yes |
| `true` and `false` swap (`INVERT_BOOLEANS`) | opt-in | no | partial: assigned values and call arguments | no | partial: in a `return` |
| A number literal changes by one, a float becomes `0.0` (`CHANGE_NUMBERS`) | opt-in | no | yes | partial: no float to `0.0` | partial: integers by one |
| A string literal becomes `""` and back (`CHANGE_STRINGS`) | opt-in | no | partial: `""` in `==` and `!=` | no | yes |
| `+` becomes `*`, `/` and the others, and `+=` the same (`REPLACE_ARITHMETIC`) | opt-in | no | no | no | yes |
| `<` becomes `>`, `==` and the others (`REPLACE_COMPARISONS`) | opt-in | no | no | no | yes |
| `&` becomes `^`, `&^` and the others, and `&=` the same (`REPLACE_BITWISE`) | opt-in | no | no | no | yes |
| A `defer`, `go` or channel send is removed (`REMOVE_STATEMENTS`) | opt-in | no | no | no | yes |
| `defer f()` and `go f()` call `f` at once (`RUN_NOW`) | opt-in | no | yes | no | no |
| A returned `err` becomes `nil` (`NIL_ERRORS`) | opt-in | no | partial: as a zeroed result | no | yes |
| A field of a struct or map literal becomes zero (`ZERO_FIELDS`) | opt-in | no | yes | no | no |
| A `context.Context` argument becomes `nil` (`NIL_CONTEXTS`) | opt-in | no | yes | no | no |
| `%w` becomes `%v` in `Errorf` (`UNWRAP_ERRORS`) | opt-in | no | yes | no | no |
| `recover()` panics again (`IGNORE_RECOVERS`) | opt-in | no | yes | no | no |
| A `select` case or default is removed (`REMOVE_SELECT_CASES`) | opt-in | no | yes | no | no |
| A `range` loop breaks first (`BREAK_RANGES`) | opt-in | no | yes | yes | no |

ooze 0.3.0 and 0.3.1 are retracted, so `go install` takes 0.2.0. gomu has made no release after 0.3.0; its main branch at [15c32f9](https://github.com/sivchari/gomu/tree/15c32f98ab6fe873e34471a5e2165d3343106eed) makes the same kinds.
