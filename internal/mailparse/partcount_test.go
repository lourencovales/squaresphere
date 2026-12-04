package mailparse

import (
	"errors"
	"fmt"
	"strings"
	"testing"
)

// partsMessage renders a multipart/mixed message of n tiny parts: the first is
// the plain body, the rest are one-byte attachments, so a part-count cap is
// exercised without any part nearing the per-part size cap.
func partsMessage(n int) string {
	var b strings.Builder
	b.WriteString("Subject: many parts\r\nMIME-Version: 1.0\r\n")
	b.WriteString("Content-Type: multipart/mixed; boundary=\"many\"\r\n\r\n")
	b.WriteString("--many\r\nContent-Type: text/plain; charset=utf-8\r\n\r\nbody\r\n")
	for i := 1; i < n; i++ {
		fmt.Fprintf(&b, "--many\r\nContent-Type: application/octet-stream\r\n")
		fmt.Fprintf(&b, "Content-Disposition: attachment; filename=\"f%d.bin\"\r\n\r\nx\r\n", i)
	}
	b.WriteString("--many--\r\n")
	return b.String()
}

// TestParsePartCountAtTheCapIsFine proves the part cap rejects nothing the other
// limits accept: a message carrying exactly maxPartCount parts parses with no
// part error, its body and every attachment intact.
func TestParsePartCountAtTheCapIsFine(t *testing.T) {
	m, err := Parse(strings.NewReader(partsMessage(maxPartCount)), Options{})
	if err != nil {
		t.Fatalf("Parse: %v", err)
	}
	if len(m.Errors) != 0 {
		t.Fatalf("Errors = %v, want none at the cap", m.Errors)
	}
	if m.Plain != "body" {
		t.Errorf("Plain = %q, want the body", m.Plain)
	}
	if got := len(m.Attachments); got != maxPartCount-1 {
		t.Errorf("len(Attachments) = %d, want %d", got, maxPartCount-1)
	}
}

// TestParsePartCountPastTheCapIsReported proves one more part than the cap takes
// the same path as the depth and no-boundary breaches: a per-part error is
// collected instead of failing the message, so the body still renders and the
// reader is warned about the part that was left out.
func TestParsePartCountPastTheCapIsReported(t *testing.T) {
	m, err := Parse(strings.NewReader(partsMessage(maxPartCount+1)), Options{})
	if err != nil {
		t.Fatalf("Parse returned a fatal error: %v", err)
	}
	if m.Plain != "body" {
		t.Errorf("Plain = %q, want the body to survive the cap", m.Plain)
	}
	if len(m.Errors) == 0 {
		t.Fatal("Errors = none, want the part-count cap reported")
	}
	if !errors.Is(m.Errors[0], errMaxPartCount) {
		t.Errorf("Errors[0] = %v, want errMaxPartCount", m.Errors[0])
	}
	if got := len(m.Attachments); got >= maxPartCount {
		t.Errorf("len(Attachments) = %d, want fewer than the cap %d", got, maxPartCount)
	}
}
