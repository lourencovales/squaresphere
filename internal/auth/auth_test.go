package auth

import (
	"context"
	"errors"
	"fmt"
	"testing"

	"git.assilvestrar.club/lourenco/webmail/internal/imap"
)

// fakeClient records the LOGIN it received and returns the configured errors.
type fakeClient struct {
	loginErr  error
	logoutErr error
	user      string
	pass      string
	loggedOut bool
}

func (f *fakeClient) Login(username, password string) error {
	f.user, f.pass = username, password
	return f.loginErr
}

func (f *fakeClient) Logout() error {
	f.loggedOut = true
	return f.logoutErr
}

func (f *fakeClient) Close() error { return nil }

// newTestAuthenticator builds an Authenticator whose dialer returns c.
func newTestAuthenticator(c *fakeClient, dialErr error) *Authenticator {
	return &Authenticator{
		cfg:  imap.Config{Host: "mail.example.org"},
		dial: func(imap.Config) (client, error) { return c, dialErr },
	}
}

func TestAuthenticateSuccessLogsInAndCloses(t *testing.T) {
	c := &fakeClient{}
	a := newTestAuthenticator(c, nil)

	if err := a.Authenticate(t.Context(), "alice", "s3cret"); err != nil {
		t.Fatalf("Authenticate: %v", err)
	}
	if c.user != "alice" || c.pass != "s3cret" {
		t.Errorf("LOGIN used %q/%q, want alice/s3cret", c.user, c.pass)
	}
	if !c.loggedOut {
		t.Error("connection was not torn down after a successful login")
	}
}

func TestAuthenticateRejectedCredentials(t *testing.T) {
	c := &fakeClient{loginErr: fmt.Errorf("%w: bad password", imap.ErrAuth)}
	a := newTestAuthenticator(c, nil)

	err := a.Authenticate(t.Context(), "alice", "wrong")
	if !errors.Is(err, ErrInvalidCredentials) {
		t.Fatalf("Authenticate error = %v, want ErrInvalidCredentials", err)
	}
}

func TestAuthenticateUnreachableHost(t *testing.T) {
	a := newTestAuthenticator(nil, fmt.Errorf("%w: connection refused", imap.ErrDial))

	err := a.Authenticate(t.Context(), "alice", "s3cret")
	if !errors.Is(err, ErrUnreachable) {
		t.Fatalf("Authenticate error = %v, want ErrUnreachable", err)
	}
}

func TestAuthenticateTransportFailureDuringLogin(t *testing.T) {
	c := &fakeClient{loginErr: fmt.Errorf("%w: connection reset", imap.ErrDial)}
	a := newTestAuthenticator(c, nil)

	err := a.Authenticate(t.Context(), "alice", "s3cret")
	if !errors.Is(err, ErrUnreachable) {
		t.Fatalf("Authenticate error = %v, want ErrUnreachable", err)
	}
}

func TestAuthenticateHonoursCancelledContext(t *testing.T) {
	a := newTestAuthenticator(&fakeClient{}, nil)
	ctx, cancel := context.WithCancel(t.Context())
	cancel()

	if err := a.Authenticate(ctx, "alice", "s3cret"); !errors.Is(err, context.Canceled) {
		t.Fatalf("Authenticate error = %v, want context.Canceled", err)
	}
}
