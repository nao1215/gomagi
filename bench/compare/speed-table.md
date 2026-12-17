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

Conditions:

- Kinds: the kinds of mutant a tool makes in full, as Kinds of mutant counts them; gomu also makes 4 kinds and go-mutesting 7 kinds only in some places. gomu's mutants leave out those the compiler rejects, as the other tools do.
- Machine: AMD Ryzen AI MAX+ 395 with 64 GB of memory, Ubuntu 26.04.1 LTS, Linux 7.0, go1.26.11.
- Every run: pinned to CPUs 0-7 with taskset, four workers, one run at a time once the load average fell below 1.5, at most 60 minutes, 8 GiB of virtual memory per process and 15 GiB per run.
- gomagi with 11 kinds: d16e994, the code of v0.8.0 (cobra with 56bfa6b, which differs only in progress notes). gomagi with all 34 kinds (`--include-mutators all`): fb6293b, and 61a3cb5 for gin.
- gomu: 15c32f9 of its main branch, every kind, --incremental=false on the first run. gremlins: 0.9.2 with all 11 kinds and --cache-dir for the second run. go-mutesting: 2.10.48 with its defaults, and --timeout-coefficient 10 where the suite outlasts its ten-second limit.
- Modules: the commits named in bench/compare/gomu.sh. gin ran with `COMPARE_TMP=/tmp/gb`, as its TestUnixSocket needs a short temporary directory.
