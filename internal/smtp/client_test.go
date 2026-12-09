package smtp_test

import (
	"bytes"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"errors"
	"io"
	"log"
	"math/big"
	"net"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/emersion/go-sasl"
	gosmtp "github.com/emersion/go-smtp"

	"git.assilvestrar.club/lourenco/squaresphere/internal/smtp"
)

// recordedEnvelope is one transaction the fake server accepted: the envelope
// the client transmitted plus the raw DATA bytes.
type recordedEnvelope struct {
	From string
	Rcpt []string
	Data []byte
	// Body and UTF8 are what the client declared on MAIL FROM: the BODY=
	// value (empty when none was declared) and the SMTPUTF8 flag.
	Body gosmtp.BodyType
	UTF8 bool
}

// fakeBackend is a minimal go-smtp server backend: it authenticates one
// credential pair over the mechanisms it advertises, refuses the recipients in
// rejectRcpt, and records every accepted transaction.
type fakeBackend struct {
	user       string
	pass       string
	mechanisms []string
	rejectRcpt map[string]string

	mu        sync.Mutex
	authUser  string
	authPass  string
	envelopes []recordedEnvelope
}

func (b *fakeBackend) NewSession(*gosmtp.Conn) (gosmtp.Session, error) {
	return &fakeSession{be: b}, nil
}

func (b *fakeBackend) accepted() []recordedEnvelope {
	b.mu.Lock()
	defer b.mu.Unlock()
	return append([]recordedEnvelope(nil), b.envelopes...)
}

// fakeSession implements gosmtp.Session plus AuthSession so the fake server
// advertises and performs AUTH.
type fakeSession struct {
	be     *fakeBackend
	authed bool
	from   string
	rcpt   []string
	opts   *gosmtp.MailOptions
}

func (s *fakeSession) AuthMechanisms() []string { return s.be.mechanisms }

func (s *fakeSession) Auth(mech string) (sasl.Server, error) {
	switch strings.ToUpper(mech) {
	case "PLAIN":
		return sasl.NewPlainServer(func(_, user, pass string) error {
			return s.be.check(user, pass, s)
		}), nil
	case "LOGIN":
		return &loginServer{be: s.be, session: s}, nil
	default:
		return nil, gosmtp.ErrAuthUnknownMechanism
	}
}

// check validates one credential pair and marks the session authenticated.
func (b *fakeBackend) check(user, pass string, s *fakeSession) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.authUser, b.authPass = user, pass
	if user == b.user && pass == b.pass {
		s.authed = true
		return nil
	}
	return errors.New("invalid credentials")
}

func (s *fakeSession) Mail(from string, opts *gosmtp.MailOptions) error {
	if !s.authed {
		return gosmtp.ErrAuthRequired
	}
	s.from = from
	s.rcpt = nil
	s.opts = opts
	return nil
}

func (s *fakeSession) Rcpt(to string, _ *gosmtp.RcptOptions) error {
	if message, ok := s.be.rejectRcpt[to]; ok {
		return &gosmtp.SMTPError{
			Code:         550,
			EnhancedCode: gosmtp.EnhancedCode{5, 1, 1},
			Message:      message,
		}
	}
	s.rcpt = append(s.rcpt, to)
	return nil
}

func (s *fakeSession) Data(r io.Reader) error {
	data, err := io.ReadAll(r)
	if err != nil {
		return err
	}
	s.be.mu.Lock()
	defer s.be.mu.Unlock()
	s.be.envelopes = append(s.be.envelopes, recordedEnvelope{
		From: s.from,
		Rcpt: append([]string(nil), s.rcpt...),
		Data: data,
		Body: s.opts.Body,
		UTF8: s.opts.UTF8,
	})
	return nil
}

func (s *fakeSession) Reset()        {}
func (s *fakeSession) Logout() error { return nil }

// loginServer is the server side of the LOGIN mechanism, which go-sasl does not
// ship: the username arrives either as the initial response or in answer to a
// Username: challenge, then the password in answer to Password:.
type loginServer struct {
	be      *fakeBackend
	session *fakeSession
	user    string
}

