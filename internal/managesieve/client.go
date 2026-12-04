// Package managesieve is the webmail's ManageSieve (RFC 5804) access layer. It
// dials the configured server over implicit TLS or STARTTLS, authenticates with
// SASL PLAIN or LOGIN (through the pinned go-sasl), and exposes the script
// operations the filter editor needs: LISTSCRIPTS, GETSCRIPT, PUTSCRIPT,
// SETACTIVE, CHECKSCRIPT and DELETESCRIPT.
//
// The protocol is implemented directly rather than through a third-party client
// so the wire surface stays small and auditable; Conn is the narrow interface a
// library client could replace later.
package managesieve

import (
	"bufio"
	"context"
	"crypto/tls"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"net"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/emersion/go-sasl"
)

// DefaultPort is the IANA-registered ManageSieve port. The server is expected
// to speak implicit TLS on it (RFC 5804 §1.8 recommends 4190 for TLS).
const DefaultPort = 4190

// TLS mode names, mirroring the imap.tls_mode values.
const (
	// TLSImplicit wraps the connection in TLS before the greeting is read.
	TLSImplicit = "implicit"
	// TLSStartTLS connects in the clear and upgrades with STARTTLS.
	TLSStartTLS = "starttls"
	// TLSNone connects in the clear and never encrypts. Credentials cross the
	// wire in the clear, so it is for loopback development only.
	TLSNone = "none"
)

const (
	// dialTimeout bounds a dial and TLS handshake when Config.Dialer is nil.
	dialTimeout = 10 * time.Second
	// defaultTimeout bounds a single command exchange when Config.Timeout is 0.
	defaultTimeout = 30 * time.Second
	// maxLineLength bounds one protocol line, so a server that never sends a
	// newline cannot grow the read buffer without limit.
	maxLineLength = 64 << 10
	// maxCapabilityLines bounds a greeting or CAPABILITY block.
	maxCapabilityLines = 128
	// maxScriptBytes bounds a script fetched into memory. Pigeonhole's default
	// sieve_max_script_size is 100 KiB; this leaves headroom without allowing an
	// unbounded literal.
	maxScriptBytes = 4 << 20
)

// Sentinel errors. A transport-level failure is wrapped with ErrConn so a
// caller (or the Manager) can tell a dead connection from a server refusal and
// reconnect.
var (
	// ErrDial reports that the connection could not be established.
	ErrDial = errors.New("managesieve: cannot reach server")
	// ErrAuth reports that the server rejected the credentials or offered no
	// supported SASL mechanism.
	ErrAuth = errors.New("managesieve: authentication failed")
	// ErrConn reports a transport failure on an established connection.
	ErrConn = errors.New("managesieve: connection failed")
	// ErrProtocol reports a malformed or unexpected server response, or a
	// command issued on a connection that is not in the required state.
	ErrProtocol = errors.New("managesieve: protocol error")
	// ErrTooLarge reports a server response or script that exceeds the client's
	// bounds.
	ErrTooLarge = errors.New("managesieve: response too large")
	// ErrScriptName reports a script name a Sieve quoted string cannot carry: an
	// embedded CR, LF or NUL would end the command line early and desynchronise
	// the session, which is cached per account and reused by the next request.
	ErrScriptName = errors.New("managesieve: script name must not contain a line break or a NUL")
)

// ServerError is a NO or BYE reply from the server. The manager of a mutation
// can inspect its response code (via ResponseCode) to distinguish, for example,
// a missing script from a transient failure.
type ServerError struct {
	// Response is the server's response line, verbatim.
	Response string
}

func (e *ServerError) Error() string { return "managesieve: server refused: " + e.Response }

// ResponseCode returns the parenthesised response code (the text up to the
// first space or closing parenthesis), e.g. "NONEXISTENT", "ACTIVE" or
// "QUOTA/MAXSCRIPTS", or "" when the response carries none. RFC 5804 §1.3
// defines the form `NO (CODE) "text"`.
func (e *ServerError) ResponseCode() string {
	_, rest, ok := strings.Cut(e.Response, "(")
	if !ok {
		return ""
	}
	rest = strings.TrimLeft(rest, " ")
	end := strings.IndexAny(rest, " )")
	if end < 0 {
		return rest
	}
	return rest[:end]
}

