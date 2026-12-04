package managesieve

import (
	"bufio"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"math/big"
	"net"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/migadu/go-managesieve/managesievemem"
	"github.com/migadu/go-managesieve/managesieveserver"
)

// testUser and testPass are the credentials every test store registers.
const (
	testUser = "alice@example.org"
	testPass = "s3cret"
)

// testStore builds a mem store with one account and the given validator.
func testStore() *managesievemem.Store {
	store := managesievemem.New()
	store.AddUser(testUser, testPass)
	return store
}

// serverHandle owns a running in-process ManageSieve server and records the
// sessions it hands out, so a test can drop a connection to exercise reconnect.
type serverHandle struct {
	store *managesievemem.Store
	addr  string
	port  int

	mu    sync.Mutex
	conns []*managesieveserver.Conn
	dials int
}

// session returns a NewSession hook that records each accepted connection.
func (h *serverHandle) session() func(*managesieveserver.Conn) (managesieveserver.Session, error) {
	return func(conn *managesieveserver.Conn) (managesieveserver.Session, error) {
		h.mu.Lock()
		h.conns = append(h.conns, conn)
		h.dials++
		h.mu.Unlock()
		return h.store.NewSession(conn)
	}
}

// dialCount returns how many connections the server has accepted.
func (h *serverHandle) dialCount() int {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.dials
}

// reset forgets the connections recorded so far, so a test's dial count starts
// from zero after the startup probe.
func (h *serverHandle) reset() {
	h.mu.Lock()
	h.conns = nil
	h.dials = 0
	h.mu.Unlock()
}

// dropLast closes the underlying socket of the most recently accepted
// connection, simulating a server-side teardown.
func (h *serverHandle) dropLast() {
	h.mu.Lock()
	conn := h.conns[len(h.conns)-1]
	h.mu.Unlock()
	_ = conn.NetConn().Close()
}

// startServer starts a server on a random port with permissive test defaults.
// When tlsConfig is non-nil the listener is wrapped in TLS (implicit TLS);
// otherwise the server runs in the clear and permits cleartext auth.
func startServer(t *testing.T, store *managesievemem.Store, tlsConfig *tls.Config) *serverHandle {
	t.Helper()
	return launchServer(t, store, tlsConfig, tlsConfig != nil)
}

// startStartTLSServer starts a plaintext server that advertises STARTTLS and
// requires the upgrade before authentication.
func startStartTLSServer(t *testing.T, store *managesievemem.Store, tlsConfig *tls.Config) *serverHandle {
	t.Helper()
	return launchServer(t, store, tlsConfig, false)
}

// launchServer starts a server on a random port. serverTLS enables TLS:
// implicit wraps the listener, otherwise the server advertises STARTTLS. A nil
// serverTLS runs in the clear and permits cleartext auth for the tests.
func launchServer(t *testing.T, store *managesievemem.Store, serverTLS *tls.Config, implicit bool) *serverHandle {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen: %v", err)
	}
	h := &serverHandle{store: store, addr: ln.Addr().String(), port: ln.Addr().(*net.TCPAddr).Port}

	opts := managesieveserver.Options{
		NewSession:           h.session(),
		IdleTimeout:          10 * time.Second,
		MaxScriptSize:        1 << 20,
		InsecureAuth:         serverTLS == nil,
		GreetingStartTLSHint: serverTLS != nil && !implicit,
		SieveExtensions:      []string{"fileinto", "imap4flags", "vacation"},
	}
	probeTLS := (*tls.Config)(nil)
	if serverTLS != nil {
		opts.TLSConfig = serverTLS
		if implicit {
			ln = tls.NewListener(ln, serverTLS)
			probeTLS = serverTLS
		}
	}
	srv := managesieveserver.New(opts)
	go func() { _ = srv.Serve(ln) }()

	// Wait until the server is accepting and has registered one connection.
	// Besides proving the listener is live, registration takes the server's
	// mutex, which orders Serve's listener assignment before the Server.Close
	// the test registers below: without it, a test that never connects races
	// with Close on the library's unguarded listener field.
	awaitReady(t, h.addr, probeTLS)
	// Forget the probe's connection so each test's dial count is exact.
	h.reset()
	t.Cleanup(func() { _ = srv.Close() })
	return h
}