func (l *loginServer) Next(response []byte) (challenge []byte, done bool, err error) {
	switch {
	case l.user == "" && len(response) > 0:
		l.user = string(response)
		return []byte("Password:"), false, nil
	case l.user == "":
		return []byte("Username:"), false, nil
	default:
		if err := l.be.check(l.user, string(response), l.session); err != nil {
			return nil, false, err
		}
		return nil, true, nil
	}
}

// startFakeServer runs a go-smtp server on a loopback port and returns its
// address and a client TLS config that trusts its self-signed certificate.
func startFakeServer(t *testing.T, be *fakeBackend) (addr string, clientTLS *tls.Config) {
	t.Helper()
	serverTLS, clientTLS := testTLS(t)

	srv := gosmtp.NewServer(be)
	srv.TLSConfig = serverTLS
	srv.Domain = "fake.test"
	srv.ErrorLog = log.New(io.Discard, "", 0)

	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen: %v", err)
	}
	go func() { _ = srv.Serve(ln) }()
	t.Cleanup(func() { _ = srv.Close() })
	return ln.Addr().String(), clientTLS
}

// testTLS builds a self-signed certificate for 127.0.0.1 and the matching
// client trust config.
func testTLS(t *testing.T) (serverTLS, clientTLS *tls.Config) {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatalf("generate key: %v", err)
	}
	tmpl := x509.Certificate{
		SerialNumber: big.NewInt(1),
		Subject:      pkix.Name{CommonName: "127.0.0.1"},
		NotBefore:    time.Now().Add(-time.Hour),
		NotAfter:     time.Now().Add(time.Hour),
		KeyUsage:     x509.KeyUsageDigitalSignature,
		ExtKeyUsage:  []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
		IPAddresses:  []net.IP{net.IPv4(127, 0, 0, 1)},
	}
	der, err := x509.CreateCertificate(rand.Reader, &tmpl, &tmpl, &key.PublicKey, key)
	if err != nil {
		t.Fatalf("create certificate: %v", err)
	}
	keyDER, err := x509.MarshalECPrivateKey(key)
	if err != nil {
		t.Fatalf("marshal key: %v", err)
	}
	certPEM := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der})
	keyPEM := pem.EncodeToMemory(&pem.Block{Type: "EC PRIVATE KEY", Bytes: keyDER})
	cert, err := tls.X509KeyPair(certPEM, keyPEM)
	if err != nil {
		t.Fatalf("key pair: %v", err)
	}
	pool := x509.NewCertPool()
	pool.AppendCertsFromPEM(certPEM)
	return &tls.Config{Certificates: []tls.Certificate{cert}}, &tls.Config{RootCAs: pool, ServerName: "127.0.0.1"}
}

// newTestClient builds a client pointed at addr.
func newTestClient(addr string, clientTLS *tls.Config, tweak func(*smtp.Config)) *smtp.Client {
	host, portStr, _ := net.SplitHostPort(addr)
	cfg := smtp.Config{
		Host:        host,
		Port:        atoi(portStr),
		TLSMode:     "starttls",
		TLSConfig:   clientTLS,
		DialTimeout: 3 * time.Second,
		Timeout:     5 * time.Second,
	}
	if tweak != nil {
		tweak(&cfg)
	}
	return smtp.NewClient(cfg)
}

func atoi(s string) int {
	n := 0
	for _, r := range s {
		n = n*10 + int(r-'0')
	}
	return n
}

func sampleMessage() *smtp.Message {
	return &smtp.Message{
		From:       "alice@example.com",
		Recipients: []string{"bob@example.com", "carol@example.com"},
		Data: []byte("From: alice@example.com\r\n" +
			"To: bob@example.com\r\n" +
			"Subject: hello\r\n" +
			"\r\n" +
			"body\r\n"),
	}
}

