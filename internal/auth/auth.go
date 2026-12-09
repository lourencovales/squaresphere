// Package auth verifies Squaresphere credentials against the user's IMAP server.
//
// Authenticate opens a short-lived implicit-TLS IMAP connection, issues LOGIN,
// verifies the server carries the IMAP extensions the 2.0 sync ladder and
// triage paths are built on (CONDSTORE, UIDPLUS — ADR-0030), and tears the
// connection down: the connection exists only long enough to prove the
// credentials are valid and the server is supported, and the caller keeps the
// accepted password in the session vault rather than this connection. Failures
// are reported through three sentinels so the HTTP layer can show one generic
// "invalid credentials" message for a rejected LOGIN, a distinct "cannot reach
// the mail server" message when the network fails, and an actionable
// missing-extension message when the server is too old, without leaking whether
// an account exists.
package auth

import (
	"context"
	"errors"
	"fmt"
	"strings"

	goimap "github.com/emersion/go-imap/v2"

	"git.assilvestrar.club/lourenco/squaresphere/internal/imap"
)

// ErrInvalidCredentials reports that the IMAP server rejected the supplied
// username/password pair.
var ErrInvalidCredentials = errors.New("auth: invalid credentials")

// ErrUnreachable reports that the mail server could not be contacted: an
// unknown host, a refused port, a failed TLS handshake, or a transport failure
// during LOGIN.
var ErrUnreachable = errors.New("auth: mail server unreachable")

// ErrUnsupportedServer reports that the mail server answered the LOGIN but
// lacks an IMAP extension the 2.0 sync ladder and triage paths are built on
// (CONDSTORE, UIDPLUS). The wrapped error names the missing extensions.
var ErrUnsupportedServer = errors.New("auth: mail server lacks required IMAP extensions")

// client is the subset of *imap.Client Authenticate drives. It is the seam that
// lets unit tests substitute a fake without opening a socket.
type client interface {
	Login(username, password string) error
	Logout() error
	Close() error
	// Capabilities reads the server's capability set, so the required-extension
	// gate can run after LOGIN. The real client issues one bounded CAPABILITY;
	// a fake answers from its configured set.
	Capabilities(ctx context.Context) (goimap.CapSet, error)
	// Identify announces the configured identity when caps advertises RFC
	// 2971's ID. Diagnostics only: the caller tolerates an error.
	Identify(ctx context.Context, caps goimap.CapSet) error
}

// dialer opens an unauthenticated client to the configured server.
type dialer func(imap.Config) (client, error)

// Authenticator verifies credentials against one IMAP server.
type Authenticator struct {
	cfg  imap.Config
	dial dialer
}

// New returns an Authenticator that dials cfg with the internal/imap wrapper.
func New(cfg imap.Config) *Authenticator {
	return &Authenticator{
		cfg:  cfg,
		dial: func(c imap.Config) (client, error) { return imap.Dial(c) },
	}
}

// requiredExtensions names the IMAP extensions Authenticate demands, in the
// order a refusal names them. CONDSTORE is what the envelope-cache validation
// ladder patches through (RFC 7162); UIDPLUS is what the triage paths' UID
// EXPUNGE and the drafts save rely on (RFC 4315). ADR-0030 records the
// requirement and why v2.0 ships it without a fallback.
var requiredExtensions = []struct {
	cap  goimap.Cap
	name string
}{
	{goimap.CapCondStore, "CONDSTORE"},
	{goimap.CapUIDPlus, "UIDPLUS"},
}

// missingExtensions returns the display names of the required extensions caps
// does not carry, so a refusal names exactly what the server lacks.
func missingExtensions(caps goimap.CapSet) []string {
	var missing []string
	for _, ext := range requiredExtensions {
		if !caps.Has(ext.cap) {
			missing = append(missing, ext.name)
		}
	}
	return missing
}

// Authenticate dials the mail server, logs in as username, verifies the server
// carries the required extensions, and closes the connection. It returns
// ErrInvalidCredentials for a rejected LOGIN, ErrUnsupportedServer when the
// server lacks a required extension (the wrapped error names which), and
// ErrUnreachable for any transport failure — including one during the
// capability read, which is a server that cannot be asked rather than one that
// answered no. A cancelled context is returned as-is.
func (a *Authenticator) Authenticate(ctx context.Context, username, password string) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	c, err := a.dial(a.cfg)
	if err != nil {
		return fmt.Errorf("%w: %w", ErrUnreachable, err)
	}
	if err := c.Login(username, password); err != nil {
		if errors.Is(err, imap.ErrAuth) {
			return fmt.Errorf("%w: %w", ErrInvalidCredentials, err)
		}
		return fmt.Errorf("%w: %w", ErrUnreachable, err)
	}
	caps, err := c.Capabilities(ctx)
	if err != nil {
		// The credentials are proven but the connection cannot be asked what the
		// server supports, so the protocol state is unknown: close rather than
		// logout, exactly as a LOGIN that fails mid-command does.
		_ = c.Close()
		return fmt.Errorf("%w: %w", ErrUnreachable, err)
	}
	// Announce the client identity when the server advertises RFC 2971's ID.
	// The capability set is in hand, so the announcement costs no extra probe.
	// Purely informational: an ID failure says nothing about proven
	// credentials, and this package has no logger to tell.
	if caps.Has(goimap.CapID) {
		_ = c.Identify(ctx, caps)
	}
	if missing := missingExtensions(caps); len(missing) > 0 {
		// The credentials are proven; the server is not supported. The connection
		// is still healthy, so it is logged out gracefully like the success path.
		_ = c.Logout()
		return fmt.Errorf("%w: missing %s", ErrUnsupportedServer, strings.Join(missing, ", "))
	}
	// The credentials are already proven; a failure to tear the socket down
	// afterwards does not change that, so it is not surfaced.
	_ = c.Logout()
	return nil
}
