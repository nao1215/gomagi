// Package newgo has a generic method, which Go 1.27 brought: a gomagi built
// with an older Go cannot type check it.
package newgo

// Box holds a number.
type Box struct{ n int }

// Map returns f applied to twice the number in b.
func (b Box) Map[T any](f func(int) T) T {
	return f(b.n * 2)
}
