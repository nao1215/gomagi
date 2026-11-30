// Command dirty breaks every harai rule once.
package main

import (
	"flag"
	"fmt"
	"os"
	"strings"
)

func main() {
	register(flag.CommandLine)
	fmt.Println(first(os.Args), second(os.Args))
}

// register is a list of calls that differ only in their arguments, which
// harai does not report as duplication.
func register(fs *flag.FlagSet) {
	fs.Int("alpha", 1, "the first flag of the declarative list")
	fs.Int("beta", 2, "the second flag of the declarative list")
	fs.Int("gamma", 3, "the third flag of the declarative list")
	fs.Int("delta", 4, "the fourth flag of the declarative list")
	fs.Int("epsilon", 5, "the fifth flag of the declarative list")
	fs.Int("zeta", 6, "the sixth flag of the declarative list")
	fs.Int("eta", 7, "the seventh flag of the declarative list")
	fs.Int("theta", 8, "the eighth flag of the declarative list")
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
