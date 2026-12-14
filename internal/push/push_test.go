package push

import (
	"bytes"
	"crypto/ecdh"
	"crypto/rand"
	"encoding/base64"
	"errors"
	"io"
	"net/http"
	"strings"
	"testing"
)

// stubTransport answers every request with a canned status, recording what
// the adapter asked for. It stands in for a push service, so the
// status-to-verdict mapping — the adapter's whole job — is exercised without
// reaching a real one.
type stubTransport struct {
	status int
	reqs   []*http.Request
}

func (s *stubTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	s.reqs = append(s.reqs, r)
	body := "stub"
	return &http.Response{
		StatusCode: s.status,
		Body:       io.NopCloser(strings.NewReader(body)),
		Header:     make(http.Header),
		Request:    r,
	}, nil
}

// stubClient adapts the stub transport to the library's HTTPClient shape.
type stubClient struct{ t *stubTransport }

func (c stubClient) Do(r *http.Request) (*http.Response, error) {
	return c.t.RoundTrip(r)
}

// vapidConfig returns throwaway VAPID material: a real P-256 keypair
// generated at test start. The library parses the private key as an ECDSA
// scalar before the stub transport ever answers, so the shape must be
// valid, not merely plausible — and generating it here keeps what looks
// like a credential out of the source tree. It signs nothing real.
func vapidConfig(t *testing.T) SenderConfig {
	t.Helper()
	priv, err := ecdh.P256().GenerateKey(rand.Reader)
	if err != nil {
		t.Fatalf("generate vapid keypair: %v", err)
	}
	privBytes := priv.Bytes()
	return SenderConfig{
		PublicKey:  base64.RawURLEncoding.EncodeToString(priv.PublicKey().Bytes()),
		PrivateKey: base64.RawURLEncoding.EncodeToString(privBytes),
		Subject:    "mailto:ops@example.test",
		TTL:        300,
	}
}

// senderFor returns a webpushSender riding the stub transport.
func senderFor(t *testing.T, tr *stubTransport) Sender {
	t.Helper()
	return &webpushSender{cfg: vapidConfig(t), client: stubClient{t: tr}}
}

const testSubEndpoint = "https://push.example.test/send/abc"

// testSub returns a subscription whose client keys are real: RFC 8291
// encryption uses the p256dh key to seal the payload before the transport is
// called, so a fabricated point would be rejected before the stub answers.
func testSub(t *testing.T) Subscription {
	t.Helper()
	client, err := ecdh.P256().GenerateKey(rand.Reader)
	if err != nil {
		t.Fatalf("generate client keypair: %v", err)
	}
	p256dh := client.PublicKey().Bytes()
	auth := make([]byte, 16)
	if _, err := rand.Read(auth); err != nil {
		t.Fatalf("generate auth secret: %v", err)
	}
	return Subscription{ID: 1, UserID: 7, Endpoint: testSubEndpoint,
		P256dh: base64.RawURLEncoding.EncodeToString(p256dh),
		Auth:   base64.RawURLEncoding.EncodeToString(auth)}
}

// TestSendVerdictMapping pins the seam's contract: 404/410 are the one
// durable verdict and come back as ErrGone so the sweep prunes; 2xx is
// success; every other status is a transient ErrDelivery carrying the status
// for the log — never ErrGone, because pruning on a 500 would drop a live
// subscription.
func TestSendVerdictMapping(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name    string
		status  int
		wantErr error // nil means success
	}{
		{"200 accepted", 200, nil},
		{"201 created", 201, nil},
		{"404 gone", 404, ErrGone},
		{"410 gone", 410, ErrGone},
		{"429 throttled", 429, ErrDelivery},
		{"500 server error", 500, ErrDelivery},
		{"503 unavailable", 503, ErrDelivery},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			tr := &stubTransport{status: tc.status}
			err := senderFor(t, tr).Send(t.Context(), testSub(t), []byte(`{"t":1}`))

			switch {
			case tc.wantErr == nil:
				if err != nil {
					t.Fatalf("status %d: want success, got %v", tc.status, err)
				}
			default:
				if !errors.Is(err, tc.wantErr) {
					t.Fatalf("status %d: want %v, got %v", tc.status, tc.wantErr, err)
				}
			}
			if tc.wantErr == ErrGone && errors.Is(err, ErrDelivery) {
				t.Fatalf("status %d: gone must not also report delivery", tc.status)
			}
		})
	}
}

