// Package sqlite is the embedded SQLite implementation of the storage seam:
// the user, rate-limit, settings, identity, session, and cache repositories
// the app consumes, backed by database/sql and the CGO-free modernc.org/sqlite
// driver (ADR-0015).
//
// The SQLite schema is the mirror of the Postgres one (migrations/sqlite/),
// with timestamps stored as unix seconds (INTEGER), jsonb as TEXT, bytea as
// BLOB, and inet as TEXT. The driver's _time_integer_format/_inttotime DSN
// parameters round-trip time.Time on DATE/DATETIME/TIMESTAMP columns, but this
// schema declares timestamps as INTEGER, so the repositories convert explicitly
// through unixSeconds/timeFromUnix rather than relying on the driver.
//
// Connection-scoped state is set through the DSN, never with Exec: SQLite's
// PRAGMAs do not survive a pool borrow. The DSN is config-supplied, so
// StrictPragmas(true) rejects a _pragma value that smuggles a second statement.
package sqlite

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"log/slog"
	"net/url"
	"os"
	"time"

	"modernc.org/sqlite"

	"git.assilvestrar.club/lourenco/squaresphere/internal/store"
)

// busyTimeoutMS bounds how long a contended writer waits for the single write
// lock before returning SQLITE_BUSY. The app's writes are short, so a few
// seconds is generous.
const busyTimeoutMS = 5000

// maxOpenConns and maxIdleConns bound the pool. database/sql opens connections
// without limit by default and every connection carries its own page cache, so
// an unbounded pool of a slow periodic query piles up (the driver's own
// warning).
const (
	maxOpenConns = 8
	maxIdleConns = 8
)

// ofdLocking and openDB are the driver's process-wide OFD-lock switch and
// database/sql's Open, indirected so tests can pin the call order and the
// errors that must not fail startup.
var (
	ofdLocking = sqlite.OFDLocking
	openDB     = sql.Open
)

// DB owns the *sql.DB every SQLite repository borrows. The repositories never
// close it; the caller that opened it does.
type DB struct {
	db *sql.DB
}

// sql exposes the underlying pool so repositories in this package can run their
// own queries. It is unexported: the seam hands out repositories, not the pool.
func (d *DB) sql() *sql.DB { return d.db }

// Ping reports whether the database file answers. It backs the readiness probe,
// and the caller supplies the deadline.
func (d *DB) Ping(ctx context.Context) error {
	return d.db.PingContext(ctx)
}

// Open opens the SQLite database at path, applies the connection parameters
// through the DSN, bounds the pool, and verifies connectivity before returning.
//
// The schema is not applied here: the caller runs Migrate, which keeps the
// migration runner in one place (internal/storage.openSQLite does exactly
// that).
func Open(ctx context.Context, path string) (*DB, error) {
	logger := slog.Default()

	// Process-wide and one-shot, so it cannot be a DSN parameter like the
	// PRAGMAs below: it must run before the first connection is opened.
	enableOFDLocking(logger)

	// The DSN may come from config, so a _pragma value must be a single
	// statement; StrictPragmas is process-wide and idempotent.
	sqlite.StrictPragmas(true)

	db, err := openDB("sqlite", DSN(path))
	if err != nil {
		return nil, fmt.Errorf("open sqlite database %q: %w", path, err)
	}
	db.SetMaxOpenConns(maxOpenConns)
	db.SetMaxIdleConns(maxIdleConns)
	if err := db.PingContext(ctx); err != nil {
		db.Close()
		return nil, fmt.Errorf("ping sqlite database %q: %w", path, err)
	}
	// Report the mode actually in effect: the process's first lock attempt
	// happens during the ping, so a filesystem that rejected OFD locks has
	// silently fallen back by now.
	logger.Debug("sqlite: connected", "ofd_locking", sqlite.OFDLockingEnabled())
	return &DB{db: db}, nil
}

// Close releases the pool.
func (d *DB) Close() { d.db.Close() }

