// Package harai holds the maintainer checks that keep gomagi free of code it
// does not need: functions no program reaches, the same statements written
// twice, and test files without the source file they test. The checks run
// through `go tool harai`, and `make lint` runs that.
//
// golangci-lint's unused and dupl see one package at a time and stop at
// test-only callers; harai analyzes the whole module from its commands, so
// a function kept alive only by its own tests is reported.
package harai
