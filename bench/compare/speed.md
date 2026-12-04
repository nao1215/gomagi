Measured on 2026-12-05 with [bench/compare/compare.sh](https://github.com/nao1215/gomagi/blob/main/bench/compare/compare.sh): AMD RYZEN AI MAX+ 395 w/ Radeon 8060S, 32 threads, go1.26.4, power profile performance, four workers per tool, one run at a time.

On these packages gomagi ran 14 to 32 times as fast as gremlins and 13 to 105 times as fast as go-mutesting.

[github.com/nao1215/imaging](https://github.com/nao1215/imaging/tree/ef8bef5f1a49010be465d109964dbef5de37fc68) at ef8bef5

| Tool | Wall time | Mutants | Per mutant | Killed | Lived | Timed out | Not covered | Score | Left running |
|---|---:|---:|---:|---:|---:|---:|---:|---:|---:|
| gomagi v0.4.0 | 19.6s | 1493 | 13 ms | 1358 | 130 | 5 | 0 | 91.3% | 0 |
| gomagi v0.4.0 `--covering-only` | 18.0s | 1493 | 12 ms | 1357 | 130 | 6 | 0 | 91.3% | 0 |
| gremlins 0.7.0 | 5m38s | 1680 | 201 ms | 1535 | 134 | 11 | 0 | 92.0% | 0 |
| gremlins 0.7.0 with --timeout-coefficient 10 | 6m08s | 1680 | 219 ms | 1535 | 133 | 12 | 0 | 92.0% | 0 |
| go-mutesting 2.10.46 | 15m53s | 4844 | 197 ms | 4169 | 631 | 0 | 0 | 86.9% | 0 |
| go-mutesting 2.10.46 with --per-test | 4m23s | 4844 | 54 ms | 4168 | 624 | 0 | 8 | 87.0% | 0 |

[github.com/nao1215/jose/internal/cmd](https://github.com/nao1215/jose/tree/3cc5388acfa992235102c282af1498c00fd9a22d/internal/cmd) at 3cc5388

| Tool | Wall time | Mutants | Per mutant | Killed | Lived | Timed out | Not covered | Score | Left running |
|---|---:|---:|---:|---:|---:|---:|---:|---:|---:|
| gomagi v0.4.0 | 6.7s | 301 | 22 ms | 276 | 23 | 0 | 2 | 92.3% | 0 |
| gomagi v0.4.0 `--covering-only` | 6.3s | 301 | 21 ms | 276 | 23 | 0 | 2 | 92.3% | 0 |
| gremlins 0.7.0 | 1m40s | 359 | 278 ms | 331 | 22 | 0 | 6 | 93.8% | 0 |
| gremlins 0.7.0 with --timeout-coefficient 10 | 1m39s | 359 | 276 ms | 331 | 22 | 0 | 6 | 93.8% | 0 |
| go-mutesting 2.10.46 | 9m20s | 1248 | 449 ms | 947 | 291 | 0 | 0 | 76.5% | 0 |
| go-mutesting 2.10.46 with --per-test | 6m31s | 1248 | 313 ms | 948 | 176 | 0 | 114 | 84.3% | 0 |

[github.com/nao1215/sqly/shell](https://github.com/nao1215/sqly/tree/ff4b9622dd4e9c84f0e2c0df37ac35cbff916981/shell) at ff4b962

| Tool | Wall time | Mutants | Per mutant | Killed | Lived | Timed out | Not covered | Score | Left running |
|---|---:|---:|---:|---:|---:|---:|---:|---:|---:|
| gomagi v0.4.0 | 29.0s | 1245 | 23 ms | 1023 | 188 | 9 | 25 | 84.5% | 0 |
| gomagi v0.4.0 `--covering-only` | 27.8s | 1245 | 22 ms | 1023 | 187 | 10 | 25 | 84.5% | 0 |
| gremlins 0.7.0 | 15m31s | 1543 | 603 ms | 1282 | 187 | 9 | 65 | 87.3% | 0 |
| gremlins 0.7.0 with --timeout-coefficient 10 | 15m39s | 1543 | 608 ms | 1283 | 188 | 7 | 65 | 87.2% | 0 |
| go-mutesting 2.10.46 | 50m47s | 3847 | 792 ms | 2691 | 1129 | 0 | 0 | 70.4% | 0 |
| go-mutesting 2.10.46 with --per-test | 16m48s | 3847 | 262 ms | 2688 | 808 | 0 | 328 | 76.9% | 0 |

