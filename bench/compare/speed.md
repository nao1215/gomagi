Measured on 2026-12-02 with [bench/compare/compare.sh](https://github.com/nao1215/gomagi/blob/main/bench/compare/compare.sh): AMD RYZEN AI MAX+ 395 w/ Radeon 8060S, 32 threads, go1.26.4, four workers per tool, one run at a time.

On these packages gomagi ran 4 to 8 times as fast as gremlins and 5 to 32 times as fast as go-mutesting.

[github.com/nao1215/imaging](https://github.com/nao1215/imaging/tree/ef8bef5f1a49010be465d109964dbef5de37fc68) at ef8bef5

| Tool | Wall time | Mutants | Per mutant | Killed | Lived | Timed out | Not covered | Score | Left running |
|---|---:|---:|---:|---:|---:|---:|---:|---:|---:|
| gomagi v0.1.6 | 51.4s | 1493 | 34 ms | 1354 | 130 | 9 | 0 | 91.2% | 0 |
| gomagi v0.1.6 `--covering-only` | 38.3s | 1493 | 26 ms | 1357 | 130 | 6 | 0 | 91.3% | 0 |
| gremlins 0.6.0 | 5m36s | 1680 | 200 ms | 1526 | 132 | 12 | 10 | 92.0% | 0 |
| gremlins 0.6.0 with --timeout-coefficient 10 | 3m40s | 1680 | 131 ms | 35 | 0 | 1635 | 10 | 100.0% | 0 |
| go-mutesting 2.10.46 | 15m53s | 4844 | 197 ms | 4169 | 631 | 0 | 0 | 86.9% | 0 |
| go-mutesting 2.10.46 with --per-test | 4m20s | 4844 | 54 ms | 4168 | 624 | 0 | 8 | 87.0% | 0 |

[github.com/nao1215/jose/internal/cmd](https://github.com/nao1215/jose/tree/3cc5388acfa992235102c282af1498c00fd9a22d/internal/cmd) at 3cc5388

| Tool | Wall time | Mutants | Per mutant | Killed | Lived | Timed out | Not covered | Score | Left running |
|---|---:|---:|---:|---:|---:|---:|---:|---:|---:|
| gomagi v0.1.6 | 17.3s | 301 | 57 ms | 276 | 23 | 0 | 2 | 92.3% | 0 |
| gomagi v0.1.6 `--covering-only` | 7.5s | 301 | 25 ms | 276 | 23 | 0 | 2 | 92.3% | 0 |
| gremlins 0.6.0 | 1m32s | 361 | 254 ms | 306 | 22 | 0 | 33 | 93.3% | 0 |
| gremlins 0.6.0 with --timeout-coefficient 10 | 1m27s | 361 | 241 ms | 278 | 11 | 39 | 33 | 96.2% | 0 |
| go-mutesting 2.10.46 | 9m16s | 1248 | 445 ms | 948 | 290 | 0 | 0 | 76.6% | 0 |
| go-mutesting 2.10.46 with --per-test | 6m30s | 1248 | 313 ms | 947 | 177 | 0 | 114 | 84.3% | 0 |

[github.com/nao1215/sqly/shell](https://github.com/nao1215/sqly/tree/ff4b9622dd4e9c84f0e2c0df37ac35cbff916981/shell) at ff4b962

| Tool | Wall time | Mutants | Per mutant | Killed | Lived | Timed out | Not covered | Score | Left running |
|---|---:|---:|---:|---:|---:|---:|---:|---:|---:|
| gomagi v0.1.6 | 1m46s | 1245 | 85 ms | 1024 | 187 | 9 | 25 | 84.6% | 0 |
| gomagi v0.1.6 `--covering-only` | 28.0s | 1245 | 22 ms | 1022 | 188 | 10 | 25 | 84.5% | 0 |
| gremlins 0.6.0 | 14m01s | 1543 | 545 ms | 1200 | 159 | 9 | 175 | 88.3% | 0 |
| gremlins 0.6.0 with --timeout-coefficient 10 | 14m37s | 1543 | 568 ms | 1203 | 158 | 7 | 175 | 88.4% | 0 |
| go-mutesting 2.10.46 | 51m32s | 3847 | 804 ms | 2693 | 1127 | 0 | 0 | 70.5% | 0 |
| go-mutesting 2.10.46 with --per-test | 16m53s | 3847 | 263 ms | 2688 | 808 | 0 | 328 | 76.9% | 0 |