// envOFDLocking is the driver's own switch for Linux OFD locks. The driver
// reads it once, when the package initializes, so Squaresphere honours it as an
// escape hatch instead of overriding it (see enableOFDLocking).
const envOFDLocking = "MODERNC_SQLITE_OFD_LOCK"

// enableOFDLocking turns on Linux open-file-description locks for this process
// before the first connection is opened (ADR-0015). It is a hardening measure,
// not a requirement: a POSIX record lock belongs to the (process, inode) pair,
// so any close of any descriptor for the database file anywhere in the process
// strips SQLite's transaction locks, while an OFD lock belongs to the open file
// description and survives it.
//
// OFD locks exist on Linux only, and a kernel or filesystem may reject them and
// fall back to POSIX locks permanently, so a failure here is logged and never
// fatal. MODERNC_SQLITE_OFD_LOCK stays a real escape hatch: when an operator has
// set it, the driver already decided at initialization and this leaves that
// decision alone, so MODERNC_SQLITE_OFD_LOCK=0 still switches OFD locks off.
func enableOFDLocking(logger *slog.Logger) {
	if _, ok := os.LookupEnv(envOFDLocking); ok {
		logger.Debug("sqlite: " + envOFDLocking + " is set; leaving the OFD locking decision to the driver")
		return
	}
	prev, err := ofdLocking(true)
	switch {
	case err == nil:
		if !prev {
			logger.Debug("sqlite: OFD locking enabled")
		}
	case errors.Is(err, sqlite.ErrOFDLockingUnavailable):
		logger.Info("sqlite: OFD locking unavailable; keeping POSIX record locks", "error", err)
	case errors.Is(err, sqlite.ErrOFDLockingTooLate):
		logger.Warn("sqlite: OFD locking requested after the first connection; POSIX record locks remain", "error", err)
	default:
		logger.Warn("sqlite: OFD locking not enabled", "error", err)
	}
}

// Migrate applies every pending SQLite migration through the shared runner in
// internal/store. It is idempotent: a second call applies nothing.
func (d *DB) Migrate(ctx context.Context) error { return store.MigrateSQLite(ctx, d.db) }

// DSN builds the SQLite URI for path with the connection-scoped PRAGMAs and
// time handling this backend needs. WAL lets readers run while the single
// writer works; busy_timeout makes a contended writer wait rather than fail;
// foreign_keys enforces the schema's cascades; _txlock=immediate locks write
// transactions up front rather than failing to upgrade mid-run.
//
// path is a filesystem path from config. It must not contain '?' or '#', which
// would be parsed as URI structure; a relative or absolute path is otherwise
// used verbatim. ":memory:" opens a private in-memory database.
func DSN(path string) string {
	q := url.Values{}
	q.Add("_pragma", "journal_mode(WAL)")
	q.Add("_pragma", fmt.Sprintf("busy_timeout(%d)", busyTimeoutMS))
	q.Add("_pragma", "synchronous(NORMAL)")
	q.Add("_pragma", "foreign_keys(1)")
	q.Set("_txlock", "immediate")
	q.Set("_time_integer_format", "unix")
	q.Set("_inttotime", "1")
	return "file:" + path + "?" + q.Encode()
}

// unixSeconds converts t to the unix-seconds integer the SQLite schema stores.
// Sub-second precision is dropped: every comparison in the schema is by second.
func unixSeconds(t time.Time) int64 { return t.Unix() }

// nullableUnix encodes a zero time as SQL NULL and any other as unix seconds.
// It mirrors cache.nullableTime: an absent INTERNALDATE stays NULL rather than
// year 1, so "newest first" can sort it after every dated row.
func nullableUnix(t time.Time) any {
	if t.IsZero() {
		return nil
	}
	return t.Unix()
}

// timeFromUnix converts a stored unix-seconds integer back to a UTC time.
func timeFromUnix(sec int64) time.Time { return time.Unix(sec, 0).UTC() }