// Capabilities is the capability set the server advertised in its greeting (or
// a later CAPABILITY exchange), keyed by upper-cased name.
type Capabilities struct {
	raw map[string]string
}

// Get returns the value of the named capability (upper-cased), or "".
func (c Capabilities) Get(name string) string { return c.raw[strings.ToUpper(name)] }

// Has reports whether the named capability was advertised.
func (c Capabilities) Has(name string) bool {
	_, ok := c.raw[strings.ToUpper(name)]
	return ok
}

// SASLMechanisms returns the SASL mechanisms the server advertised, upper-cased.
func (c Capabilities) SASLMechanisms() []string {
	value := c.Get("SASL")
	if value == "" {
		return nil
	}
	return strings.Fields(strings.ToUpper(value))
}

// SieveExtensions returns the Sieve extensions the server advertised in its
// SIEVE capability, in the order advertised. This is the baseline a rule
// builder can rely on.
func (c Capabilities) SieveExtensions() []string {
	value := c.Get("SIEVE")
	if value == "" {
		return nil
	}
	return strings.Fields(value)
}

// ScriptInfo describes one script in a LISTSCRIPTS response: its name and
// whether it is the active script. At most one script per account is active.
type ScriptInfo struct {
	Name   string
	Active bool
}

// Config describes the server a Client connects to. It carries no credentials:
// Dial takes them per connection, so one credential is never shared between
// accounts.
type Config struct {
	// Host is the ManageSieve server hostname. Required.
	Host string
	// Port is the listener port; DefaultPort (4190) is used when zero.
	Port int
	// TLSMode is TLSImplicit, TLSStartTLS or TLSNone. The zero value is treated
	// as TLSImplicit, matching the IMAP wrapper's secure default.
	TLSMode string
	// TLSConfig overrides the TLS settings. When nil, or when its ServerName is
	// empty, the host is verified against the system roots and MinVersion is
	// pinned to TLS 1.3.
	TLSConfig *tls.Config
	// Dialer overrides the network dialer.
	Dialer *net.Dialer
	// Timeout bounds a single command exchange. Zero selects a sensible
	// default.
	Timeout time.Duration
}

// Conn is the narrow, swappable ManageSieve operation surface. *Client
// implements it over the socket; the Manager hands one out per account. The
// interface deliberately holds no connect/auth handshake, so a replacement can
// be a thin adapter over another library client.
type Conn interface {
	// Capabilities returns the server's advertised capabilities.
	Capabilities() Capabilities
	// ListScripts returns every script, flagging the active one.
	ListScripts(ctx context.Context) ([]ScriptInfo, error)
	// GetScript returns the content of the named script.
	GetScript(ctx context.Context, name string) (string, error)
	// PutScript stores name with content, reporting any validation warnings the
	// server returned alongside its acceptance.
	PutScript(ctx context.Context, name, content string) (warnings string, err error)
	// SetActive makes the named script active; an empty name deactivates all.
	SetActive(ctx context.Context, name string) error
	// CheckScript validates content without storing it, returning warnings.
	CheckScript(ctx context.Context, content string) (warnings string, err error)
	// DeleteScript removes the named script.
	DeleteScript(ctx context.Context, name string) error
	// Logout sends LOGOUT and closes the connection.
	Logout(ctx context.Context) error
	// Close closes the connection immediately.
	Close() error
}

// Client is a single authenticated ManageSieve connection. Its methods are safe
// for concurrent use: a mutex serializes whole command exchanges, so two
// requests on one pooled connection cannot interleave commands. A Client is
// single-use; after Close (or a transport failure) it must not be reused.
type Client struct {
	conn net.Conn
	br   *bufio.Reader
	bw   *bufio.Writer

	addr    string
	timeout time.Duration
	caps    Capabilities

	mu sync.Mutex
}

