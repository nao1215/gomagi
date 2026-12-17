First run over the module: wall time (mutants).

| Module | gomagi, 11 kinds | gomagi, 42 kinds | gomu main, 22 kinds | gremlins 0.9.2, 11 kinds | go-mutesting 2.10.48, 21 kinds |
|---|---:|---:|---:|---:|---:|
| cobra | 7.5s (607) | 42.1s (5450) | 14m22s (4185) | 4m52s (609) | 8m04s (2885) |
| pflag | 3.0s (415) | 14.0s (4933) | 10m29s (3764) | 16.1s (415) | 5m32s (2394) |
| logrus | 8.1s (194) | 32.8s (2065) | 12m24s (1684) | 26.6s (193) | 3m23s (1099) |
| mux | 3.4s (246) | 7.0s (2013) | 7m35s (1465) | 34.3s (246) | 1m53s (1013) |
| toml | 15.8s (842) | 1m32s (7600) | 24m13s (5838) | 1m37s (844) | 4m01s (1988) |
| uuid | 10.3s (205) | 1m53s (2053) | 10m41s (1821) | 24.5s (205) | 1m28s (800) |

Second run, nothing changed: wall time (mutants).

| Module | gomagi, 11 kinds | gomagi, 42 kinds | gomu main, 22 kinds | gremlins 0.9.2, 11 kinds | go-mutesting 2.10.48, 21 kinds |
|---|---:|---:|---:|---:|---:|
| cobra | 0.1s (607) | 0.3s (5450) | 0.8s (no outcomes reported) | 2m41s (609) | no cache: repeats the first run |
| pflag | 0.1s (415) | 0.3s (4933) | 0.1s (wrote no report) | 16.2s (415) | no cache: repeats the first run |
| logrus | 0.1s (194) | 0.2s (2065) | 0.3s (no outcomes reported) | 19.4s (193) | no cache: repeats the first run |
| mux | 0.1s (246) | 0.1s (2013) | 0.3s (no outcomes reported) | 19.0s (246) | no cache: repeats the first run |
| toml | 0.1s (842) | 0.3s (7600) | 1.0s (no outcomes reported) | 42.8s (844) | no cache: repeats the first run |
| uuid | 0.1s (205) | 0.1s (2053) | 0.5s (no outcomes reported) | 20.2s (205) | no cache: repeats the first run |

gomagi with its 11 default kinds took the least time of every tool on all 6 modules. With the same 11 kinds it was 2.4x to 39x faster than gremlins on a first run, and with all 42 kinds 5.7x to 65x faster than gomu. On a second run gomagi took 0.1s with 11 kinds and 0.1s to 0.3s with 42. gremlins took 16.2s to 2m41s, since it tests every killed mutant again, and go-mutesting, which has no cache, took as long as its first run.

Measured on an AMD Ryzen AI MAX+ 395 with Ubuntu 26.04 and go1.26.11, each run pinned to CPUs 0-7 with four workers, one at a time and for at most 60 minutes. [Compare](https://nao1215.github.io/gomagi/compare/#speed) gives the versions, flags and limits.
