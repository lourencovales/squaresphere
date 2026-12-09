package main

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"math/big"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"testing"
	"time"

	"git.assilvestrar.club/lourenco/squaresphere/internal/config"
)

// testConfig returns the development defaults with the listener pinned to a
// loopback address, so a test that starts a server does not depend on the
// deployment's port.
func testConfig() *config.Config {
	cfg := config.Defaults()
	cfg.Server.ListenAddr = "127.0.0.1:0"
	return &cfg
}

// TestNewHTTPServerAppliesTimeouts pins the slow-client bounds. ReadTimeout,
// WriteTimeout and MaxHeaderBytes are the ones that close the slow-client class:
// ReadTimeout bounds a dribbled body, MaxHeaderBytes a dribbled header set, and
// WriteTimeout a reader that stops taking bytes. The three paths that legitimately
// take longer than the backstop — a /mail/updates long poll, an attachment or
// part stream, and /static/ — override it per response through
// http.ResponseController, which is what makes a fixed WriteTimeout safe here.
func TestNewHTTPServerAppliesTimeouts(t *testing.T) {
	t.Parallel()

	srv := newHTTPServer(testConfig(), http.NewServeMux())

	if srv.ReadHeaderTimeout != readHeaderTimeout {
		t.Errorf("ReadHeaderTimeout = %v, want %v", srv.ReadHeaderTimeout, readHeaderTimeout)
	}
	if srv.ReadTimeout != readTimeout {
		t.Errorf("ReadTimeout = %v, want %v", srv.ReadTimeout, readTimeout)
	}
	if srv.WriteTimeout != writeTimeout {
		t.Errorf("WriteTimeout = %v, want %v: without a backstop a client that reads one byte and "+
			"stops pins its goroutine and connection indefinitely on any non-overriding response",
			srv.WriteTimeout, writeTimeout)
	}
	if srv.IdleTimeout != idleTimeout {
		t.Errorf("IdleTimeout = %v, want %v", srv.IdleTimeout, idleTimeout)
	}
	if srv.MaxHeaderBytes != maxHeaderBytes {
		t.Errorf("MaxHeaderBytes = %d, want %d", srv.MaxHeaderBytes, maxHeaderBytes)
	}
	if writeTimeout <= realtimeWriteBudget {
		t.Errorf("WriteTimeout %v is not above the %v stream write budget: the backstop would cut a stream "+
			"write before its handler's own deadline was reached", writeTimeout, realtimeWriteBudget)
	}
	if readTimeout <= realtimeWriteBudget {
		t.Errorf("ReadTimeout %v must exceed the %v stream write budget, or a stream holding its "+
			"connection open outlives it", readTimeout, realtimeWriteBudget)
	}
}

// TestNewHTTPServerEnablesTLS proves server.tls.enabled reaches the listener.
// Without it the documented [server.tls] section is inert: an operator who
// enables TLS gets cleartext HTTP on that port, and the session cookie's
// Secure attribute makes the browser drop the session.
func TestNewHTTPServerEnablesTLS(t *testing.T) {
	t.Parallel()

	cfg := testConfig()
	cfg.Server.TLS = config.TLS{Enabled: true, CertFile: "cert.pem", KeyFile: "key.pem"}

	srv := newHTTPServer(cfg, http.NewServeMux())
	if srv.TLSConfig == nil {
		t.Fatal("TLSConfig is nil with server.tls.enabled = true: the listener would serve plaintext")
	}
	if srv.TLSConfig.MinVersion != tls.VersionTLS12 {
		t.Errorf("TLSConfig.MinVersion = %#x, want tls.VersionTLS12 (%#x)", srv.TLSConfig.MinVersion, tls.VersionTLS12)
	}

	plain := newHTTPServer(testConfig(), http.NewServeMux())
	if plain.TLSConfig != nil {
		t.Errorf("TLSConfig = %+v with server.tls disabled, want nil", plain.TLSConfig)
	}
}