// Dial connects to cfg, negotiates TLS, reads the greeting's capability block
// and authenticates with the supplied credentials. A rejected login returns an
// error matching ErrAuth; an unreachable server matches ErrDial.
func Dial(ctx context.Context, cfg Config, username, password string) (*Client, error) {
	if cfg.Host == "" {
		return nil, fmt.Errorf("%w: host is empty", ErrDial)
	}
	addr := net.JoinHostPort(cfg.Host, strconv.Itoa(cfg.port()))
	raw, err := cfg.dialer().DialContext(ctx, "tcp", addr)
	if err != nil {
		return nil, fmt.Errorf("%w: %s: %w", ErrDial, addr, err)
	}

	conn := raw
	mode := cfg.tlsMode()
	if mode == TLSImplicit {
		tconn := tls.Client(raw, cfg.tlsConfig())
		if err := tconn.HandshakeContext(ctx); err != nil {
			_ = raw.Close()
			return nil, fmt.Errorf("%w: %s: tls: %w", ErrDial, addr, err)
		}
		conn = tconn
	}

	c := &Client{
		conn:    conn,
		br:      bufio.NewReader(conn),
		bw:      bufio.NewWriter(conn),
		addr:    addr,
		timeout: cfg.timeout(),
	}
	if err := c.readCapabilities(ctx); err != nil {
		_ = c.Close()
		return nil, err
	}
	if mode == TLSStartTLS {
		if err := c.startTLS(ctx, cfg); err != nil {
			_ = c.Close()
			return nil, err
		}
	}
	if err := c.authenticate(ctx, username, password); err != nil {
		_ = c.Close()
		return nil, err
	}
	return c, nil
}

// Capabilities returns the capabilities from the most recent greeting or
// STARTTLS re-negotiation.
func (c *Client) Capabilities() Capabilities { return c.caps }

// startTLS upgrades the connection after STARTTLS and re-reads the capability
// block, which RFC 5804 §2.2 requires the server to re-issue.
func (c *Client) startTLS(ctx context.Context, cfg Config) error {
	if !c.caps.Has("STARTTLS") {
		return fmt.Errorf("%w: server does not advertise STARTTLS", ErrProtocol)
	}
	if err := c.writeLine(ctx, "STARTTLS"); err != nil {
		return err
	}
	line, err := c.readLine(ctx)
	if err != nil {
		return err
	}
	if err := statusResult(line); err != nil {
		return err
	}
	tconn := tls.Client(c.conn, cfg.tlsConfig())
	if err := tconn.HandshakeContext(ctx); err != nil {
		return fmt.Errorf("%w: %s: tls: %w", ErrConn, c.addr, err)
	}
	c.conn = tconn
	c.br = bufio.NewReader(tconn)
	c.bw = bufio.NewWriter(tconn)
	return c.readCapabilities(ctx)
}

// authenticate runs the SASL exchange, preferring PLAIN and falling back to
// LOGIN from the mechanisms the server advertised.
func (c *Client) authenticate(ctx context.Context, username, password string) error {
	mechs := c.caps.SASLMechanisms()
	var client sasl.Client
	switch {
	case slicesContains(mechs, sasl.Plain):
		client = sasl.NewPlainClient("", username, password)
	case slicesContains(mechs, sasl.Login):
		client = sasl.NewLoginClient(username, password)
	default:
		return fmt.Errorf("%w: server offers no PLAIN or LOGIN mechanism (SASL=%q)", ErrAuth, strings.Join(mechs, " "))
	}
	if err := c.saslExchange(ctx, client); err != nil {
		return fmt.Errorf("%w: %s: %w", ErrAuth, c.addr, err)
	}
	return nil
}

// saslExchange drives a SASL client through the RFC 5804 §2.1 AUTHENTICATE
// exchange. When the server advertises SASL-IR (RFC 4959) the mechanism's
// initial response rides on the AUTHENTICATE line; otherwise the server's
// challenge requests it, and later challenges are answered in turn.
func (c *Client) saslExchange(ctx context.Context, client sasl.Client) error {
	mech, ir, err := client.Start()
	if err != nil {
		return err
	}
	// RFC 5804 §2.1 permits an initial response on the AUTHENTICATE line only
	// when the server advertises SASL-IR (RFC 4959); without it the server sends
	// an empty challenge that requests the initial response.
	useIR := ir != nil && c.caps.Has("SASL-IR")
	line := "AUTHENTICATE " + quote(mech)
	if useIR {
		line += " " + quote(base64.StdEncoding.EncodeToString(ir))
	}
	if err := c.writeLine(ctx, line); err != nil {
		return err
	}

	var pendingIR []byte
	if !useIR {
		pendingIR = ir
	}
	for {
		resp, err := c.readLine(ctx)
		if err != nil {
			return err
		}
		if isOK(resp) {
			return nil
		}
		if isStatus(resp, "NO") || isStatus(resp, "BYE") {
			return &ServerError{Response: resp}
		}
		var out []byte
		if pendingIR != nil {
			// The first challenge after a no-IR AUTHENTICATE asks for the
			// initial response; send it verbatim.
			out = pendingIR
			pendingIR = nil
		} else {
			challenge := strings.TrimSpace(unquote(resp))
			decoded, err := base64.StdEncoding.DecodeString(challenge)
			if err != nil {
				return fmt.Errorf("%w: malformed SASL challenge %q", ErrProtocol, resp)
			}
			out, err = client.Next(decoded)
			if err != nil {
				return err
			}
		}
		if err := c.writeLine(ctx, quote(base64.StdEncoding.EncodeToString(out))); err != nil {
			return err
		}
	}
}