// TestSendTransmitsEnvelopeAndData is the core contract: the fake server sees
// exactly the MAIL FROM and RCPT TO the caller supplied, and the same DATA
// bytes, after authenticating with the session credentials.
func TestSendTransmitsEnvelopeAndData(t *testing.T) {
	be := &fakeBackend{user: "alice@example.com", pass: "s3cret", mechanisms: []string{"PLAIN", "LOGIN"}}
	addr, clientTLS := startFakeServer(t, be)

	msg := sampleMessage()
	if err := newTestClient(addr, clientTLS, nil).Send(t.Context(), be.user, be.pass, msg); err != nil {
		t.Fatalf("Send: %v", err)
	}

	accepted := be.accepted()
	if len(accepted) != 1 {
		t.Fatalf("accepted transactions = %d, want 1", len(accepted))
	}
	if accepted[0].From != msg.From {
		t.Errorf("MAIL FROM = %q, want %q", accepted[0].From, msg.From)
	}
	if !equalStrings(accepted[0].Rcpt, msg.Recipients) {
		t.Errorf("RCPT TO = %v, want %v", accepted[0].Rcpt, msg.Recipients)
	}
	if !bytes.Equal(accepted[0].Data, msg.Data) {
		t.Errorf("DATA = %q, want %q", accepted[0].Data, msg.Data)
	}
	if be.authUser != be.user || be.authPass != be.pass {
		t.Errorf("server authenticated (%q, %q), want the session credentials", be.authUser, be.authPass)
	}
}

// TestSendFallsBackToLogin proves a server that does not advertise PLAIN is
// still authenticated, using LOGIN.
func TestSendFallsBackToLogin(t *testing.T) {
	be := &fakeBackend{user: "alice@example.com", pass: "s3cret", mechanisms: []string{"LOGIN"}}
	addr, clientTLS := startFakeServer(t, be)

	if err := newTestClient(addr, clientTLS, nil).Send(t.Context(), be.user, be.pass, sampleMessage()); err != nil {
		t.Fatalf("Send with LOGIN fallback: %v", err)
	}
	if len(be.accepted()) != 1 {
		t.Fatalf("accepted transactions = %d, want 1", len(be.accepted()))
	}
}

// TestSendAuthFailureIsTypedAndSecretFree proves a rejected password yields
// ErrAuth and never echoes the password.
func TestSendAuthFailureIsTypedAndSecretFree(t *testing.T) {
	be := &fakeBackend{user: "alice@example.com", pass: "s3cret", mechanisms: []string{"PLAIN"}}
	addr, clientTLS := startFakeServer(t, be)

	err := newTestClient(addr, clientTLS, nil).Send(t.Context(), be.user, "wrong-password", sampleMessage())
	if !errors.Is(err, smtp.ErrAuth) {
		t.Fatalf("Send error = %v, want ErrAuth", err)
	}
	if strings.Contains(err.Error(), "wrong-password") {
		t.Fatalf("Send error leaked the password: %v", err)
	}
	if len(be.accepted()) != 0 {
		t.Errorf("server accepted a transaction despite failed auth")
	}
}

// TestSendRecipientRejectionIsTyped proves a relay-denied recipient surfaces as
// a per-recipient error carrying the server's status.
func TestSendRecipientRejectionIsTyped(t *testing.T) {
	be := &fakeBackend{
		user: "alice@example.com", pass: "s3cret",
		mechanisms: []string{"PLAIN"},
		rejectRcpt: map[string]string{"carol@example.com": "Relay access denied"},
	}
	addr, clientTLS := startFakeServer(t, be)

	err := newTestClient(addr, clientTLS, nil).Send(t.Context(), be.user, be.pass, sampleMessage())
	rerr, ok := errors.AsType[*smtp.RecipientError](err)
	if !ok {
		t.Fatalf("Send error = %v, want *smtp.RecipientError", err)
	}
	if rerr.Recipient != "carol@example.com" {
		t.Errorf("Recipient = %q, want carol@example.com", rerr.Recipient)
	}
	if rerr.Code != 550 || !strings.Contains(rerr.Message, "Relay access denied") {
		t.Errorf("RecipientError = %+v, want the server's 550 status", rerr)
	}
	if len(be.accepted()) != 0 {
		t.Errorf("server accepted a transaction after RCPT rejection")
	}
}

