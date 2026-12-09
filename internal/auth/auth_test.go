package auth

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"

	goimap "github.com/emersion/go-imap/v2"

	"git.assilvestrar.club/lourenco/webmail/internal/imap"
)

// fakeClient records the LOGIN it received and returns the configured errors.
// Its capability set defaults to one carrying both required extensions, so a
// test that does not care about the gate exercises the supported-server path.
type fakeClient struct {
	loginErr  error
	logoutErr error
	capsErr   error
	caps      goimap.CapSet
	user      string
	pass      string
	loggedOut bool
}

func (f *fakeClient) Login(username, password string) error {
	f.user, f.pass = username, password
	return f.loginErr
}

// allCaps is a capability set carrying every extension Authenticate requires.
var allCaps = goimap.CapSet{
	goimap.CapIMAP4rev1: struct{}{},
	goimap.CapCondStore: struct{}{},
	goimap.CapUIDPlus:   struct{}{},
}

// Capabilities reports the configured capability set, or the configured read
// failure. The default set answers with every extension Authenticate requires.
func (f *fakeClient) Capabilities(context.Context) (goimap.CapSet, error) {
	if f.capsErr != nil {
		return nil, f.capsErr
	}
	if f.caps == nil {
		return allCaps, nil
	}
	return f.caps, nil
}

func (f *fakeClient) Close() error { return nil }

func (f *fakeClient) Logout() error {
	f.loggedOut = true
	return f.logoutErr
}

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

// TestAuthenticateRefusesServerWithoutCondStore proves the 2.0 requirement:
// a server whose post-login capability set lacks CONDSTORE is refused with
// ErrUnsupportedServer, the refusal names the extension, and the connection is
// still torn down.
func TestAuthenticateRefusesServerWithoutCondStore(t *testing.T) {
	caps := goimap.CapSet{
		goimap.CapIMAP4rev1: struct{}{},
		goimap.CapUIDPlus:   struct{}{},
	}
	c := &fakeClient{caps: caps}
	a := newTestAuthenticator(c, nil)

	err := a.Authenticate(t.Context(), "alice", "s3cret")
	if !errors.Is(err, ErrUnsupportedServer) {
		t.Fatalf("Authenticate error = %v, want ErrUnsupportedServer", err)
	}
	if !strings.Contains(err.Error(), "CONDSTORE") {
		t.Errorf("refusal %v does not name the missing extension", err)
	}
	if !c.loggedOut {
		t.Error("connection was not torn down after a capability refusal")
	}
}

// TestAuthenticateRefusesServerWithoutUIDPlus proves the same requirement for
// UIDPLUS: the sync ladder is built on CONDSTORE, and the triage paths on
// UIDPLUS, so either one missing refuses the server.
func TestAuthenticateRefusesServerWithoutUIDPlus(t *testing.T) {
	caps := goimap.CapSet{
		goimap.CapIMAP4rev1: struct{}{},
		goimap.CapCondStore: struct{}{},
	}
	c := &fakeClient{caps: caps}
	a := newTestAuthenticator(c, nil)

	err := a.Authenticate(t.Context(), "alice", "s3cret")
	if !errors.Is(err, ErrUnsupportedServer) {
		t.Fatalf("Authenticate error = %v, want ErrUnsupportedServer", err)
	}
	if !strings.Contains(err.Error(), "UIDPLUS") {
		t.Errorf("refusal %v does not name the missing extension", err)
	}
	if !c.loggedOut {
		t.Error("connection was not torn down after a capability refusal")
	}
}

// TestAuthenticateCapabilityReadFailureIsUnreachable proves a CAPABILITY
// exchange that fails is a transport failure, not a capability verdict: the
// server answered LOGIN but could not be asked, which is the unreachable
// case's definition.
func TestAuthenticateCapabilityReadFailureIsUnreachable(t *testing.T) {
	c := &fakeClient{capsErr: errors.New("connection reset during CAPABILITY")}
	a := newTestAuthenticator(c, nil)

	err := a.Authenticate(t.Context(), "alice", "s3cret")
	if !errors.Is(err, ErrUnreachable) {
		t.Fatalf("Authenticate error = %v, want ErrUnreachable", err)
	}
	if errors.Is(err, ErrUnsupportedServer) {
		t.Errorf("a transport failure masquerades as a capability refusal: %v", err)
	}
}