// ListScripts issues LISTSCRIPTS and returns the scripts it named.
func (c *Client) ListScripts(ctx context.Context) ([]ScriptInfo, error) {
	c.mu.Lock()
	defer c.mu.Unlock()

	if err := c.writeLine(ctx, "LISTSCRIPTS"); err != nil {
		return nil, err
	}
	var scripts []ScriptInfo
	for i := 0; ; i++ {
		if i >= maxCapabilityLines {
			return nil, fmt.Errorf("%w: LISTSCRIPTS response too long", ErrTooLarge)
		}
		line, err := c.readLine(ctx)
		if err != nil {
			return nil, err
		}
		if isOK(line) {
			return scripts, nil
		}
		if isStatus(line, "NO") || isStatus(line, "BYE") {
			return nil, &ServerError{Response: line}
		}
		info, err := parseScriptLine(line)
		if err != nil {
			return nil, err
		}
		scripts = append(scripts, info)
	}
}

// GetScript issues GETSCRIPT for name and returns its content.
func (c *Client) GetScript(ctx context.Context, name string) (string, error) {
	if err := checkScriptName(name); err != nil {
		return "", err
	}
	c.mu.Lock()
	defer c.mu.Unlock()

	if err := c.writeLine(ctx, "GETSCRIPT "+quote(name)); err != nil {
		return "", err
	}
	content, err := c.readLiteral(ctx)
	if err != nil {
		return "", err
	}
	return content, nil
}

// PutScript stores name with content, returning any warnings the server sent
// with its OK (WARNINGS) reply. A validation failure is a *ServerError.
func (c *Client) PutScript(ctx context.Context, name, content string) (string, error) {
	if err := checkScriptName(name); err != nil {
		return "", err
	}
	c.mu.Lock()
	defer c.mu.Unlock()

	return c.putOrCheck(ctx, "PUTSCRIPT "+quote(name), content)
}

// CheckScript validates content without storing it, returning warnings.
func (c *Client) CheckScript(ctx context.Context, content string) (string, error) {
	c.mu.Lock()
	defer c.mu.Unlock()

	return c.putOrCheck(ctx, "CHECKSCRIPT", content)
}

// putOrCheck sends a command whose final argument is a non-synchronizing script
// literal and returns the warnings from the OK (WARNINGS) reply, if any.
func (c *Client) putOrCheck(ctx context.Context, command, content string) (string, error) {
	c.setDeadline(ctx)
	head := fmt.Sprintf("%s {%d+}\r\n", command, len(content))
	if err := c.writeRaw(ctx, head, content, "\r\n"); err != nil {
		return "", err
	}
	line, err := c.readLine(ctx)
	if err != nil {
		return "", err
	}
	if err := statusResult(line); err != nil {
		return "", err
	}
	return warningsFromOK(line), nil
}

// SetActive makes the named script active; an empty name deactivates all.
func (c *Client) SetActive(ctx context.Context, name string) error {
	if err := checkScriptName(name); err != nil {
		return err
	}
	c.mu.Lock()
	defer c.mu.Unlock()

	if err := c.writeLine(ctx, "SETACTIVE "+quote(name)); err != nil {
		return err
	}
	line, err := c.readLine(ctx)
	if err != nil {
		return err
	}
	return statusResult(line)
}