// TestSendEnforcesRecipientLimit proves the configured recipient cap is checked
// before any connection is opened.
func TestSendEnforcesRecipientLimit(t *testing.T) {
	be := &fakeBackend{user: "alice@example.com", pass: "s3cret", mechanisms: []string{"PLAIN"}}
	addr, clientTLS := startFakeServer(t, be)

	msg := sampleMessage()
	msg.Recipients = []string{"a@example.com", "b@example.com", "c@example.com"}
	client := newTestClient(addr, clientTLS, func(c *smtp.Config) { c.MaxRecipients = 2 })

	err := client.Send(t.Context(), be.user, be.pass, msg)
	if !errors.Is(err, smtp.ErrTooManyRecipients) {
		t.Fatalf("Send error = %v, want ErrTooManyRecipients", err)
	}
	// The typed error must name both the supplied count and the effective cap,
	// so the HTTP layer can render a message with the limit in it.
	over, ok := errors.AsType[*smtp.TooManyRecipientsError](err)
	if !ok {
		t.Fatalf("Send error = %v, want *smtp.TooManyRecipientsError", err)
	}
	if over.Count != 3 || over.Limit != 2 {
		t.Errorf("TooManyRecipientsError = %+v, want Count 3, Limit 2", over)
	}
	if len(be.accepted()) != 0 {
		t.Errorf("server accepted a transaction with too many recipients")
	}
}

// TestSendRefusesPlaintextAuth proves the client never sends the password over
// an unencrypted connection: with tls_mode "none", Send fails with
// ErrInsecureAuth before any AUTH exchange.
func TestSendRefusesPlaintextAuth(t *testing.T) {
	be := &fakeBackend{user: "alice@example.com", pass: "s3cret", mechanisms: []string{"PLAIN", "LOGIN"}}
	addr, clientTLS := startFakeServer(t, be)

	// tls_mode "none" leaves the connection plaintext even though the fake server
	// offers STARTTLS.
	client := newTestClient(addr, clientTLS, func(c *smtp.Config) { c.TLSMode = "none" })

	err := client.Send(t.Context(), be.user, be.pass, sampleMessage())
	if !errors.Is(err, smtp.ErrInsecureAuth) {
		t.Fatalf("Send error = %v, want ErrInsecureAuth", err)
	}
	if be.authUser != "" || be.authPass != "" {
		t.Errorf("server saw credentials over a plaintext connection: (%q, %q)", be.authUser, be.authPass)
	}
	if len(be.accepted()) != 0 {
		t.Errorf("server accepted a transaction over a plaintext connection")
	}
}

// TestSendEnforcesConfiguredSizeLimit proves the local size cap rejects an
// oversized message before any connection is opened.
func TestSendEnforcesConfiguredSizeLimit(t *testing.T) {
	be := &fakeBackend{user: "alice@example.com", pass: "s3cret", mechanisms: []string{"PLAIN"}}
	addr, clientTLS := startFakeServer(t, be)

	msg := sampleMessage()
	client := newTestClient(addr, clientTLS, func(c *smtp.Config) { c.MaxMessageSize = 8 })

	if err := client.Send(t.Context(), be.user, be.pass, msg); !errors.Is(err, smtp.ErrTooLarge) {
		t.Fatalf("Send error = %v, want ErrTooLarge", err)
	}
	if len(be.accepted()) != 0 {
		t.Errorf("server accepted an oversized message")
	}
}

