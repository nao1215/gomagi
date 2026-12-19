---
title: Mutants
description: The kinds of mutant gomagi makes, and what it leaves alone.
---

Every run makes the first eleven kinds. They have the same names as in gremlins, so the reports compare line by line. `--include-mutators` adds the others, and a package `--critical` names gets the first four of those too. Those four change code that has no operator: a call whose effect no test checks, a result or a value no test reads, or a block a test enters without checking what it did. They add a mutant for most calls, returns, blocks and assignments. The next three change a condition: they drop an operand of `&&` or `||`, make a condition `true` or `false`, or drop a `!`. They find a check that no test makes fail, such as `owner && !locked` when no test locks the item. Three change a literal: `true` becomes `false` and back, a number becomes one more and one less, which finds a limit no test reaches, such as a length of 8 that no test gives 8 or 9 bytes, and a string becomes empty. Two remove what a test may not wait for or read: a `defer`, `go` or channel send, and a returned error. The last three replace an arithmetic, comparison or bitwise operator with every other one of its kind, as gomu does; they make the most mutants.

<!-- BEGIN GENERATED: mutants -->
| Kind | Change |
|---|---|
| `ARITHMETIC_BASE` | `+` and `-` swap, `*` and `/` swap, `%` becomes `*` (numbers only) |
| `CONDITIONALS_BOUNDARY` | `<` becomes `<=`, `>` becomes `>=`, and back |
| `CONDITIONALS_NEGATION` | `==` and `!=` swap, `<` becomes `>=`, `>` becomes `<=` |
| `INCREMENT_DECREMENT` | `++` and `--` swap |
| `INVERT_NEGATIVES` | `-x` becomes `+x` |
| `INVERT_LOGICAL` | `&&` and `\|\|` swap |
| `INVERT_LOOPCTRL` | `break` and `continue` swap inside a loop |
| `INVERT_ASSIGNMENTS` | `+=` and `-=` swap, `*=` and `/=` swap |
| `REMOVE_SELF_ASSIGNMENTS` | `x op= y` becomes `x = y` |
| `INVERT_BITWISE` | `&` and `\|` swap, `<<` and `>>` swap, `^` and `&^` become `&` |
| `INVERT_BITWISE_ASSIGNMENTS` | the same for `&=`, `\|=`, `^=`, `&^=`, `<<=` and `>>=` |
| `REMOVE_CALLS` | a statement that only calls a function is removed, `panic` aside; only with `--include-mutators remove-calls` or in a package `--critical` names |
| `ZERO_RETURNS` | `return x, err` returns the zero values, such as `return 0, nil`, unless it returns them already; only with `--include-mutators zero-returns` or in a package `--critical` names |
| `REMOVE_BLOCKS` | the body of an `if`, an `else`, a `for` or a case of a `switch` or a `select` is emptied, unless the function needs it to end; only with `--include-mutators remove-blocks` or in a package `--critical` names |
| `REMOVE_ASSIGNMENTS` | an assignment such as `x = y`, `x += y` or `x++` is removed, unless it declares a variable or assigns only to `_`; only with `--include-mutators remove-assignments` or in a package `--critical` names |
| `REMOVE_OPERANDS` | `a && b` becomes `a` and `b`, the same for `\|\|`; the dropped operand still runs where it ran; only with `--include-mutators remove-operands` |
| `FORCE_CONDITIONS` | the condition of an `if` or a case of a `switch` without a tag becomes `true` and `false`, and that of a `for` `false`, after it runs; only with `--include-mutators force-conditions` |
| `REMOVE_NOT` | `!x` becomes `x`; only with `--include-mutators remove-not` |
| `INVERT_BOOLEANS` | `true` becomes `false` and `false` becomes `true`, outside constant declarations and constant expressions; only with `--include-mutators invert-booleans` |
| `CHANGE_NUMBERS` | a number literal becomes one more and one less, and a float other than zero `0.0`, outside constant declarations and constant expressions, unless its type cannot hold the value, `0` becomes `-1` or a divisor `1` becomes `0`; only with `--include-mutators change-numbers` |
| `CHANGE_STRINGS` | a string literal on one line becomes `""` and `""` becomes `"gomagi"`, outside constant declarations, constant expressions, imports and struct tags; only with `--include-mutators change-strings` |
| `REMOVE_STATEMENTS` | a `defer`, `go` or channel send statement is removed; only with `--include-mutators remove-statements` |
| `NIL_ERRORS` | `return x, err` returns `nil` for the variable `err` of type `error`; only with `--include-mutators nil-errors` |
| `REPLACE_ARITHMETIC` | `+`, `-`, `*`, `/` and `%` each become every other one, `%` only for integers, and the same for `+=` and the other assignments; only with `--include-mutators replace-arithmetic` |
| `REPLACE_COMPARISONS` | `<`, `<=`, `>`, `>=`, `==` and `!=` each become every other one, for values that `<` compares; only with `--include-mutators replace-comparisons` |
| `REPLACE_BITWISE` | `&`, `\|`, `^` and `&^` each become every other one, and the same for `&=` and the other assignments; only with `--include-mutators replace-bitwise` |
| `FORCE_LOOPS` | the condition of a `for` becomes `true`; a loop that then does not end stops as an endless loop; only with `--include-mutators force-loops` |
| `RUN_NOW` | `defer f()` and `go f()` call `f` at once, when the statement is on one line or calls a function literal with no arguments; only with `--include-mutators run-now` |
| `BREAK_RANGES` | a `range` loop stops before the body of its first iteration; only with `--include-mutators break-ranges` |
| `ZERO_FIELDS` | the value of a keyed field of a struct or map literal becomes the zero value, unless it is one already or a mutant of `change-strings`, `invert-booleans` or `change-numbers` makes the field its zero value; only with `--include-mutators zero-fields` |
| `NIL_CONTEXTS` | an argument of type `context.Context` becomes `nil`; only with `--include-mutators nil-contexts` |
| `UNWRAP_ERRORS` | `%w` becomes `%v` in the format of a function named `Errorf`, so the error no longer wraps its cause; only with `--include-mutators unwrap-errors` |
| `IGNORE_RECOVERS` | `recover()` panics again with what it recovered, so the panic goes on; only with `--include-mutators ignore-recovers` |
| `REMOVE_SELECT_CASES` | a case of a `select` with two or more clauses is never chosen, and its `default` is removed, so the `select` waits; only with `--include-mutators remove-select-cases` |
| `NEGATE_CONDITIONS` | the condition of an `if` or a case of a `switch` without a tag, and that of a `for`, becomes its negation, `c` becoming `!(c)`, unless it is a comparison that `CONDITIONALS_NEGATION` already negates, such as `err == nil` or `n < 3` of integers; only with `--include-mutators negate-conditions` |
| `TRUE_RETURNS` | `return x` of a function that returns one `bool` becomes `return true`, after `x` runs, unless `x` is `true` already; only with `--include-mutators true-returns` |
| `DETACH_CONTEXTS` | an argument of type `context.Context` becomes `context.Background()`, so canceling the caller's context no longer reaches the call, unless the argument is `context.Background()` already; only with `--include-mutators detach-contexts` |
| `REMOVE_LOOPCTRL` | a `break` or a `continue` of a loop, without a label, is removed, unless nothing runs after the `continue` before the next iteration; only with `--include-mutators remove-loopctrl` |
| `SWAP_MIN_MAX` | `min` and `max` swap, the builtins with two arguments and `math.Min` and `math.Max`; only with `--include-mutators swap-min-max` |
| `SWAP_CALLS` | a call of the standard library calls another of the same signature. `strings.HasPrefix` and `strings.HasSuffix` become `strings.Contains`. In `strings` and `bytes`, each `Prefix` function swaps with its `Suffix` one (`TrimPrefix`, `CutPrefix`), and each `Index` function with its `LastIndex` one (`Index`, `IndexByte`, `IndexAny`). `strings.ToUpper` swaps with `strings.ToLower`, and `math.Floor` with `math.Ceil`; only with `--include-mutators swap-calls` |
| `BUFFER_CHANNELS` | `make(chan T)` becomes `make(chan T, 1)`, so a send no longer waits for its receiver; only with `--include-mutators buffer-channels` |
| `EMPTY_RETURNS` | a returned slice or map becomes an empty one that is not `nil`, unless it is empty and not `nil` already: an empty literal, a `make` of a map, or a `make` of a slice of length 0 without a capacity; only with `--include-mutators empty-returns` |
<!-- END GENERATED: mutants -->

gomagi makes no mutant that cannot compile: string concatenation keeps its `+`, a `break` outside a loop keeps its `break`, and `%=` is only removed, since inverting it gives itself. A constant expression whose mutant the compiler would reject, such as a negative array length, is reported as not viable without being built.

Generated files, files that import `C`, files with a `//line` directive, lines that end with a `//gomagi:ignore` comment and functions whose doc comment holds one are not mutated.
