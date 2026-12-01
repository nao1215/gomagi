// Package cancel is a gomagi fixture: the mutant of Store and the mutant of
// Load each live through the tests that cover them and die in the whole
// suite, where TestLoad reads what TestStore left. Active together they
// would cancel out, so a whole-suite run of both passes.
package cancel

var last int

// Store keeps n plus one for Load.
func Store(n int) { last = n + 1 }

// Load returns n as Store got it.
func Load() int { return last - 1 }
