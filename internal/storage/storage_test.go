package storage_test

import (
	"context"
	"fmt"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"git.assilvestrar.club/lourenco/squaresphere/internal/storage"
)

// TestOpenSQLiteCreatesSchemaAndRepositories proves the sqlite driver is
// selected, its schema is migrated at Open, and a repository works end to end
// against a file database.
func TestOpenSQLiteCreatesSchemaAndRepositories(t *testing.T) {
	path := filepath.Join(t.TempDir(), "squaresphere.sqlite3")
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

// testPostgresSchema creates a private schema on the dev database and returns
// the DSN to open it with — the env DSN with the schema's search_path
// appended, in whichever form the DSN spells (a URL query when the DSN carries
// one, the keyword/value form when it does not) — and the schema name, dropped
// on cleanup. The same isolation the store tests use, so tests never touch the
// shared public tables.
func testPostgresSchema(t *testing.T) (dsn, schema string) {
	t.Helper()
	dsn = devEnv("SQUARESPHERE_POSTGRES_DSN")
	if dsn == "" {
		t.Skip("SQUARESPHERE_POSTGRES_DSN is not set; skipping Postgres-backed storage tests")
	}
	ctx := t.Context()
	schema = fmt.Sprintf("storage_test_%d", time.Now().UnixNano())

	pool, err := pgxpool.New(ctx, dsn)
	if err != nil {
		t.Fatalf("connect admin pool: %v", err)
	}
	if _, err := pool.Exec(ctx, "CREATE SCHEMA "+schema); err != nil {
		pool.Close()
		t.Fatalf("create schema %s: %v", schema, err)
	}
	t.Cleanup(func() {
		dropCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		if _, err := pool.Exec(dropCtx, "DROP SCHEMA "+schema+" CASCADE"); err != nil {
			t.Errorf("drop schema %s: %v", schema, err)
		}
		pool.Close()
	})
	if strings.Contains(dsn, "?") {
		return dsn + "&search_path=" + schema, schema
	}
	return dsn + " search_path=" + schema, schema
}

// TestOpenPostgresAutoMigrates pins the server's startup migration (ADR-0033):
// opening a Postgres backend with AutoMigrate applies the pending migrations to
// an empty schema, so the running schema always matches the binary's embedded
// set and a forgotten migrate step cannot meet a save with a missing column.
// The opt-out leaves the schema unmigrated, because the operator who sets it
// keeps the DDL step an explicit squaresphere-migrate run.
func TestOpenPostgresAutoMigrates(t *testing.T) {
	dsn, schema := testPostgresSchema(t)

	t.Run("default applies the pending migrations", func(t *testing.T) {
		backend, err := storage.Open(t.Context(), storage.Config{
			Driver:      storage.DriverPostgres,
			AutoMigrate: true,
			Postgres:    storage.PostgresConfig{DSN: dsn + "&search_path=" + schema},
		})
		if err != nil {
			t.Fatalf("Open: %v", err)
		}
		defer backend.Close()
		// The settings table is a migration product, not part of any pre-open
		// DDL: its presence is the proof the schema was applied, and a working
		// round trip through it is the proof the schema matches the binary.
		uid, err := backend.Users.EnsureUser(t.Context(), "auto-migrate@example.org")
		if err != nil {
			t.Fatalf("EnsureUser: %v", err)
		}
		if _, err := backend.Settings.GetUserSettings(t.Context(), uid); err != nil {
			t.Fatalf("GetUserSettings against the auto-migrated schema: %v", err)
		}
	})

	t.Run("opt-out leaves the schema unmigrated", func(t *testing.T) {
		// Its own empty schema: the default subtest above migrated the first one,
		// and the opt-out's promise is about a schema nothing has migrated yet.
		optOutDSN, optOutSchema := testPostgresSchema(t)
		backend, err := storage.Open(t.Context(), storage.Config{
			Driver:      storage.DriverPostgres,
			AutoMigrate: false,
			Postgres:    storage.PostgresConfig{DSN: optOutDSN + "&search_path=" + optOutSchema},
		})
		if err != nil {
			t.Fatalf("Open: %v", err)
		}
		defer backend.Close()
		if _, err := backend.Settings.GetUserSettings(t.Context(), 1); err == nil {
			t.Error("GetUserSettings on an unmigrated schema succeeded; the opt-out did not leave the DDL to the explicit step")
		}
	})

	t.Run("the applied schema is idempotent on re-open", func(t *testing.T) {
		backend, err := storage.Open(t.Context(), storage.Config{
			Driver:      storage.DriverPostgres,
			AutoMigrate: true,
			Postgres:    storage.PostgresConfig{DSN: dsn + "&search_path=" + schema},
		})
		if err != nil {
			t.Fatalf("re-open over a migrated schema: %v", err)
		}
		defer backend.Close()
	})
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
