// Package initorder computes a value while it initializes, through an
// interface, in a file that sorts before the file of the method and holds
// no mutant.
package initorder

// Sum is computed as the package initializes. The call goes through an
// interface, so Go cannot see that Sum depends on Plain.Add and
// initializes it in declaration order.
var Sum = via.Add(2, 3)
