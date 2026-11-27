package store

import (
	"cmp"
	"context"
	"database/sql"
	"fmt"
	"io/fs"
	"regexp"
	"slices"
	"strconv"

	"github.com/jackc/pgx/v5"

	"git.assilvestrar.club/lourenco/webmail/migrations"
)

// migrationLockKey is an arbitrary advisory-lock key that serializes
// concurrent Postgres migration runs so two processes cannot apply the same
// migration. The value spells "webmail" in hex. SQLite needs no equivalent:
// it permits a single writer, and the migration transaction holds that write
// lock for the whole batch.
const migrationLockKey int64 = 0x7765626d61696c

// postgresSchemaMigrationsDDL tracks applied migrations in Postgres. The runner
// creates it on demand, so it is not part of any migration file.
const postgresSchemaMigrationsDDL = `
CREATE TABLE IF NOT EXISTS schema_migrations (
    version    bigint PRIMARY KEY,
    name       text NOT NULL,
    applied_at timestamptz NOT NULL DEFAULT now()
)`

// sqliteSchemaMigrationsDDL is the SQLite counterpart. version and name match
// Postgres exactly; applied_at is unix seconds, like every other timestamp in
// the SQLite set.
const sqliteSchemaMigrationsDDL = `
CREATE TABLE IF NOT EXISTS schema_migrations (
    version    INTEGER PRIMARY KEY,
    name       TEXT NOT NULL,
    applied_at INTEGER NOT NULL DEFAULT (unixepoch())
)`

// ErrSchemaTooNew reports that the database's schema is ahead of this binary:
// schema_migrations already records a version this build does not embed. That
// is what a rollback leaves behind when an operator deploys a newer build, lets
// it migrate the database, then goes back to an older one. The runner refuses
// in that state rather than apply anything, because a binary writing through
// columns and constraints it does not know mangles rows silently.
//
// The remedy is the operator's: upgrade to the build that migrated the database
// (or newer), or restore the backup taken before the newer build ran. Rolling
// the schema backwards is not offered; migrations are forward-only.
//
// It is returned by value and reachable from a caller with
// errors.As/errors.AsType[ErrSchemaTooNew].
type ErrSchemaTooNew struct {
	// DBVersion is the highest migration version the database records.
	DBVersion int64
	// BuildVersion is the highest migration version this binary embeds.
	BuildVersion int64
}

func (e ErrSchemaTooNew) Error() string {
	return fmt.Sprintf("database schema is at version %d but this build's newest migration is %d: "+
		"this database was migrated by a newer build; upgrade the binary to that build or later, "+
		"or restore the pre-migration backup", e.DBVersion, e.BuildVersion)
}

// migration is one embedded SQL migration, ordered by version.
type migration struct {
	version int64
	name    string
	sql     string
}

// migrationFile matches embedded migration filenames such as 0001_init.sql.
var migrationFile = regexp.MustCompile(`^(\d+)_([a-zA-Z0-9_-]+)\.sql$`)

// loadMigrations reads and parses the embedded Postgres migrations.
func loadMigrations() ([]migration, error) {
	return loadMigrationsFrom(migrations.Postgres())
}

// loadMigrationsFrom reads and parses every migration in fsys, returning them
// in ascending version order. A malformed filename or duplicate version is an
// error: silently skipping either would apply an incomplete schema.
func loadMigrationsFrom(fsys fs.FS) ([]migration, error) {
	entries, err := fs.ReadDir(fsys, ".")
	if err != nil {
		return nil, fmt.Errorf("read embedded migrations: %w", err)
	}
	var out []migration
	for _, entry := range entries {
		if entry.IsDir() {
			continue
		}
		match := migrationFile.FindStringSubmatch(entry.Name())
		if match == nil {
			return nil, fmt.Errorf("migration filename %q does not match <version>_<name>.sql", entry.Name())
		}
		version, err := strconv.ParseInt(match[1], 10, 64)
		if err != nil {
			return nil, fmt.Errorf("migration %q: invalid version: %w", entry.Name(), err)
		}
		body, err := fs.ReadFile(fsys, entry.Name())
		if err != nil {
			return nil, fmt.Errorf("read migration %q: %w", entry.Name(), err)
		}
		out = append(out, migration{version: version, name: match[2], sql: string(body)})
	}
	slices.SortFunc(out, func(a, b migration) int { return cmp.Compare(a.version, b.version) })
	for i := 1; i < len(out); i++ {
		if out[i-1].version == out[i].version {
			return nil, fmt.Errorf("duplicate migration version %d", out[i].version)
		}
	}
	return out, nil
}

