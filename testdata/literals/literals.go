// Package literals decides by numbers and flags whose tests leave values out.
package literals

// strict makes Valid check the length of a name.
var strict = true

// Valid reports whether name is a valid user name: not empty and, while
// strict, at most 8 bytes long.
func Valid(name string) bool {
	if strict {
		return name != "" && len(name) <= 8
	}
	return true
}

// Fee is the fee in cents for an amount in cents: 3% plus 30.
func Fee(amount int) int {
	return amount*3/100 + 30
}
