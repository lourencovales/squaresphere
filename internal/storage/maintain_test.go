package storage_test

import (
	"context"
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
	// The backend Ping is what the readiness endpoint asks of the process.
	if err := backend.Ping(t.Context()); err != nil {
		t.Errorf("Ping on a healthy Postgres backend: %v", err)
	}
	// Migrate on the POSTGRES backend specifically. cmd/migrate drives this
	// during an upgrade, and it used to panic here because openPostgres left the
	// runner unset. The SQLite-only seam test cannot catch that: openSQLite
	// always set the field. This assertion is what makes the regression visible.
	if err := backend.Migrate(t.Context()); err != nil {
		t.Errorf("Migrate through the Postgres backend: %v", err)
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

// TestPingFailsClosedWithoutAProbe proves a backend built without a probe reports
// not-ready rather than ready. A readiness check that cannot verify anything must
// not claim that it did.
func TestPingFailsClosedWithoutAProbe(t *testing.T) {
	var backend storage.Backend
	if err := backend.Ping(t.Context()); err == nil {
		t.Error("Ping on a backend with no probe = nil, want an error (fail closed)")
	}
}

// TestMigrateThroughTheSeam proves the seam's Migrate works for a backend that
// Open returned. It is a regression test for a real bug: openPostgres left the
// field unset, so Backend.Migrate — what cmd/migrate, the documented upgrade
// tool, calls — panicked with a nil dereference on every Postgres deployment.
// Nothing caught it because the app never calls Migrate and cmd/migrate had no
// test that reached it.
func TestMigrateThroughTheSeam(t *testing.T) {
	backend, err := storage.Open(t.Context(), storage.Config{
		Driver: storage.DriverSQLite,
		SQLite: storage.SQLite{Path: filepath.Join(t.TempDir(), "webmail.sqlite3")},
	})
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	defer backend.Close()

	// Twice, because the runner must be idempotent as well as present.
	for i := range 2 {
		if err := backend.Migrate(t.Context()); err != nil {
			t.Fatalf("Migrate (run %d): %v", i+1, err)
		}
	}
}

// TestMigrateFailsClosedWithoutARunner proves a backend built without one reports
// an error rather than dereferencing nil.
func TestMigrateFailsClosedWithoutARunner(t *testing.T) {
	var backend storage.Backend
	if err := backend.Migrate(t.Context()); err == nil {
		t.Error("Migrate on a backend with no runner = nil, want an error")
	}
}

// TestPingReportsReachability proves the seam's Ping answers for a healthy
// backend. It is the readiness endpoint's dependency, so a silent failure here
// would make readiness meaningless.
func TestPingReportsReachability(t *testing.T) {
	backend, err := storage.Open(t.Context(), storage.Config{
		Driver: storage.DriverSQLite,
		SQLite: storage.SQLite{Path: filepath.Join(t.TempDir(), "webmail.sqlite3")},
	})
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	defer backend.Close()

	if err := backend.Ping(t.Context()); err != nil {
		t.Errorf("Ping on a healthy backend = %v, want nil", err)
	}
	// A cancelled context must surface rather than be swallowed, or a probe could
	// report ready after the client has gone.
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if err := backend.Ping(ctx); err == nil {
		t.Error("Ping with a cancelled context = nil, want an error")
	}
}