// migrationTx is the slice of a transaction the runner needs: run a statement,
// and read the versions already recorded. pgx.Tx and database/sql's *sql.Tx
// satisfy it through the adapters below, so one runner drives both backends.
type migrationTx interface {
	exec(ctx context.Context, query string, args ...any) error
	appliedVersions(ctx context.Context, query string) (map[int64]bool, error)
}

// migrationDialect holds the SQL that differs between the two backends so the
// runner itself is shared. The version order, the skip-if-applied logic, and
// the schema_migrations rows are identical across dialects; only the
// bookkeeping DDL, the placeholder style, and the concurrency lock differ.
type migrationDialect struct {
	// createSchemaMigrations creates the schema_migrations table if absent.
	createSchemaMigrations string
	// selectVersions reads every recorded version, in any order.
	selectVersions string
	// insertVersion records one applied migration; it takes (version, name).
	insertVersion string
	// lock serialises concurrent runners inside the migration transaction.
	// Postgres takes an advisory xact lock; SQLite's writes are already
	// serialised by the database, so its hook does nothing.
	lock func(ctx context.Context, tx migrationTx) error
}

// postgresDialect applies the Postgres set, keeping the advisory lock the
// runner has always taken.
var postgresDialect = migrationDialect{
	createSchemaMigrations: postgresSchemaMigrationsDDL,
	selectVersions:         `SELECT version FROM schema_migrations`,
	insertVersion:          `INSERT INTO schema_migrations (version, name) VALUES ($1, $2)`,
	lock: func(ctx context.Context, tx migrationTx) error {
		return tx.exec(ctx, `SELECT pg_advisory_xact_lock($1)`, migrationLockKey)
	},
}

// sqliteDialect applies the SQLite set. It takes no lock: SQLite allows a
// single writer, and the migration transaction is that writer.
var sqliteDialect = migrationDialect{
	createSchemaMigrations: sqliteSchemaMigrationsDDL,
	selectVersions:         `SELECT version FROM schema_migrations`,
	insertVersion:          `INSERT INTO schema_migrations (version, name) VALUES (?, ?)`,
	lock:                   func(context.Context, migrationTx) error { return nil },
}

// applyMigrations applies every migration in fsys not yet recorded, using the
// dialect's bookkeeping SQL. The caller owns the transaction, so the whole
// batch commits or rolls back as one and a failure leaves the schema and the
// version table unchanged.
func applyMigrations(ctx context.Context, tx migrationTx, fsys fs.FS, d migrationDialect) error {
	ms, err := loadMigrationsFrom(fsys)
	if err != nil {
		return err
	}
	if err := d.lock(ctx, tx); err != nil {
		return fmt.Errorf("acquire migration lock: %w", err)
	}
	if err := tx.exec(ctx, d.createSchemaMigrations); err != nil {
		return fmt.Errorf("create schema_migrations: %w", err)
	}
	applied, err := tx.appliedVersions(ctx, d.selectVersions)
	if err != nil {
		return fmt.Errorf("read applied migrations: %w", err)
	}
	// Refuse before applying anything when the database has moved past this
	// build: the newest recorded version is higher than the newest embedded one.
	var dbVersion int64
	for version := range applied {
		dbVersion = max(dbVersion, version)
	}
	var buildVersion int64
	if len(ms) > 0 {
		buildVersion = ms[len(ms)-1].version
	}
	if dbVersion > buildVersion {
		return ErrSchemaTooNew{DBVersion: dbVersion, BuildVersion: buildVersion}
	}
	for _, m := range ms {
		if applied[m.version] {
			continue
		}
		if err := tx.exec(ctx, m.sql); err != nil {
			return fmt.Errorf("apply migration %04d_%s: %w", m.version, m.name, err)
		}
		if err := tx.exec(ctx, d.insertVersion, m.version, m.name); err != nil {
			return fmt.Errorf("record migration %04d_%s: %w", m.version, m.name, err)
		}
	}
	return nil
}

