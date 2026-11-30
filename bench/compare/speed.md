Measured with [bench/compare/compare.sh](https://github.com/nao1215/gomagi/blob/main/bench/compare/compare.sh) on 2026-12-01: AMD RYZEN AI MAX+ 395 w/ Radeon 8060S, 32 threads, go1.26.4 or the newer toolchain a module's go.mod selects, four workers per tool, one run at a time. Score is killed / (killed + lived) for every tool; Left running counts the processes a run left behind. A timed-out mutant counts toward no score, so a tool whose mutants mostly time out, as gremlins does on imaging and jose, scores only the few that finished.

On these packages gomagi ran 2 to 6 times as fast as gremlins and 6 to 36 times as fast as go-mutesting, with the whole-suite recheck on.

github.com/nao1215/imaging

| Tool | Wall time | Mutants | Per mutant | Killed | Lived | Timed out | Not covered | Score | Left running |
|---|---:|---:|---:|---:|---:|---:|---:|---:|---:|
| gomagi | 37.1s | 1493 | 25 ms | 1352 | 132 | 9 | 0 | 91.1% | 0 |
| gomagi `--covering-only` | 22.5s | 1493 | 15 ms | 1353 | 132 | 8 | 0 | 91.1% | 0 |
| gremlins 0.6.0 | 1m19s | 1680 | 47 ms | 20 | 0 | 1650 | 10 | 100.0% | 0 |
| gremlins 0.6.0 with --timeout-coefficient 10 | 3m19s | 1680 | 119 ms | 35 | 0 | 1635 | 10 | 100.0% | 0 |
| go-mutesting 2.10.46 | 9m38s | 4844 | 119 ms | 4169 | 631 | 0 | 0 | 86.9% | 0 |
| go-mutesting 2.10.46 with --per-test | 4m35s | 4844 | 57 ms | 4169 | 623 | 0 | 8 | 87.0% | 0 |

github.com/nao1215/jose/internal/cmd

| Tool | Wall time | Mutants | Per mutant | Killed | Lived | Timed out | Not covered | Score | Left running |
|---|---:|---:|---:|---:|---:|---:|---:|---:|---:|
| gomagi | 18.7s | 301 | 62 ms | 276 | 23 | 0 | 2 | 92.3% | 0 |
| gomagi `--covering-only` | 6.3s | 301 | 21 ms | 276 | 23 | 0 | 2 | 92.3% | 0 |
| gremlins 0.6.0 | 48.2s | 361 | 134 ms | 54 | 0 | 274 | 33 | 100.0% | 0 |
| gremlins 0.6.0 with --timeout-coefficient 10 | 1m42s | 361 | 283 ms | 255 | 8 | 65 | 33 | 97.0% | 0 |
| go-mutesting 2.10.46 | 11m18s | 1248 | 543 ms | 947 | 291 | 0 | 0 | 76.5% | 0 |
| go-mutesting 2.10.46 with --per-test | 8m42s | 1248 | 418 ms | 947 | 177 | 0 | 114 | 84.3% | 0 |

github.com/nao1215/sqly/shell

| Tool | Wall time | Mutants | Per mutant | Killed | Lived | Timed out | Not covered | Score | Left running |
|---|---:|---:|---:|---:|---:|---:|---:|---:|---:|
| gomagi | 2m41s | 1245 | 130 ms | 1022 | 189 | 9 | 25 | 84.4% | 0 |
| gomagi `--covering-only` | 42.4s | 1245 | 34 ms | 1021 | 189 | 10 | 25 | 84.4% | 0 |
| gremlins 0.6.0 | 16m01s | 1543 | 623 ms | 1201 | 158 | 9 | 175 | 88.4% | 0 |
| gremlins 0.6.0 with --timeout-coefficient 10 | 16m43s | 1543 | 650 ms | 1204 | 158 | 6 | 175 | 88.4% | 0 |
| go-mutesting 2.10.46 | 55m24s | 3847 | 864 ms | 2693 | 1127 | 0 | 0 | 70.5% | 0 |
| go-mutesting 2.10.46 with --per-test | 17m27s | 3847 | 272 ms | 2688 | 808 | 0 | 328 | 76.9% | 0 |

