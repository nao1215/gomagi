// Package statements is a gomagi fixture for the optional kinds: a call
// whose effect no test checks and results no test reads.
package statements

import "errors"

// Box holds strings.
type Box struct {
	items []string
	added int
}

// Add appends s and counts it.
func (b *Box) Add(s string) {
	b.push(s)
	b.count()
}

func (b *Box) push(s string) { b.items = append(b.items, s) }

func (b *Box) count() { b.added++ }

// Find returns the index of s, and an error when the box lacks it.
func (b *Box) Find(s string) (int, error) {
	for i, v := range b.items {
		if v == s {
			return i, nil
		}
	}
	return -1, errors.New("missing")
}

// Map applies f to each of xs.
func Map[T any](xs []T, f func(T) T) []T {
	out := make([]T, 0, len(xs))
	for _, x := range xs {
		out = append(out, f(x))
	}
	return out
}
