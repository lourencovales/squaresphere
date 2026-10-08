package integration

import (
	"net"
	"strconv"
	"testing"
	"time"

	"git.assilvestrar.club/lourenco/webmail/internal/imap"
)

// TestQuotaGracefulUnavailable runs the quota fetch against the provided mail
// server, which does not advertise QUOTA. QuotaRoot must therefore report the
// unavailable state with no error, so the folder pane degrades gracefully
// instead of failing the folder load. It skips when the shared dev environment
// file is absent.
func TestQuotaGracefulUnavailable(t *testing.T) {
	loadDevEnv(t)

	host := requireEnv(t, "WEBMAIL_IMAP_HOST")
	port, err := strconv.Atoi(requireEnv(t, "WEBMAIL_IMAP_PORT"))
	if err != nil {
		t.Fatalf("WEBMAIL_IMAP_PORT: %v", err)
	}
	user := requireEnv(t, "WEBMAIL_TEST1_USER")
	pass := requireEnv(t, "WEBMAIL_TEST1_PASS")

	c, err := imap.Dial(imap.Config{
		Host:   host,
		Port:   port,
		Dialer: &net.Dialer{Timeout: 10 * time.Second},
	})
	if err != nil {
		t.Fatalf("dial %s:%d: %v", host, port, err)
	}
	defer c.Close()

	if err := c.Login(user, pass); err != nil {
		t.Fatalf("login %s: %v", user, err)
	}

	q, err := c.QuotaRoot("INBOX")
	if err != nil {
		t.Fatalf("QuotaRoot: %v (the provided server has no QUOTA, so this must be the graceful-unavailable path)", err)
	}
	if q.Available {
		t.Errorf("QuotaRoot = %+v, want the unavailable state: the provided server does not advertise QUOTA", q)
	}
	if q.Used != 0 || q.Limit != 0 {
		t.Errorf("QuotaRoot used/limit = %d/%d, want 0/0 when unavailable", q.Used, q.Limit)
	}
}
