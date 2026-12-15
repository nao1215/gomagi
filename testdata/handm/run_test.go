//go:build !wrapped

package handm

import "testing"

func runTests(m *testing.M) int { return m.Run() }
