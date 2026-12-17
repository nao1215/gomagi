First run over the module: wall time (mutants).

| Module | gomagi, 11 kinds (as gremlins) | gomagi, all 34 kinds (the most) | gomu main | gremlins 0.9.2 | go-mutesting 2.10.48 |
|---|---:|---:|---:|---:|---:|
| cobra | 7.5s (607) | 36.2s (4846) | 14m22s (4784) | 4m52s (609) | 8m04s (2885) |
| pflag | 3.0s (415) | 12.7s (4527) | 26m51s (4574) | 16.1s (415) | 5m32s (2394) |
| logrus | 8.1s (194) | 34.0s (1857) | 15m23s (1989) | 26.6s (193) | 3m23s (1099) |
| mux | 3.4s (246) | 7.6s (1751) | 7m35s (1682) | 34.3s (246) | 1m53s (1013) |
| toml | 15.8s (842) | 1m24s (6917) | 24m13s (6600) | 1m37s (844) | not run |

Second run, nothing changed: wall time (mutants).

| Module | gomagi, 11 kinds (as gremlins) | gomagi, all 34 kinds (the most) | gomu main | gremlins 0.9.2 | go-mutesting 2.10.48 |
|---|---:|---:|---:|---:|---:|
| cobra | 0.1s (607) | 0.3s (4846) | 0.8s (0) | 2m41s (609) | no cache |
| pflag | 0.1s (415) | 0.3s (4527) | no report | 16.2s (415) | no cache |
| logrus | 0.1s (194) | 0.2s (1857) | 0.8s (0) | 19.4s (193) | no cache |
| mux | 0.1s (246) | 0.1s (1751) | 0.3s (0) | 19.0s (246) | no cache |
| toml | 0.1s (842) | 0.3s (6917) | 1.0s (0) | not run | no cache |

gomu's second run tests no mutant and reports none of the outcomes of the first, so it counts 0 mutants. go-mutesting has no cache, so its second run repeats the first.