// TestServeServesTLSOverHTTPS starts the real serve loop with a throwaway
// self-signed certificate and proves the listener speaks TLS: a plaintext
// request to the same address must not be answered.
func TestServeServesTLSOverHTTPS(t *testing.T) {
	t.Parallel()

	certFile, keyFile := writeSelfSignedCert(t)
	cfg := testConfig()
	cfg.Server.TLS = config.TLS{Enabled: true, CertFile: certFile, KeyFile: keyFile}

	srv := newHTTPServer(cfg, http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Set-Cookie", "probe=1; Secure")
		_, _ = w.Write([]byte("ok"))
	}))

	ln, err := net.Listen("tcp", cfg.Server.ListenAddr)
	if err != nil {
		t.Fatalf("listen: %v", err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan error, 1)
	go func() { done <- serve(ctx, srv, cfg.Server.TLS, ln) }()

	client := &http.Client{
		Timeout: 5 * time.Second,
		Transport: &http.Transport{
			TLSClientConfig: &tls.Config{InsecureSkipVerify: true, MinVersion: tls.VersionTLS12},
		},
	}
	url := "https://" + ln.Addr().String() + "/"
	var resp *http.Response
	for range 100 {
		resp, err = client.Get(url)
		if err == nil {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	if err != nil {
		cancel()
		<-done
		t.Fatalf("GET %s over TLS: %v (a TLS-enabled listener must not fall back to cleartext)", url, err)
	}
	resp.Body.Close()
	if resp.TLS == nil {
		t.Error("response has no TLS state: the listener answered plaintext")
	}
	cancel()
	if err := <-done; err != nil {
		t.Errorf("serve over TLS returned %v, want nil", err)
	}
}

// TestServeWithoutCertificatesIsAnError proves the one outcome that must never
// survive: TLS enabled with unusable key material cannot silently degrade to
// cleartext. serve must fail, not serve HTTP.
func TestServeWithoutCertificatesIsAnError(t *testing.T) {
	t.Parallel()

	cfg := testConfig()
	cfg.Server.TLS = config.TLS{
		Enabled:  true,
		CertFile: filepath.Join(t.TempDir(), "missing-cert.pem"),
		KeyFile:  filepath.Join(t.TempDir(), "missing-key.pem"),
	}
	srv := newHTTPServer(cfg, http.NewServeMux())

	ln, err := net.Listen("tcp", cfg.Server.ListenAddr)
	if err != nil {
		t.Fatalf("listen: %v", err)
	}
	if err := serve(t.Context(), srv, cfg.Server.TLS, ln); err == nil {
		t.Fatal("serve returned nil with unusable TLS files, want an error: cleartext on a " +
			"TLS-enabled port is a silent downgrade")
	}
}

// TestServeDrainsInFlightRequest proves graceful shutdown: on cancellation the
// server stops accepting, lets the in-flight response finish, and returns nil
// rather than cutting the connection. That is the difference between a SIGTERM
// that completes a send and one that leaves the SMTP transaction half-written.
func TestServeDrainsInFlightRequest(t *testing.T) {
	t.Parallel()

	started := make(chan struct{})
	srv := newHTTPServer(testConfig(), http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		close(started)
		time.Sleep(300 * time.Millisecond)
		_, _ = w.Write([]byte("finished"))
	}))

	ln, err := net.Listen("tcp", srv.Addr)
	if err != nil {
		t.Fatalf("listen: %v", err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan error, 1)
	go func() { done <- serve(ctx, srv, config.TLS{}, ln) }()

	type result struct {
		status int
		body   string
		err    error
	}
	results := make(chan result, 1)
	go func() {
		resp, err := (&http.Client{Timeout: 10 * time.Second}).Get("http://" + ln.Addr().String() + "/")
		if err != nil {
			results <- result{err: err}
			return
		}
		defer resp.Body.Close()
		buf := make([]byte, 32)
		n, _ := resp.Body.Read(buf)
		results <- result{status: resp.StatusCode, body: string(buf[:n])}
	}()

	<-started
	cancel()

	got := <-results
	if got.err != nil {
		t.Fatalf("in-flight request failed during drain: %v", got.err)
	}
	if got.status != http.StatusOK || got.body != "finished" {
		t.Errorf("in-flight request got status %d body %q, want 200 %q: a drain that cuts the "+
			"response is not graceful", got.status, got.body, "finished")
	}
	if err := <-done; err != nil {
		t.Errorf("serve returned %v, want nil after a clean drain", err)
	}

	// Once drained, the listener is closed: a new request is refused.
	if _, err := (&http.Client{Timeout: time.Second}).Get("http://" + ln.Addr().String() + "/"); err == nil {
		t.Error("server still answers after shutdown, want the listener closed")
	}
}

// writeSelfSignedCert writes a throwaway certificate and key for 127.0.0.1 to a
// temporary directory and returns their paths.
func writeSelfSignedCert(t *testing.T) (certFile, keyFile string) {
	t.Helper()

	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatalf("generate key: %v", err)
	}
	tmpl := x509.Certificate{
		SerialNumber:          big.NewInt(1),
		Subject:               pkix.Name{CommonName: "localhost"},
		NotBefore:             time.Now().Add(-time.Hour),
		NotAfter:              time.Now().Add(time.Hour),
		KeyUsage:              x509.KeyUsageDigitalSignature | x509.KeyUsageCertSign,
		ExtKeyUsage:           []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
		BasicConstraintsValid: true,
		IsCA:                  true,
		IPAddresses:           []net.IP{net.ParseIP("127.0.0.1")},
		DNSNames:              []string{"localhost"},
	}
	der, err := x509.CreateCertificate(rand.Reader, &tmpl, &tmpl, &key.PublicKey, key)
	if err != nil {
		t.Fatalf("create certificate: %v", err)
	}
	keyDER, err := x509.MarshalECPrivateKey(key)
	if err != nil {
		t.Fatalf("marshal key: %v", err)
	}

	dir := t.TempDir()
	certFile = filepath.Join(dir, "cert.pem")
	keyFile = filepath.Join(dir, "key.pem")
	if err := os.WriteFile(certFile, pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der}), 0o600); err != nil {
		t.Fatalf("write certificate: %v", err)
	}
	if err := os.WriteFile(keyFile, pem.EncodeToMemory(&pem.Block{Type: "EC PRIVATE KEY", Bytes: keyDER}), 0o600); err != nil {
		t.Fatalf("write key: %v", err)
	}
	return certFile, keyFile
}
