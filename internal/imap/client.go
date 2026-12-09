// Package imap is Squaresphere's IMAP access layer. It wraps the go-imap/v2
// client with the connection lifecycle the application needs: an implicit-TLS
// dial to the configured server, LOGIN, and a graceful logout or close. It also
// installs the MIME word decoder and the unilateral-data hook point that later
// sync and realtime code build on.
package imap

import (
	"cmp"
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"mime"
	"net"
	"strconv"
	"sync/atomic"
	"time"

	"github.com/emersion/go-imap/v2"
	"github.com/emersion/go-imap/v2/imapclient"
	"github.com/emersion/go-message/charset"
)

// DefaultPort is the implicit-TLS IMAP port. The provided mail server has port
// 143 (plain/STARTTLS) closed, so the wrapper dials TLS on this port unless
// Config.Port overrides it.
const DefaultPort = 993

// dialTimeout bounds the TCP connect and TLS handshake when Config.Dialer is nil.
const dialTimeout = 10 * time.Second

// ErrDial reports that the connection to the IMAP server could not be
// established: an unknown host, a refused port, or a failed TLS handshake. The
// wrapped error carries the underlying transport detail.
var ErrDial = errors.New("imap: cannot reach server")

// ErrAuth reports that the server rejected the supplied credentials. The
// wrapped error carries the server's status response.
var ErrAuth = errors.New("imap: authentication failed")

// IDData is one RFC 2971 client identity. It is the go-imap type, aliased so
// callers configure an identity without importing the wire package.
type IDData = imap.IDData

// Config describes the server a Client connects to. It deliberately carries no
// credentials: Login takes them per connection, so a pool can hold several
// connections for one account without duplicating secrets in configuration.
type Config struct {
	// Host is the IMAP server hostname, e.g. "mail.example.org". Required.
	Host string
	// Port is the implicit-TLS port; DefaultPort is used when zero.
	Port int
	// TLSConfig overrides the TLS settings. When nil, or when its ServerName is
	// empty, the host is verified against the system roots.
	TLSConfig *tls.Config
	// Dialer overrides the network dialer; a dialer with a 10s timeout is used
	// when nil.
	Dialer *net.Dialer
	// UnilateralDataHandler is the hook point for unsolicited server updates
	// (EXISTS/EXPUNGE/FETCH). The client invokes it on an arbitrary goroutine and
	// blocks that goroutine while it runs, so slow work must be buffered, e.g.
	// handed to a channel. A nil handler ignores unsolicited data.
	UnilateralDataHandler *imapclient.UnilateralDataHandler
	// ID is the client identity announced after LOGIN when the server advertises
	// RFC 2971's ID extension (Identify). A zero Name announces nothing.
	ID IDData
	// WireDebug, when non-nil, receives the raw IMAP wire — both directions —
	// for every connection dialed with this config, through the library's
	// DebugWriter hook. Production passes a redacting, debug-level writer (see
	// NewWireDebugWriter); nil is the default and logs nothing.
	WireDebug io.Writer
}

// Client is a single IMAP connection created by Dial.
type Client struct {
	c    *imapclient.Client
	addr string
	// id is the identity Identify announces when the server advertises RFC
	// 2971's ID extension. Set once by Dial; read-only afterwards.
	id IDData
	// broken records that a bounded wait gave up on a command while its reply
	// was still owed. IMAP replies cannot be cancelled: the abandoned reply (or
	// the rest of a half-read literal) is still in the reader, so the next
	// command on this connection would read it as its own answer. The pool
	// discards a connection marked broken instead of pooling it.
	broken atomic.Bool
	// log receives the record for a command that panicked or was abandoned. The
	// pool sets it from its own logger; nil falls back to slog.Default.
	log *slog.Logger
}

// markBroken records that a command was abandoned mid-flight, leaving the
// connection in an unknown protocol state.
func (c *Client) markBroken() { c.broken.Store(true) }

// isBroken reports whether a command was abandoned mid-flight on this
// connection, so it must not be reused.
func (c *Client) isBroken() bool { return c.broken.Load() }

// logger returns the logger for this connection's failure records.
func (c *Client) logger() *slog.Logger { return cmp.Or(c.log, slog.Default()) }

// Dial opens an implicit-TLS connection to cfg.Host:cfg.Port and reads the
// server greeting. It does not authenticate; call Login next.
func Dial(cfg Config) (*Client, error) {
	if cfg.Host == "" {
		return nil, fmt.Errorf("%w: host is empty", ErrDial)
	}
	addr := net.JoinHostPort(cfg.Host, strconv.Itoa(cfg.port()))

	c, err := imapclient.DialTLS(addr, &imapclient.Options{
		TLSConfig:             cfg.tlsConfig(),
		Dialer:                cfg.dialer(),
		WordDecoder:           WordDecoder(),
		UnilateralDataHandler: cfg.UnilateralDataHandler,
		DebugWriter:           cfg.WireDebug,
	})
	if err != nil {
		return nil, fmt.Errorf("%w: %s: %w", ErrDial, addr, err)
	}
	return &Client{c: c, addr: addr, id: cfg.ID}, nil
}

