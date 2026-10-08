// Package smtp submits outgoing messages to the configured SMTP submission
// server using the authenticated user's password. It is the only package that
// speaks SMTP: the HTTP layer builds the message bytes (with internal/compose)
// and this package transmits them.
//
// The password is used only to authenticate the current submission and is
// never logged, stored, or echoed in an error.
package smtp

import (
	"cmp"
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"net"
	"strconv"
	"time"

	"github.com/emersion/go-sasl"
	gosmtp "github.com/emersion/go-smtp"
)

const (
	// DefaultMaxMessageSize caps the raw message bytes when Config.MaxMessageSize
	// is zero.
	DefaultMaxMessageSize int64 = 25 << 20
	// DefaultMaxRecipients caps the envelope recipients when Config.MaxRecipients
	// is zero.
	DefaultMaxRecipients = 100
	// DefaultTimeout bounds one whole submission when Config.Timeout is zero.
	DefaultTimeout = 30 * time.Second
	// DefaultDialTimeout bounds the connection attempt when Config.DialTimeout is
	// zero.
	DefaultDialTimeout = 10 * time.Second
)

// ErrAuth reports that the submission server rejected the session credentials.
var ErrAuth = errors.New("smtp: authentication failed")

// ErrInsecureAuth reports that authentication was refused because the
// connection is not protected by TLS. Sending the password as an AUTH PLAIN or
// AUTH LOGIN exchange over a plaintext connection would expose it to anyone on
// the path, so the client refuses instead.
var ErrInsecureAuth = errors.New("smtp: refusing to authenticate over an unencrypted connection")

// ErrTooLarge reports that the message exceeds the configured or server-advertised
// size limit.
var ErrTooLarge = errors.New("smtp: message exceeds the size limit")

// ErrTooManyRecipients reports that the envelope carries more recipients than
// allowed.
var ErrTooManyRecipients = errors.New("smtp: too many recipients")

// TooManyRecipientsError reports an envelope that carried more recipients than
// the effective cap. It unwraps to ErrTooManyRecipients, so errors.Is keeps
// working, and carries the cap so the HTTP layer can name it in the user-facing
// message.
type TooManyRecipientsError struct {
	// Count is the number of envelope recipients the caller supplied.
	Count int
	// Limit is the effective recipient cap that Count exceeded.
	Limit int
}

// Error renders the violation, naming both the count and the cap.
func (e *TooManyRecipientsError) Error() string {
	return fmt.Sprintf("%s: %d recipients, limit %d", ErrTooManyRecipients, e.Count, e.Limit)
}

// Unwrap exposes the sentinel so errors.Is(err, ErrTooManyRecipients) holds.
func (e *TooManyRecipientsError) Unwrap() error { return ErrTooManyRecipients }

// RecipientError reports one recipient the server refused at RCPT TO, for
// example a relay-denied destination. Recipient is the address as submitted.
type RecipientError struct {
	Recipient string
	Code      int
	Message   string
}

// Error renders the rejection so the HTTP layer can name the recipient.
func (e *RecipientError) Error() string {
	if e.Message == "" {
		return fmt.Sprintf("smtp: recipient %s rejected with code %d", e.Recipient, e.Code)
	}
	return fmt.Sprintf("smtp: recipient %s rejected: %s", e.Recipient, e.Message)
}

// Config describes the submission server and the client-side limits.
type Config struct {
	Host        string
	Port        int
	StartTLS    bool
	DialTimeout time.Duration
	Timeout     time.Duration

	// MaxMessageSize caps the raw message bytes. Zero selects
	// DefaultMaxMessageSize.
	MaxMessageSize int64
	// MaxRecipients caps the envelope recipients. Zero selects
	// DefaultMaxRecipients.
	MaxRecipients int

	// TLSConfig overrides the STARTTLS configuration. A nil value is equivalent
	// to a config whose ServerName is Host.
	TLSConfig *tls.Config
}

// Message is one outgoing SMTP transaction: the envelope plus the raw RFC 5322
// message. Recipients carries To + Cc + Bcc; Data must not contain a Bcc
// header, which is the caller's responsibility (Bcc is an envelope-only
// concept).
type Message struct {
	From       string
	Recipients []string
	Data       []byte
}

// Client submits messages to one submission server. It is stateless and safe
// for concurrent use; each Send opens and closes its own connection. It
// satisfies the server package's Sender seam.
type Client struct {
	cfg Config
}

// NewClient returns a Client for the given submission server.
func NewClient(cfg Config) *Client {
	return &Client{cfg: cfg}
}

