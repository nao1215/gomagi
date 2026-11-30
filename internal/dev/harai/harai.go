package harai

import "errors"

// Lint runs every check on the module at root and returns the findings in
// file and line order.
func Lint(root string) ([]Finding, error) {
	dead, deadErr := DeadCode(root)
	dup, dupErr := Duplicates(root, DefaultDuplicate)
	tests, testErr := TestFiles(root)
	if err := errors.Join(deadErr, dupErr, testErr); err != nil {
		return nil, err
	}
	out := append(append(dead, dup...), tests...)
	sortFindings(out)
	return out, nil
}