// TestSendHonoursServerSizeLimit proves the message is checked against the
// server's advertised SIZE before MAIL, even when the local cap is larger.
func TestSendHonoursServerSizeLimit(t *testing.T) {
	be := &fakeBackend{user: "alice@example.com", pass: "s3cret", mechanisms: []string{"PLAIN"}}

	// Advertise a tiny SIZE so the client sees the server's limit after EHLO.
	serverTLS, clientTLS := testTLS(t)
	srv := gosmtp.NewServer(be)
	srv.TLSConfig = serverTLS
	srv.Domain = "fake.test"
	srv.MaxMessageBytes = 8
	srv.ErrorLog = log.New(io.Discard, "", 0)
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen: %v", err)
	}
	go func() { _ = srv.Serve(ln) }()
	t.Cleanup(func() { _ = srv.Close() })

	client := newTestClient(ln.Addr().String(), clientTLS, func(c *smtp.Config) { c.MaxMessageSize = 1 << 20 })
	err = client.Send(t.Context(), be.user, be.pass, sampleMessage())
	if !errors.Is(err, smtp.ErrTooLarge) {
		t.Fatalf("Send error = %v, want ErrTooLarge from the advertised SIZE", err)
	}
	if len(be.accepted()) != 0 {
		t.Errorf("server accepted a message over its advertised SIZE")
	}
}

// TestSendRespectsTimeout proves a server that never answers cannot hold the
// call open past the configured timeout.
func TestSendRespectsTimeout(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen: %v", err)
	}
	defer ln.Close()
	go func() {
		for {
			conn, err := ln.Accept()
			if err != nil {
				return
			}
			// Hold the connection open without sending a greeting.
			t.Cleanup(func() { _ = conn.Close() })
		}
	}()

	host, portStr, _ := net.SplitHostPort(ln.Addr().String())
	client := smtp.NewClient(smtp.Config{
		Host: host, Port: atoi(portStr), TLSMode: "starttls",
		DialTimeout: 2 * time.Second, Timeout: 200 * time.Millisecond,
	})

	start := time.Now()
	err = client.Send(t.Context(), "alice@example.com", "s3cret", sampleMessage())
	elapsed := time.Since(start)
	if err == nil {
		t.Fatal("Send against a silent server returned nil")
	}
	if elapsed > 3*time.Second {
		t.Fatalf("Send took %v, want it bounded by the 200ms timeout", elapsed)
	}
}

// TestSendRejectsEmptyEnvelope covers the programmer-error guards.
func TestSendRejectsEmptyEnvelope(t *testing.T) {
	client := smtp.NewClient(smtp.Config{Host: "127.0.0.1", Port: 1, TLSMode: "starttls", Timeout: time.Second})
	if err := client.Send(t.Context(), "u", "p", &smtp.Message{Recipients: []string{"a@b"}}); err == nil {
		t.Error("Send without a sender returned nil")
	}
	if err := client.Send(t.Context(), "u", "p", &smtp.Message{From: "a@b"}); err == nil {
		t.Error("Send without recipients returned nil")
	}
}

func equalStrings(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

// startSMTPUTF8FakeServer is startFakeServer with the server advertising
// SMTPUTF8 (RFC 6531), so a test can drive the envelope-conditional UTF8
// declaration against a server that supports it.
func startSMTPUTF8FakeServer(t *testing.T, be *fakeBackend) (addr string, clientTLS *tls.Config) {
	t.Helper()
	serverTLS, clientTLS := testTLS(t)

	srv := gosmtp.NewServer(be)
	srv.TLSConfig = serverTLS
	srv.Domain = "fake.test"
	srv.EnableSMTPUTF8 = true
	srv.ErrorLog = log.New(io.Discard, "", 0)

	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen: %v", err)
	}
	t.Cleanup(func() { ln.Close() })
	go srv.Serve(ln)

	host, portStr, _ := net.SplitHostPort(ln.Addr().String())
	return net.JoinHostPort(host, portStr), clientTLS
}

// startImplicitTLSFakeServer is startFakeServer with the listener wrapped in
// TLS before the first byte flows: RFC 8314 §3.3's implicit-TLS submission
// port, which a client configured with tls_mode "implicit" dials.
func startImplicitTLSFakeServer(t *testing.T, be *fakeBackend) (addr string, clientTLS *tls.Config) {
	t.Helper()
	serverTLS, clientTLS := testTLS(t)

	srv := gosmtp.NewServer(be)
	srv.TLSConfig = serverTLS
	srv.Domain = "fake.test"
	srv.ErrorLog = log.New(io.Discard, "", 0)

	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen: %v", err)
	}
	tlsLn := tls.NewListener(ln, serverTLS)
	t.Cleanup(func() { tlsLn.Close() })
	go srv.Serve(tlsLn)

	host, portStr, _ := net.SplitHostPort(tlsLn.Addr().String())
	return net.JoinHostPort(host, portStr), clientTLS
}

