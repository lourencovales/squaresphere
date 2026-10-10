package managesieve

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"errors"
	"math/big"
	"net"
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
