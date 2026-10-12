package storage_test

import (
	"errors"
	"strings"
	"testing"

	"git.assilvestrar.club/lourenco/webmail/internal/storage"
)

// TestOpenRejectsSQLiteWithClearError proves the SQLite driver is recognised but
// not yet available, and that the error names the driver and the way out.
func TestOpenRejectsSQLiteWithClearError(t *testing.T) {
	_, err := storage.Open(t.Context(), storage.Config{
		Driver: storage.DriverSQLite,
		SQLite: storage.SQLite{Path: "/var/lib/webmail/webmail.sqlite3"},
	})
	if err == nil {
		t.Fatal("Open: want a not-implemented error, got nil")
	}
	if !errors.Is(err, storage.ErrSQLiteNotImplemented) {
		t.Errorf("Open error = %v, want it to wrap ErrSQLiteNotImplemented", err)
	}
	for _, want := range []string{"sqlite", "postgres"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("Open error = %v, want it to mention %q", err, want)
		}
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
// driver cannot parse fails from the Postgres driver, not from driver selection,
// and does not surface the SQLite error. It needs no live database.
func TestOpenSelectsPostgresDriver(t *testing.T) {
	_, err := storage.Open(t.Context(), storage.Config{
		Driver:   storage.DriverPostgres,
		Postgres: storage.PostgresConfig{DSN: "://not-a-postgres-dsn"},
	})
	if err == nil {
		t.Fatal("Open: want a parse error for a bad DSN, got nil")
	}
	if errors.Is(err, storage.ErrSQLiteNotImplemented) {
		t.Errorf("Open error = %v, want the Postgres branch, not the SQLite one", err)
	}
	if !strings.Contains(err.Error(), "postgres") {
		t.Errorf("Open error = %v, want it to come from the Postgres driver", err)
	}
}