// awaitReady dials addr and reads one byte, proving the server accepted a
// connection and sent its greeting (and so has registered it). A non-nil
// serverTLS performs the handshake the implicit-TLS server waits for before it
// sends anything.
func awaitReady(t *testing.T, addr string, serverTLS *tls.Config) {
	t.Helper()
	dialer := &net.Dialer{Timeout: 2 * time.Second}
	var conn net.Conn
	var err error
	if serverTLS != nil {
		pool := x509.NewCertPool()
		for _, cert := range serverTLS.Certificates {
			for _, der := range cert.Certificate {
				if leaf, perr := x509.ParseCertificate(der); perr == nil {
					pool.AddCert(leaf)
				}
			}
		}
		conn, err = tls.DialWithDialer(dialer, "tcp", addr, &tls.Config{RootCAs: pool, ServerName: "127.0.0.1"})
	} else {
		conn, err = dialer.Dial("tcp", addr)
	}
	if err != nil {
		t.Fatalf("probe %s: %v", addr, err)
	}
	defer conn.Close()
	_ = conn.SetReadDeadline(time.Now().Add(2 * time.Second))
	if _, err := conn.Read(make([]byte, 1)); err != nil {
		t.Fatalf("read greeting from %s: %v", addr, err)
	}
}

// plainConfig points at a plaintext in-process server.
func plainConfig(h *serverHandle) Config {
	return Config{Host: "127.0.0.1", Port: h.port, TLSMode: TLSNone, Timeout: 5 * time.Second}
}

// testCert generates a self-signed certificate for 127.0.0.1 and the matching
// root pool.
func testCert(t *testing.T) (*tls.Certificate, *x509.CertPool) {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatalf("generate key: %v", err)
	}
	tmpl := &x509.Certificate{
		SerialNumber:          big.NewInt(1),
		Subject:               pkix.Name{CommonName: "127.0.0.1"},
		NotBefore:             time.Now().Add(-time.Hour),
		NotAfter:              time.Now().Add(time.Hour),
		KeyUsage:              x509.KeyUsageDigitalSignature | x509.KeyUsageCertSign,
		ExtKeyUsage:           []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
		BasicConstraintsValid: true,
		IsCA:                  true,
		IPAddresses:           []net.IP{net.ParseIP("127.0.0.1")},
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &key.PublicKey, key)
	if err != nil {
		t.Fatalf("create certificate: %v", err)
	}
	leaf, err := x509.ParseCertificate(der)
	if err != nil {
		t.Fatalf("parse certificate: %v", err)
	}
	pool := x509.NewCertPool()
	pool.AddCert(leaf)
	return &tls.Certificate{Certificate: [][]byte{der}, PrivateKey: key}, pool
}

func TestListAndGetScript(t *testing.T) {
	store := testStore()
	if err := store.AddScript(testUser, "work", "keep;\n", true); err != nil {
		t.Fatalf("seed script: %v", err)
	}
	if err := store.AddScript(testUser, "personal", "discard;\n", false); err != nil {
		t.Fatalf("seed script: %v", err)
	}
	h := startServer(t, store, nil)

	c, err := Dial(t.Context(), plainConfig(h), testUser, testPass)
	if err != nil {
		t.Fatalf("dial: %v", err)
	}
	defer c.Close()

	scripts, err := c.ListScripts(t.Context())
	if err != nil {
		t.Fatalf("list scripts: %v", err)
	}
	want := []ScriptInfo{{Name: "work", Active: true}, {Name: "personal"}}
	if len(scripts) != len(want) {
		t.Fatalf("scripts = %+v, want %+v", scripts, want)
	}
	for i := range want {
		if scripts[i] != want[i] {
			t.Errorf("script[%d] = %+v, want %+v", i, scripts[i], want[i])
		}
	}

	content, err := c.GetScript(t.Context(), "work")
	if err != nil {
		t.Fatalf("get script: %v", err)
	}
	if content != "keep;\n" {
		t.Errorf("content = %q, want %q", content, "keep;\n")
	}

	if _, err := c.GetScript(t.Context(), "missing"); err == nil {
		t.Fatal("get missing script succeeded, want a server error")
	} else {
		var serr *ServerError
		if !errors.As(err, &serr) || serr.ResponseCode() != "NONEXISTENT" {
			t.Errorf("get missing script = %v, want NONEXISTENT ServerError", err)
		}
	}
}

