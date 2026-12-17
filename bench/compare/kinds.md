| Change | gomagi | gomu 0.3.0 | gremlins 0.9.2 | go-mutesting 2.10.48 | ooze 0.2.0 |
|---|---|---|---|---|---|
| `+` and `-`, `*` and `/` swap (`ARITHMETIC_BASE`) | yes | yes | yes | yes | yes |
| `<` becomes `<=` and back (`CONDITIONALS_BOUNDARY`) | yes | yes | yes | yes | yes |
| `<` becomes `>=`, `==` becomes `!=` (`CONDITIONALS_NEGATION`) | yes | yes | yes | yes | yes |
| `++` and `--` swap (`INCREMENT_DECREMENT`) | yes | yes | yes | no | no |
| `-x` becomes `+x` (`INVERT_NEGATIVES`) | yes | yes | yes | yes | no |
| `&&` and `\|\|` swap (`INVERT_LOGICAL`) | yes | yes | yes | yes | no |
| `break` and `continue` swap (`INVERT_LOOPCTRL`) | yes | yes | opt-in | yes | yes |
| `+=` and `-=` swap (`INVERT_ASSIGNMENTS`) | yes | yes | yes | yes | yes |
| `x += y` becomes `x = y` (`REMOVE_SELF_ASSIGNMENTS`) | yes | yes | yes | yes | yes |
| `&` and `\|` swap, `<<` and `>>` swap (`INVERT_BITWISE`) | yes | yes | opt-in | yes | yes |
| `&=` and `\|=` swap (`INVERT_BITWISE_ASSIGNMENTS`) | yes | yes | yes | yes | no |
| A call statement is removed (`REMOVE_CALLS`) | opt-in | yes | no | yes | no |
| A `return` gives the zero values (`ZERO_RETURNS`) | opt-in | partial: a literal result | no | partial: one result at a time | no |
| The body of an `if`, an `else`, a loop or a `case` is emptied (`REMOVE_BLOCKS`) | opt-in | yes | no | partial: no loop | no |
| An assignment is removed (`REMOVE_ASSIGNMENTS`) | opt-in | yes | no | yes | no |
| `a && b` becomes `a` and `b` (`REMOVE_OPERANDS`) | opt-in | no | no | yes | yes |
| A condition becomes `true` and `false` (`FORCE_CONDITIONS`) | opt-in | partial: no `switch` case | no | partial: a loop's `false`, an `err` check's | partial: a loop's `false` |
| A loop condition becomes `true` (`FORCE_LOOPS`) | opt-in | yes | no | no | no |
| `!x` becomes `x` (`REMOVE_NOT`) | opt-in | yes | no | partial: in `if`, `for`, `&&` and `\|\|` | no |
| `true` and `false` swap (`INVERT_BOOLEANS`) | opt-in | partial: in a `return` | no | partial: assigned values and call arguments | no |
| A number literal changes by one, a float becomes `0.0` (`CHANGE_NUMBERS`) | opt-in | partial: integers by one | no | yes | partial: no float to `0.0` |
| A string literal becomes `""` and back (`CHANGE_STRINGS`) | opt-in | yes | no | partial: `""` in `==` and `!=` | no |
| `+` becomes `*`, `/` and the others, and `+=` the same (`REPLACE_ARITHMETIC`) | opt-in | yes | no | no | no |
| `<` becomes `>`, `==` and the others (`REPLACE_COMPARISONS`) | opt-in | yes | no | no | no |
| `&` becomes `^`, `&^` and the others, and `&=` the same (`REPLACE_BITWISE`) | opt-in | yes | no | no | no |
| A `defer`, `go` or channel send is removed (`REMOVE_STATEMENTS`) | opt-in | yes | no | no | no |
| `defer f()` and `go f()` call `f` at once (`RUN_NOW`) | opt-in | no | no | yes | no |
| A returned `err` becomes `nil` (`NIL_ERRORS`) | opt-in | yes | no | partial: as a zeroed result | no |
| A field of a struct or map literal becomes zero (`ZERO_FIELDS`) | opt-in | no | no | yes | no |
| A `context.Context` argument becomes `nil` (`NIL_CONTEXTS`) | opt-in | no | no | yes | no |
| `%w` becomes `%v` in `Errorf` (`UNWRAP_ERRORS`) | opt-in | no | no | yes | no |
| `recover()` panics again (`IGNORE_RECOVERS`) | opt-in | no | no | yes | no |
| A `select` case or default is removed (`REMOVE_SELECT_CASES`) | opt-in | no | no | yes | no |
| A `range` loop breaks first (`BREAK_RANGES`) | opt-in | no | no | yes | yes |
