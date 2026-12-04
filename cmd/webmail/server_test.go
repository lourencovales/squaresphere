package main

import (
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

	"git.assilvestrar.club/lourenco/webmail/internal/config"
)

// testConfig returns the development defaults with the listener pinned to a
// loopback address, so a test that starts a server does not depend on the
// deployment's port.
func testConfig() *config.Config {
	cfg := config.Defaults()
	cfg.Server.ListenAddr = "127.0.0.1:0"
	return &cfg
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
	done := make(chan error, 1)
	go func() { done <- serve(srv, cfg.Server.TLS, ln) }()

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
		ln.Close()
		<-done
		t.Fatalf("GET %s over TLS: %v (a TLS-enabled listener must not fall back to cleartext)", url, err)
	}
	resp.Body.Close()
	if resp.TLS == nil {
		t.Error("response has no TLS state: the listener answered plaintext")
	}
	ln.Close()
	<-done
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
	if err := serve(srv, cfg.Server.TLS, ln); err == nil {
		t.Fatal("serve returned nil with unusable TLS files, want an error: cleartext on a " +
			"TLS-enabled port is a silent downgrade")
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