func TestPutCheckActivateDelete(t *testing.T) {
	store := testStore()
	h := startServer(t, store, nil)

	c, err := Dial(t.Context(), plainConfig(h), testUser, testPass)
	if err != nil {
		t.Fatalf("dial: %v", err)
	}
	defer c.Close()

	if warnings, err := c.CheckScript(t.Context(), "keep;\n"); err != nil || warnings != "" {
		t.Fatalf("check = (%q, %v), want (\"\", nil)", warnings, err)
	}

	if _, err := c.PutScript(t.Context(), "news", "fileinto \"News\";\n"); err != nil {
		t.Fatalf("put: %v", err)
	}
	if err := c.SetActive(t.Context(), "news"); err != nil {
		t.Fatalf("activate: %v", err)
	}

	// The active script must not be deletable (RFC 5804 §2.10).
	if err := c.DeleteScript(t.Context(), "news"); err == nil {
		t.Fatal("deleting the active script succeeded, want an ACTIVE error")
	} else {
		var serr *ServerError
		if !errors.As(err, &serr) || serr.ResponseCode() != "ACTIVE" {
			t.Errorf("delete active = %v, want ACTIVE ServerError", err)
		}
	}

	if err := c.SetActive(t.Context(), ""); err != nil {
		t.Fatalf("deactivate all: %v", err)
	}
	if err := c.DeleteScript(t.Context(), "news"); err != nil {
		t.Fatalf("delete inactive: %v", err)
	}
	scripts, err := c.ListScripts(t.Context())
	if err != nil {
		t.Fatalf("list: %v", err)
	}
	if len(scripts) != 0 {
		t.Errorf("scripts after delete = %+v, want none", scripts)
	}
}

func TestPutSurfacesValidationError(t *testing.T) {
	store := testStore()
	store.Validate = func(content string) (string, error) {
		if strings.Contains(content, "bogus") {
			return "", errors.New(`unknown command "bogus" at line 1`)
		}
		return "", nil
	}
	h := startServer(t, store, nil)

	c, err := Dial(t.Context(), plainConfig(h), testUser, testPass)
	if err != nil {
		t.Fatalf("dial: %v", err)
	}
	defer c.Close()

	_, err = c.PutScript(t.Context(), "bad", "bogus;\n")
	if err == nil {
		t.Fatal("put invalid script succeeded, want a server error")
	}
	var serr *ServerError
	if !errors.As(err, &serr) || !strings.Contains(serr.Response, "unknown command") {
		t.Errorf("put invalid = %v, want a ServerError naming the compile failure", err)
	}
}

func TestImplicitTLS(t *testing.T) {
	cert, pool := testCert(t)
	store := testStore()
	h := startServer(t, store, &tls.Config{Certificates: []tls.Certificate{*cert}})

	cfg := Config{
		Host:      "127.0.0.1",
		Port:      h.port,
		TLSMode:   TLSImplicit,
		TLSConfig: &tls.Config{RootCAs: pool, ServerName: "127.0.0.1"},
		Timeout:   5 * time.Second,
	}
	c, err := Dial(t.Context(), cfg, testUser, testPass)
	if err != nil {
		t.Fatalf("dial TLS: %v", err)
	}
	defer c.Close()

	if _, err := c.ListScripts(t.Context()); err != nil {
		t.Fatalf("list over TLS: %v", err)
	}
	if got := c.Capabilities().SieveExtensions(); len(got) == 0 {
		t.Error("SIEVE capability missing over TLS")
	}
}

func TestStartTLS(t *testing.T) {
	cert, pool := testCert(t)
	store := testStore()
	h := startStartTLSServer(t, store, &tls.Config{Certificates: []tls.Certificate{*cert}})

	cfg := Config{
		Host:      "127.0.0.1",
		Port:      h.port,
		TLSMode:   TLSStartTLS,
		TLSConfig: &tls.Config{RootCAs: pool, ServerName: "127.0.0.1"},
		Timeout:   5 * time.Second,
	}
	c, err := Dial(t.Context(), cfg, testUser, testPass)
	if err != nil {
		t.Fatalf("dial STARTTLS: %v", err)
	}
	defer c.Close()

	if _, err := c.ListScripts(t.Context()); err != nil {
		t.Fatalf("list over STARTTLS: %v", err)
	}
}

