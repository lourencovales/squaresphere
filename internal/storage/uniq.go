package storage

import (
	"errors"

	"github.com/jackc/pgx/v5/pgconn"
	"modernc.org/sqlite"
	sqlite3 "modernc.org/sqlite/lib"
)

// IsUniqueViolation reports whether err is a unique-constraint violation from
// either backend: Postgres SQLSTATE 23505, or SQLite's SQLITE_CONSTRAINT_UNIQUE
// (plus the PRIMARY KEY / ROWID variants one backend may report where the other
// reports UNIQUE). It lives at the seam so a caller maps a duplicate identity
// address the same way whichever driver is configured, without naming a driver.
func IsUniqueViolation(err error) bool {
	if pgErr, ok := errors.AsType[*pgconn.PgError](err); ok && pgErr.Code == "23505" {
		return true
	}
	var sqErr *sqlite.Error
	if errors.As(err, &sqErr) {
		switch sqErr.Code() {
		case sqlite3.SQLITE_CONSTRAINT_UNIQUE,
			sqlite3.SQLITE_CONSTRAINT_PRIMARYKEY,
			sqlite3.SQLITE_CONSTRAINT_ROWID:
			return true
		}
	}
	return false
}