// Send authenticates as username and transmits msg. It reports ErrAuth for a
// rejected login, ErrTooManyRecipients or ErrTooLarge for a limit violation,
// and *RecipientError for a refused recipient. Any other failure is wrapped
// with the failing command so the caller can render an actionable message.
func (c *Client) Send(ctx context.Context, username, password string, msg *Message) error {
	if msg == nil {
		return errors.New("smtp: no message to send")
	}
	if msg.From == "" {
		return errors.New("smtp: message has no envelope sender")
	}
	if len(msg.Recipients) == 0 {
		return errors.New("smtp: message has no recipients")
	}

	maxRecipients := cmp.Or(c.cfg.MaxRecipients, DefaultMaxRecipients)
	if len(msg.Recipients) > maxRecipients {
		return &TooManyRecipientsError{Count: len(msg.Recipients), Limit: maxRecipients}
	}
	maxSize := cmp.Or(c.cfg.MaxMessageSize, DefaultMaxMessageSize)
	if int64(len(msg.Data)) > maxSize {
		return fmt.Errorf("%w: %d bytes, limit %d", ErrTooLarge, len(msg.Data), maxSize)
	}

	ctx, cancel := context.WithTimeout(ctx, cmp.Or(c.cfg.Timeout, DefaultTimeout))
	defer cancel()

	conn, err := c.dial(ctx)
	if err != nil {
		return err
	}
	defer conn.Close()

	// Close the connection when the context is done: the go-smtp client's own
	// command timeouts are minutes long, so without this a stalled server would
	// hold the request open past its deadline.
	stop := context.AfterFunc(ctx, func() { _ = conn.Close() })
	defer stop()

	client, err := c.connect(conn)
	if err != nil {
		return err
	}
	defer client.Close()

	if err := c.authenticate(client, username, password); err != nil {
		return err
	}

	if size, ok := client.MaxMessageSize(); ok && int64(len(msg.Data)) > int64(size) {
		return fmt.Errorf("%w: server limit %d bytes", ErrTooLarge, size)
	}

	if err := client.Mail(msg.From, &gosmtp.MailOptions{Size: int64(len(msg.Data))}); err != nil {
		if smtpErr, ok := errors.AsType[*gosmtp.SMTPError](err); ok && smtpErr.Code == 552 {
			return fmt.Errorf("%w: %s", ErrTooLarge, smtpErr.Message)
		}
		return fmt.Errorf("smtp: MAIL FROM <%s>: %w", msg.From, err)
	}
	for _, rcpt := range msg.Recipients {
		if err := client.Rcpt(rcpt, nil); err != nil {
			if smtpErr, ok := errors.AsType[*gosmtp.SMTPError](err); ok {
				return &RecipientError{Recipient: rcpt, Code: smtpErr.Code, Message: smtpErr.Message}
			}
			return fmt.Errorf("smtp: RCPT TO <%s>: %w", rcpt, err)
		}
	}

	w, err := client.Data()
	if err != nil {
		return fmt.Errorf("smtp: DATA: %w", err)
	}
	if _, err := w.Write(msg.Data); err != nil {
		_ = w.Close()
		return fmt.Errorf("smtp: write message: %w", err)
	}
	if err := w.Close(); err != nil {
		return fmt.Errorf("smtp: finish message: %w", err)
	}
	return nil
}

// dial opens the TCP connection to the submission server.
func (c *Client) dial(ctx context.Context) (net.Conn, error) {
	addr := net.JoinHostPort(c.cfg.Host, strconv.Itoa(c.cfg.Port))
	dialer := &net.Dialer{Timeout: cmp.Or(c.cfg.DialTimeout, DefaultDialTimeout)}
	conn, err := dialer.DialContext(ctx, "tcp", addr)
	if err != nil {
		return nil, fmt.Errorf("smtp: connect to %s: %w", addr, err)
	}
	return conn, nil
}

// connect wraps conn in a go-smtp client, upgrading with STARTTLS when
// configured. The go-smtp STARTTLS wrapper sends EHLO, issues STARTTLS, and
// re-EHLOs after the handshake.
func (c *Client) connect(conn net.Conn) (*gosmtp.Client, error) {
	if !c.cfg.StartTLS {
		return gosmtp.NewClient(conn), nil
	}
	client, err := gosmtp.NewClientStartTLS(conn, c.tlsConfig())
	if err != nil {
		return nil, fmt.Errorf("smtp: starttls: %w", err)
	}
	return client, nil
}

// tlsConfig returns the STARTTLS configuration, defaulting ServerName to the
// configured host so certificate verification checks the right name.
func (c *Client) tlsConfig() *tls.Config {
	cfg := &tls.Config{MinVersion: tls.VersionTLS12}
	if c.cfg.TLSConfig != nil {
		cfg = c.cfg.TLSConfig.Clone()
		if cfg.MinVersion == 0 {
			cfg.MinVersion = tls.VersionTLS12
		}
	}
	if cfg.ServerName == "" {
		cfg.ServerName = c.cfg.Host
	}
	return cfg
}

// authenticate logs in with AUTH PLAIN, falling back to LOGIN when the server
// does not advertise PLAIN. It first refuses to proceed unless the connection
// is TLS-protected, so the password is never sent in cleartext. A permanent
// rejection stops the fallback: the credentials are wrong, not the mechanism.
func (c *Client) authenticate(client *gosmtp.Client, username, password string) error {
	if _, ok := client.TLSConnectionState(); !ok {
		return ErrInsecureAuth
	}

	attempts := []struct {
		mech string
		sasl sasl.Client
	}{
		{"PLAIN", sasl.NewPlainClient("", username, password)},
		{"LOGIN", sasl.NewLoginClient(username, password)},
	}

	var lastErr error
	tried := false
	for _, a := range attempts {
		if !client.SupportsAuth(a.mech) {
			continue
		}
		tried = true
		err := client.Auth(a.sasl)
		if err == nil {
			return nil
		}
		lastErr = err
		if smtpErr, ok := errors.AsType[*gosmtp.SMTPError](err); ok && smtpErr.Code >= 530 && smtpErr.Code < 540 {
			break
		}
	}
	if !tried {
		return fmt.Errorf("%w: server advertises no supported mechanism", ErrAuth)
	}
	return fmt.Errorf("%w: %v", ErrAuth, lastErr)
}