func TestCapabilitiesAdvertised(t *testing.T) {
	h := startServer(t, testStore(), nil)
	c, err := Dial(t.Context(), plainConfig(h), testUser, testPass)
	if err != nil {
		t.Fatalf("dial: %v", err)
	}
	defer c.Close()

	exts := c.Capabilities().SieveExtensions()
	want := []string{"fileinto", "imap4flags", "vacation"}
	if len(exts) != len(want) {
		t.Fatalf("SIEVE = %v, want %v", exts, want)
	}
	for i := range want {
		if exts[i] != want[i] {
			t.Errorf("SIEVE[%d] = %q, want %q", i, exts[i], want[i])
		}
	}
}

func TestAuthFailure(t *testing.T) {
	h := startServer(t, testStore(), nil)
	_, err := Dial(t.Context(), plainConfig(h), testUser, "wrong")
	if err == nil {
		t.Fatal("dial with a bad password succeeded")
	}
	if !errors.Is(err, ErrAuth) {
		t.Errorf("dial with a bad password = %v, want ErrAuth", err)
	}
}

func TestDialUnreachable(t *testing.T) {
	// Bind and immediately close a listener to get a port nothing listens on.
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen: %v", err)
	}
	addr := ln.Addr().(*net.TCPAddr)
	_ = ln.Close()

	cfg := Config{Host: "127.0.0.1", Port: addr.Port, TLSMode: TLSNone, Timeout: 2 * time.Second}
	if _, err := Dial(t.Context(), cfg, testUser, testPass); err == nil {
		t.Fatal("dial to a closed port succeeded")
	} else if !errors.Is(err, ErrDial) {
		t.Errorf("dial to closed port = %v, want ErrDial", err)
	}
}

func TestDialEmptyHost(t *testing.T) {
	if _, err := Dial(t.Context(), Config{}, testUser, testPass); !errors.Is(err, ErrDial) {
		t.Errorf("dial with an empty host = %v, want ErrDial", err)
	}
}

// TestParseCapabilitySegmentedValue proves a capability value split across
// several quoted strings is decoded whole, so SASLMechanisms and
// SieveExtensions tokenize it correctly (RFC 5804 §1.9).
func TestParseCapabilitySegmentedValue(t *testing.T) {
	cases := []struct{ line, name, value string }{
		{`"SASL" "PLAIN" "LOGIN"`, "SASL", "PLAIN LOGIN"},
		{`"SIEVE" "fileinto" "imap4flags"`, "SIEVE", "fileinto imap4flags"},
		{`"SASL" "PLAIN"`, "SASL", "PLAIN"},
		{`"STARTTLS"`, "STARTTLS", ""},
		{`SASL PLAIN LOGIN`, "SASL", "PLAIN LOGIN"},
	}
	for _, tc := range cases {
		name, value := parseCapabilityLine(tc.line)
		if name != tc.name || value != tc.value {
			t.Errorf("parseCapabilityLine(%q) = (%q, %q), want (%q, %q)", tc.line, name, value, tc.name, tc.value)
		}
	}

	caps := Capabilities{raw: map[string]string{}}
	name, value := parseCapabilityLine(`"SASL" "PLAIN" "LOGIN"`)
	caps.raw[name] = value
	if got := caps.SASLMechanisms(); !slices.Equal(got, []string{"PLAIN", "LOGIN"}) {
		t.Errorf("SASLMechanisms() = %v, want [PLAIN LOGIN]", got)
	}
	name, value = parseCapabilityLine(`"SIEVE" "fileinto" "imap4flags"`)
	caps.raw[name] = value
	if got := caps.SieveExtensions(); !slices.Equal(got, []string{"fileinto", "imap4flags"}) {
		t.Errorf("SieveExtensions() = %v, want [fileinto imap4flags]", got)
	}
}

// scriptedServer runs a caller-supplied ManageSieve exchange against one
// accepted connection, for the wire shapes the in-process migadu server cannot
// express (a greeting without SASL-IR, a hand-written OK warning).
type scriptedServer struct {
	cfg  Config
	done chan error
}

