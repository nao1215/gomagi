# Changelog

All notable changes to this project are documented in this file. The format is based on [Keep a Changelog](https://keepachangelog.com/en/1.1.0/), and this project adheres to [Semantic Versioning](https://semver.org/spec/v2.0.0.html).

## [Unreleased]

## [0.11.1] - 2026-12-27

### Fixed

- A test that keeps state in a package variable could kill a mutant that lives under `go test`. A test binary kept running runs such a test once for each mutant, so a test that appends to a variable of its file, or counts its runs there, met what its earlier runs left. A mutant that only shows with a count above zero then failed the test, and gomagi reported it KILLED. A test that leaves a package variable changed now starts a process for every run. A test that saves the value and puts it back, as `old := timeout`, `timeout = time.Second` and `defer func() { timeout = old }()` do, still runs in the kept binary. On spf13/pflag 20 of 197 tests leave a variable changed, and the run took 3.3 s before and after with the same 400 outcomes.
- A process that a test starts with an environment of its own, as with `cmd.Env = []string{"HELPER=1"}`, runs the mutant. It inherited none of the variables that name the mutant, so it ran the original code and the mutant lived. The test process now writes those variables to a file in the user cache directory, and a process started without them reads the file of its parent. Its environment stays as the test made it. A line that only such a process runs still counts as NOT COVERED, because the coverage data is not written there either.
- A mutant compiled on its own, as the one of `counts[k]++` on a map element, runs with the tests of the other packages that reach it. It used to run only with the tests of its own package, and stayed LIVED or NOT COVERED when a test of an importer would have killed it. Each such survivor costs one build of the importer's tests. A mutant in a constant expression or in the initializer of a package variable still runs only with its own package's tests, because coverage does not tell which other tests reach it.
- On Windows, a test process killed for its time limit just as it started could stop the whole run with `put the test process in a job object: Access is denied`. For a moment such a process refuses a job and still reports no exit code. gomagi now waits up to two seconds for it to end before it takes that for an error.
- `--diff` selects a mutant when the change is on a later line of its expression or statement. The mutant of a call that goes over several lines sits on the first line, and so does the one of `a +` with its other operand on the next line, so a change below that line used to leave it out. A changed statement also selects the `remove-blocks` mutant of the block it sits in directly. A line inside a nested block or a function literal selects only the mutants there.

## [0.11.0] - 2026-12-27

### Changed

- `replace-comparisons` knows two more values that a number cannot pass.
  - The remainder of a number that is never below zero is never below zero, and neither is its quotient by a constant above zero or its shift to the right. `len(s)%3 != 0` no longer gets `>`, nor `len(s)/2 == 0` `<=`.
  - A number is never below the least value of its type or above the greatest, so `v == math.MinInt64` no longer gets `<=` and `b == 255` for a `uint8` no longer gets `>=`. This holds for the integer types of a fixed size, since `int` and `uint` have other ends where they have 32 bits.
- `zero-returns` leaves out a `return` without values where no statement of the function writes the named results, as the guard `if s == "" { return }` at the top of `func f(s string) (n int, ok bool)`. The results still hold their zero values there, so the mutant was the same program.
- `remove-loopctrl` no longer removes the `break` of a search loop that only sets flags, as `for _, v := range values { if v == want { found = true; break } }`. gomagi already left out the `continue` in its place for the same reason.
- `remove-blocks` empties a `case` that returns when its `switch` ends the body of a loop. gomagi used to take such a `switch` for the statement that ends the function and made no mutant, though the code after the loop ends it.
- `zero-fields` reports the place where the key of the field starts, so `N: 7` to `N: 0` covers `N: 7` in the JSON and HTML reports. The place used to be the value alone, and the replacement written over it read `N: N: 0`.
- `replace-comparisons` knows that the index of `for i := range xs` is never above `len(xs)-1`, so `i != len(xs)-1` no longer becomes `<`, nor `i == len(xs)-1` `>=`. This is how a loop tells its last element. The slice or string must be one that nothing replaces.
- `replace-bitwise` no longer turns `|` into `^`, or `^` into `|`, where no bit can be set on both sides, as in `uint16(b[0])<<8 | uint16(b[1])`. Both set the same bits there. gomagi works out the bits a side may have from constants, unsigned types, conversions, shifts by a constant and masks.
- gomagi no longer moves the boundary of a comparison whose two sides are known to differ. Under `if a.Key != b.Key`, `return a.Key < b.Key` is the same program with `<=`, and so is the comparison right after `if a.Key == b.Key { return a.ID < b.ID }`. This is the usual shape of a sort by several keys, and the mutant could not be killed.
- `replace-comparisons` treats -1 as the least result of a search. `strings.Index` and the other functions of `strings`, `bytes` and `slices` whose names start with `Index` or `LastIndex` return -1 or an index, so against -1 `!=` is `>` and `==` is `<=`. The same holds for a variable declared with such a result that nothing sets again.
- `remove-self-assignments`, `invert-assignments` and `replace-bitwise` leave out the first `+=` to a variable that still holds its zero value. Right after `var s string`, `s += x` is `s = x`, and after `n := 0` so are `n += x`, `n |= x` and `n ^= x`.
- gomagi no longer turns the `break` of a search loop into `continue` when the loop only sets flags, as `for _, v := range values { if v == want { found = true; break } }`. Every later match would write the same constants again, so the mutant always lived. The body of the range must be that one `if`, and its condition must only read variables, constants and fields that need no pointer. On gorilla/mux and one other of 18 modules that removes one survivor each.
- gomagi no longer moves the boundary of a comparison when both branches give the same result where the two sides are equal, the only place `<` and `<=` differ. That holds for a clamp such as `if n > max { n = max }`, and for `if a < b { return a }` with `return b` after it or as its `else`. It also holds for a cut to a length, `if len(s) > n { s = s[:n] }`, which at that length gives the string or slice it had. The sides are variables, constants or the `len` or `cap` of a variable, of an integer or string type. A float keeps the mutant, as `0` and `-0` are equal and differ, and so does a write to a variable of the package, or to one a function literal uses or whose address is taken, which the race detector can see. Across 18 modules that removes 18 of 10,937 mutants of the default kinds, none of which a test could kill.
- A test process or build of an earlier package that asks for part of a worker takes the free parts at once when the first one waiting needs more than are free. It used to wait for the next process to end, with those parts idle.
- On Linux, a test binary that stays up to serve its runs is no longer measured against every process of the machine before each run. gomagi reads the scheduler times of that one process, and goes through `/proc` only for a run that hits its time limit. On a machine with 640 processes that took 6 ms a run, longer than a fast test. A package of 200 fast tests and 1,199 mutants went from 7.8 s to 3.6 s with the same results.
- `--shard K/N` counts the mutants of each package by themselves, from a start that the import path of the package gives. A mutant added to one package used to move the mutants of every later package to other shards, so a job that keeps its own `--cache` ran those packages again. The sizes of the shards can now differ by up to one mutant for each package, and a mutant may be in another shard than before.
- gomagi no longer makes three kinds of mutant that are the same program as the original, which no test can kill. Across ten modules that removes 726 of 98,615 mutants with every kind on, and 4 with the default kinds.
  - Against zero, `==` to `<=` and `!=` to `>` (and back) for a `len`, a `cap` or an unsigned value, which is never below zero. `len(s) > 0` no longer gets `len(s) != 0` from `replace-comparisons`.
  - `x + 0` to `x - 0` and `x * 1` to `x / 1` (and back), with the bitwise operators and shifts that give `x` for a zero.
  - `zero-returns` on `return zero, false` after `var zero T`, when nothing writes `zero`.
- `replace-comparisons` no longer turns `s == ""` into `s <= ""` or `s != ""` into `s > ""` (and back) for a string `s`. No string sorts before the empty one, so those mutants were the same program. On mapstructure, pflag and go-runewidth that removes 45 mutants, none of which was ever killed.
- `replace-comparisons` no longer makes two mutants of one comparison that are the same program. Against zero for a `len`, a `cap` or an unsigned value, and against `""` for a string, `!=` and `>` are one comparison and so are `==` and `<=`. `len(s) == 0` now gets `!=`, `<` and `>=`, and no longer `>` as well.
- `replace-comparisons` now treats the index of a `range` over a slice, an array, a string or an integer as it treats a `len`, and the counter of `for i := 0; i < n; i++` too. So is an `int` or `int64` that starts at zero or a constant above it and that only `i++` and `i = 0` set, as the count a loop over a map keeps. None is ever below zero, so `i > 0` no longer gets `i != 0`, which was the same program. A variable that another statement sets, or that a closure holds, keeps every mutant.
- A number under a constant mask, as `x&4`, lies between zero and the mask, so gomagi no longer makes `>=` for `x&4 == 4`, `<` for `x&4 != 4` or `>` for `x&4 != 0`, nor the same changes the other way.
- `replace-comparisons` no longer turns the `<` of `for i := 0; i < len(s); i++` into `!=`. A counter that starts at zero and grows by one reaches the length before it passes it, so both loops end at the same step and no test can tell them apart. A constant bound not below the start counts as well. The loop keeps the mutant when it sets the counter itself, or replaces the string or slice it measures.
- `change-numbers` no longer makes the float `1.0` zero twice. `1.0 - 1` and `0.0` were two mutants with one value.
- `change-numbers`, `change-strings` and `invert-negatives` no longer make a `case` equal to another `case` of its `switch`, or a key equal to another key of its composite literal. Neither compiles, and each such mutant cost a build of its own before it was reported NOT VIABLE. semver v4 has 20 of them and go-humanize 76.
- gomagi no longer swaps `break` and `continue` inside a `switch` or `select` statement that ends a loop body. A `break` there leaves the statement and the next iteration starts, as after a `continue`, so the mutant was the same program and always lived. On gjson that removes 7 of the 18 survivors of this kind.
- `change-numbers` on the count of a shift, as the `16` of `uint32(b[0])<<16`, now runs in the shared build. Each such mutant had a build of its own. On rs/xid that is 124 of 897 mutants, and the run takes about half as long.
- `change-numbers` no longer moves a constant index past its array, as `id[11]` to `id[11 + 1]` for a `[12]byte`, nor a bound of a slice past the array or past the other bound. The same holds through a pointer to an array and for a constant string. None of these compiles, and each took a build of its own to be reported NOT VIABLE. That is 13 mutants on tidwall/pretty and 5 on rs/xid.
- An operator beside a constant integer zero no longer becomes `/` or `%`, as `i += 0` to `i /= 0` and `i * 0` to `i / 0`. The compiler rejects a division by a constant zero, and the mutants were reported NOT VIABLE.
- Four places where the shared build cannot hold a mutant now go to the one-at-a-time build from the start. They are a constant expression that is the index of an array or slice literal, as `[]string{slot + 2: "x"}`, one converted to a type parameter, as `T(1 + 2)`, an element of a map named by a type parameter, as `m["x"]++`, and a comparison that is a defined boolean type. The results were right before, but the shared build was made again for each line that did not compile.
- Without `--memory-limit`, the limit of a test process on Linux follows the memory of the machine or the container. It is that memory split among the workers when that is less than 4096 MiB, and never below 512 MiB. Other systems keep 4096 MiB. A mutant compiled on its own can allocate without end until it reaches the limit, and in a container with 3 GiB the kernel killed a process of the run before the mutant reached 4096 MiB.

### Fixed

- `--cache` no longer reuses a result after an environment variable or a file that a test read has changed, when the test ran in a test binary that stays up to serve its runs. The testing package writes out the log of what the tests read only for the first run of a process, so gomagi saw nothing of what the later runs read. With `STRICT=1` a mutant was killed, and with `STRICT=0` the next run still took KILLED from the cache. Each served run now pushes its log out, and a run whose log stays empty runs again next time.
- A run holds the binaries and coverage profiles of the packages under way and not of every package so far. They used to stay in the temporary directory until the whole run ended, so a module with many packages could fill it.
- An interrupted build no longer leaves the `go-build` directory of the go command in the temporary directory. The go command builds beside the binary in gomagi's work directory now, which gomagi removes. A `GOTMPDIR` you set is kept.
- With the temporary directory inside a package, as `TMPDIR=$PWD/testdata/tmp` has it, gomagi no longer takes its own work files for files the tests wrote. It reported them as removed and moved its mutated sources into the cache directory.
- `--matrix` names every test that a panicking mutant fails. The panic ends the process in the first test that reaches the mutant, so the other tests never ran and that test alone got the kill, as a unique one.
- A file that tests of an importing package changed is put back, and stays as the tests left it when its copy is gone. The copies of one package's files shared a directory name with the work of another package's measurement, which is removed when it is done. The file was then removed and could not be put back. This came in after 0.10.1 and was in no release.
- A comment that starts with `//line ` and names no line number, as `//line numbers start at one`, no longer keeps every mutant of its file away. The compiler takes it for a comment too.
- A command that a test builds from named files, as `go run main.go` does, counts as reaching its code. The coverage it writes names each file by its path, which gomagi left out, so the mutants were NOT COVERED.
- `--cache-mutants` keeps and takes no result for a mutant at a line only the suite reaches. What each test ran alone does not include the code the suite ran on the way there, so a change in that code went unseen.
- `ZERO_RETURNS` leaves a return whose type is a generic alias with a type argument that a local variable hides, as `List[item]` inside `for _, item := range xs`. The mutant did not compile.
- `IGNORE_RECOVERS` leaves `defer recover()` alone. The shared build called `recover` when the defer statement ran, and no longer when the function returned.
- `REMOVE_BLOCKS` leaves a case that ends in a labeled `fallthrough`, as it leaves one that ends in a plain `fallthrough`. The mutant did not compile.
- What a command ran counts for the test that started it when a subtest of that test skips. The run that measures the command was thrown away, so the mutants were NOT COVERED.
- A build that fails because the disk is full, or over its quota, ends the package with that error. A mutant whose own build failed that way was reported as NOT VIABLE, left the score, and with `--cache` stayed so in later runs.
- A run in a test binary that ended between two runs no longer waits for a process that binary left running. It waited until that process ended, past its own time limit.
- A package that declares its own `any`, as code older than Go 1.18 does with a function of that name, builds with the mutants in it. The code gomagi adds used `any` as a type, so the shared build failed and no mutant ran.
- Four kinds of mutant are built one at a time, since they behaved differently in the shared build.
  - Arithmetic in the constant size of a `make`, as in `make([]byte, block*2)`. With a helper there the compiler no longer knew the size and put the array on the heap, so a test that counts allocations killed a mutant it does not kill.
  - Constant arithmetic that becomes a type parameter, as `return 3 * 2` in a function that returns `T`. Where `T` is a float type the helper divided two floats and gave 1.5 for `3 / 2`, which is 1.
  - `remove-select-cases` on the `default` of a select. The shared build went back to the select again and again, and two goroutines that each wait in such a select never met, so the mutant was TIMED OUT where it lives.
  - A comparison that takes a boolean type of its own from a struct field or an argument, as `Result{OK: n < 1}`. The helper returned a `bool`, the build failed, and every mutant of the function was rebuilt.
- `--cache` alone no longer reads back a result that a run with `--cache-mutants` stored. Such a result can hold outcomes kept by what each mutant depends on, which is an approximation, and `--cache` alone is the way to check it. The two now keep their results apart.
- `--cache` runs a package again after an edit to a package in the module's `vendor` directory, or to the `go.mod` of a module that a `replace` directive points at a local directory. Neither changed `go.mod`, `go.sum` or `vendor/modules.txt`, so the stored result came back.
- `--cache-mutants` runs a mutant again in three more cases.
  - A test it rests on calls a function literal on the spot, as in `func(x int) int { ... }(1)`, and the argument changed. Coverage counts what follows the literal's closing brace in no block.
  - The test that killed it failed and then passed without a mutant in this run. A kill by such a test counts only when it repeats, and the stored one may not have.
  - It is in one of two `init` functions of the same text in one file. The two shared an entry, so the outcome of one was reported for both.
- `--diff` reads the changed lines of a Go file that a git attribute such as `-diff` marks as binary. Git printed no lines for it, so its mutants were left out and a gate on the changed lines passed with nothing to judge.
- A cache restored into a checkout at another path is read back in a workspace too. The key named `go.work` and the `go.mod` of each workspace module by absolute path.
- With `--matrix`, a mutant that one test kills is no longer reported as timed out when a later test then waits until the time limit ends the process. The test that failed runs alone and kills the mutant, as it does without `--matrix`.
- The run count of a mutant adds the runs in a process that the tests start to those in the test itself. gomagi took the count of the test alone, so code that ran once there and more than a million times in the process was stopped as an endless loop, and the mutant was reported as killed.
- A separate build of `remove-select-cases` keeps the statements of the `default` it removes under a case that is never chosen. It used to blank them, so a package, a variable or a label that only they use made the build fail. The mutant was then not viable in a separate build and lived or died in the shared one.
- gomagi no longer makes `x / 0` from `x * 0` where `x` has a type parameter of integers. The compiler rejects it, and the shared build reported a kill for the division by zero at run time.
- A mutant inside the array of `for range [1]int{*p + 1}` is built alone. Go does not evaluate such an array, and the helper of the shared build made it do so, which could kill a mutant that changes nothing.
- A command that a test builds with the go command and that ran the line of a mutant more than a million times could kill that mutant by nothing but the count. gomagi measured the command with the go command's default coverage, which only says that a line ran, took that for one run, and the guard of endless loops then stopped the command. The command is now measured by its runs, as the tests are.
- The HTML report of a run that failed now says so, as the Markdown report does. It holds only the packages that finished, and their totals alone read as a run that passed, as a score of 100% beside a package whose tests fail without a mutant.
- The Markdown report no longer prints a score that meets `--min-score` as a number below it. A score of 83.333% against `--min-score 83.33` read `meets --min-score 83.33 (score 83.3%)`. It now prints as many digits as it takes, here 83.33%.
- A mutant that only a command reaches was NOT COVERED when `--diff`, `--exclude` or `--shard` left the package of that command without a mutant in the run. Its tests build the command with `go run` or `go build`, and the measurement that stands in for the package's own run did not look into it. It now does, where the package, its tests or a package of the run they link imports `os/exec`.
- With `--matrix`, a mutant that one test fails by and a later test then loops on without end was TIMED OUT. The run does not stop at the first failure, so the guard ended it, and that took the place of the failure. Where the guard of endless loops ended the run, the tests that failed before it now run alone, and the mutant is KILLED by each that fails again and passes without the mutant.
- A gomagi built with an older Go than the go command now says so and how to reinstall it. It used to fail with `internal error in importing "math/rand/v2" ... please report an issue` on any package whose imports the newer Go compiles with a newer language feature, as after an upgrade to Go 1.27 with a gomagi installed by Go 1.26.
- `--verify` no longer prints `no mutant finished in the last ...` every minute while it builds mutants one at a time. Each mutant it checks now counts as one that finished. A check of 8,000 mutants ran for over an hour under that note and looked stalled.
- `zero-returns` no longer skips `return out` after `var out T; copy(out[:], src)` in a generic function. A slice of a type parameter that may be an array writes through to the variable, which gomagi took for one still holding its zero value.
- An uncovered mutant that turns `-128` into `+128` where an `int8` is wanted is reported `NOT VIABLE`. It was reported `NOT COVERED`, because the type check that finds such mutants did not see it.
- `GOFLAGS=-test.short` now reaches the tests as `GOFLAGS=-short` does. The go command takes both names, and gomagi, which runs the test binaries itself, passed on only the second, so a test that checks `testing.Short()` ran its long form under gomagi. A flag quoted whole, as `'-short=false'`, is read as the go command reads it.
- A survivor is now killed by a test of another package that ends its test binary without naming itself, as a panic in a goroutine the test started or an `os.Exit` does. Such a run prints no `--- FAIL` line, and gomagi counted only failures that name a test, so the mutant stayed `LIVED`. Each test of the run now runs alone with the mutant, and the ones that end the process or fail twice kill it when they pass together without it. When none does alone and the crash of them all repeats, they kill it together.
- A mutant inside a constant expression is no longer killed by a value the source never has. In `((50 - 10) * 5) / 5` as a `uint8`, `+` gives 60, which the compiler computes exactly, and the shared build multiplied its 60 by 5 at run time, in `uint8`, where 300 wraps. gomagi checked the value of the mutated operation alone. It now follows that value through the expressions around it and builds the mutant on its own when one of them leaves the type. A minus sign that goes, as in `((10 + -5) * 10) / 10`, is followed the same way. So is an operand written as a float, as in `((5 - 1) / 4.0) * 4`, which divides exactly in the source and as an integer in the shared build, where a mutant stayed `LIVED` that the source mutant fails. A mutant sent to its own build this way is still reported `NOT VIABLE` when it does not compile.
- A run no longer waits for a process a test left behind in a session of its own. When a test in a resident worker ran out of time, or the run was interrupted, gomagi killed the worker's group and then waited for its output to close, which such a process holds open. A Ctrl-C could then take as long as that process lived. A process that also dropped its environment is not found, and the wait for the output now ends after a second without it.
- With `--cache-mutants`, a run of one shard or with `--diff` now keeps the stored outcomes of the mutants it leaves out. It stored only its own, so after a quick `--diff` run the next run of the whole package ran every other mutant again. It keeps them only while the imports, constants, types and variables of the package stand as they were stored.
- `--cache` now reads results back when the cache is inside the package it tests, as `XDG_CACHE_HOME` set to a directory of the checkout puts it on CI. The key of a package holds every file in its directory, and that took in the results of earlier runs and the go command's build cache, so each run changed the key of the next and stored one more result. Both directories are now left out, and a result stored there while the tests of that package run is no longer removed as something they wrote.
- In a workspace, `--cache` and `--cache-mutants` now run a package again when the `go.mod` or `go.sum` of another module of the workspace changes. The versions a workspace builds with come from every module it uses, and the key held the files of the tested module alone, so a requirement raised in a neighbor could leave an old result in place.
- gomagi now runs under the flags that `go env -w GOFLAGS=...` stored. It read the `GOFLAGS` variable alone, so with `-race` stored and no variable set it asked for `-covermode=count`, which the go command refuses, and no package was tested. The `go` commands a test starts also lost the stored flags, as `-tags`, because gomagi sets `GOFLAGS` for them.
- A test that runs a command built from another package of the module, as `go run .` in the tests of `cmd`, covers what the command ran of the packages it imports too. Their mutants were NOT COVERED though the test fails with them.
- `--whole-suite` measures the tests that build a command as the default run does. It left NOT COVERED the code only the command runs.
- Two functions at the same offsets of two files of a package no longer share a loop count. The second took the count of the first, zero when no test ran it, and a mutant after a loop of more than ten million iterations was TIMED OUT.
- An ordered comparison with a slice of bytes converted to a string, as `string(b) < key`, is built one mutant at a time. The compiler compares it without making the string, but made it to pass it to a helper, so a test that counts allocations killed mutants it lets live.
- An element of a slice named by a type parameter, as `s[0]` of `S ~[]int`, counts as memory a call can write. A mutant beside a call that changes the element got another outcome in the shared build than built alone.
- The Markdown report shows a score or a coverage below its threshold with enough digits to tell the two apart. Two of three mutants killed under `--min-score 66.7` read "below --min-score 66.7 (score 66.7%)", and now reads "score 66.67%".
- Code that only a command the tests build runs is no longer NOT COVERED. A test that starts the command with `go build` or `go run` is measured once more with `-cover` in `GOFLAGS`, so the command writes what it ran and its mutants run that test. In a package whose tests build the command, 21 of 32 NOT COVERED mutants became 12 KILLED and 9 LIVED. The run took 30 s where it took 13 s, because those mutants now run.
- `--cache` no longer misses on every run when `--output` writes the report into a package directory. The report was part of what the package's result depends on, so each run changed the key of the next. A package with one mutant took 0.5 s on each run and now takes 0.08 s from the second.
- `--cache-mutants` sees a change to a test whose name the package and its external test package both use. Only the test in the file read last was hashed, so a mutant could keep the outcome it had before the other test changed.
- A test that both fails beside a copy of itself and starts the command it tests, as one that builds the binary and serves on a fixed port does, now runs for every survivor of its package. No run held it, so a mutant only it kills was reported LIVED.
- A survivor is now KILLED when two tests of a package that imports it fail only together, as when one stores what the other reads. The failed test passed when it ran again alone, so gomagi took the failure for a flaky one.
- With `--matrix`, the tests of an importing package no longer stop at the first failure. The report named one test as the only one to kill a mutant that a second test of that package kills too.
- A mutant that makes a test panic is no longer TIMED OUT when the test had started a process that keeps the output open. In a package whose tests share one process, the run waited for the time limit of the test.
- A test that prints the lines Go prints for a test past its time limit, as the tests of a tool that reads test output do, no longer makes gomagi stop with `the tests do not finish before any mutation`.
- `--diff` now finds the changed lines when the working directory is a symbolic link to a directory below the top of the repository. Until now it found none and reported no mutants.
- A mutant that makes a test call `os.Exit(0)` is now KILLED, as `go test` fails such a test. gomagi started the test binary without `-test.paniconexit0`, took the early exit for a pass and reported LIVED.
- With `-short` in `GOFLAGS`, the tests now run short, as under `go test`. A test that skips itself under `-short` ran anyway and killed mutants the user's suite does not kill.
- `invert-loopctrl` now turns a `continue` into a `break` inside a `switch` or `select` of a `for {}` that ends its function. The `break` leaves the `switch`, so the mutant compiles, and gomagi had left it out as one that does not.
- An operator beside an expression with `iota`, as the `*` of `6 * (2 - iota)`, keeps its mutants. gomagi read the value the expression has for the last constant that repeats it, took a `1` or a `0` there for one that changes nothing, and left out mutants that change the other constants.
- A score just under its threshold no longer reads `mutation score 91.67% is below --min-score 91.67%`. The message shows as many digits as it takes to tell the two apart, here `91.667%` and `91.670%`. `--min-coverage` does the same.
- The Markdown report of a run that failed no longer says it meets `--min-score`. When the tests of one package fail before any mutation, the packages that finished could meet the threshold alone, and the report passed it while the command exited 1. It now opens with a sentence that the run failed.
- A comment that starts with `//line` after indentation no longer keeps every mutant of its file away. Go reads `//line` as a directive only at the start of a line.
- The Markdown report counts both mutants of a list item that reports two when it says how many lived mutants are folded or not shown.
- `--diff` no longer takes the lines around a change for changed lines when `GIT_DIFF_OPTS` asks git for context, and reads the lines of the file when a `textconv` filter shows git diff another text.
- `--cache-mutants` no longer keeps an outcome after four edits it did not see. Coverage counts a `case` from after its colon and a function from its brace, so an edit to the labels of a `case` or to the parameters of a function the tests ran changed no block. The comment that says what an example must print did not count as part of the example. Two `//go:embed` directives swapped inside one `var` group left the group as it was. A constant, a type or a test helper that left one file and came changed in another passed for a new declaration. An import of another path under the same name, as `math/rand/v2` for `math/rand`, passed for a new import.
- `--cache` and `--cache-mutants` run a package again when `CGO_CPPFLAGS`, `CGO_CXXFLAGS`, `CGO_FFLAGS` or `CXX` changed, as they did for `CGO_CFLAGS`.
- A mutant that one covering test kills and another hangs on is less often KILLED in one run and TIMED OUT in the next. Tests that reported the same time ran in the order of the times their processes took, which differ by a few milliseconds from run to run. They now keep the order the test binary lists them in unless a tenth of a second parts the times of their processes. On go-humanize with every kind on, 4 or 5 mutants changed between two runs, and none did in four runs after the change.
- `remove-select-cases` now reports NOT VIABLE when removing the `default` of a `select` leaves a variable or a label unused, which the compiler rejects. The mutant was reported LIVED, and `--verify` failed on it.
- gomagi now removes the temporary directory of a test that left a directory without permissions in it. A test that closes a directory with `os.Chmod(dir, 0)` and opens it again when it ends leaves it closed when a mutant stops the test first. A `gomagi-tests-` directory then stayed in the temporary directory after the run.
- A test that fails beside a copy of itself, as one that serves on a fixed port does, now runs alone as well when it runs for the mutants of a package it imports. Those tests run last, one run at a time, and the other tests of a run still share the machine. A package whose other tests need what a colliding test does keeps its runs whole. Two such runs at once used to fail each other, and a mutant was KILLED by a test that had nothing to do with it. On chi that changed the outcome of three mutants from one run to the next.
- In a package that has colliding tests and confirms each survivor with the whole suite, the suite now runs once for a survivor. It ran twice, first without the colliding tests and then whole, and the second run holds every test of the first. A copy of gin set up this way took 9m35s, down from 10m44s, with the same mutants killed.
- A mutant that the whole suite decides is now reported when that run ends. It was reported only after the last mutant of its package, so a package whose survivors all run the suite, as gin does, printed nothing for minutes and then `no mutant finished in the last 6m29s`.
- The warning about a slow test wrote a test of under half a second as `takes 0s`. It now gives milliseconds, as in `takes 310ms and may run for 2327 mutants, about 12m`.
- A data race is gone between the memory watch of a shared test process and the report of the run it stopped.
- Outside Linux, `--memory-limit` now also stops a mutant that gomagi compiled on its own, as `--verify` does and as a mutant in a constant expression needs. Such a binary did not watch its memory, so a mutant that appends as it loops grew until the time limit, and once more for four times as long.
- A mutant in a function that writes a package variable, or that calls one of its package that does, is no longer KILLED on what earlier runs left in a shared test process. A mutant that empties a `Reset` function used to fail there on the total of the last run, while under `go test` the variable starts at zero and the test passes. Those mutants now run in a process of their own. They are 1 to 3% of the mutants of gin, gjson and chi.
- In a package whose `TestMain` drops the result of `m.Run()` and then calls `os.Exit`, as with `os.Exit(0)`, mutants are no longer KILLED by tests whose failure `go test` does not report. They live, as they do compiled on their own, and `--verify` no longer reports a mismatch there.
- `--output` with a path in a directory that does not exist, or with the path of a directory, is refused before the run starts. The run used to finish first and then fail to write the report.
- A shift by a constant written as a float or a complex number, as in `x << 2.0`, no longer makes the rewritten package fail to compile. Until now gomagi recovered by compiling every mutant on that line one at a time, which was slow.
- A mutant in the send or the receive of a `select` case, such as the `+` of `case ch <- v + 1:`, is no longer NOT COVERED when tests run the `select`. Go's coverage counts the body of a case and not the case itself, so gomagi found no test for it.
- A mutant no longer gets one outcome in the shared test binary and another compiled on its own when an expression reads a variable before a call that changes it, as in `c.n*2 + c.Next()`. The compiler calls `Next` first. The shared binary read `c.n` first, so a test could kill the mutant on a value the mutated program never computes. gomagi now compiles such a site one mutant at a time. In ten modules it checked, no site of the default kinds is of this form.
- `x = y` in place of `x += y` is now NOT VIABLE when nothing else reads `x`. The compiler rejects the unused variable, but the shared binary ran the mutant and gomagi reported it LIVED.
- `x / 0` in place of `x * 0` is now NOT VIABLE. The compiler rejects a division by a constant zero, but the shared binary ran it and gomagi counted the panic as a kill.
- With `--include-mutators replace-comparisons`, the survivors of a package run with the tests of the packages that import it again. When the tests of the package killed every mutant of an `==` but its `!=`, the code gomagi wrote for those tests did not compile. No survivor of the package ran with them, and gomagi reported each LIVED under a note about the failed build.
- A constant inside a larger constant expression, such as the `-` of `(200 - 100) / 2` returned as a `uint8`, is now compiled on its own when a mutant's value does not fit the type. The compiler computes `(200 + 100) / 2` exactly and gets 150. The shared binary added in `uint8`, got 22, and could report LIVED for a mutant the tests kill.
- `--verify` no longer reports a mismatch for `NIL_ERRORS` on `return err`. Compiled on its own, the mutant wrote `return nil`, which left `err` unused where nothing else reads it, and read a parameter named `nil` where there is one.
- A mutant inside a `len`, a `cap` or an `unsafe.Sizeof` that is a constant, as in `len([1]int{*p + 1})`, is compiled on its own. The program never computes such an argument. The shared binary did, so a nil `p` counted as a kill, and in an array length in a signature gomagi stopped with a panic of its own.
- `GOFLAGS` with `-cover`, `-covermode`, `-coverpkg` or `-coverprofile` no longer breaks a run. With `-cover` gomagi found no mutant and reported a score of 0%, and with `-coverpkg` it failed to load the packages. gomagi measures coverage itself and now leaves those flags out of the go commands it starts.
- `GOFLAGS=-race` no longer fails the coverage build with `-covermode must be "atomic"`.
- A mutant is no longer NOT VIABLE when the kernel kills the compiler or the linker of its build, as it does when a container runs out of memory. The run stops with an error that says so.
- The warning about a slow test no longer suggests `--diff` in a run that already uses it.
- A mutant that makes a loop written with a label and `goto` endless stops by the count of the loop's iterations, as one in a `for` statement does. It waited for the time limit before.
- A directory whose permissions a test changed gets them back when the run ends, as files already did.
- `--verify` no longer fails on a function with a parameter named `true` or `false`. The mutants compiled on their own wrote `if false { ... }` and read the parameter.
- `negate-conditions` no longer turns `!ready` into `!(!ready)` when `remove-not` already turns it into `ready`.
- `a + b` of a type parameter whose constraint allows strings, such as `~int | ~string`, no longer gets arithmetic mutants. None of them compiles, and gomagi built each on its own to report NOT VIABLE.
- `&&` and `||` between values of a boolean type of your own, such as `type Level bool`, switch in the shared test binary. So does code in a function with a parameter named `int` or `bool`. gomagi compiled their mutants one at a time, which was slow.

## [0.10.1] - 2026-12-21

### Fixed

- `--diff` skipped changed files in a directory whose name has a space. Git ends such a path with a tab, and gomagi read the tab as part of the name.
- `--diff` run from a subdirectory with `diff.relative=true` missed files outside that subdirectory. gomagi now turns the setting off for its own `git diff`.
- `--diff` mutated unchanged lines between two nearby edits when `diff.interHunkContext` was set, because git merged the edits into one hunk. gomagi now asks for no context between hunks.
- An added line such as `++ b/other.go` in a comment no longer moves the next change to `other.go`. Git shows the line as `+++ b/other.go`, which gomagi read as the header of a new file.
- `UNWRAP_ERRORS` no longer changes a string argument after the format, as in `fmt.Errorf(format, "%w")`. It finds the format from the signature of `Errorf`, not from the first string literal.
- A Markdown report cut short by the size limit before the fold no longer ends with a stray `</details>`.
- `--cache` no longer misses a package in a checkout whose path has a space. gomagi split the paths of local dependencies on spaces.
- `--cache` now notices a change to a file a package embeds from below another package's directory. The walk of the package skipped that directory, so a cached KILLED could stay after the change.
- `--cache-mutants` now notices constants of an `iota` group put in another order. Each constant was hashed by name alone.
- `--cache-mutants` with `--matrix` now lists a test that started killing a mutant. The cache kept the old list of killing tests while one of them was unchanged.
- A hint read from the cache in another checkout now points at that checkout's files, like the mutants it names.
- After a run, gomagi no longer deletes a Go file a test created when it could not move the file out. It keeps the directory.
- After a run, gomagi decides which directories belong to other packages from what they were before the tests ran. A test that added or removed a Go file could make it leave files behind or delete a neighboring package's files.
- After a run in a checkout whose path has `[`, gomagi no longer deletes what a test wrote into a subpackage. It read the path as a glob.
- After a test replaced a file with a directory, gomagi now moves the Go files out of the directory before it puts the file back, and the run no longer fails.
- Canceling a run during a build no longer reports the mutant as NOT VIABLE, and canceling it during a test no longer reports TIMED OUT. The run stops with the cancellation.
- `--output -- . --matrix` now writes to a file named `--` and still reads `--matrix` as a flag. gomagi took that `--` for the end of the flags.
- The kills-by-test table of `--matrix` now lists a test of another package by its package and name. It credited a same-named test of the package, or left the test out.
- A mutant in a package variable's initializer is now tried against the tests of packages that import it. Go's coverage has no block for an initializer, so gomagi skipped those tests and could report LIVED for a mutant they kill.
- In a package without test files, a mutant that does not compile is now NOT VIABLE. gomagi reported it NOT COVERED with the rest.
- The JSON report now ends the range of a removed call at its closing parenthesis. It added the length of the shown text, such as `b.Use(...)`, to the start, which pointed inside a call that spans lines.
- `ZERO_RETURNS` and `ZERO_FIELDS` now mutate a zero stored in an interface, as in `return 0` from a function that returns `any`. Replacing it with nil changes the program, but gomagi took it for the zero value already.
- A compiler error in a file whose name has a space no longer stops the run. gomagi could not read the file name from the error, so it did not rebuild the mutant on its own.
- The help for `--min-score` now says that a positive threshold fails a run whose mutants all timed out or did not compile. The exit code table also lists `--min-coverage`.

## [0.10.0] - 2026-12-19

### Added

- Before any mutant runs, gomagi warns of a test that may take most of the run. The warning estimates the time and tells you to speed the test up or pass `--diff`. It goes to stderr as soon as the tests are timed, to the GitHub Actions run as an annotation, and under the verdict of the Markdown report. On go-chi/chi it came a minute into a 54-minute run and named the test that took a third of it.

### Fixed

- `zero-fields` no longer makes a mutant that another kind already makes. `Short: ""` used to appear next to `CHANGE_STRINGS` turning the same `"..."` into `""`, so one program ran twice and took two lines of the report. The same goes for `true` made `false`, `1` made `0` and a float made `0`. In the last report of nao1215/jose, 38 of its 3209 mutants were such pairs.
- `negate-conditions` no longer turns `err == nil` into `!(err == nil)`, which is the `err != nil` that `CONDITIONALS_NEGATION` already makes. The same goes for `<`, `<=`, `>` and `>=`, except between floats, where NaN makes the two programs differ. With `--exclude-mutators conditionals-negation`, `negate-conditions` negates them again.
- On Windows, gomagi now asks the console to show colors before it writes them, and writes none when the console can't. Before, a console that had not been asked showed the progress marks and the LIVED lines with escape codes such as `←[32m`.

### Changed

- A survivor that the tests of one other package killed no longer runs with the tests of the packages that come after it in import path order. Those packages already ran in that order, and the first kill was the one reported, so every outcome stays the same; only the runs that could not change it are left out. The skipped runs go into the cache's list of runs to repeat, so a later run with `--cache` runs them if the earlier kill goes away. On mpyw/declscope this left out 29 of 431 such runs, and the whole run took 1553s instead of 1581s, the medians of two runs each.

## [0.9.0] - 2026-12-18

### Added

- Eight kinds of mutant that only `--include-mutators` turns on, which bring gomagi to 42. Like the others, each switches at run time in the shared test binary.
  - `negate-conditions` negates the condition of an `if`, a `for` or a case of a `switch` without a tag.
  - `true-returns` returns `true` in place of a returned `bool`.
  - `detach-contexts` passes `context.Background()` for a `context.Context` argument, so canceling the caller's context no longer reaches the call.
  - `remove-loopctrl` removes the `break` or `continue` of a loop.
  - `swap-min-max` swaps `min` and `max`, both the builtins of two arguments and `math.Min` and `math.Max`.
  - `swap-calls` calls another function of the standard library with the same signature, such as `strings.Contains` for `strings.HasPrefix` or `math.Ceil` for `math.Floor`.
  - `buffer-channels` gives `make(chan T)` a capacity of one, so a send no longer waits for a receiver.
  - `empty-returns` returns an empty slice or map where the function returned `nil` or a filled one.

### Fixed

- A type parameter whose constraint allows floating-point types, such as `~int | ~float64`, no longer gets the mutants that only an integer allows, `%` and the bitwise operators. Their rewrite did not compile, so `--include-mutators all` sent every mutant of the line to separate builds, as in samber/lo's math functions.


## [0.8.0] - 2026-12-18

### Added

- Three kinds of mutant, made only when `--include-mutators` names them. `remove-operands` turns `a && b` into `a` and into `b`, and the same for `||`. `force-conditions` makes the condition of an `if`, or of a case of a `switch` without a tag, `true` and `false`; the condition of a `for` only becomes `false`, since a loop whose condition is `true` would not end. `remove-not` turns `!x` into `x`. These kinds find a check that no test makes fail, such as the `!locked` of `owner && !locked` when no test locks the item, which no operator kind changes. They switch at run time in the shared test binary like the other kinds. The dropped operand and the forced condition still run, so what they call and declare stays the same. `--critical` makes the same four kinds as before.
- Two kinds of mutant that change a literal, made only when `--include-mutators` names them. `invert-booleans` makes `true` false and `false` true. `change-numbers` makes a number literal one more and one less, which finds a limit no test reaches, such as a length of at most 8 bytes that no test checks with 8 or 9. Neither changes a literal in a constant declaration or inside a constant expression. `change-numbers` leaves out a value the literal's type cannot hold, a `0` made `-1` and a divisor `1` made `0`, and type checks a changed case, key or index before it runs.
- A kind of mutant that changes a string literal, made only when `--include-mutators change-strings` names it. A string becomes `""`, and `""` becomes `"gomagi"`. It finds a value no test compares, such as the text of an error a caller matches. It leaves alone literals in constant declarations and constant expressions, import paths, struct tags and raw strings over several lines.
- Five kinds of mutant, made only when `--include-mutators` names them. `replace-arithmetic`, `replace-comparisons` and `replace-bitwise` replace an operator with every other one of its kind: `+` becomes `-`, `*`, `/` and, for integers, `%`; `<` becomes `<=`, `>`, `>=`, `==` and `!=`, also for `==` and `!=` between values that `<` compares; `&` becomes `|`, `^` and `&^`; and assignments such as `+=` and `&=` the same. `remove-statements` removes a `defer`, `go` or channel send statement. `nil-errors` makes a returned variable of type `error` `nil`. All five switch at run time in the shared test binary.
- Eight more kinds of mutant, made only when `--include-mutators` names them: the kinds that only go-mutesting, ooze or gomu made. `force-loops` makes the condition of a `for` `true`; a loop that then does not end stops as an endless loop. `run-now` makes `defer f()` and `go f()` call `f` at once, when the statement is on one line or calls a function literal with no arguments. `break-ranges` leaves a `range` loop before the body of its first iteration. `zero-fields` gives a keyed field of a struct or map literal its zero value. `nil-contexts` passes `nil` for a `context.Context` argument. `unwrap-errors` turns `%w` into `%v` in the format of a function named `Errorf`. `ignore-recovers` makes `recover()` panic again with what it recovered, so the panic goes on. `remove-select-cases` keeps a case of a `select` from being chosen and removes its `default`. `nil-errors` also passes `nil` to a `context.CancelCauseFunc`, and `change-numbers` also makes a float other than zero `0.0`. Each switches at run time in the shared test binary.
- `--include-mutators all` makes every kind that a run leaves out unless asked, including kinds added in later versions.
- `--output report.md` writes a Markdown report for a pull request comment: one sentence with how many mutants lived and whether the score meets `--min-score`, then a line for each lived mutant with its place, the change and the first test that ran it, those of `--critical` packages first and the rest past twenty folded. In GitHub Actions gomagi also writes it to the summary of the job, with each place linked to its line at the head of the pull request, and writes the counts to the step outputs `score`, `coverage`, `killed`, `lived`, `not-covered`, `timed-out` and `not-viable`. A summary or output that cannot be written fails nothing.

### Changed

- `--cache` reuses the outcome of a mutant whose test process crashed, as one that panics does. Such a process never writes the log of what its tests read, so the next run ran the mutant again, and with it the build and the coverage of its package. The crash comes from the mutant's own code, as the stop of a run past its time limit does, which the cache already reused. A process without a mutant that crashed, as tests that depend on the order they run in can when gomagi runs only some of them, no longer keeps the whole package out of the cache: the run of the whole suite logged what they read. A second run over google/uuid with every kind took 0.3s instead of 3.3s.
- `--cache` also reuses the runs of a package's survivors with the tests of other packages, while the results of both packages come from the cache. They used to run on every run, linking and running a test binary per package. A survivor whose run hit its time limit while the machine was busy runs again on the next run, and the others are read back. A second run over sirupsen/logrus with every kind took 0.3s instead of 1.2s.
- The type check that finds mutants the compiler would reject checks the function the mutant is in, leaving the other bodies out, and runs side by side. On spf13/pflag with every kind, the time before the first test runs fell from 0.95s to 0.44s, with the same mutants marked not viable on twelve modules.

### Fixed

- When the survivors of a package ran with the tests of a package that imports it, what those tests wrote into their own directory while gomagi measured them, before the survivors ran, stayed there. Their directory is now recorded before those tests first run, and what they wrote goes when they are done.
- On a busy machine, gomagi could try a slow covering test before a fast one and name the slow one as the killer. It ordered the tests by how long the process that ran each test alone took, and on such a machine a process can take longer to start than a test that sleeps for a second takes to run. It now orders them by the time each test reports.
- A package whose tests check that the compiler inlines a function, or that a call does not allocate, as the tests of cespare/xxhash do, stopped with `the tests fail before any mutation` although `go test` passed. The helpers that switch mutants at run time make a function larger, so the compiler no longer inlined it. gomagi now builds and measures such a package again: first with the mutants of the `--include-mutators` kinds compiled one at a time, then, if the tests still fail, with all of its mutants compiled one at a time, so the tests see the original code around each mutant. It notes which tests failed. A suite that fails either way still stops the run.
- A survivor run with the tests of another package that hit its time limit counted as alive and said nothing, even when a busy machine had slowed it. It now runs again with a limit four times as long, as a run with its own package's tests does, and the run notes how many still hit the limit.
- A gomagi built with a Go older than a module's go line, such as one installed with Go 1.26 and run on a module with `go 1.27.0`, stopped with type errors such as `method must have no type parameters` and `undefined: T`, which did not say what was wrong. gomagi type checks code with the Go that built it, whatever Go the go command switches to. It now names the module, the Go it needs and the command that installs gomagi with that Go: `example.com/m needs go 1.27.0, newer than go1.26.11 that built this gomagi: install gomagi with Go 1.27.0 or newer, as in GOTOOLCHAIN=go1.27.0 go install github.com/nao1215/gomagi/cmd/gomagi@latest`.
- With `--cache`, a package whose tests leave a file in the package directory even without a mutant, as the upload tests of gin-gonic/gin leave one named `test`, ran in full again on the next run. gomagi removed what mutants wrote there but kept what the run without a mutant wrote, and the new file changed the cache key. It now removes both, so the next run finds the files it hashed. A second run over gin-gonic/gin with every kind took 0.4s instead of 5m04s.

## [0.7.5] - 2026-12-16

### Fixed

- A test that starts the go command, as the analysistest package of golang.org/x/tools does for a go/analysis linter, failed under gomagi when the module's go line was newer than the Go on PATH: the go command switched to the newer toolchain to build the tests, but a test binary got the environment as it was, so the test ran the older go command, `analysistest` reported `go tool not available: 'go env GOROOT' does not match runtime.GOROOT`, and the run stopped with `the tests fail before any mutation` although `go test` passed. As under `go test`, a test binary now gets the bin of the Go that builds it first in `PATH`, and `GOROOT` names that Go.

## [0.7.4] - 2026-12-15

### Fixed

- A package whose TestMain hands `m` to a function of its tests that takes `*testing.M`, as `os.Exit(runTests(m))` does, failed with a build error: `cannot use _gomagiServing(m) (value of struct type _gomagiServingM) as *testing.M value in argument to runTests`. gomagi rewrites TestMain so the test binary can serve runs, and builds the package again without serving when the rewritten TestMain does not compile, but it looked for the error under the test file's own name, while the compiler names the copy gomagi builds in its place (`serving_<name>`). The package now builds without serving, says so (`the test binary cannot serve runs; a process runs each`), and its mutants run as usual.

## [0.7.3] - 2026-12-15

### Fixed

- A test that removed a directory above its own temporary directory, as a mutant of a cleanup path can make it do, removed the test binaries of every package, since each test's `TMPDIR` was inside gomagi's work directory. The run then stopped with `stat /tmp/gomagi-NNN: no such file or directory`, and the other packages failed with errors that name only a missing test binary. The test directories are now in a tree of their own, made again when a test removes it. A test that removes more, such as the whole system temporary directory, still removes the binaries; the run then says first that gomagi's work directory was removed during the run.

## [0.7.2] - 2026-12-14

### Fixed

- Naming a package of a nested module, a directory under the module with its own go.mod, from the outer module stopped with only the go command's error, `main module (example.com/outer) does not contain package example.com/outer/inner/calc`, which does not say why. The error now starts with `./inner/calc is in the module in inner, not in the module gomagi runs in: run gomagi in inner, or add that module to go.work`. A load error without a position no longer starts with `-: `.
- A test that printed more than a megabyte before it failed, skipped itself or ran out of time was not named: gomagi keeps only the first megabyte of a run's output and read the `--- FAIL:` line and the list of a timeout panic from that part. A mutant such a test killed was reported with no killing test, and one only that test reached could be judged on the wrong tests. gomagi still keeps the first megabyte, and past it now also keeps the lines that name a failing, skipped or hung test, up to another megabyte.
- A survivor that ran with the tests of another package could be killed by a test that never reaches its line when that other package's tests had not been measured in the run: its result came from `--cache`, or `--diff`, `--exclude` or `--shard` left it no mutant. The survivor then ran every test of that package, and a test that fails for another reason, such as one that fails whenever any mutant is switched on, killed it, so the same code got other outcomes and another mutant coverage with these flags than without them. A result in the cache now keeps which tests of the package reach each line of the packages they link, and a package whose tests did not run for its own mutants has them measured one by one once a survivor needs them, as its own run does.
- A survivor that ran with the tests of another package counted as killed when a test failed with it once and then passed without it, so a flaky test there could kill a mutant no test kills. A kill in the mutant's own package already had to repeat. The failing tests now run with the mutant again, alone, and the kill counts only when they fail again; when they pass, the tests that reach the mutant run once more, in case the flaky failure hid another test behind it.

## [0.7.1] - 2026-12-13

### Fixed

- A mutant that a package variable's initializer reached through a call Go's initialization order cannot see, such as a method called through an interface (`var sum = via.Add(2, 3)`), never ran during initialization: the variable that selects the active mutant was declared after the package's own variables and was still zero then. Such a mutant was reported as lived even when a test of the variable would fail with it. That variable is now declared before the variables of the first file the go command compiles, when that file has no build constraint and no system or architecture in its name; otherwise before those of the first file gomagi rewrites, so a variable in a file before that one can still miss the mutant.
- The variables the switched code reads were declared after the package's own, so a package variable whose initializer reached a mutation site waited for them, and the variables declared between them were initialized first: with no mutant active, the rewritten package could initialize its variables in another order than the original. They are now declared with the switch, in the shared binary and in the recorder alike.
- In a module whose go.mod declares a version before 1.21, a rewritten file that starts with a byte order mark lost its build constraint and failed to compile, as the mark ended up after the line gomagi adds. The mark now stays first.
- `--cache-mutants` reused the outcome of a mutant after two package variables of a file swapped places, though Go may initialize them in the new order and the mutant end otherwise. The order of a file's variables now counts as a change.
- Where gomagi kept a test binary running for many runs, as it does for a package whose binary takes longer to start than its tests take to run, a mutant on a line that runs while the package initializes, or in its `TestMain` before the tests, could be reported as killed though it lives. That process had initialized the package without the mutant, so a test that compared a value computed then with the same value computed again failed with the mutant active and passed without it. gomagi now runs the coverage build once with no test selected before it keeps a binary running, and gives a process of their own to the mutants of the lines that ran then and of the initializers of package variables, which coverage does not record.

## [0.7.0] - 2026-12-13

### Added

- `--include-mutators remove-blocks` empties the body of an `if`, an `else`, a `for` loop or a case of a `switch` or a `select`, which finds a block a test enters without checking what it did: `LIVED REMOVE_BLOCKS clamp.go:10:3 if n < lo { … } -> if n < lo {}`. A block the function needs to end, as in an `if` and `else` that both return at its end, stays, and so does a clause that falls through. A loop its emptied body leaves endless is reported as timed out. Like `remove-calls`, it switches in the shared binary, and a run without the flag makes the same mutants as before.
- `--include-mutators remove-assignments` removes an assignment, an operator assignment or an increment or decrement statement, which finds a value no test reads: `LIVED REMOVE_ASSIGNMENTS counter.go:33:2 c.resets++ -> removed`. A short variable declaration and an assignment to `_` only stay, and a body of one assignment is left to it when `remove-blocks` is on too.
- `--critical PATTERN` names the packages to test hardest, such as those that refuse callers with an authorization or tenant check, written as the packages of the command line are: `--critical ./internal/auth/...`. In them gomagi makes every kind `--include-mutators` can ask for, and a mutant that survives gets a LIVED line with its reason, `LIVED REMOVE_BLOCKS auth/auth.go:24:3 if got != want { … } -> if got != want {}, and ZERO_RETURNS return ErrWrongIssuer -> return nil: its package's tests ran it, and none failed (covered by TestIssuer)`. One that the coverage of its package's tests does not record gets a NOT COVERED line. When the `REMOVE_BLOCKS` and `ZERO_RETURNS` mutants of a block that starts with a return, as in `if err != nil { return err }`, end the same way on the same tests, one line names both. The summary counts the mutants of those packages by outcome, 0 included, so a run that leaves them all out shows it; a pattern that names no package stops the run. A run without the flag makes the same mutants as before.
- When gomagi runs the recorder for a package, with `--whole-suite`, for a package whose tests it runs as a whole anyway, or with `--critical` in a critical package where a mutant lives, a LIVED line says what the recorder saw in one run of the package's tests without the mutant: `its package's tests never made it change a value`, `it changed a value in its package's tests, and none failed`, or, for the kinds that change what runs, `its package's tests ran it, and none failed`. "None failed" means the tests gomagi ran with the mutant: those that reach it, or the whole suite where gomagi runs it. The JSON report puts the same words in `statusReason`, and the GitHub Actions annotations carry them too. A result taken from `--cache-mutants` gets one only with `--critical`. The reason is the only change to the report of a run without `--critical`; such a run builds and runs nothing more than before.

### Fixed

- `--exclude` matched the path of a file without resolving symbolic links, so a run from a directory reached through a link, whose packages load by their real paths, left in the files an expression such as `^cmd/` names. A file with no path relative to the directory, as on another drive on Windows, was matched by its absolute path; it now matches no expression. A file that is itself a link now matches by the path of the file it links to.
- A mutant inside a function literal in the condition or the post statement of a `for` loop, as in `for step(func() { n++ }) {`, counted as covered whenever the loop body ran, though the literal runs only when it is called: a mutant of a literal no test calls showed as lived instead of not covered.
- The recorder took the removal of a shift in place by a negative count, as in `c <<= n` with `n` below zero, for one that changes nothing, though the shift panics and the removal does not. Where the whole suite checks survivors, such a mutant was reported as lived without that run; it now runs the whole suite.
- In a package with a variable whose value comes through an interface method, such as `var v = I(T{}).Value(2)`, the recorder could reach a helper before its own state and failed, so the survivors of the package ran the whole suite and got no reason. It now records them.

## [0.6.1] - 2026-12-11

### Changed

- A mutant that runs with the tests of another package now runs only the tests of that package that reach its line, the quickest first, as a mutant does with the tests of its own package. The coverage build of each package's tests instruments the packages they link as well, so the runs that measure those tests one by one tell which of them reach each line, and no build or run without a mutant is added. A line only the whole suite reaches, as when a test skips something alone, still runs the whole suite. The packages whose tests run go side by side. In v0.6.0 every such mutant ran the whole suite of the other package: on go-chi/chi a test of the middleware package that takes 10 seconds ran for each mutant of the router, and the run took 8m13s against 5m08s for v0.5.1. It now takes 1m39s.

## [0.6.0] - 2026-12-10

### Added

- In GitHub Actions, each lived mutant is also written as a warning command on its line, with its path from the repository root, so a pull request shows it in the changed files: `::warning file=calc/calc.go,line=13,col=7,title=LIVED CONDITIONALS_BOUNDARY::< -> <= survived the tests (covered by TestClamp)`. gomagi reads `GITHUB_ACTIONS` and `GITHUB_WORKSPACE`, which every step has; no flag is needed. GitHub shows the first ten warnings of a step.

- When no mutant finishes for a minute, a note names what the run still has going, by package and with how long each has gone: a build, the tests of a mutant or without one, moving the Go files mutants wrote, or a wait for a worker. A CI job stopped for its time otherwise ends without saying where gomagi was.

- A `LIVED` line names the tests that ran the mutant and let it live, the first three and how many more, such as `LIVED CONDITIONALS_BOUNDARY calc.go:13:7 < -> <= (covered by TestClamp)`: a stronger assertion in one of them kills it. The JSON report lists them all in `coveredBy`, the field of the Stryker schema, for every mutant that ran. They come from the coverage gomagi already gathers, so the run takes no longer.

- A mutant that the tests of its own package let live or never reach now runs with the tests of the other packages the run names whose test binaries link it, such as a command's tests over the library it imports, and counts as killed when one of them fails with it and passes without it. Those tests run only the mutants whose lines they reach, measured in one run without a mutant. The JSON report names the package whose tests killed it in `killedIn`. No flag is needed; `--covering-only` leaves it out.

- `--include-mutators remove-calls,zero-returns` adds two kinds of mutant gomagi makes only when asked: `REMOVE_CALLS` removes a statement that only calls a function, such as `b.count()`, and `ZERO_RETURNS` makes a return statement return the zero values of the function's results, such as `return 0, nil` for `return i, nil`. They find what no operator reaches, a call whose effect no test checks and a result no test reads, at the cost of a mutant for most call and return statements. Both switch in the shared binary like the others. A run without the flag makes and numbers its mutants as before.

### Fixed

- `--verify` failed a run when a test fed random input made the shared binary and a separate build disagree by chance: a difference counted once each side repeated its outcome in one more run. tidwall/gjson's TestRandomData, which reads crypto/rand, killed a mutant in two separate builds and in neither of two shared runs. Each side now runs up to four more times, stopping at the first run that does not repeat its outcome, and the difference counts only when every run repeats it; a wrong rewriting differs every time. Only mutants whose outcomes differ run again.

- `--diff` left out files git does not track yet, so a pull request's new file was not mutated when the run came before `git add`, as it does in a working tree or in CI steps that generate code. A file that is neither tracked nor ignored now counts as changed in every line.

### Changed

- `--min-score` fails a run that had mutants but none killed or lived, every one of them timed out or not viable, with exit code 3, as it already did when no test covered them. Such a run judged nothing, and passed. A run with no mutant at all, such as `--diff` on a change that touches no Go code, still passes.

## [0.5.1] - 2026-12-06

### Fixed

- A run that hit its time limit while its threads spun on the processors the whole time, as a mutant that loops without end in several goroutines does, ran a second time with four times the limit: its threads, more than the processors it had, also waited for one, which counted as a busy machine. It now counts as timed out at once. gorilla/mux took 3.3s in some runs and 11.8s in others with `--workers 4`, and now takes 3.3s in each of five.

## [0.5.0] - 2026-12-06

### Added

- `HINT` lines before the totals name what a change to the tests would improve: a test that took a large share of the mutants' run time, mutants that ran until the time limit, tests that fail beside another copy of the suite, flaky tests and tests that depend on others. They are left out when nothing stands out. The JSON report lists them under `hints`, with kinds, tests, mutant ids and the milliseconds each accounts for.

- `--cache-mutants`: `--cache`, and in a package that changed, each mutant keeps its outcome while what it depends on is unchanged: its function and its place there, the declarations outside the functions that code can use, the other files the build reads, and each test it rests on, by that test's function and the code it ran without a mutant. A kill rests on the tests that killed it alone, any other outcome on every test that ran for it. An edit to one function runs again the mutants in it and those whose tests run it; a file no build reads, as a README, changes nothing. When every mutant runs again, a note says what changed. A mutant that sends a test into code the test never ran without it, and that changed since, can keep an outcome it would no longer have. With `--workers 4`, run on each of the last 20 commits that changed Go files of nao1215/imaging in turn, the runs took 169s in all against 210s without the cache, a commit that changed one function 3.5 to 7s instead of about 10s; on the last 12 of nao1215/sqly, 348s against 409s. The outcomes differed from runs without the cache no more than two such runs differ from each other.
### Fixed

- A package stopped with "failed with a mutant and fails without one too" when two runs beside each other failed by the same test without a mutant: the first set the test aside, and the second, finding nothing new to set aside, ended the package though the test no longer ran. It starts again without the test. A test set aside no longer runs in a test binary kept running either. Seen on google/uuid, whose tests depend on the order they run in.

### Changed

- On Linux, a run that hits its time limit while its processes waited for a processor less than a tenth of that limit counts as timed out at once: it blocked, as a mutant that deadlocks does, and a busy machine did not slow it, so the second run with four times the limit would only block again. A note gives how many runs that was. Elsewhere every such run still runs again. With `--workers 4`, one run each over the whole module, spf13/pflag went from 11.0s to 2.9s, gorilla/mux from 11.3s to 3.3s, go-chi/chi from 7m56s to 5m09s and gin-gonic/gin from 1m08s to 35s; no detected mutant survived, though some counted as timed out instead of killed or the other way round.

- The second run of a mutant compiled on its own, after it hit its time limit, no longer multiplies the allowance for the first start of a new binary, which the first run already spent. A mutant that blocks there cost about fifty seconds and now costs about twenty: on google/uuid, whose constant `randPoolSize` has such a mutant, a run with `--workers 4` took 17 to 59s and now takes 17 to 26s in most runs.

- `--cache` keeps test binaries running, as a run without it does: each run they serve logs what its tests read to a file of its own. It started a process for every run. With `--workers 4` and an empty cache, three runs each, nao1215/imaging went from 24.8s to 15.4s and nao1215/sqly's shell package from 37.0s to 30.9s.

- A kill whose first run finished only after its time limit, within the longer limit of its second chance, repeats with the longer limit at once, instead of waiting out the shorter one again first. A test that waits a few seconds before it fails, as one with its own deadline does, paid for the shorter limit on every repeat. With `--workers 4`, three runs each against v0.4.1, nao1215/embargo's internal/output went from 15.6s to 13.6s.

## [0.4.1] - 2026-12-05

### Changed

- A package with a `TestMain` of its own keeps its test binary running too when the `TestMain` calls `m.Run()` or hands `m` to a function that takes an interface with `Run() int`, as `goleak.VerifyTestMain(m)` does: each `m.Run()` serves the runs, and the setup and teardown around it run once, as in a process of its own; the function gets a value whose `Run` serves and then ends the process, so a leak check runs only in fresh processes. Such a package started a process for every run. With `--workers 4`, nao1215/sqly's shell package went from 27s to 23s.

- A kill in a test binary kept running is confirmed there by the failing tests alone, as in a process of its own, instead of the whole batch up to them; a mutant whose run ended a kept-running binary, as a panic does, runs in processes of its own from then on instead of ending another. On disintegration/imaging the binaries ended about half as often. With `--workers 4`, three runs each against the previous commit, imaging went from 18.2s to 17.2s and nao1215/sqly's shell package from 23.4s to 22.4s.

- A run stops a mutant as an endless loop once it runs its site a hundred times as often as the tests of that run did without it, instead of the whole suite. A test that runs a line millions of times let a mutant of that line spin a hundred times that in a run of tests that run it a few times, so the run timed out instead. With `--workers 4`, three runs each against the previous commit, tidwall/gjson went from 113s to 94s and disintegration/imaging from 18.8s to 14.8s.

- A mutant whose batches of covering tests all passed in a kept-running test binary runs them again in one process of its own, instead of one process for each batch. With `--workers 4`, three runs each against the previous commit, disintegration/imaging went from 14.4s to 13.0s.

- The copy of the suite that finds tests colliding with themselves, as a test on a fixed port does, starts 50ms after the first run of the suite without a mutant, beside it, instead of two copies after the tests are measured with every other run held. Both take their workers before either starts, so the copy cannot wait for one while the suite runs; a suite that ends before the copy would start still gets the two copies. With `--workers 4`, three runs each against the previous commit, samber/lo, whose suite mostly sleeps, went from 29.8s to 22.3s and tidwall/gjson from 100s to 83s.

- A mutant that makes another loop of its function endless stops by counting, as one that loops on its own line does, instead of waiting out the time limit and then four times as long. The loops of the function count their iterations while one of its mutants is active, and the run stops once they run a hundred times as often as without it, and at least a million times. In go-playground/validator, `b += 5` turned into `b -= 5` wraps an unsigned counter and the loop below it never ends; with `--workers 4`, three runs each against the previous commit, validator went from 11.8s to 4.6s.

- A kill whose test ended a kept-running test binary, as a panic in the test does, and then failed in a process of its own counts there, without one more run: the binary reports a test failing as it ends only when the test's own goroutine panicked. A run that other tests failed, or that only unsure or flaky tests failed, still runs again. With `--workers 4`, three runs each against the previous commit, disintegration/imaging went from 11.8s to 10.5s and samber/lo from 22.3s to 21.0s.

- A kill in a batch of covering tests stands without running the batch again without the mutant when the failing test repeated it alone: every covering test passes alone without a mutant, so no other test of the batch took part. The batch still runs without the mutant when only the whole batch repeats the kill, and `--matrix` still runs its tests one at a time. With `--workers 4`, three runs each against the previous commit, tidwall/gjson went from 80.6s to 75.6s, nao1215/sqly's shell package from 20.5s to 19.0s and disintegration/imaging from 11.3s to 10.5s.

### Fixed

- A test binary kept running runs the covering tests of a mutant in source order, as `-test.run` does in a process of its own. It ran them fastest first, so a test that hangs with the mutant could run there before one that fails, and the mutant time out where a process of its own reports it killed.

## [0.4.0] - 2026-12-05

### Changed

- A batch of covering tests that passes in a kept-running test binary runs again in a process of its own only when no later batch kills the mutant. It ran again at once, so a mutant that a later batch killed paid for every earlier batch twice. A package now keeps its test binary running once starting it costs 30% of a test's median run, down from 60%. With `--workers 4`, disintegration/imaging went from 21s to 19s, BurntSushi/toml from 5.0s to 4.6s and go-jose's command from 7.0s to 6.5s.
- A test that killed another mutant of the same line, or else of the same function, runs alone before the covering tests of the next mutant there when it takes less time than the tests it skips ahead of. The first mutant of every line runs before the second of any, so the later mutants of a line find the test. With `--workers 4`, disintegration/imaging went from 23s to 21s and BurntSushi/toml from 5.8s to 4.8s, with the same kills.
- The shared test binary of a package whose tests mostly spend their time starting the process keeps running, and runs the covering tests of each mutant one at a time without a start. Only a failure decides a run there, and only after the failing test passes without the mutant in the same process; a run whose tests all pass, and a process that panics or exits, start a fresh process as before. A package with a `TestMain` of its own, and Windows, start a process for every run. With `--workers 4`, disintegration/imaging went from 31s to 25s and mvdan.cc/gofumpt from 23s to 20s, with the same kills.
- A kill by a test that starts a process holding the package counts as soon as it repeats once, as a kill by a test that reaches the mutant does. It ran twice more and twice without the mutant, as a failure of a test that never reached the mutant does. mvdan.cc/gofumpt went from 24s to 22s with `--workers 4`.
- A mutant the covering tests let live no longer runs the whole suite by default. The suite used to catch what the profiles miss, the code a process started by a test runs, such as the test binary run again or a command built with `go build`. Now every process that holds the rewritten package notes its parent as it starts; when the first run of the suite shows one, each test runs alone once more, and a survivor runs only the tests that start one in place of the whole suite. A package whose suite starts such a process that no test starts alone, or with a test that fails or skips alone, still runs the whole suite for a survivor. `--whole-suite` runs it for every survivor, as before, which also catches a kill by a test that reads state a covering test left behind. With `--workers 4`, disintegration/imaging went from 46s to 25s, samber/lo from 75s to 31s, and nao1215/sqly's shell package from 102s to 29s, with the same kills apart from one mutant that depends on map iteration order.

### Added

- `--whole-suite` runs the whole suite for every mutant the covering tests let live, in every package.

### Fixed

- A test that keeps failing without a mutant while mutants run, as a test of elapsed time does on a busy machine, no longer stops the package with an error: it stops running, the other tests decide the mutants, and the progress names it. samber/lo's `TestSynchronize` stopped the run this way on a macOS runner.

## [0.3.0] - 2026-12-03

### Changed

- A survivor whose operator never gives another value in a run of the whole suite without a mutant no longer runs the whole suite: until its operator first gives another value, a mutant runs exactly as the original does, so the suite passes with it as it passed without it. The first survivor of a package compiles the switched sources once more with a recorder in place of the helpers and runs the whole suite with it; every helper computes the original operator and its mutants and notes a mutant whose operator would have given another value or changed what runs. A mutant compiled on its own, one whose suite leaves out colliding tests, and every mutant of a package whose suite fails with the recorder still run the whole suite. The progress counts the survivors this saved. `gomagi run --workers 4 ./...` in Docker without network on a 32-thread Ryzen AI Max+ 395 with Go 1.27.4, two runs each against v0.2.0: zeebo/xxh3 at e05079a left out 46 suite runs and took 72 s instead of 103 s, with the same outcome for all 2371 mutants; emirpasic/gods at 1d83d5a left out 45 and google/uuid at 2d3c2a9 left out 5, with times that the runs past their time limit moved by more than that; on chetto1983/Aura's internal/arcadedb at e61161e it left out 117. There v0.2.0 reported about 110 more kills, each by a test the whole suite ran beside other suites that could not open a local port; with the suite left out those mutants survive, as they do when their suite runs alone.

### Fixed

- A kill by tests that are flaky, collide or never reached the mutant's line counts only when those tests then pass without the mutant. They used to count when they failed three times with it, and a test can fail three times for the machine: on chetto1983/Aura's internal/arcadedb at e61161e, run in Docker without network, 104 mutants died by `TestListEntitiesListsThePredicatesInUse`, which could not open a local port while the suites beside it held every one, and each of their suites passes when run alone. When the tests fail without the mutant too, the mutant runs again after 5 seconds, then 20, then a minute, and the progress counts these waits; tests that still fail stop the package with an error.

## [0.2.0] - 2026-12-03

### Changed

- Breaking: `--output report.json` writes the mutation-testing-report-schema of Stryker, version 2, instead of the field names of the gremlins report, so the mutation-testing-elements viewer and the Stryker dashboard read it. A mutant's outcome is `Killed`, `Survived`, `NoCoverage`, `Timeout` or `CompileError`; `files` maps each path to its source and its mutants. The totals, `test_efficacy`, `mutator_statistics` and `packages` are gone: count the statuses instead, as `jq '[.files[].mutants[].status] | map(select(. == "Killed")) | length'` does. The text summary keeps its names.

### Added

- `--exclude REGEXP` leaves out the files whose path relative to the directory gomagi runs in, with slashes, the regular expression matches, such as generated code or `cmd/`. It may repeat.
- `--min-coverage P` exits 3 when the share of mutants some test reaches is below P percent. With `--min-score`, a run below both thresholds reports both.
- `--exclude-mutators LIST` leaves out the kinds of mutant a comma-separated list names, each as the report names it in lower case with dashes, such as `invert-bitwise`. It may repeat.

### Fixed

- A package that stops, such as one whose suite runs past its time limit, is named in the progress as soon as it stops, besides the error after the results. A run that CI stopped later reported nothing of it: on blnkfinance/blnk the error that names the hanging test never appeared, because the run was stopped 40 minutes after it.
- A Go file that a mutant writes into the package directory is moved to `gomagi/moved` in the user's cache directory before the next build of the package, and the progress names where. gomagi left such a file in place, as it may be the user's, so every later build of the package failed: on jmrplens/gitlab-mcp-server a test sent to the wrong directory wrote another package's `limits.go`, every separate build after it reported its mutant as not viable, and the module no longer compiled after the run. A new directory's Go files are moved too before it is removed.
- The progress follows the order the packages start instead of their import paths. The first import path often has few mutants and starts last, which held back every line until the end: on tsouza/cerberus, 50 minutes and 41 finished packages passed without one line of progress.
- A suite that does not finish without a mutant stops its package at once, with an error that names the tests still running after 9 minutes. Before, gomagi waited 10 minutes and then ran the suite again with every other package held, so on blnkfinance/blnk one hanging test held the whole run for more than 20 minutes and the error named no test.

## [0.1.8] - 2026-12-02

### Changed

- A function with mutants keeps its body as written beside the switched copy, and the copy runs only when one of that function's mutants is active, so the rest of the package runs at its own speed instead of checking the selected mutant at every operator. Both copies run in one frame, so recover, runtime.Caller and the names of function literals stay as they were, and a //line directive keeps the copy's positions those of the original. A function with a compiler directive, or whose top-level := redeclares one of its parameters or results, keeps the helpers in place. With no mutant active, the suite of zeebo/xxh3 at e05079a takes 2.6 s against 2.6 s without gomagi and 8.8 s with v0.1.7. `gomagi run --workers 4 --verify 20 ./...` on a 32-thread Ryzen AI Max+ 395 with Go 1.26.4, one run each after v0.1.7, took 92 s instead of 293 s on zeebo/xxh3 with the same outcome for all 2379 mutants, 32 s instead of 42 s on rivo/uniseg at 3a37041, 66 s instead of 109 s on google/uuid at 2d3c2a9 and 381 s instead of 484 s on emirpasic/gods at 1d83d5a; nao1215/imaging, golang/groupcache, samber/lo, shopspring/decimal and tidwall/btree took about as long as before. No verified mutant disagreed with its separate build.

### Fixed

- A run's time limit starts when its test process starts instead of before gomagi prepares the process, which on a loaded Windows runner outlasted a two-second limit and stopped gomagi with "start ...: context deadline exceeded".
- A test process waiting for a worker behind a larger one that gave up, as one does when its package's run is cancelled, now starts at once instead of at the next process's end.
- With `--cache`, a mutant whose separate build did not compile shows in the progress when its result comes from the cache, as it does in a fresh run.

## [0.1.7] - 2026-12-02

### Changed

- Every helper that stands in for an operator is now inlined by the compiler, so with no mutant active an operator costs a comparison with the selected mutant instead of one to three function calls. The run count guard panics past its limit, and the panic ends the process with the exit code of an endless loop when Go prints it; the memory guard checks the heap after every garbage collection. Neither keeps a timer or a goroutine, so Go still reports a deadlock and a test that looks for leaked goroutines finds none. The suite of zeebo/xxh3 at e05079a with no mutant active takes 15 s instead of 50 s (3.9 s without gomagi), and that of buger/jsonparser at 36a686d 48 s instead of 150 to 180 s (8.6 s without gomagi).
- An operator inside a constant expression that takes its type from its context, such as `prAny<<32` in `case lbBK | prAny<<32:` of a switch on a uint64, is switched at run time in that type instead of compiled one at a time, when every value of the expression fits the type (int and uint as 32 bits wide). rivo/uniseg at 3a37041 compiles 19 of its 1522 mutants one at a time instead of 358, and `--verify 400` found no mutant whose outcome differs from its separate build. An operator whose constant operands do not fit the type it computes in, as in `(1<<31 + 1<<31) >> 1` for a uint32, is now compiled one at a time from the start instead of after the shared build failed.
- With both changes, `gomagi run --workers 4 ./...` on a 32-thread Ryzen AI Max+ 395 with Go 1.26.4, one run each and alternating with v0.1.6 while other jobs shared the machine, took 5 min 3 s instead of 34 min 18 s on zeebo/xxh3 at e05079a with `--verify 20` and the same outcome for all 2379 mutants, 64 s instead of 103 s on rivo/uniseg, 40 s instead of 56 s on emirpasic/gods at 1d83d5a, 20 s instead of 27 s on golang/groupcache at 2c02b82 and 77 s instead of 88 s on nao1215/imaging at ef8bef5. The outcomes were the same but for mutants that end killed or timed out depending on whether a failing test or the run count comes first, which already varied between runs.

### Fixed

- A mutant that a pgregory.net/rapid property reveals with only some of its random inputs no longer gets a different verdict from run to run: test binaries run with `RAPID_SEED=1` unless the environment sets a seed, and with `RAPID_NOFAILFILE=true`, so no fail file under testdata replays one mutant's failing input in another mutant's run. In sqly/shell, shell/import.go:513 was killed in five runs of six and now lives in every run; on imaging the killed count stayed within 1356 to 1358 and the mutants that changed between killed and lived no longer do.

## [0.1.6] - 2026-12-02

### Changed

- A run that its tests failed with a mutant repeats only the failing tests, and the whole selection again only when they pass alone. The confirmation that v0.1.5 added had made imaging about 50% slower than v0.1.4.
- Test binaries run with `RAPID_SHRINKTIME=0s`, so a pgregory.net/rapid property that a mutant fails does not spend up to thirty seconds shrinking its input. The outcome is the same. With both changes, `gomagi run --workers 4 .` on imaging at ef8bef5 takes 50 s, the median of seven runs on a 32-thread Ryzen AI Max+ 395, against 59 s for v0.1.5 and 40 s for v0.1.4.

## [0.1.5] - 2026-12-02

### Changed

- Packages overlap: one compiles and measures its coverage while another's mutants run, and a package waiting for its last mutant leaves its idle workers to the next, the package with the most mutants first. The test processes of all of them stay within `--workers`, the progress still comes in import path order, and a run that must be alone, such as one that includes a colliding test, now waits for the test processes of every package.
- On Linux a test process whose tests used little processor time without a mutant, such as tests that sleep or wait for a server, takes a part of a worker, so up to eight of them run per worker. With `--workers 4` on a 32-thread Ryzen AI Max+ 395, robfig/cron at bc59245 went from 540 s to 158 s, emirpasic/gods at 1d83d5a from 52 s to 26 s and gorilla/websocket at e064f32 from 47 s to 38 s, with the same outcomes. `--workers 1` still runs one process at a time.
- The suite runs without a mutant while the tests' coverage is measured, instead of before it.

### Fixed

- `--cache` stores a package in which some mutant makes a test panic. A crashed test process never writes its test log, and the whole package used to be left out of the cache without a word, which happened in most packages; now only the mutants whose runs crashed run again, and a package is left out, with a note, only when a run without a mutant crashed. dustin/go-humanize went from 4.3 s to 0.6 s on a second run.
- A run that the run count stopped as an endless loop runs once more with ten times the count before the mutant counts as timed out. A mutant can make its line run far more often and still end: tidwall/pretty's `break -> continue` in its backslash scan runs eleven million times over the suite, ends in a quarter of a second with every test passing, and was reported timed out where a separate build lived. In that module 8 of the 23 runs the count stopped ended under the higher count. A mutant that loops for good now takes about a tenth of a second more, and one that allocates as it loops can hold ten times the memory before it stops.
- A run that its tests fail with a mutant runs once more, and the mutant counts as killed only when the failure repeats; a test that fails and then passes is flaky from then on, so its later kills must repeat twice. gorilla/websocket's proxy tests fail about one run in thirty without any mutant and killed mutants they cannot detect. A module with many kills does more runs, as emirpasic/gods with about a third more.
- A kill in a whole-suite run by a test that never reached the mutant's line when it ran alone counts only when it repeats in two more runs, as a kill by a flaky test does. On a busy machine, gorilla/websocket's proxy tests failed by chance and killed eleven mutants they never reach.
- A test that fails beside the test processes of other packages and passes alone is treated as colliding, not as flaky.

## [0.1.4] - 2026-12-02

### Changed

- `--cache` reuses a result only while what the tests read is unchanged: the environment variables they looked up, GODEBUG, and the files and directories inside the module they opened or looked at, which the test binary logs as it does for go test's cache, in every run, so a variable only a mutant's branch reads counts too. The key also holds the workspace's go.work, the instruction set levels such as GOAMD64 and the cgo settings. A result used to depend on the package's own files and the go settings only, so a test that read an environment variable or a file at the module root got a result made with other values.

### Fixed

- Constant float arithmetic outside a constant declaration, such as `return 0.1 + 0.2`, is compiled one mutant at a time. Rewritten, each operand was rounded to float64 on its own, so with no mutant active the package computed another value than the compiler does.
- Files with a `//line` directive are left alone; their positions name another file, and rewriting them crashed.
- On a 32-bit target, a constant that overflows `int` there, such as a mutant of `2147483647 - 1`, is not viable; the check used the sizes of amd64.
- In a package with tests set apart as colliding, a mutant the other tests let live runs the whole suite once more in one process. It used to run only the colliding tests, alone, where a colliding test that checks what an earlier test kept could not see the mutant, so it lived.
- A batch of covering tests that also fails without a mutant, because one test leaves state another rejects, no longer kills mutants: the first kill by a batch runs it without a mutant, and a batch that fails then runs its tests one at a time. `--matrix` ran every covering test in one process and was most exposed.
- A test that skips when run alone, such as one that needs another test before it, no longer leaves the mutants only it reaches as not covered: the whole suite runs once more with coverage.
- The files a mutant removes or changes are put back more completely: an empty directory, a symbolic link and where it pointed, a new directory holding a go.mod, and every file of a package directory that is itself a symbolic link.
- Cancelling gomagi stops the compilers a go command started, not only the go command.

## [0.1.3] - 2026-12-01

### Changed

- Every run has exactly one mutant active. Mutants the covering tests let live no longer run the whole suite in groups of eight: two mutants active together can hide each other's effect, and a group that passed reported mutants as lived that the suite kills on their own. A package with a slow suite and many such mutants takes longer again, as before 0.1.1.
- `--min-score` fails a run in which no mutant was killed or lived but some are not covered by any test, such as `--diff` on new code without tests; a run without mutants, or with only timed-out and non-viable ones, still passes.
- A test's coverage includes what the child processes it starts from its own binary executed, and when a test fails alone the whole suite runs once more with coverage: a mutant only that run reaches runs against the whole suite instead of counting as not covered.
- The JSON report gives, per package, the test binaries gomagi compiled (`builds`) and the test processes it started (`test_runs`), and a run that let some runs take a second, longer time limit ends with a note of how many did and how many then finished.
- `--diff` selects its lines before gomagi type-checks the package for mutants the compiler may reject, and a package without such mutants is not type-checked again at all.

### Fixed

- A test that loads its own package with go/packages, as a linter's or a code generator's test does, no longer fails before any mutation: the helpers go into a rewritten file of the package instead of a file of their own, which go/packages looked for on disk.
- In a module reached through a symbolic link, such as one under /tmp on macOS, a test that builds its own command now builds the mutant: test processes and go commands get a PWD naming their own directory, where an inherited PWD made the go command resolve the link and miss the overlay, so such mutants were reported as lived.
- A mutated expression right after `return` without a space, such as `return+a<b`, no longer makes the rewritten package fail to compile.
- Restoring the files of a package no longer writes outside it when a mutant replaced one of its directories, such as testdata, with a symbolic link.
- `--shard` keeps the shared binary for a site whose mutants it splits, such as the two mutants of `a < b`; the rewritten package used to fail to compile and every mutant of the function was compiled on its own.
- Colliding tests stay in the whole-suite runs when the suite fails without them because another test needs what they do; mutants were killed by that failure.
- `--cache` stores results relative to the module, so another checkout of the same code no longer reports the files of the checkout that stored them, and the key includes where symbolic links in the package point.
- Listing the tests of a package runs under the same time limit, temporary directory and process cleanup as every other run, so a TestMain that blocks no longer stops gomagi.
- Interrupting gomagi stops the loading of packages.

## [0.1.2] - 2026-12-01

### Fixed

- A constant shift or bitwise operation that takes a float type from its context, such as `1 << 10` in a `map[string]float64` in himorime, no longer makes the rewritten package fail to compile; it is compiled one mutant at a time.
- The JSON report writes `"files": []` and `"packages": []` instead of null when nothing was mutated, such as for a module without mutants, so readers of the gremlins layout can iterate over them.

## [0.1.1] - 2026-12-01

### Changed

- Mutants the covering tests let live run the whole suite in groups of up to eight, active together and each from a different function, when the suite takes a second or more; a group that fails splits until each mutant runs alone, so a kill is always one mutant's. robfig/cron went from 587 s to 352 s and shopspring/decimal from 478 s to 249 s (32 CPUs, `--workers 4`).
- A package with a test that collides with other test processes, such as one that listens on a fixed port, no longer runs every mutant one at a time: mutants run side by side without that test, and the ones the other tests let live run it afterwards.
- When the covering tests still to run take half as long as the whole suite, the suite runs in their place, so a mutant that lives runs its slow tests once.
- The progress names each rewritten line the compiler rejects; gomagi then compiles the mutants around it one at a time.

### Fixed

- A flaky test no longer stops a package or kills mutants by chance: the suite without a mutant and a test that fails alone run up to three times, and a kill made only by a flaky test, or by a test set apart as colliding, counts only when two more runs fail too.
- The collision check starts its second copy of the suite 50 ms later, so a test that ignores a failure to listen on a fixed port, as go-chi/chi's TestWrapWriterHTTP2 does, is found to collide instead of killing mutants of other runs.
- Test binaries carry the name go test gives them, such as cobra.test, so tests that read os.Args[0], as spf13/cobra's do, pass.
- Packages that declare a name the helper file imports, such as cmp in golang/snappy's tests, compile.
- The right side of && or || that starts on the next line compiles once rewritten, instead of moving its whole function to one-at-a-time builds.
- A constant whose type a local name hides at its site, as a range variable called index does in sergi/go-diff, and a continue in an endless loop with a labeled break of an inner loop, as in BurntSushi/toml, no longer make the rewritten package fail to compile.
- `--verify` runs a mutant whose shared and separate outcomes differ once more on each side, and reports a difference only when both sides repeat their outcome; a flaky test, such as one with a short deadline on a busy machine, is named in a note instead of failing the run.
- `gomagi --version` prints the version a `go install github.com/nao1215/gomagi/cmd/gomagi@v0.1.0` build records instead of `devel`.

## [0.1.0] - 2026-12-01

### Added

- `gomagi run` mutates the packages named by go package patterns with eleven kinds of mutant: arithmetic, conditional boundary and negation, increment/decrement, unary negation, logical, loop control, assignment, removed self-assignment, bitwise and bitwise assignment.
- One test binary per package holds every switchable mutant; each mutant runs only the tests whose coverage reaches it, fastest first, and a mutant those tests let live runs against the whole suite before it is reported as lived (`--covering-only` skips that step).
- Sites that cannot be switched at run time, such as constant declarations, are compiled one mutant at a time; `--verify N` compiles N switched mutants per package the same way and fails the run when an outcome differs.
- A memory limit per test process (`--memory-limit`), a time limit of ten times the unmutated duration of the tests a mutant runs, and `--min-score` for CI gates on the mutation score, killed / (killed + lived); a run with no killed or lived mutant, such as `--diff` on a change without Go code, passes the gate.
- A JSON report (`--output`) that keeps the gremlins field names and adds the killing tests, rebuilt mutants and memory-limit kills.
- `--output` writes a self-contained HTML page instead of JSON when the file name ends in `.html`: the totals, then each file with the lines that hold mutants, their source and the outcome of each mutant.
- A test that builds the package with the go command, such as one that runs the built command, builds the same mutant: the overlay reaches it through `GOFLAGS`.
- `--diff REV` mutates only the lines changed since a git revision.
- `--matrix` runs every covering test of a mutant and reports, per test, how many mutants it kills and how many no other test kills.
- A package that cannot be mutated, such as one whose tests already fail, is reported after the packages that finished instead of stopping the run.
- `--shard K/N` runs only the K-th of N equal parts of the mutants, so N CI jobs share one run; the parts follow import paths and source order, and together they hold every mutant once.
- On Linux, a process a test started that left the test's process group, such as the child of a timeout command a mutant keeps from ending, is found by its temporary directory and killed when the run ends.
- What mutants write into a package directory while they run, such as a file generated into the current directory instead of a temporary one, a rapid failure file under testdata or a fixture rewritten in place, is removed or restored after the package finishes and named in the progress; a changed Go source file is only reported.
- A `//gomagi:ignore` comment at the end of a line keeps gomagi from mutating that line, and in the doc comment of a function it keeps gomagi from mutating the function.
- `--cache` keeps the result of each package in the user cache directory and reuses it while the package's files, the files of the packages its tests build from the module or from a module replaced by a local directory, go.mod, go.sum, the go settings, the mutants selected, the flags that change outcomes and the gomagi executable stay the same. It is off by default.
- A mutant that runs far more often than its line runs without it stops its own test process as an endless loop, and one that holds more memory than `--memory-limit` stops it as killed, without waiting for the time limit.