// Login authenticates the connection with the IMAP LOGIN command. On failure it
// closes the connection and returns an error matching ErrAuth when the server
// rejected the LOGIN, or ErrDial when the connection failed mid-command.
func (c *Client) Login(username, password string) error {
	if err := c.c.Login(username, password).Wait(); err != nil {
		_ = c.Close()
		if _, ok := errors.AsType[*imap.Error](err); ok {
			return fmt.Errorf("%w: %s: %w", ErrAuth, c.addr, err)
		}
		return fmt.Errorf("%w: %s: %w", ErrDial, c.addr, err)
	}
	return nil
}

// Logout sends LOGOUT and closes the connection. The Client must not be reused
// afterwards. A failure to tear down the socket after the server accepted
// LOGOUT (for example a server that closes its side first) is not reported: the
// session has already ended.
func (c *Client) Logout() error {
	if err := c.c.Logout().Wait(); err != nil {
		_ = c.Close()
		return fmt.Errorf("imap: logout %s: %w", c.addr, err)
	}
	_ = c.Close()
	return nil
}

// Close closes the connection immediately, without a LOGOUT. It is safe to call
// after Logout or after a failed Login.
func (c *Client) Close() error {
	if err := c.c.Close(); err != nil {
		return fmt.Errorf("imap: close %s: %w", c.addr, err)
	}
	return nil
}

// Capabilities returns the server's capability set as one CAPABILITY command
// reports it, bounded by ctx and the pool's default command timeout. It exists
// for the auth layer's required-extension gate, which runs it on the
// short-lived authentication connection after a successful LOGIN; the pooled
// paths keep their own bounded capability probe (Conn.capability). A server
// that answers LOGIN and then stalls on CAPABILITY cannot hold the login
// request open: the wait gives up, closes the connection and returns, exactly
// as every other bounded exchange does.
func (c *Client) Capabilities(ctx context.Context) (imap.CapSet, error) {
	caps, err := boundedValue(ctx, defaultCommandTimeout, c, func() (imap.CapSet, error) {
		return c.c.Capability().Wait()
	})
	if err != nil {
		return nil, fmt.Errorf("imap: capability: %w", err)
	}
	return caps, nil
}

// Identify announces the configured identity (Config.ID) to the server, and is
// a no-op when no identity is configured or caps does not advertise RFC
// 2971's ID. It is how an operator tells this client's sessions from another
// client's in the server's imap_id_log; Dovecot logs the fields it is
// configured to log. The exchange is bounded by ctx and the pool's default
// command timeout, and the reply — the server's own identity, which the app
// does not use — is discarded.
func (c *Client) Identify(ctx context.Context, caps imap.CapSet) error {
	if c.id.Name == "" || !caps.Has(imap.CapID) {
		return nil
	}
	_, err := boundedValue(ctx, defaultCommandTimeout, c, func() (*imap.IDData, error) {
		return c.c.ID(&c.id).Wait()
	})
	if err != nil {
		return fmt.Errorf("imap: id: %w", err)
	}
	return nil
}

// SelectedMailbox returns the name of the mailbox the connection currently has
// selected, or "" when none is selected. It reports the server-confirmed state,
// so it verifies that a reconnect re-SELECTed the mailbox.
func (c *Client) SelectedMailbox() string {
	if mbox := c.c.Mailbox(); mbox != nil {
		return mbox.Name
	}
	return ""
}

// WordDecoder returns the RFC 2047 decoder installed on every connection. It is
// wired to go-message's charset collection, so encoded words in legacy charsets
// (ISO-8859-1, Windows-1252, etc.) decode instead of returning an error.
func WordDecoder() *mime.WordDecoder {
	return &mime.WordDecoder{CharsetReader: charset.Reader}
}

// port returns the configured port, defaulting to DefaultPort.
func (cfg Config) port() int {
	if cfg.Port != 0 {
		return cfg.Port
	}
	return DefaultPort
}

// dialer returns the configured dialer, defaulting to one with a dial timeout.
func (cfg Config) dialer() *net.Dialer {
	if cfg.Dialer != nil {
		return cfg.Dialer
	}
	return &net.Dialer{Timeout: dialTimeout}
}

// tlsConfig returns a copy of the configured TLS settings with ServerName
// defaulted to the host, so certificate verification works without the caller
// having to set it. MinVersion is pinned to TLS 1.3 on both branches so a
// future change to Go's default cannot weaken this connection.
func (cfg Config) tlsConfig() *tls.Config {
	if cfg.TLSConfig == nil {
		return &tls.Config{ServerName: cfg.Host, MinVersion: tls.VersionTLS13}
	}
	clone := cfg.TLSConfig.Clone()
	if clone.ServerName == "" {
		clone.ServerName = cfg.Host
	}
	clone.MinVersion = tls.VersionTLS13
	return clone
}
