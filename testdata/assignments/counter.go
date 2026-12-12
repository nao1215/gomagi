// Package assignments is a gomagi fixture for REMOVE_ASSIGNMENTS: an
// assignment a test checks, one no test checks, one whose removal leaves a
// loop endless and one to a map element.
package assignments

// Counter counts hits per key.
type Counter struct {
	hits   map[string]int
	total  int
	resets int
}

// NewCounter returns an empty Counter.
func NewCounter() *Counter {
	return &Counter{hits: map[string]int{}}
}

// Hit counts one hit of key.
func (c *Counter) Hit(key string) {
	c.hits[key]++
	c.total++
}

// Hits returns the hits of key.
func (c *Counter) Hits(key string) int {
	return c.hits[key]
}

// Reset forgets every hit.
func (c *Counter) Reset() {
	c.hits = map[string]int{}
	c.total = 0
	c.resets++
}

// Countdown counts n down to zero and returns the number of steps.
func Countdown(n int) int {
	steps := 0
	for n > 0 {
		n--
		steps++
	}
	return steps
}
