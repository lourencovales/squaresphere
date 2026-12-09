package storage_test

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"testing"

	"github.com/jackc/pgx/v5/pgconn"
	_ "modernc.org/sqlite"

	"git.assilvestrar.club/lourenco/squaresphere/internal/storage"
)

// TestIsUniqueViolationRecognisesPostgresSQLState proves the seam maps the
// Postgres unique-violation SQLSTATE, including through a wrapped error, without
// the caller naming a driver.
func TestIsUniqueViolationRecognisesPostgresSQLState(t *testing.T) {
	if !storage.IsUniqueViolation(&pgconn.PgError{Code: "23505"}) {
		t.Error("a 23505 PgError must be a unique violation")
	}
	if storage.IsUniqueViolation(&pgconn.PgError{Code: "23503"}) {
		t.Error("a foreign-key violation must not be reported as unique")
	}
	wrapped := fmt.Errorf("save identity: %w", &pgconn.PgError{Code: "23505"})
	if !storage.IsUniqueViolation(wrapped) {
		t.Error("a wrapped 23505 must still be recognised")
	}
}

// TestIsUniqueViolationRecognisesSQLiteConstraints drives the SQLite branch
// against a real database rather than a synthesised error, because
// modernc's *sqlite.Error has unexported fields and cannot be constructed from
// outside the driver.
func TestIsUniqueViolationRecognisesSQLiteConstraints(t *testing.T) {
	db, err := sql.Open("sqlite", ":memory:")
	if err != nil {
		t.Fatalf("open in-memory sqlite: %v", err)
	}
	defer db.Close()

	ctx := t.Context()
	if _, err := db.ExecContext(ctx, `create table t (id integer primary key, email text unique)`); err != nil {
		t.Fatalf("create table: %v", err)
	}
	if _, err := db.ExecContext(ctx, `insert into t (id, email) values (1, 'a@example.org')`); err != nil {
		t.Fatalf("seed row: %v", err)
	}

	_, err = db.ExecContext(ctx, `insert into t (id, email) values (2, 'a@example.org')`)
	if err == nil {
		t.Fatal("a duplicate unique column must fail")
	}
	if !storage.IsUniqueViolation(err) {
		t.Errorf("duplicate email: IsUniqueViolation(%v) = false, want true", err)
	}

	_, err = db.ExecContext(ctx, `insert into t (id, email) values (1, 'b@example.org')`)
	if err == nil {
		t.Fatal("a duplicate primary key must fail")
	}
	if !storage.IsUniqueViolation(err) {
		t.Errorf("duplicate id: IsUniqueViolation(%v) = false, want true", err)
	}
}

func TestIsUniqueViolationRejectsOtherErrors(t *testing.T) {
	for _, err := range []error{nil, errors.New("boom"), sql.ErrNoRows, context.Canceled} {
		if storage.IsUniqueViolation(err) {
			t.Errorf("IsUniqueViolation(%v) = true, want false", err)
		}
	}
}