// DeleteScript removes the named script.
func (c *Client) DeleteScript(ctx context.Context, name string) error {
	if err := checkScriptName(name); err != nil {
		return err
	}
	c.mu.Lock()
	defer c.mu.Unlock()

	if err := c.writeLine(ctx, "DELETESCRIPT "+quote(name)); err != nil {
		return err
	}
	line, err := c.readLine(ctx)
	if err != nil {
		return err
	}
	return statusResult(line)
}

// Logout sends LOGOUT and closes the connection.
func (c *Client) Logout(ctx context.Context) error {
	c.mu.Lock()
	defer c.mu.Unlock()

	if err := c.writeLine(ctx, "LOGOUT"); err != nil {
		_ = c.Close()
		return err
	}
	if _, err := c.readLine(ctx); err != nil {
		_ = c.Close()
		return err
	}
	return c.Close()
}

// Close closes the connection immediately, without a LOGOUT. It is safe to call
// after Logout or a failed Dial.
func (c *Client) Close() error {
	if c.conn == nil {
		return nil
	}
	if err := c.conn.Close(); err != nil {
		return fmt.Errorf("managesieve: close %s: %w", c.addr, err)
	}
	return nil
}

// noop issues NOOP as a liveness probe on a reused connection.
func (c *Client) noop(ctx context.Context) error {
	c.mu.Lock()
	defer c.mu.Unlock()

	if err := c.writeLine(ctx, "NOOP"); err != nil {
		return err
	}
	line, err := c.readLine(ctx)
	if err != nil {
		return err
	}
	return statusResult(line)
}

// readCapabilities reads a capability block up to and including its terminating
// OK line, storing the result. It is used for the greeting and after STARTTLS.
func (c *Client) readCapabilities(ctx context.Context) error {
	raw := make(map[string]string)
	for i := 0; ; i++ {
		if i >= maxCapabilityLines {
			return fmt.Errorf("%w: capability block too long", ErrProtocol)
		}
		line, err := c.readLine(ctx)
		if err != nil {
			return err
		}
		if isOK(line) {
			c.caps = Capabilities{raw: raw}
			return nil
		}
		if isStatus(line, "NO") || isStatus(line, "BYE") {
			return &ServerError{Response: line}
		}
		if name, value := parseCapabilityLine(line); name != "" {
			raw[strings.ToUpper(name)] = value
		}
	}
}

// readLiteral reads a `{N}` response literal and its trailing CRLF, then
// consumes the OK line that terminates the response.
func (c *Client) readLiteral(ctx context.Context) (string, error) {
	line, err := c.readLine(ctx)
	if err != nil {
		return "", err
	}
	n, ok := parseLiteralLength(line)
	if !ok {
		return "", responseError(line)
	}
	if n < 0 || n > maxScriptBytes {
		return "", fmt.Errorf("%w: %d byte literal", ErrTooLarge, n)
	}
	buf := make([]byte, n)
	if _, err := io.ReadFull(c.br, buf); err != nil {
		return "", fmt.Errorf("%w: %s: read literal: %w", ErrConn, c.addr, err)
	}
	// The literal body is followed by CRLF, then the OK line.
	if _, err := c.readLine(ctx); err != nil {
		return "", err
	}
	status, err := c.readLine(ctx)
	if err != nil {
		return "", err
	}
	if err := statusResult(status); err != nil {
		return "", err
	}
	return string(buf), nil
}

// writeLine writes one CRLF-terminated command line.
func (c *Client) writeLine(ctx context.Context, line string) error {
	return c.writeRaw(ctx, line, "\r\n")
}

// writeRaw writes the parts to the buffered writer and flushes them.
func (c *Client) writeRaw(ctx context.Context, parts ...string) error {
	c.setDeadline(ctx)
	for _, p := range parts {
		if _, err := c.bw.WriteString(p); err != nil {
			return fmt.Errorf("%w: %s: write: %w", ErrConn, c.addr, err)
		}
	}
	if err := c.bw.Flush(); err != nil {
		return fmt.Errorf("%w: %s: flush: %w", ErrConn, c.addr, err)
	}
	return nil
}

