// Package migratestore copies the application's durable tables from a SQLite
// database into a Postgres one, so a small SQLite install can graduate to
// Postgres when it grows. The direction is one-way: Postgres is the scale
// answer, so there is no Postgres-to-SQLite path.
//
// The repository seam (internal/storage) hands out per-entity repositories and
// never enumerates a table, so a table-level copy cannot go through those
// interfaces. This package therefore opens the same connections the seam opens
// — the SQLite driver through its exported DSN builder, Postgres through
// internal/store — and reuses the store migration runner, but reads and writes
// rows directly. It does not change any storage interface.
//
// The source copy is migrated in place before it is read: a backup taken by an
// older release is brought up to the current SQLite schema with the same
// additive migrations the server applies on open, so the copy never reads a
// table shape this release does not know. That writes to the file, so the
// SQLite path must be writable — the documented procedure migrates from a
// VACUUM INTO backup, never the live file.
//
// The copy is idempotent (every table upserts on its primary key) and
// resumable (each table commits on its own), and it verifies per-table row
// counts before reporting success. The one backend-specific subtlety is
// users.id and identities.id: Postgres declares them GENERATED ALWAYS AS
// IDENTITY, so explicit ids need OVERRIDING SYSTEM VALUE and each identity
// sequence must be advanced afterwards or the next created row collides.
package migratestore

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"log/slog"
	"strings"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"git.assilvestrar.club/lourenco/squaresphere/internal/store"
)

// Config names the source and destination databases. SQLitePath and
// PostgresDSN are required.
type Config struct {
	// SQLitePath is the source SQLite database file.
	SQLitePath string
	// PostgresDSN is the destination Postgres connection string.
	PostgresDSN string
	// PostgresSearchPath, when set, is applied as the destination's
	// search_path. The schema must already exist; its tables are created by
	// the migration runner. Empty means the connection's default.
	PostgresSearchPath string
	// MaxConns and MinConns bound the destination pool. Zero leaves pgx's
	// default.
	MaxConns int32
	MinConns int32
	// IncludeRateLimit copies the transient login rate-limit counters. They
	// are skipped by default because they expire on their own.
	IncludeRateLimit bool
	// IncludeRenderCache copies the persisted render cache. It is skipped by
	// default because the app rebuilds it on first open.
	IncludeRenderCache bool
}

// Report is the per-table outcome of a successful migration.
type Report struct {
	Tables []TableReport
}

// TableReport records one table's row counts. Copied is false for a table the
// run skipped (an opt-in cache or transient table).
type TableReport struct {
	Name       string
	SourceRows int64
	DestRows   int64
	Copied     bool
}

// Migrate opens the source and destination, migrates both to the current
// schema, copies every selected table, advances the identity sequences, and
// verifies per-table row counts. It returns the first error and never reports
// success on a count mismatch.
func Migrate(ctx context.Context, cfg Config) (Report, error) {
	if cfg.SQLitePath == "" {
		return Report{}, errors.New("sqlite source path is required")
	}
	if cfg.PostgresDSN == "" {
		return Report{}, errors.New("postgres destination DSN is required")
	}

	src, err := openSQLite(ctx, cfg.SQLitePath)
	if err != nil {
		return Report{}, err
	}
	defer src.Close()

	// A source older than this release lacks the columns the copy selects, so
	// the same additive migrations the server applies on open run here first.
	if err := store.MigrateSQLite(ctx, src); err != nil {
		return Report{}, fmt.Errorf("apply sqlite migrations to source: %w", err)
	}

	pool, err := openPostgres(ctx, cfg)
	if err != nil {
		return Report{}, err
	}
	defer pool.Close()

	if err := store.New(pool).Migrate(ctx); err != nil {
		return Report{}, fmt.Errorf("apply postgres migrations: %w", err)
	}

	selected := selectedTables(cfg)
	report := Report{Tables: make([]TableReport, 0, len(allTables))}
	for _, t := range allTables {
		if !t.selected(cfg) {
			report.Tables = append(report.Tables, TableReport{Name: t.name})
			continue
		}
		tr, err := copyTable(ctx, src, pool, t)
		if err != nil {
			return Report{}, err
		}
		report.Tables = append(report.Tables, tr)
	}

	// Advance only the sequences of the tables actually copied; a later
	// EnsureUser/SaveIdentity must not collide with a migrated id.
	for _, t := range selected {
		if t.identityColumn == "" {
			continue
		}
		if err := advanceIdentity(ctx, pool, t); err != nil {
			return Report{}, err
		}
	}

	for _, tr := range report.Tables {
		if !tr.Copied {
			continue
		}
		if tr.SourceRows != tr.DestRows {
			return Report{}, fmt.Errorf("row count mismatch for %s: source has %d, destination has %d",
				tr.Name, tr.SourceRows, tr.DestRows)
		}
	}
	return report, nil
}

