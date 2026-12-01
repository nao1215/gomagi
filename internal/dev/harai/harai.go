package harai

import "errors"

// Lint runs every check on the module at root and returns the findings in
// file and line order.
func Lint(root string) ([]Finding, error) {
	dead, deadErr := deadCode(root)
	dup, dupErr := findDuplicates(root, defaultDuplicate)
	tests, testErr := testFiles(root)
	if err := errors.Join(deadErr, dupErr, testErr); err != nil {
		return nil, err
	}
	out := append(append(dead, dup...), tests...)
	sortFindings(out)
	return out, nil
}
