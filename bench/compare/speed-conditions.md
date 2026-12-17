Conditions of the speed comparison:

- Kinds: the kinds of mutant a tool makes in full, as Kinds of mutant counts them; gomu also makes 4 kinds and go-mutesting 7 kinds only in some places. gomu's mutants leave out those the compiler rejects, as the other tools do.
- Machine: AMD Ryzen AI MAX+ 395 with 64 GB of memory, Ubuntu 26.04.1 LTS, Linux 7.0, go1.26.11.
- Every run: pinned to CPUs 0-7 with taskset, four workers, one run at a time once the load average fell below 1.5, at most 60 minutes, 8 GiB of virtual memory per process and 15 GiB per run.
- gomagi with 11 kinds: d16e994, the code of v0.8.0 (cobra with 56bfa6b, which differs only in progress notes). gomagi with all 34 kinds (`--include-mutators all`): fb6293b, and 61a3cb5 for gin.
- gomu: 15c32f9 of its main branch, every kind, --incremental=false on the first run. gremlins: 0.9.2 with all 11 kinds and --cache-dir for the second run. go-mutesting: 2.10.48 with its defaults, and --timeout-coefficient 10 where the suite outlasts its ten-second limit.
- Modules: the commits named in bench/compare/gomu.sh. gin ran with `COMPARE_TMP=/tmp/gb`, as its TestUnixSocket needs a short temporary directory.