// TestSendDeclaresBody8BitMIMEWhenSupported pins the BODY declaration: on a
// server advertising 8BITMIME the library declares BODY=8BITMIME for every
// message (RFC 6152 allows it on any message), so the declaration is a
// capability statement, not a per-message decision.
func TestSendDeclaresBody8BitMIMEWhenSupported(t *testing.T) {
	be := &fakeBackend{user: "alice@example.com", pass: "s3cret", mechanisms: []string{"PLAIN"}}
	addr, clientTLS := startFakeServer(t, be)
	client := newTestClient(addr, clientTLS, nil)

	if err := client.Send(t.Context(), be.user, be.pass, sampleMessage()); err != nil {
		t.Fatalf("Send: %v", err)
	}

	env := be.accepted()[len(be.accepted())-1]
	if env.Body != gosmtp.Body8BitMIME {
		t.Errorf("declared BODY = %q, want 8BITMIME (the server advertises the extension)", env.Body)
	}
	if env.UTF8 {
		t.Error("declared SMTPUTF8 for an ASCII envelope, want false")
	}
}

// TestSendDeclaresSMTPUTF8ForEAIEnvelope proves the client's own declaration
// decision: an internationalized envelope (here: the recipient) is announced
// with SMTPUTF8, and an ASCII envelope on the same server is not — the
// declaration follows the envelope, not the content.
func TestSendDeclaresSMTPUTF8ForEAIEnvelope(t *testing.T) {
	be := &fakeBackend{user: "alice@example.com", pass: "s3cret", mechanisms: []string{"PLAIN"}}
	addr, clientTLS := startSMTPUTF8FakeServer(t, be)
	client := newTestClient(addr, clientTLS, nil)

	msg := sampleMessage()
	msg.Recipients = []string{"bob@bücher.example"}
	if err := client.Send(t.Context(), be.user, be.pass, msg); err != nil {
		t.Fatalf("Send: %v", err)
	}
	env := be.accepted()[len(be.accepted())-1]
	if !env.UTF8 {
		t.Error("SMTPUTF8 was not declared for an internationalized envelope")
	}

	be2 := &fakeBackend{user: "alice@example.com", pass: "s3cret", mechanisms: []string{"PLAIN"}}
	addr2, clientTLS2 := startSMTPUTF8FakeServer(t, be2)
	client2 := newTestClient(addr2, clientTLS2, nil)
	if err := client2.Send(t.Context(), be2.user, be2.pass, sampleMessage()); err != nil {
		t.Fatalf("Send (ASCII envelope): %v", err)
	}
	env2 := be2.accepted()[len(be2.accepted())-1]
	if env2.UTF8 {
		t.Error("SMTPUTF8 declared for an ASCII envelope, want none")
	}
}

// TestSendImplicitTLS proves tls_mode "implicit" completes a submission over a
// TLS-first listener: the handshake happens before any SMTP byte, and the
// transaction succeeds end to end.
func TestSendImplicitTLS(t *testing.T) {
	be := &fakeBackend{user: "alice@example.com", pass: "s3cret", mechanisms: []string{"PLAIN"}}
	addr, clientTLS := startImplicitTLSFakeServer(t, be)

	client := newTestClient(addr, clientTLS, func(c *smtp.Config) { c.TLSMode = "implicit" })
	if err := client.Send(t.Context(), be.user, be.pass, sampleMessage()); err != nil {
		t.Fatalf("Send over implicit TLS: %v", err)
	}
	if got := len(be.accepted()); got != 1 {
		t.Errorf("accepted envelopes = %d, want 1", got)
	}
}
