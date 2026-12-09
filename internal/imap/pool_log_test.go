package imap_test

import (
	"log/slog"
	"testing"
	"time"

	"git.assilvestrar.club/lourenco/squaresphere/internal/imap"
)

// TestPoolLogsReconnectAtInfo proves a dropped connection the pool replaced is
// reported at info — a connection-lifecycle outcome — while the idle expiry that
// is routine housekeeping stays at debug.
func TestPoolLogsReconnectAtInfo(t *testing.T) {
	srv := newFakeServer(t)
	srv.setUIDValidity(1000)
	handler := &captureHandler{}
	p, err := imap.NewPool(srv.config(), "alice", "s3cret", imap.PoolOptions{
		MaxConns: 1,
		Logger:   slog.New(handler),
	})
	if err != nil {
		t.Fatalf("NewPool: %v", err)
	}
	t.Cleanup(func() { _ = p.Close() })

	first := acquire(t, p)
	if _, err := first.Select(t.Context(), "INBOX"); err != nil {
		t.Fatalf("Select: %v", err)
	}
	first.Release()

	srv.dropAll()

	acquire(t, p).Release()

	rec, ok := handler.find("imap: pool reconnected a dropped connection")
	if !ok {
		t.Fatal("replacing a dropped connection logged nothing")
	}
	if rec.level != slog.LevelInfo {
		t.Errorf("reconnect logged at %s, want INFO (one line per replaced connection)", rec.level)
	}
	if got := rec.attrs["mailbox"]; got != "INBOX" {
		t.Errorf("mailbox field = %v, want INBOX (the re-SELECTed mailbox)", got)
	}
}

// TestPoolLogsIdleExpiryAtDebug proves closing a connection that simply outlived
// the idle timeout stays off the default level: it is housekeeping, not an
// outcome.
func TestPoolLogsIdleExpiryAtDebug(t *testing.T) {
	srv := newFakeServer(t)
	handler := &captureHandler{}
	p, err := imap.NewPool(srv.config(), "alice", "s3cret", imap.PoolOptions{
		MaxConns:    1,
		IdleTimeout: 40 * time.Millisecond,
		Logger:      slog.New(handler),
	})
	if err != nil {
		t.Fatalf("NewPool: %v", err)
	}
	t.Cleanup(func() { _ = p.Close() })

	acquire(t, p).Release()
	time.Sleep(120 * time.Millisecond)
	acquire(t, p).Release()

	rec, ok := handler.find("imap: pool closed idle connections")
	if !ok {
		t.Fatal("closing an idle-expired connection logged nothing")
	}
	if rec.level != slog.LevelDebug {
		t.Errorf("idle expiry logged at %s, want DEBUG (routine housekeeping)", rec.level)
	}
}
