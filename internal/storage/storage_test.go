package storage_test

import (
	"path/filepath"
	"strings"
	"testing"

	"git.assilvestrar.club/lourenco/webmail/internal/storage"
)

// TestOpenSQLiteCreatesSchemaAndRepositories proves the sqlite driver is
// selected, its schema is migrated at Open, and a repository works end to end
// against a file database.
func TestOpenSQLiteCreatesSchemaAndRepositories(t *testing.T) {
	path := filepath.Join(t.TempDir(), "webmail.sqlite3")
	backend, err := storage.Open(t.Context(), storage.Config{
		Driver: storage.DriverSQLite,
		SQLite: storage.SQLite{Path: path},
	})
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	defer backend.Close()

	id, err := backend.Users.EnsureUser(t.Context(), "alice@example.org")
	if err != nil {
		t.Fatalf("EnsureUser: %v", err)
	}
	if id == 0 {
		t.Fatalf("EnsureUser returned id 0")
	}
	if err := backend.Maintain(t.Context()); err != nil {
		t.Errorf("Maintain: %v", err)
	}
	if err := backend.Migrate(t.Context()); err != nil {
		t.Errorf("Migrate (idempotent re-run): %v", err)
	}
}

// TestOpenRejectsUnknownDriver proves an unrecognised driver fails at the seam
// with the valid values named, rather than falling through to a driver.
func TestOpenRejectsUnknownDriver(t *testing.T) {
	_, err := storage.Open(t.Context(), storage.Config{Driver: "mysql"})
	if err == nil {
		t.Fatal("Open: want an error for an unknown driver, got nil")
	}
	for _, want := range []string{`"mysql"`, storage.DriverPostgres, storage.DriverSQLite} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("Open error = %v, want it to mention %q", err, want)
		}
	}
}

// TestOpenSelectsPostgresDriver proves the postgres branch is taken: a DSN the
// driver cannot parse fails from the Postgres driver, not from driver selection.
// It needs no live database.
func TestOpenSelectsPostgresDriver(t *testing.T) {
	_, err := storage.Open(t.Context(), storage.Config{
		Driver:   storage.DriverPostgres,
		Postgres: storage.PostgresConfig{DSN: "://not-a-postgres-dsn"},
	})
	if err == nil {
		t.Fatal("Open: want a parse error for a bad DSN, got nil")
	}
	if !strings.Contains(err.Error(), "postgres") {
		t.Errorf("Open error = %v, want it to come from the Postgres driver", err)
	}
}
