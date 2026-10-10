package integration

import (
	"context"
	"errors"
	"net"
	"os"
	"strconv"
	"testing"
	"time"

	"git.assilvestrar.club/lourenco/webmail/internal/config"
	"git.assilvestrar.club/lourenco/webmail/internal/managesieve"
)

// TestManageSieveFilterRoundTrip exercises the ManageSieve client against the
// dev server named by WEBMAIL_MANAGESIEVE_HOST/PORT (falling back to the config
// defaults) with the test1 account. It skips when the suite's dev environment
// is absent or the ManageSieve port does not answer: the reference server's
// 4190 listener and Pigeonhole delivery are unverified, so its absence must not
// fail the build. A reachable server that rejects the credentials still fails.
//
// The script it writes is uniquely named per run and removed before the test
// ends, so it never clobbers a real filter.
func TestManageSieveFilterRoundTrip(t *testing.T) {
	loadDevEnv(t)

	host := os.Getenv("WEBMAIL_MANAGESIEVE_HOST")
	if host == "" {
		host = config.Defaults().ManageSieve.Host
	}
	port := config.Defaults().ManageSieve.Port
	if raw := os.Getenv("WEBMAIL_MANAGESIEVE_PORT"); raw != "" {
		p, err := strconv.Atoi(raw)
		if err != nil {
			t.Fatalf("WEBMAIL_MANAGESIEVE_PORT: %v", err)
		}
		port = p
	}
	user := requireEnv(t, "WEBMAIL_TEST1_USER")
	pass := requireEnv(t, "WEBMAIL_TEST1_PASS")

	// Honor the configured TLS mode so a reachable STARTTLS (or cleartext
	// loopback) endpoint is exercised instead of being skipped when implicit
	// TLS is not what the dev server offers.
	tlsMode := config.Defaults().ManageSieve.TLSMode
	if mode := os.Getenv("WEBMAIL_MANAGESIEVE_TLS_MODE"); mode != "" {
		tlsMode = mode
	}

	ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
	defer cancel()

	cfg := managesieve.Config{
		Host:    host,
		Port:    port,
		TLSMode: tlsMode,
		Dialer:  &net.Dialer{Timeout: 5 * time.Second},
		Timeout: 10 * time.Second,
	}
	c, err := managesieve.Dial(ctx, cfg, user, pass)
	if err != nil {
		if errors.Is(err, managesieve.ErrDial) {
			t.Skipf("ManageSieve at %s:%d is unavailable (the reference server's 4190 status is unverified): %v", host, port, err)
		}
		t.Fatalf("dial %s:%d: %v", host, port, err)
	}
	defer c.Close()

	if _, err := c.ListScripts(ctx); err != nil {
		t.Fatalf("LISTSCRIPTS: %v", err)
	}
	if _, err := c.CheckScript(ctx, "require [\"fileinto\"];\nfileinto \"News\";\n"); err != nil {
		t.Fatalf("CHECKSCRIPT: %v", err)
	}

	name := scratchName("WebmailFilterTest")
	const content = "keep;\n"
	if _, err := c.PutScript(ctx, name, content); err != nil {
		t.Fatalf("PUTSCRIPT %q: %v", name, err)
	}
	t.Cleanup(func() {
		// The connection is closed by the deferred Close after this runs, but
		// use a fresh context so a cancelled test context cannot skip cleanup.
		_ = c.DeleteScript(context.WithoutCancel(ctx), name)
	})

	got, err := c.GetScript(ctx, name)
	if err != nil {
		t.Fatalf("GETSCRIPT %q: %v", name, err)
	}
	if got != content {
		t.Errorf("GETSCRIPT %q = %q, want %q", name, got, content)
	}

	if err := c.DeleteScript(ctx, name); err != nil {
		t.Fatalf("DELETESCRIPT %q: %v", name, err)
	}
}
