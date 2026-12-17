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
