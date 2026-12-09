package auth

import (
	"context"
	"errors"
	"testing"

	"git.assilvestrar.club/lourenco/squaresphere/internal/imap"
)

// TestNewWiresTheIMAPDialer proves the constructor returns a usable
// Authenticator wired to the internal/imap dialer, and that a cancelled context
// short-circuits before any dial is attempted.
func TestNewWiresTheIMAPDialer(t *testing.T) {
	a := New(imap.Config{Host: "localhost", Port: 993})
	if a == nil {
		t.Fatal("New returned nil")
	}
	if a.dial == nil {
		t.Fatal("New left the dialer unset")
	}

	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if err := a.Authenticate(ctx, "user", "password"); !errors.Is(err, context.Canceled) {
		t.Fatalf("Authenticate with a cancelled context = %v, want context.Canceled", err)
	}
}
