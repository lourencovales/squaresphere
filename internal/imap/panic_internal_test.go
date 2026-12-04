package imap

import (
	"bytes"
	"log/slog"
	"strings"
	"testing"
	"time"
)

// TestBoundedWaitRecoversCommandPanic proves the command goroutine cannot take
// the process down. A panic inside fn is recovered, logged at error with its
// stack, and turned into an error for the caller — which is the only way the
// caller learns, since an abandoned goroutine can report nothing else. The
// connection is marked broken in the same breath: a panic unwound through an
// IMAP exchange leaves the reply in the reader unknown, so the pool must discard
// the connection rather than reuse it.
func TestBoundedWaitRecoversCommandPanic(t *testing.T) {
	var logged bytes.Buffer
	client := &Client{addr: "test:993", log: slog.New(slog.NewTextHandler(&logged, nil))}

	err := boundedWait(t.Context(), time.Second, client, func() error { panic("boom") })
	if err == nil {
		t.Fatal("boundedWait with a panicking command error = nil, want an error naming the panic")
	}
	if !strings.Contains(err.Error(), "panicked") || !strings.Contains(err.Error(), "boom") {
		t.Errorf("boundedWait error = %q, want it to name the recovered panic", err)
	}
	if !client.isBroken() {
		t.Error("client is not marked broken after a panicking command; the pool would reuse a connection in an unknown state")
	}

	out := logged.String()
	if !strings.Contains(out, "level=ERROR") {
		t.Errorf("panic log level: got %q, want a record at ERROR", out)
	}
	if !strings.Contains(out, "stack=") || !strings.Contains(out, "panic_internal_test.go") {
		t.Errorf("panic log has no stack: got %q, want the recovered stack trace", out)
	}
}
