// Package inner gives the calls fixture a result whose type it does not
// export, which no mutant of the caller can spell.
package inner

type level int

// Pair returns two levels.
func Pair() (level, level) {
	return 1, 2
}
