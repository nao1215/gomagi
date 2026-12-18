// Package inner gives the calls fixture a result whose type it does not
// export, which no mutant of the caller can spell, and an alias of
// context.Context in a package with no Background.
package inner

import "context"

// Context is context.Context under the name of this package.
type Context = context.Context

type level int

// Pair returns two levels.
func Pair() (level, level) {
	return 1, 2
}