// A transport failure (DNS, TLS, reset) is transient by definition: it is
// ErrDelivery, never ErrGone, so a network blip cannot prune a live
// subscription.
func TestSendTransportErrorIsDelivery(t *testing.T) {
	t.Parallel()

	s := &webpushSender{
		cfg:    SenderConfig{Subject: "mailto:ops@example.test", TTL: 60},
		client: failingClient{},
	}
	err := s.Send(t.Context(), testSub(t), []byte(`{}`))
	if !errors.Is(err, ErrDelivery) {
		t.Fatalf("transport error: want ErrDelivery, got %v", err)
	}
	if errors.Is(err, ErrGone) {
		t.Fatal("transport error must never report ErrGone")
	}
}

type failingClient struct{}

func (failingClient) Do(*http.Request) (*http.Response, error) {
	return nil, errors.New("connection reset")
}

// TestValidateEndpoint pins the endpoint shape a push service must have: an
// https URL on the default port with no userinfo, and no direct IP literal in
// a non-public range.
func TestValidateEndpoint(t *testing.T) {
	t.Parallel()
	valid := []string{
		"https://push.example.test/send/abc",
		"https://fcm.googleapis.com/fcm/send/abc",
		"https://updates.push.services.mozilla.com/wpush/v2/xyz",
		"https://web.push.apple.com/abc",
	}
	for _, endpoint := range valid {
		if err := ValidateEndpoint(endpoint); err != nil {
			t.Errorf("ValidateEndpoint(%q) = %v, want nil", endpoint, err)
		}
	}

	invalid := []string{
		"",
		"not a url",
		"http://push.example.test/send/abc",
		"//push.example.test/send/abc",
		"https:///send/abc",
		"https://push.example.test:8443/send/abc",
		"https://user:pass@push.example.test/send/abc",
		"https://127.0.0.1/send/abc",
		"https://169.254.169.254/latest/meta-data",
		"https://10.0.0.1/send/abc",
		"https://[::1]/send/abc",
		"https://[::ffff:127.0.0.1]/send/abc",
		"https://100.64.1.1/send/abc",
	}
	for _, endpoint := range invalid {
		if err := ValidateEndpoint(endpoint); !errors.Is(err, ErrEndpoint) {
			t.Errorf("ValidateEndpoint(%q) error = %v, want ErrEndpoint", endpoint, err)
		}
	}
}

// TestGuardEndpointAddrRefusesNonPublicAddresses proves the dial-time guard,
// which sees the resolved address a hostname points at: loopback, private,
// link-local, mapped and reserved ranges are refused while a public address is
// allowed through.
func TestGuardEndpointAddrRefusesNonPublicAddresses(t *testing.T) {
	t.Parallel()
	blocked := []string{
		"127.0.0.1:443",
		"10.0.0.5:443",
		"172.16.0.1:443",
		"192.168.1.1:443",
		"169.254.169.254:443",
		"100.64.0.1:443",
		"0.0.0.0:443",
		"[::1]:443",
		"[::ffff:127.0.0.1]:443",
		"[fe80::1]:443",
	}
	for _, address := range blocked {
		if err := guardEndpointAddr("tcp", address, nil); !errors.Is(err, ErrEndpointBlocked) {
			t.Errorf("guardEndpointAddr(%q) = %v, want ErrEndpointBlocked", address, err)
		}
	}
	for _, address := range []string{"93.184.216.34:443", "[2606:2800:220:1:248:1893:25c8:1946]:443"} {
		if err := guardEndpointAddr("tcp", address, nil); err != nil {
			t.Errorf("guardEndpointAddr(%q) = %v, want nil", address, err)
		}
	}
}

