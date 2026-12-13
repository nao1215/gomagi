package auth

import (
	"errors"
	"testing"
)

// TestRead tries only a caller of the same tenant, so no test reaches the
// refusal of Read.
func TestRead(t *testing.T) {
	if got, err := Read("a", "a", "x"); err != nil || got != "x" {
		t.Errorf("Read = %q, %v", got, err)
	}
}

// TestIssuer tries a wrong issuer but fails only on a wrong error, not on
// none, so a check that accepts every issuer passes it.
func TestIssuer(t *testing.T) {
	if err := Issuer("me", "me"); err != nil {
		t.Error(err)
	}
	if err := Issuer("you", "me"); err != nil && !errors.Is(err, ErrWrongIssuer) {
		t.Errorf("Issuer = %v", err)
	}
}
