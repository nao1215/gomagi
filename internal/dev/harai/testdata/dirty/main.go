// Command dirty breaks every harai rule once.
package main

import (
	"fmt"
	"os"
	"strings"
)

func main() {
	fmt.Println(first(os.Args), second(os.Args))
}

func first(args []string) int {
	total := 0
	for i, a := range args {
		total += len(a) * i
	}
	if total > 100 {
		total = total % 100
	}
	label := strings.ToUpper(strings.TrimSpace(args[0]))
	fmt.Fprintln(os.Stderr, "first", label, total)
	return total
}

func second(names []string) int {
	sum := 0
	for j, n := range names {
		sum += len(n) * j
	}
	if sum > 200 {
		sum = sum % 200
	}
	name := strings.ToLower(strings.TrimSpace(names[0]))
	fmt.Fprintln(os.Stderr, "second", name, sum)
	return sum
}

// onlyTested is called by a test and nothing else.
func onlyTested() int { return 1 }
