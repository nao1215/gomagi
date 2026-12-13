// Package auth is a gomagi fixture for --critical: the package refuses
// callers, and the calc package beside it does not.
package auth

import "errors"

// ErrForbidden is the refusal of Read.
var ErrForbidden = errors.New("forbidden")

// ErrWrongIssuer is the refusal of Issuer.
var ErrWrongIssuer = errors.New("wrong issuer")

// Read returns body to a caller of the same tenant.
func Read(caller, owner, body string) (string, error) {
	if caller != owner {
		return "", ErrForbidden
	}
	return body, nil
}

// Issuer accepts a token only from want.
func Issuer(got, want string) error {
	if got != want {
		return ErrWrongIssuer
	}
	return nil
}