// startScriptedServer listens on a random loopback port and runs script against
// the first connection. wait must be called to surface the script's error.
func startScriptedServer(t *testing.T, script func(r *bufio.Reader, w *bufio.Writer) error) *scriptedServer {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen: %v", err)
	}
	t.Cleanup(func() { _ = ln.Close() })
	s := &scriptedServer{
		cfg:  Config{Host: "127.0.0.1", Port: ln.Addr().(*net.TCPAddr).Port, TLSMode: TLSNone, Timeout: 5 * time.Second},
		done: make(chan error, 1),
	}
	go func() {
		conn, err := ln.Accept()
		if err != nil {
			s.done <- err
			return
		}
		defer conn.Close()
		_ = conn.SetDeadline(time.Now().Add(10 * time.Second))
		s.done <- script(bufio.NewReader(conn), bufio.NewWriter(conn))
	}()
	return s
}

// wait reports the script's error, failing the test if the exchange went wrong.
func (s *scriptedServer) wait(t *testing.T) {
	t.Helper()
	if err := <-s.done; err != nil {
		t.Fatalf("scripted server: %v", err)
	}
}

// scriptLine writes one CRLF-terminated line and flushes it.
func scriptLine(w *bufio.Writer, line string) error {
	if _, err := w.WriteString(line + "\r\n"); err != nil {
		return err
	}
	return w.Flush()
}

// TestAuthenticateWithoutSASLIR proves that when the server does not advertise
// SASL-IR the initial response is withheld from the AUTHENTICATE line and sent
// after the server's empty challenge (RFC 5804 §2.1).
func TestAuthenticateWithoutSASLIR(t *testing.T) {
	srv := startScriptedServer(t, func(r *bufio.Reader, w *bufio.Writer) error {
		for _, line := range []string{
			`"IMPLEMENTATION" "scripted"`,
			`"SIEVE" "fileinto"`,
			`"SASL" "PLAIN"`, // deliberately no SASL-IR
			`OK "ready"`,
		} {
			if err := scriptLine(w, line); err != nil {
				return err
			}
		}
		line, err := r.ReadString('\n')
		if err != nil {
			return err
		}
		mech, ir, ok := parseAuthenticate(strings.TrimSpace(line))
		if !ok || mech != "PLAIN" {
			return fmt.Errorf("expected AUTHENTICATE PLAIN, got %q", strings.TrimSpace(line))
		}
		if ir != "" {
			return fmt.Errorf("initial response %q sent without SASL-IR", ir)
		}
		// Without an initial response the server requests it with an empty
		// challenge; the client must answer with the mechanism's blob.
		if err := scriptLine(w, `""`); err != nil {
			return err
		}
		challenge, err := r.ReadString('\n')
		if err != nil {
			return err
		}
		blob, err := base64.StdEncoding.DecodeString(unquote(strings.TrimSpace(challenge)))
		if err != nil {
			return err
		}
		if want := "\x00" + testUser + "\x00" + testPass; string(blob) != want {
			return fmt.Errorf("initial response = %q, want %q", blob, want)
		}
		if err := scriptLine(w, `OK "Authenticated"`); err != nil {
			return err
		}
		// One command proves the client resumes reading after auth.
		if _, err := r.ReadString('\n'); err != nil {
			return err
		}
		return scriptLine(w, "OK")
	})

	c, err := Dial(t.Context(), srv.cfg, testUser, testPass)
	if err != nil {
		t.Fatalf("dial: %v", err)
	}
	defer c.Close()
	if _, err := c.ListScripts(t.Context()); err != nil {
		t.Fatalf("list after no-IR auth: %v", err)
	}
	srv.wait(t)
}

