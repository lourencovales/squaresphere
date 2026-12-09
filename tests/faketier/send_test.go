// This file exercises the SMTP submission client (internal/smtp) against the
// in-process submission server: it submits a message over STARTTLS with AUTH
// and asserts the fake recorded the exact envelope and DATA, then checks a
// rejected password maps to ErrAuth.
package faketier

import (
	"errors"
	"testing"
	"time"

	internalsmtp "git.assilvestrar.club/lourenco/squaresphere/internal/smtp"
)

// TestSendSubmissionRoundTrip submits a message and checks the fake server
// received exactly it.
func TestSendSubmissionRoundTrip(t *testing.T) {
	fake := startFakeSMTP(t)

	client := internalsmtp.NewClient(internalsmtp.Config{
		Host:        fake.host,
		Port:        fake.port,
		TLSMode:     "starttls",
		TLSConfig:   fake.tls,
		Timeout:     10 * time.Second,
		DialTimeout: 5 * time.Second,
	})

	data := []byte("From: " + fakeUser + "\r\n" +
		"To: someone@example.test\r\n" +
		"Subject: submit me\r\n" +
		"\r\n" +
		"body\r\n")
	if err := client.Send(t.Context(), fakeUser, fakePass, &internalsmtp.Message{
		From:       fakeUser,
		Recipients: []string{"someone@example.test"},
		Data:       data,
	}); err != nil {
		t.Fatalf("Send: %v", err)
	}

	recorded := fake.recorded()
	if len(recorded) != 1 {
		t.Fatalf("fake recorded %d transactions, want 1", len(recorded))
	}
	got := recorded[0]
	if got.From != fakeUser {
		t.Errorf("envelope from = %q, want %q", got.From, fakeUser)
	}
	if len(got.Rcpt) != 1 || got.Rcpt[0] != "someone@example.test" {
		t.Errorf("envelope recipients = %v, want [someone@example.test]", got.Rcpt)
	}
	if string(got.Data) != string(data) {
		t.Errorf("recorded DATA = %q, want %q", got.Data, data)
	}
}

// TestSendWrongPasswordIsErrAuth proves a rejected AUTH surfaces as ErrAuth.
func TestSendWrongPasswordIsErrAuth(t *testing.T) {
	fake := startFakeSMTP(t)

	client := internalsmtp.NewClient(internalsmtp.Config{
		Host:        fake.host,
		Port:        fake.port,
		TLSMode:     "starttls",
		TLSConfig:   fake.tls,
		Timeout:     10 * time.Second,
		DialTimeout: 5 * time.Second,
	})
	err := client.Send(t.Context(), fakeUser, "wrong-password", &internalsmtp.Message{
		From:       fakeUser,
		Recipients: []string{"someone@example.test"},
		Data:       []byte("From: x\r\n\r\nbody\r\n"),
	})
	if !errors.Is(err, internalsmtp.ErrAuth) {
		t.Fatalf("Send with wrong password error = %v, want ErrAuth", err)
	}
}