// readLine reads one CRLF-terminated line and returns it without the terminator.
// The read is bounded to maxLineLength bytes so a non-compliant server that
// never sends a newline cannot grow the buffer without limit.
func (c *Client) readLine(ctx context.Context) (string, error) {
	c.setDeadline(ctx)
	var b strings.Builder
	for b.Len() <= maxLineLength {
		ch, err := c.br.ReadByte()
		if err != nil {
			return "", fmt.Errorf("%w: %s: read: %w", ErrConn, c.addr, err)
		}
		if ch == '\n' {
			return strings.TrimRight(b.String(), "\r\n"), nil
		}
		b.WriteByte(ch)
	}
	return "", fmt.Errorf("%w: response line exceeds %d bytes", ErrTooLarge, maxLineLength)
}

// setDeadline arms the socket deadline for one operation, bounded by both the
// configured timeout and the context's deadline.
func (c *Client) setDeadline(ctx context.Context) {
	deadline := time.Now().Add(c.timeout)
	if dl, ok := ctx.Deadline(); ok && dl.Before(deadline) {
		deadline = dl
	}
	_ = c.conn.SetDeadline(deadline)
}

// port returns the configured port, defaulting to DefaultPort.
func (cfg Config) port() int {
	if cfg.Port != 0 {
		return cfg.Port
	}
	return DefaultPort
}

// tlsMode returns the configured TLS mode, defaulting to implicit TLS.
func (cfg Config) tlsMode() string {
	if cfg.TLSMode == "" {
		return TLSImplicit
	}
	return cfg.TLSMode
}

// dialer returns the configured dialer, defaulting to one with a dial timeout.
func (cfg Config) dialer() *net.Dialer {
	if cfg.Dialer != nil {
		return cfg.Dialer
	}
	return &net.Dialer{Timeout: dialTimeout}
}

// timeout returns the configured command timeout, defaulting to
// defaultTimeout.
func (cfg Config) timeout() time.Duration {
	if cfg.Timeout > 0 {
		return cfg.Timeout
	}
	return defaultTimeout
}

// tlsConfig returns a copy of the configured TLS settings with ServerName
// defaulted to the host and MinVersion pinned to TLS 1.3, so certificate
// verification works without the caller setting it and a future change to Go's
// default cannot weaken the connection.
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

// statusResult turns an OK line into nil, a NO/BYE line into a *ServerError,
// and anything else into a protocol error.
func statusResult(line string) error {
	switch {
	case isOK(line):
		return nil
	case isStatus(line, "NO"), isStatus(line, "BYE"):
		return &ServerError{Response: line}
	default:
		return fmt.Errorf("%w: unexpected response %q", ErrProtocol, line)
	}
}

// responseError builds the error for a response that should have been a literal
// but was not.
func responseError(line string) error {
	if isStatus(line, "NO") || isStatus(line, "BYE") {
		return &ServerError{Response: line}
	}
	return fmt.Errorf("%w: expected a literal, got %q", ErrProtocol, line)
}

// warningsFromOK extracts the quoted text of an `OK (WARNINGS) "..."` reply, or
// "" for a bare OK or "Script stored/updated" reply.
func warningsFromOK(line string) string {
	rest, ok := strings.CutPrefix(line, "OK (WARNINGS)")
	if !ok {
		return ""
	}
	return strings.TrimSpace(unquote(strings.TrimSpace(rest)))
}

// parseScriptLine parses one LISTSCRIPTS line: a quoted script name optionally
// followed by the ACTIVE marker.
func parseScriptLine(line string) (ScriptInfo, error) {
	line = strings.TrimSpace(line)
	end := closingQuote(line)
	if end < 0 {
		return ScriptInfo{}, fmt.Errorf("%w: malformed LISTSCRIPTS line %q", ErrProtocol, line)
	}
	info := ScriptInfo{Name: unquote(line[:end+1])}
	rest := strings.ToUpper(strings.TrimSpace(line[end+1:]))
	if rest == "ACTIVE" {
		info.Active = true
	} else if rest != "" {
		return ScriptInfo{}, fmt.Errorf("%w: malformed LISTSCRIPTS line %q", ErrProtocol, line)
	}
	return info, nil
}

// parseLiteralLength parses a `{N}` or `{N+}` literal marker.
func parseLiteralLength(line string) (int, bool) {
	line = strings.TrimSpace(line)
	inner, ok := strings.CutPrefix(line, "{")
	if !ok {
		return 0, false
	}
	inner, ok = strings.CutSuffix(inner, "}")
	if !ok {
		return 0, false
	}
	inner, _ = strings.CutSuffix(inner, "+")
	n, err := strconv.Atoi(inner)
	if err != nil || n < 0 {
		return 0, false
	}
	return n, true
}

