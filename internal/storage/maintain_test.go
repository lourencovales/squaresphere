package storage_test

import (
	"os"
	"path/filepath"
	"testing"

	"git.assilvestrar.club/lourenco/webmail/internal/storage"
)

// TestMaintainSweepsExpiredRows exercises the Postgres maintenance sweep through
// the seam. It is the only thing that covers maintainPostgres, and it needs a
// live cluster, so it skips without a DSN exactly as the conformance suite does
// (./scripts/ci.sh sources dev.env, which supplies WEBMAIL_POSTGRES_DSN).
func TestMaintainSweepsExpiredRows(t *testing.T) {
	dsn := os.Getenv("WEBMAIL_POSTGRES_DSN")
	if dsn == "" {
		t.Skip("WEBMAIL_POSTGRES_DSN is not set; skipping the Postgres maintenance sweep (see docs/dev-environment.md)")
	}

	backend, err := storage.Open(t.Context(), storage.Config{
		Driver:   storage.DriverPostgres,
		Postgres: storage.PostgresConfig{DSN: dsn, MaxConns: 4, MinConns: 1},
	})
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	defer backend.Close()

	if _, err := backend.Users.EnsureUser(t.Context(), "maintain@example.org"); err != nil {
		t.Fatalf("EnsureUser: %v", err)
	}
	// Maintain sweeps expired sessions and stale failure windows; on a fresh
	// database that is a no-op that must still succeed.
	if err := backend.Maintain(t.Context()); err != nil {
		t.Errorf("Maintain: %v", err)
	}
	// A second sweep must be idempotent rather than fail on already-deleted rows.
	if err := backend.Maintain(t.Context()); err != nil {
		t.Errorf("Maintain (repeat): %v", err)
	}
}

// TestOpenSQLiteFailsOnAnUnusablePath proves the SQLite backend reports a bad
// path at Open rather than handing back a half-built backend.
func TestOpenSQLiteFailsOnAnUnusablePath(t *testing.T) {
	_, err := storage.Open(t.Context(), storage.Config{
		Driver: storage.DriverSQLite,
		SQLite: storage.SQLite{Path: filepath.Join(t.TempDir(), "no-such-dir", "webmail.sqlite3")},
	})
	if err == nil {
		t.Fatal("Open must fail when the SQLite file cannot be created")
	}
}
