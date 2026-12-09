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
