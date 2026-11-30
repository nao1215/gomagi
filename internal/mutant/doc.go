// Package mutant finds the places in a type-checked Go package where an
// operator can be replaced, and describes each replacement as a mutant.
//
// A Site is one operator occurrence in the source; it carries one or more
// Mutants (a comparison such as < has a boundary and a negation mutant). The
// operator set matches the defaults of gremlins so that scores stay
// comparable: arithmetic, conditional boundary, conditional negation,
// increment/decrement and unary negation. Unlike gremlins, a binary minus is
// one arithmetic mutant rather than two identical ones, and string
// concatenation is not mutated because "a" - "b" does not compile.
package mutant
