package harai

import (
	"cmp"
	"fmt"
	"slices"
)

// Check names one rule.
type Check string

// The rules harai enforces.
const (
	// Dead reports a function no command of the module can reach.
	Dead Check = "dead"
	// Duplicate reports statements that repeat elsewhere up to identifier
	// and literal names.
	Duplicate Check = "duplicate"
	// TestFile reports a test file whose name matches no source file.
	TestFile Check = "test-file"
)

// Finding is one violation.
type Finding struct {
	Check   Check
	File    string
	Line    int
	Message string
}

func (f Finding) String() string {
	return fmt.Sprintf("%s:%d: [%s] %s", f.File, f.Line, f.Check, f.Message)
}

func sortFindings(fs []Finding) {
	slices.SortFunc(fs, func(a, b Finding) int {
		return cmp.Or(cmp.Compare(a.File, b.File), cmp.Compare(a.Line, b.Line), cmp.Compare(a.Check, b.Check))
	})
}
