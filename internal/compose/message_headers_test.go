package compose_test

import (
	"bytes"
	"net/mail"
	"strings"
	"testing"

	"git.assilvestrar.club/lourenco/squaresphere/internal/compose"
	"github.com/emersion/go-message"
)

// TestWriteBccAndExtraHeaders covers the two writer additions the compose and
// draft paths rely on: a Bcc address list, and caller-supplied extra fields.
func TestWriteBccAndExtraHeaders(t *testing.T) {
	msg := &compose.Message{
		From:    []*mail.Address{mustAddress(t, "Alice <alice@example.com>")},
		To:      []*mail.Address{mustAddress(t, "Bob <bob@example.com>")},
		Bcc:     []*mail.Address{mustAddress(t, "Carol <carol@example.com>")},
		Subject: "hello",
		Text:    "body",
		Headers: []compose.HeaderField{{Key: "X-Webmail-Draft", Value: "alice@example.com"}},
	}

	var buf bytes.Buffer
	if err := compose.Write(&buf, msg); err != nil {
		t.Fatalf("Write: %v", err)
	}
	e, err := message.Read(bytes.NewReader(buf.Bytes()))
	if err != nil {
		t.Fatalf("message.Read: %v", err)
	}

	if got := e.Header.Get("Bcc"); !strings.Contains(got, "carol@example.com") {
		t.Errorf("Bcc = %q, want it to carry carol@example.com", got)
	}
	if got := e.Header.Get("X-Webmail-Draft"); got != "alice@example.com" {
		t.Errorf("X-Webmail-Draft = %q, want alice@example.com", got)
	}
}

// TestWriteExtraHeaderInjectionNeutralized proves the extra-field path carries
// the same CR/LF guard as the standard fields.
func TestWriteExtraHeaderInjectionNeutralized(t *testing.T) {
	msg := &compose.Message{
		From:    []*mail.Address{mustAddress(t, "Alice <alice@example.com>")},
		To:      []*mail.Address{mustAddress(t, "Bob <bob@example.com>")},
		Subject: "hi",
		Text:    "body",
		Headers: []compose.HeaderField{{Key: "X-Draft", Value: "ok\r\nX-Injected: yes"}},
	}

	var buf bytes.Buffer
	if err := compose.Write(&buf, msg); err != nil {
		t.Fatalf("Write: %v", err)
	}
	if bytes.Contains(buf.Bytes(), []byte("\r\nX-Injected:")) {
		t.Fatalf("extra header injected a field:\n%s", buf.Bytes())
	}
	e, err := message.Read(bytes.NewReader(buf.Bytes()))
	if err != nil {
		t.Fatalf("message.Read: %v", err)
	}
	if got := e.Header.Get("X-Draft"); got != "okX-Injected: yes" {
		t.Errorf("X-Draft = %q, want the CR/LF stripped from the value", got)
	}
}