// parseCapabilityLine splits a capability line into its (unquoted) name and
// decoded value, tolerating a bare, unquoted token.
func parseCapabilityLine(line string) (name, value string) {
	line = strings.TrimSpace(line)
	if line == "" {
		return "", ""
	}
	if line[0] != '"' {
		head, rest, _ := strings.Cut(line, " ")
		return head, parseCapabilityValue(rest)
	}
	end := closingQuote(line)
	if end < 0 {
		return "", ""
	}
	name = unquote(line[:end+1])
	return name, parseCapabilityValue(line[end+1:])
}

// parseCapabilityValue decodes a capability value. RFC 5804 renders the value
// as one or more quoted strings (a bare atom is tolerated), so a server may
// split it — e.g. `"SASL" "PLAIN" "LOGIN"` or `"SIEVE" "fileinto"
// "imap4flags"`. The decoded segments are joined with single spaces so
// SASLMechanisms and SieveExtensions can tokenize the whole value.
func parseCapabilityValue(s string) string {
	s = strings.TrimSpace(s)
	var parts []string
	for len(s) > 0 {
		if s[0] == '"' {
			end := closingQuote(s)
			if end < 0 {
				parts = append(parts, unquote(s))
				break
			}
			parts = append(parts, unquote(s[:end+1]))
			s = strings.TrimSpace(s[end+1:])
			continue
		}
		head, rest, _ := strings.Cut(s, " ")
		parts = append(parts, head)
		s = strings.TrimSpace(rest)
	}
	return strings.Join(parts, " ")
}

// closingQuote returns the index of the unescaped closing quote of a quoted
// string starting at index 0, or -1.
func closingQuote(s string) int {
	escaped := false
	for i := 1; i < len(s); i++ {
		if escaped {
			escaped = false
			continue
		}
		switch s[i] {
		case '\\':
			escaped = true
		case '"':
			return i
		}
	}
	return -1
}

// unquote removes surrounding quotes and backslash escapes, passing a
// non-quoted string through unchanged.
func unquote(s string) string {
	if len(s) < 2 || s[0] != '"' || s[len(s)-1] != '"' {
		return s
	}
	var b strings.Builder
	b.Grow(len(s) - 2)
	escaped := false
	for i := 1; i < len(s)-1; i++ {
		if escaped {
			b.WriteByte(s[i])
			escaped = false
		} else if s[i] == '\\' {
			escaped = true
		} else {
			b.WriteByte(s[i])
		}
	}
	return b.String()
}

// quote renders s as an RFC 5804 quoted string, escaping backslash and
// double-quote and dropping CR, LF and NUL. The escape keeps an embedded quote
// inside the string; the drop is the backstop that keeps a caller which skips
// checkScriptName from splitting the command line in two, since RFC 5804 quoted
// strings can carry no line terminator and no NUL. Callers that build a script
// name still validate it first, so the drop never changes a name that is sent.
func quote(s string) string {
	s = strings.NewReplacer("\r", "", "\n", "", "\x00", "").Replace(s)
	return `"` + strings.NewReplacer(`\`, `\\`, `"`, `\"`).Replace(s) + `"`
}

// checkScriptName rejects a name the protocol cannot carry in one quoted string
// before the command line is built, so the refusal costs the shared connection
// nothing. It mirrors BuildScript's rejection of a line break inside a Sieve
// string: the two quoting paths apply one rule. A name only trimmed of edge
// whitespace is the handler's business and is accepted here.
func checkScriptName(name string) error {
	if strings.ContainsAny(name, "\r\n\x00") {
		return ErrScriptName
	}
	return nil
}

// isOK reports whether line is an OK status response.
func isOK(line string) bool { return isStatus(line, "OK") }

// isStatus reports whether line is a status response with the given code as a
// distinct token, so a capability named e.g. "NOTIFY" is not read as a NO.
func isStatus(line, code string) bool {
	return line == code ||
		strings.HasPrefix(line, code+" ") ||
		strings.HasPrefix(line, code+"(") ||
		strings.HasPrefix(line, code+" (")
}

// slicesContains reports whether xs contains want.
func slicesContains(xs []string, want string) bool {
	for _, x := range xs {
		if x == want {
			return true
		}
	}
	return false
}
