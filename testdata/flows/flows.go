// Package flows is a fixture for gomagi's tests: it holds the code the
// kinds that change where the program goes or what a value holds mutate,
// and flows_test.go kills some mutants and lets others live on purpose.
package flows

import (
	"context"
	"errors"
	"fmt"
	"sync"
)

// Config is what Open reads.
type Config struct {
	Name    string
	Retries int
	Off     bool
}

// Defaults returns the configuration Open uses without one.
func Defaults() Config {
	return Config{Name: "main", Retries: 3}
}

// ErrMissing is the error Find wraps.
var ErrMissing = errors.New("missing")

// Find returns the index of name in names.
func Find(ctx context.Context, names []string, name string) (int, error) {
	for i, n := range names {
		if err := ctx.Err(); err != nil {
			return 0, err
		}
		if n == name {
			return i, nil
		}
	}
	return 0, fmt.Errorf("find %q: %w", name, ErrMissing)
}

// Lookup finds name with a context Find checks.
func Lookup(names []string, name string) (int, error) {
	return Find(context.Background(), names, name)
}

// Total adds the counts in parallel.
func Total(counts []int) int {
	var mu sync.Mutex
	var wg sync.WaitGroup
	total := 0
	for _, c := range counts {
		wg.Add(1)
		go func() {
			defer wg.Done()
			mu.Lock()
			defer mu.Unlock()
			total += c
		}()
	}
	wg.Wait()
	return total
}

// Safe runs f and returns the value of its panic, if it panics.
func Safe(f func()) (recovered any) {
	defer func() {
		recovered = recover()
	}()
	f()
	return nil
}

// Poll returns the value ready on ch, or -1 when none is.
func Poll(ch chan int) int {
	select {
	case v := <-ch:
		return v
	default:
		return -1
	}
}

// Countdown counts n down to zero, step by step.
func Countdown(n int) []int {
	var steps []int
	for n > 0 {
		steps = append(steps, n)
		n--
	}
	return steps
}

// Retrying reports whether c retries: not when it is off, and not without
// retries.
func Retrying(c Config) bool {
	if !c.Off && c.Retries > 0 {
		return true
	}
	return false
}