// TestPutScriptExtractsWarnings proves the client surfaces the text of an
// `OK (WARNINGS) "..."` reply from PUTSCRIPT (RFC 5804 §2.6).
func TestPutScriptExtractsWarnings(t *testing.T) {
	srv := startScriptedServer(t, func(r *bufio.Reader, w *bufio.Writer) error {
		for _, line := range []string{
			`"IMPLEMENTATION" "scripted"`,
			`"SASL" "PLAIN"`,
			`"SASL-IR"`,
			`OK "ready"`,
		} {
			if err := scriptLine(w, line); err != nil {
				return err
			}
		}
		// SASL-IR: the PLAIN blob rides on the AUTHENTICATE line.
		if _, err := r.ReadString('\n'); err != nil {
			return err
		}
		if err := scriptLine(w, `OK "Authenticated"`); err != nil {
			return err
		}
		// PUTSCRIPT "<name>" {N+}, then the literal body and its trailing CRLF.
		head, err := r.ReadString('\n')
		if err != nil {
			return err
		}
		brace := strings.LastIndex(head, "{")
		if brace < 0 {
			return fmt.Errorf("expected a PUTSCRIPT literal, got %q", strings.TrimSpace(head))
		}
		n, ok := parseLiteralLength(head[brace:])
		if !ok {
			return fmt.Errorf("expected a PUTSCRIPT literal, got %q", strings.TrimSpace(head))
		}
		if _, err := io.ReadFull(r, make([]byte, n+2)); err != nil {
			return err
		}
		return scriptLine(w, `OK (WARNINGS) "line 3: deprecated construct"`)
	})

	c, err := Dial(t.Context(), srv.cfg, testUser, testPass)
	if err != nil {
		t.Fatalf("dial: %v", err)
	}
	defer c.Close()

	warnings, err := c.PutScript(t.Context(), "news", "keep;\n")
	if err != nil {
		t.Fatalf("put: %v", err)
	}
	if want := "line 3: deprecated construct"; warnings != want {
		t.Errorf("warnings = %q, want %q", warnings, want)
	}
	srv.wait(t)
}

// TestReadLineBounded proves readLine refuses a line longer than maxLineLength
// instead of growing the read buffer without limit (RFC 5804 requires CRLF
// framing; a non-compliant server must not be able to OOM the client).
func TestReadLineBounded(t *testing.T) {
	srv := startScriptedServer(t, func(r *bufio.Reader, w *bufio.Writer) error {
		for _, line := range []string{
			`"SASL" "PLAIN"`,
			`"SASL-IR"`,
			`OK "ready"`,
		} {
			if err := scriptLine(w, line); err != nil {
				return err
			}
		}
		if _, err := r.ReadString('\n'); err != nil {
			return err
		}
		if err := scriptLine(w, `OK "Authenticated"`); err != nil {
			return err
		}
		if _, err := r.ReadString('\n'); err != nil {
			return err
		}
		// A line far past the bound, with no terminator.
		if _, err := w.WriteString(strings.Repeat("a", maxLineLength+10)); err != nil {
			return err
		}
		return w.Flush()
	})

	c, err := Dial(t.Context(), srv.cfg, testUser, testPass)
	if err != nil {
		t.Fatalf("dial: %v", err)
	}
	defer c.Close()
	if _, err := c.ListScripts(t.Context()); !errors.Is(err, ErrTooLarge) {
		t.Errorf("ListScripts over a long line = %v, want ErrTooLarge", err)
	}
	srv.wait(t)
}

