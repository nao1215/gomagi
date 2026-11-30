// Command builds is a gomagi fixture: TestDouble runs Double in the test
// process without checking much, and TestBinary builds the command with go
// build and checks its output, so only the built binary kills the mutant.
package main

import (
	"fmt"
	"os"
	"strconv"
)

// Double returns n times two.
func Double(n int) int { return n * 2 }

func main() {
	n, err := strconv.Atoi(os.Args[1])
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(2)
	}
	fmt.Println(Double(n))
}
