---
title: Mutants
description: The kinds of mutant gomagi makes, and what it leaves alone.
---

Every run makes the first eleven kinds. Their names are those of gremlins, so reports compare directly. The last seven run when `--include-mutators` names them, and the first four of those run in the packages `--critical` names too. These four reach code without an operator, such as a call whose effect no test checks, a result or a value no test reads or a block a test enters without looking at what it did, and they add a mutant for most calls, returns, blocks and assignments. The other three change a condition as a whole: they drop an operand of `&&` or `||`, make a condition `true` or `false`, or drop a `!`. They find a check no test makes fail, such as an `owner && !locked` whose tests never lock the item, and add one or two mutants for each condition and each operand of `&&` and `||`.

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
<!-- END GENERATED: mutants -->

gomagi makes no mutant that cannot compile: string concatenation keeps its `+`, a `break` outside a loop keeps its `break`, and `%=` is only removed, since inverting it gives itself. A constant expression whose mutant the compiler would reject, such as a negative array length, is reported as not viable without being built.

Generated files, files that import `C`, files with a `//line` directive, lines that end with a `//gomagi:ignore` comment and functions whose doc comment holds one are not mutated.