// TestScriptNameWithAnEmbeddedLineBreakIsRejected proves a script name carrying
// an embedded CR, LF or NUL is refused before any command line is written: at
// HEAD `quote` escaped only the backslash and the double quote, so
// `PUTSCRIPT "a<CRLF>b" {...+}` put two protocol lines on the stream, the session
// desynchronised, and the next request on that cached connection read the
// previous command's reply. A leading or trailing line break is not this case —
// the filters handler trims the name before the client sees it.
func TestScriptNameWithAnEmbeddedLineBreakIsRejected(t *testing.T) {
	store := testStore()
	if err := store.AddScript(testUser, "work", "keep;\n", false); err != nil {
		t.Fatalf("seed script: %v", err)
	}
	h := startServer(t, store, nil)

	c, err := Dial(t.Context(), plainConfig(h), testUser, testPass)
	if err != nil {
		t.Fatalf("dial: %v", err)
	}
	defer c.Close()

	for _, name := range []string{"a\r\nb", "a\rb", "a\nb", "a\x00b"} {
		if _, err := c.PutScript(t.Context(), name, "keep;\n"); !errors.Is(err, ErrScriptName) {
			t.Errorf("PutScript(%q) = %v, want ErrScriptName", name, err)
		}
		if err := c.SetActive(t.Context(), name); !errors.Is(err, ErrScriptName) {
			t.Errorf("SetActive(%q) = %v, want ErrScriptName", name, err)
		}
		if err := c.DeleteScript(t.Context(), name); !errors.Is(err, ErrScriptName) {
			t.Errorf("DeleteScript(%q) = %v, want ErrScriptName", name, err)
		}
	}

	// Nothing was written to the shared connection, so the session still works
	// and holds no extra script: the refusals did not leave it desynchronised.
	if _, err := c.PutScript(t.Context(), "after", "keep;\n"); err != nil {
		t.Fatalf("PutScript after the refusals: %v", err)
	}
	scripts, err := c.ListScripts(t.Context())
	if err != nil {
		t.Fatalf("list scripts: %v", err)
	}
	if len(scripts) != 2 {
		t.Fatalf("scripts = %+v, want the seeded script and the one saved after the refusals", scripts)
	}
	for _, script := range scripts {
		if script.Name != "work" && script.Name != "after" {
			t.Errorf("scripts = %+v, want only work and after", scripts)
		}
	}
	if content, err := c.GetScript(t.Context(), "work"); err != nil || content != "keep;\n" {
		t.Errorf("GetScript(work) = (%q, %v), want the seeded content intact", content, err)
	}

	// Whitespace the handler trims is not rejected here: the client's rule is
	// the embedded break, and a name that only has edges keeps working.
	if _, err := c.PutScript(t.Context(), "late", "keep;\n"); err != nil {
		t.Errorf("PutScript(late) = %v, want a name without an embedded break accepted", err)
	}
}

// TestGetScriptRejectsAScriptNameWithAnEmbeddedLineBreak proves the read side
// applies the same name rule as the mutations. At HEAD GetScript quoted the
// name straight onto the wire: `GETSCRIPT "a<CRLF>DELETESCRIPT "work""` became
// two protocol lines, so the second one ran against the caller's account and
// the shared connection was left holding a reply nobody would read.
func TestGetScriptRejectsAScriptNameWithAnEmbeddedLineBreak(t *testing.T) {
	store := testStore()
	if err := store.AddScript(testUser, "work", "keep;\n", false); err != nil {
		t.Fatalf("seed script: %v", err)
	}
	h := startServer(t, store, nil)

	c, err := Dial(t.Context(), plainConfig(h), testUser, testPass)
	if err != nil {
		t.Fatalf("dial: %v", err)
	}
	defer c.Close()

	for _, name := range []string{"a\r\nb", "a\rb", "a\nb", "a\x00b", "a\r\nDELETESCRIPT \"work\""} {
		if _, err := c.GetScript(t.Context(), name); !errors.Is(err, ErrScriptName) {
			t.Errorf("GetScript(%q) = %v, want ErrScriptName", name, err)
		}
	}

	// The refusal cost the connection nothing: the seeded script is still there
	// and the session is still in step.
	if content, err := c.GetScript(t.Context(), "work"); err != nil || content != "keep;\n" {
		t.Errorf("GetScript(work) = (%q, %v), want the seeded content intact", content, err)
	}
	scripts, err := c.ListScripts(t.Context())
	if err != nil {
		t.Fatalf("list scripts after the refusals: %v", err)
	}
	if len(scripts) != 1 || scripts[0].Name != "work" {
		t.Errorf("scripts = %+v, want only the seeded work script", scripts)
	}
}

// TestQuoteCannotFrameSplit proves the quoting helper is a framing backstop on
// its own, so a future value path that forgets checkScriptName cannot put a
// second protocol line on the stream.
func TestQuoteCannotFrameSplit(t *testing.T) {
	for _, in := range []string{"a\r\nb", "a\rb", "a\nb", "a\x00b", "x\"y\\z"} {
		if got := quote(in); strings.ContainsAny(got, "\r\n\x00") {
			t.Errorf("quote(%q) = %q, want no CR, LF or NUL in the result", in, got)
		}
	}
	if got, want := quote(`a"b\c`), `"a\"b\\c"`; got != want {
		t.Errorf("quote = %q, want %q", got, want)
	}
}
