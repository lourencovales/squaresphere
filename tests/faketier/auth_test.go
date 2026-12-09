// This file exercises the internal/imap connection wrapper (Dial, Login,
// Logout) against the in-process fake server, covering the auth round-trip and
// the rejected-credential path that tests/integration proves against the real
// server.
package faketier

import (
	"errors"
	"testing"

	webimap "git.assilvestrar.club/lourenco/squaresphere/internal/imap"
)

// TestAuthLoginLogout drives the wrapper's implicit-TLS dial, LOGIN and LOGOUT
// against the fake server.
func TestAuthLoginLogout(t *testing.T) {
	fake := startFakeIMAP(t)

	c, err := webimap.Dial(fake.config())
	if err != nil {
		t.Fatalf("Dial: %v", err)
	}
	if err := c.Login(fakeUser, fakePass); err != nil {
		t.Fatalf("Login: %v", err)
	}
	if err := c.Logout(); err != nil {
		t.Fatalf("Logout: %v", err)
	}
}

// TestAuthWrongPasswordIsErrAuth proves the wrapper maps a rejected LOGIN to
// ErrAuth rather than a transport error.
func TestAuthWrongPasswordIsErrAuth(t *testing.T) {
	fake := startFakeIMAP(t)

	c, err := webimap.Dial(fake.config())
	if err != nil {
		t.Fatalf("Dial: %v", err)
	}
	if err := c.Login(fakeUser, "not-the-password"); !errors.Is(err, webimap.ErrAuth) {
		t.Fatalf("Login with wrong password error = %v, want ErrAuth", err)
	}
}