// selectedTables returns the tables a run copies, in dependency order.
func selectedTables(cfg Config) []table {
	out := make([]table, 0, len(allTables))
	for _, t := range allTables {
		if t.selected(cfg) {
			out = append(out, t)
		}
	}
	return out
}

// copyTable streams every source row into dst inside one transaction, then
// reports both counts. A failure rolls the whole table back, so a re-run
// resumes from that table rather than half of it.
func copyTable(ctx context.Context, src *sql.DB, dst *pgxpool.Pool, t table) (TableReport, error) {
	query := "SELECT " + strings.Join(t.columnNames(), ", ") + " FROM " + t.name
	rows, err := src.QueryContext(ctx, query)
	if err != nil {
		return TableReport{}, fmt.Errorf("read %s: %w", t.name, err)
	}
	defer rows.Close()

	insert := t.insertSQL()
	args := make([]any, len(t.columns))

	tx, err := dst.Begin(ctx)
	if err != nil {
		return TableReport{}, fmt.Errorf("begin %s copy: %w", t.name, err)
	}
	defer tx.Rollback(ctx) //nolint:errcheck // best-effort; Commit below is authoritative

	var copied int64
	for rows.Next() {
		values := make([]any, len(t.columns))
		dest := make([]any, len(t.columns))
		for i := range values {
			dest[i] = &values[i]
		}
		if err := rows.Scan(dest...); err != nil {
			return TableReport{}, fmt.Errorf("scan %s row: %w", t.name, err)
		}
		for i, col := range t.columns {
			v, err := convert(col.kind, values[i])
			if err != nil {
				return TableReport{}, fmt.Errorf("convert %s.%s: %w", t.name, col.name, err)
			}
			args[i] = v
		}
		if _, err := tx.Exec(ctx, insert, args...); err != nil {
			return TableReport{}, fmt.Errorf("insert %s row %d: %w", t.name, copied, err)
		}
		copied++
	}
	if err := rows.Err(); err != nil {
		return TableReport{}, fmt.Errorf("read %s: %w", t.name, err)
	}
	if err := tx.Commit(ctx); err != nil {
		return TableReport{}, fmt.Errorf("commit %s copy: %w", t.name, err)
	}

	sourceRows, err := countRows(src.QueryRowContext(ctx, "SELECT COUNT(*) FROM "+t.name))
	if err != nil {
		return TableReport{}, fmt.Errorf("count source %s: %w", t.name, err)
	}
	destRows, err := countRows(dst.QueryRow(ctx, "SELECT COUNT(*) FROM "+t.name))
	if err != nil {
		return TableReport{}, fmt.Errorf("count destination %s: %w", t.name, err)
	}
	if copied != sourceRows {
		return TableReport{}, fmt.Errorf("copied %d rows from %s but the source holds %d", copied, t.name, sourceRows)
	}
	slog.Default().Info("copied table", "table", t.name, "rows", copied)
	return TableReport{Name: t.name, SourceRows: sourceRows, DestRows: destRows, Copied: true}, nil
}

// countRows scans a single COUNT(*) result from either driver's row type.
func countRows(row interface{ Scan(...any) error }) (int64, error) {
	var n int64
	if err := row.Scan(&n); err != nil {
		return 0, err
	}
	return n, nil
}

// advanceIdentity moves a table's identity sequence past the highest copied id
// so the next INSERT without an explicit id gets a fresh one. is_called=false
// makes nextval return the value, so max+1 (or 1 when the table is empty) is
// exactly the next id. Both identifiers come from this package's static table
// definitions — never from a caller — and are quoted through pgx.Identifier.
func advanceIdentity(ctx context.Context, pool *pgxpool.Pool, t table) error {
	query := fmt.Sprintf(
		`SELECT setval(pg_get_serial_sequence($1, $2), COALESCE(MAX(%s), 0) + 1, false) FROM %s`,
		pgx.Identifier{t.identityColumn}.Sanitize(), pgx.Identifier{t.name}.Sanitize(),
	)
	if _, err := pool.Exec(ctx, query, t.name, t.identityColumn); err != nil {
		return fmt.Errorf("advance identity sequence for %s: %w", t.name, err)
	}
	return nil
}