// Migrate applies every embedded Postgres migration whose version is not yet
// recorded in schema_migrations, in ascending version order. It is idempotent:
// a second call applies nothing. The whole batch runs in one transaction under
// an advisory lock, so a failure leaves the schema and the version table
// unchanged, and concurrent runners cannot double-apply.
//
// A database migrated by a newer build is refused with ErrSchemaTooNew before
// any migration is applied.
func (s *Store) Migrate(ctx context.Context) error {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return fmt.Errorf("begin migration transaction: %w", err)
	}
	defer tx.Rollback(ctx) //nolint:errcheck // best-effort rollback; Commit below is authoritative

	if err := applyMigrations(ctx, pgxMigrationTx{tx}, migrations.Postgres(), postgresDialect); err != nil {
		return err
	}
	if err := tx.Commit(ctx); err != nil {
		return fmt.Errorf("commit migrations: %w", err)
	}
	return nil
}

// MigrateSQLite applies every embedded SQLite migration whose version is not
// yet recorded in schema_migrations, in ascending version order, over
// database/sql. It is the SQLite counterpart to Store.Migrate and shares its
// runner: same ordering, same skip-if-applied logic, same schema_migrations
// rows. SQLite needs no advisory lock, so the whole batch runs in one
// transaction that holds the database's write lock. Like Store.Migrate, it
// refuses a database migrated by a newer build with ErrSchemaTooNew before
// applying anything.
//
// db is the caller's; MigrateSQLite borrows it and leaves it open. The caller
// should open the database with a DSN that sets `_txlock=immediate` (and
// `_pragma=foreign_keys(1)`), so the transaction locks up front rather than
// failing to upgrade mid-run.
func MigrateSQLite(ctx context.Context, db *sql.DB) error {
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("begin migration transaction: %w", err)
	}
	defer tx.Rollback() //nolint:errcheck // best-effort rollback; Commit below is authoritative

	if err := applyMigrations(ctx, sqlMigrationTx{tx}, migrations.SQLite(), sqliteDialect); err != nil {
		return err
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("commit migrations: %w", err)
	}
	return nil
}

// pgxMigrationTx adapts a pgx transaction to migrationTx.
type pgxMigrationTx struct{ tx pgx.Tx }

func (a pgxMigrationTx) exec(ctx context.Context, query string, args ...any) error {
	_, err := a.tx.Exec(ctx, query, args...)
	return err
}

func (a pgxMigrationTx) appliedVersions(ctx context.Context, query string) (map[int64]bool, error) {
	rows, err := a.tx.Query(ctx, query)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[int64]bool{}
	for rows.Next() {
		var version int64
		if err := rows.Scan(&version); err != nil {
			return nil, err
		}
		out[version] = true
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return out, nil
}

// sqlMigrationTx adapts a database/sql transaction to migrationTx.
type sqlMigrationTx struct{ tx *sql.Tx }

func (a sqlMigrationTx) exec(ctx context.Context, query string, args ...any) error {
	_, err := a.tx.ExecContext(ctx, query, args...)
	return err
}

func (a sqlMigrationTx) appliedVersions(ctx context.Context, query string) (map[int64]bool, error) {
	rows, err := a.tx.QueryContext(ctx, query)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[int64]bool{}
	for rows.Next() {
		var version int64
		if err := rows.Scan(&version); err != nil {
			return nil, err
		}
		out[version] = true
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return out, nil
}
