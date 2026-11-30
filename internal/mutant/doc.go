// Package mutant finds the places in a type-checked Go package where an
// operator can be replaced, and describes each replacement as a mutant.
//
// A Site is one operator occurrence in the source; it carries one or more
// Mutants (a comparison such as < has a boundary and a negation mutant). The
// eleven kinds and their names are those of gremlins, so reports compare line
// by line; Kinds lists them. Unlike gremlins, a binary minus is one
// arithmetic mutant rather than two identical ones, and no mutant that cannot
// compile is made: string concatenation keeps its +, a break outside a loop
// keeps its break, and %= is only removed.
package mutant