// TestEndpointClientBlocksLoopbackDial proves the transport actually installs
// the guard: a dial to a loopback endpoint fails with ErrEndpointBlocked.
func TestEndpointClientBlocksLoopbackDial(t *testing.T) {
	client := newEndpointClient()
	_, err := client.Get("https://127.0.0.1:1/")
	if !errors.Is(err, ErrEndpointBlocked) {
		t.Fatalf("Get(loopback) error = %v, want ErrEndpointBlocked", err)
	}
}

// TestSendRefusesNonPermittedEndpointBeforeTransport proves a stored endpoint
// that fails validation never reaches the HTTP transport.
func TestSendRefusesNonPermittedEndpointBeforeTransport(t *testing.T) {
	t.Parallel()
	tr := &stubTransport{status: http.StatusCreated}
	sub := testSub(t)
	sub.Endpoint = "http://push.example.test/send/abc"
	err := senderFor(t, tr).Send(t.Context(), sub, []byte(`{}`))
	if !errors.Is(err, ErrDelivery) || !errors.Is(err, ErrEndpoint) {
		t.Fatalf("Send(plain http) error = %v, want ErrDelivery wrapping ErrEndpoint", err)
	}
	if len(tr.reqs) != 0 {
		t.Errorf("transport received %d requests, want 0", len(tr.reqs))
	}
}

// TestNewSenderUsesBoundedClient proves the production sender carries a client
// with an overall timeout and redirect refusal, so one stalled or redirecting
// endpoint cannot hold the reminder sweep open.
func TestNewSenderUsesBoundedClient(t *testing.T) {
	t.Parallel()
	s, ok := NewSender(SenderConfig{}).(*webpushSender)
	if !ok {
		t.Fatalf("NewSender returned %T, want *webpushSender", NewSender(SenderConfig{}))
	}
	client, ok := s.client.(*http.Client)
	if !ok {
		t.Fatalf("client = %T, want *http.Client", s.client)
	}
	if client.Timeout <= 0 {
		t.Errorf("client timeout = %v, want a positive overall timeout", client.Timeout)
	}
	if client.CheckRedirect == nil {
		t.Error("client CheckRedirect is nil: redirects would be followed")
	}
}

// TestSendRequestShape checks what the adapter asks the push service for,
// at the headers the RFCs pin: the subscription's endpoint, the aes128gcm
// content encoding, the TTL and urgency the config chose, and an
// Authorization header — the VAPID JWT's presence, not its signature.
func TestSendRequestShape(t *testing.T) {
	t.Parallel()

	tr := &stubTransport{status: 201}
	err := senderFor(t, tr).Send(t.Context(), testSub(t), []byte(`{"t":1}`))
	if err != nil {
		t.Fatalf("send: %v", err)
	}
	if len(tr.reqs) != 1 {
		t.Fatalf("want exactly one request, got %d", len(tr.reqs))
	}
	r := tr.reqs[0]
	if r.Method != http.MethodPost {
		t.Errorf("method = %q, want POST", r.Method)
	}
	if r.URL.String() != testSubEndpoint {
		t.Errorf("url = %q, want the subscription's endpoint", r.URL.String())
	}
	if got := r.Header.Get("Content-Encoding"); got != "aes128gcm" {
		t.Errorf("Content-Encoding = %q, want aes128gcm (RFC 8291)", got)
	}
	if got := r.Header.Get("TTL"); got != "300" {
		t.Errorf("TTL = %q, want the configured 300", got)
	}
	if got := r.Header.Get("Urgency"); got != "high" {
		t.Errorf("Urgency = %q, want high: a reminder is time-critical", got)
	}
	if got := r.Header.Get("Authorization"); !strings.HasPrefix(got, "vapid ") {
		t.Errorf("Authorization = %q, want a vapid scheme header", got)
	}
	body, err := io.ReadAll(r.Body)
	if err != nil || len(body) == 0 {
		t.Errorf("request body unreadable or empty: %v", err)
	}
	// The library encrypts before the transport sees the payload, so the
	// wire body must differ from the plaintext — a 201 with the plaintext
	// on the wire would be a security bug, not a mapping one.
	if bytes.Equal(body, []byte(`{"t":1}`)) {
		t.Error("wire body equals the plaintext: the payload was not encrypted")
	}
}
