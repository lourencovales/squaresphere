package main

import (
	"os"
	"path/filepath"
	"testing"
)

// TestCaptureComposeReply covers the reader interaction end to end: the mail
// page opens its newest message into the pane, then the message's reply form.
// It is the shape that failed in every phase-0 run with a bare
// "context deadline exceeded".
//
// It skips unless a live app answers at WEBMAIL_SMOKE_BASE: this module's
// probes are on demand and never wired into go test or CI (see the README),
// and the check needs a signed-in session, a non-empty INBOX and a real
// Chrome. Point it at a running app to run it:
//
//	WEBMAIL_SMOKE_BASE=http://127.0.0.1:8081 go test -run ComposeReply ./cmd/shots
func TestCaptureComposeReply(t *testing.T) {
	base := os.Getenv(appBaseEnv)
	if base == "" {
		t.Skip(appBaseEnv + " is unset: no live app to capture")
	}
	env, err := loadDevEnv(devEnvPath)
	if err != nil {
		t.Fatalf("load dev env: %v", err)
	}
	user, pass := env["WEBMAIL_TEST1_USER"], env["WEBMAIL_TEST1_PASS"]
	if user == "" || pass == "" {
		t.Fatalf("%s carries no WEBMAIL_TEST1_USER/PASS", devEnvPath)
	}

	dst := filepath.Join(t.TempDir(), "compose-reply-1440x900-light.png")
	p := page{name: "compose-reply", path: "/mail", reply: true}
	if err := capture(base, user, pass, p, viewport{1440, 900, "desktop"}, "light", dst); err != nil {
		t.Fatalf("capture %s: %v", p.name, err)
	}
	st, err := os.Stat(dst)
	if err != nil {
		t.Fatalf("stat capture: %v", err)
	}
	if st.Size() == 0 {
		t.Fatal("capture wrote an empty PNG")
	}
}
