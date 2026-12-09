package imap

import (
	"log/slog"
	"strings"
	"testing"
)

// TestWireDebugWriterRedactsCredentials proves the wire dump is safe to run at
// debug level in production: LOGIN and AUTHENTICATE arguments are replaced,
// while a CAPABILITY line advertising AUTH= mechanisms — which contains the
// same substring — is left intact, and a line split across writes is held
// until its terminator arrives.
func TestWireDebugWriterRedactsCredentials(t *testing.T) {
	var out strings.Builder
	// slog's default handler writes to stderr; route it to the builder so the
	// redacted lines are assertable.
	prev := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&out, &slog.HandlerOptions{Level: slog.LevelDebug})))
	t.Cleanup(func() { slog.SetDefault(prev) })

	w := NewWireDebugWriter()
	// A LOGIN split across two writes, then capability and an untagged line.
	w.Write([]byte("T1 LOGIN \"al"))
	w.Write([]byte("ice\" \"hunter2 secret\"\r\n"))
	w.Write([]byte("* CAPABILITY IMAP4rev1 AUTH=PLAIN AUTH=LOGIN\r\n"))
	w.Write([]byte("* 3 EXISTS\r\n"))

	got := out.String()
	if strings.Contains(got, "hunter2") {
		t.Errorf("the wire dump leaked the password:\n%s", got)
	}
	if !strings.Contains(got, "T1 LOGIN <redacted>") {
		t.Errorf("the LOGIN line was not logged redacted:\n%s", got)
	}
	if !strings.Contains(got, "AUTH=PLAIN") {
		t.Errorf("the CAPABILITY line lost its mechanisms:\n%s", got)
	}
	if !strings.Contains(got, "* 3 EXISTS") {
		t.Errorf("the untagged line is missing:\n%s", got)
	}
}
