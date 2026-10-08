// Package auth verifies webmail credentials against the user's IMAP server.
//
// Authenticate opens a short-lived implicit-TLS IMAP connection, issues LOGIN,
// and tears it down: the connection exists only long enough to prove the
// credentials are valid, and the caller keeps the accepted password in the
// session vault rather than this connection. Failures are reported through two
// sentinels so the HTTP layer can show one generic "invalid credentials"
// message for a rejected LOGIN but a distinct "cannot reach the mail server"
// message when the network fails, without leaking whether an account exists.
package auth

import (
	"context"
	"errors"
	"fmt"

	"git.assilvestrar.club/lourenco/webmail/internal/imap"
)

// ErrInvalidCredentials reports that the IMAP server rejected the supplied
// username/password pair.
var ErrInvalidCredentials = errors.New("auth: invalid credentials")

// ErrUnreachable reports that the mail server could not be contacted: an
// unknown host, a refused port, a failed TLS handshake, or a transport failure
// during LOGIN.
var ErrUnreachable = errors.New("auth: mail server unreachable")

// client is the subset of *imap.Client Authenticate drives. It is the seam that
// lets unit tests substitute a fake without opening a socket.
type client interface {
	Login(username, password string) error
	Logout() error
	Close() error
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

// Authenticate dials the mail server, logs in as username, and closes the
// connection. It returns ErrInvalidCredentials for a rejected LOGIN and
// ErrUnreachable for any transport failure; a cancelled context is returned
// as-is.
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
	// The credentials are already proven; a failure to tear the socket down
	// afterwards does not change that, so it is not surfaced.
	_ = c.Logout()
	return nil
}
