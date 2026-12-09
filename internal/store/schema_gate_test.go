package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"io/fs"
	"slices"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/jackc/pgx/v5/pgxpool"

	"git.assilvestrar.club/lourenco/squaresphere/migrations"
)

// schemaGateVersion is the synthetic migration version these tests treat as
// "written by a newer build". It is higher than any embedded version, so a
// binary carrying only the embedded set must refuse the database at that point.
const schemaGateVersion int64 = 9001

// schemaGateTable is the table the synthetic migration creates. It stands for
// everything a newer build's migrations add: the columns and constraints an
// older binary does not know, which it must not write through.
const schemaGateTable = "schema_gate_future"

// futureMigrationsFS returns fsys plus one migration at schemaGateVersion that
// creates schemaGateTable, so a test can migrate a database exactly as a newer
// build would and then point this build's runner at it.
func futureMigrationsFS(t *testing.T, fsys fs.FS) fs.FS {
	t.Helper()
	entries, err := fs.ReadDir(fsys, ".")
	if err != nil {
		t.Fatalf("read migrations: %v", err)
	}
	out := fstest.MapFS{}
	for _, entry := range entries {
		body, err := fs.ReadFile(fsys, entry.Name())
		if err != nil {
			t.Fatalf("read migration %s: %v", entry.Name(), err)
		}
		out[entry.Name()] = &fstest.MapFile{Data: body}
	}
	out[fmt.Sprintf("%04d_future.sql", schemaGateVersion)] = &fstest.MapFile{
		Data: fmt.Appendf(nil, "CREATE TABLE %s (id bigint PRIMARY KEY);", schemaGateTable),
	}
	return out
}

// highestEmbedded is the newest version in fsys: the build version the gate
// compares the database against.
func highestEmbedded(t *testing.T, fsys fs.FS) int64 {
	t.Helper()
	ms, err := loadMigrationsFrom(fsys)
	if err != nil {
		t.Fatalf("load migrations: %v", err)
	}
	if len(ms) == 0 {
		t.Fatal("migration set is empty")
	}
	return ms[len(ms)-1].version
}

// recordingMigrationTx is a migrationTx that serves a fixed set of applied
// versions and records the statements executed, so the runner's decisions are
// testable without a database.
type recordingMigrationTx struct {
	applied  map[int64]bool
	executed []string
}

func (tx *recordingMigrationTx) exec(_ context.Context, query string, _ ...any) error {
	tx.executed = append(tx.executed, query)
	return nil
}

func (tx *recordingMigrationTx) appliedVersions(context.Context, string) (map[int64]bool, error) {
	return tx.applied, nil
}

// TestApplyMigrationsRefusesANewerSchemaBeforeApplyingAnything pins the gate's
// placement, which is the whole point: with the database at a version this
// build does not embed, the runner refuses instead of applying the migrations
// it does embed on top of a schema it cannot reason about.
func TestApplyMigrationsRefusesANewerSchemaBeforeApplyingAnything(t *testing.T) {
	fsys := fstest.MapFS{
		"0001_init.sql": {Data: []byte("CREATE TABLE users (id INTEGER PRIMARY KEY);")},
		"0002_more.sql": {Data: []byte("ALTER TABLE users ADD COLUMN name TEXT;")},
	}
	tx := &recordingMigrationTx{applied: map[int64]bool{1: true, 3: true}}

	err := applyMigrations(t.Context(), tx, fsys, sqliteDialect)
	tooNew, ok := errors.AsType[ErrSchemaTooNew](err)
	if !ok {
		t.Fatalf("applyMigrations with the database at version 3 = %v, want ErrSchemaTooNew", err)
	}
	if tooNew.DBVersion != 3 || tooNew.BuildVersion != 2 {
		t.Errorf("refusal = db %d / build %d, want db 3 / build 2", tooNew.DBVersion, tooNew.BuildVersion)
	}
	// Only the bookkeeping DDL may have run: version 2 is still pending, and
	// applying it against a version-3 database is what the gate prevents.
	for _, query := range tx.executed {
		if query != sqliteSchemaMigrationsDDL {
			t.Errorf("executed %q before refusing; the gate must return before any migration", query)
		}
	}
}

// TestErrSchemaTooNewNamesBothVersionsAndTheRemedy pins the message an operator
// sees: both versions, and what to do about it.
func TestErrSchemaTooNewNamesBothVersionsAndTheRemedy(t *testing.T) {
	err := ErrSchemaTooNew{DBVersion: 12, BuildVersion: 9}
	msg := err.Error()
	for _, want := range []string{"12", "9", "newer build", "upgrade", "restore"} {
		if !strings.Contains(msg, want) {
			t.Errorf("ErrSchemaTooNew %q does not contain %q", msg, want)
		}
	}

	// The refusal must survive the caller's wrapping: storage.openSQLite wraps a
	// failed migration with the database path, and the server still has to
	// recognise it.
	wrapped := fmt.Errorf("migrate sqlite database %q: %w", "/var/lib/squaresphere/squaresphere.sqlite3", err)
	if got, ok := errors.AsType[ErrSchemaTooNew](wrapped); !ok || got != err {
		t.Errorf("errors.AsType through a wrap = (%v, %v), want (%v, true)", got, ok, err)
	}
}

// TestMigrateRefusesSchemaFromANewerBuild is the Postgres leg of the rollback
// case: a database migrated by a newer build, then an older binary.
func TestMigrateRefusesSchemaFromANewerBuild(t *testing.T) {
	st := testStore(t)
	ctx := t.Context()
	buildVersion := highestEmbedded(t, migrations.Postgres())

	applyMigrationsFile(t, st.pool, futureMigrationsFS(t, migrations.Postgres()))
	applied := appliedRowCount(t, st.pool)

	err := st.Migrate(ctx)
	tooNew, ok := errors.AsType[ErrSchemaTooNew](err)
	if !ok {
		t.Fatalf("Migrate on a database migrated by a newer build = %v, want ErrSchemaTooNew", err)
	}
	if tooNew.DBVersion != schemaGateVersion || tooNew.BuildVersion != buildVersion {
		t.Errorf("refusal = db %d / build %d, want db %d / build %d",
			tooNew.DBVersion, tooNew.BuildVersion, schemaGateVersion, buildVersion)
	}

	// No schema change: the newer build's table is untouched and no migration
	// row was added or removed.
	if !tableExists(t, st.pool, schemaGateTable) {
		t.Errorf("table %s disappeared; the refusal must not touch the newer schema", schemaGateTable)
	}
	if got := appliedRowCount(t, st.pool); got != applied {
		t.Errorf("schema_migrations rows = %d after the refusal, want %d", got, applied)
	}
}

// TestMigrateSQLiteRefusesSchemaFromANewerBuild is the SQLite leg: both
// dialects share the runner, so the gate must hold through MigrateSQLite too.
func TestMigrateSQLiteRefusesSchemaFromANewerBuild(t *testing.T) {
	db := openSQLite(t, sqliteFileDSN(t))
	ctx := t.Context()
	buildVersion := highestEmbedded(t, migrations.SQLite())

	applySQLiteMigrationsFile(t, db, futureMigrationsFS(t, migrations.SQLite()))
	applied := appliedRowCountSQLite(t, db)

	err := MigrateSQLite(ctx, db)
	tooNew, ok := errors.AsType[ErrSchemaTooNew](err)
	if !ok {
		t.Fatalf("MigrateSQLite on a database migrated by a newer build = %v, want ErrSchemaTooNew", err)
	}
	if tooNew.DBVersion != schemaGateVersion || tooNew.BuildVersion != buildVersion {
		t.Errorf("refusal = db %d / build %d, want db %d / build %d",
			tooNew.DBVersion, tooNew.BuildVersion, schemaGateVersion, buildVersion)
	}

	if tables := sqliteTables(t, db); !slices.Contains(tables, schemaGateTable) {
		t.Errorf("tables = %v, want them to still include %s; the refusal must not touch the newer schema", tables, schemaGateTable)
	}
	if got := appliedRowCountSQLite(t, db); got != applied {
		t.Errorf("schema_migrations rows = %d after the refusal, want %d", got, applied)
	}
}

// applyMigrationsFile applies fsys to the schema pool resolves to, the way
// Store.Migrate does but from a caller-supplied set: it is how these tests play
// the newer build whose migrations the binary under test does not embed.
func applyMigrationsFile(t *testing.T, pool *pgxpool.Pool, fsys fs.FS) {
	t.Helper()
	ctx := t.Context()
	tx, err := pool.Begin(ctx)
	if err != nil {
		t.Fatalf("begin migration transaction: %v", err)
	}
	defer tx.Rollback(ctx) //nolint:errcheck // best-effort rollback; Commit below is authoritative

	if err := applyMigrations(ctx, pgxMigrationTx{tx}, fsys, postgresDialect); err != nil {
		t.Fatalf("apply the newer build's migrations: %v", err)
	}
	if err := tx.Commit(ctx); err != nil {
		t.Fatalf("commit the newer build's migrations: %v", err)
	}
}

// applySQLiteMigrationsFile is applyMigrationsFile over database/sql.
func applySQLiteMigrationsFile(t *testing.T, db *sql.DB, fsys fs.FS) {
	t.Helper()
	ctx := t.Context()
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		t.Fatalf("begin migration transaction: %v", err)
	}
	defer tx.Rollback() //nolint:errcheck // best-effort rollback; Commit below is authoritative

	if err := applyMigrations(ctx, sqlMigrationTx{tx}, fsys, sqliteDialect); err != nil {
		t.Fatalf("apply the newer build's migrations: %v", err)
	}
	if err := tx.Commit(); err != nil {
		t.Fatalf("commit the newer build's migrations: %v", err)
	}
}

// appliedRowCount counts the recorded migrations in the Postgres schema the
// pool resolves to.
func appliedRowCount(t *testing.T, pool *pgxpool.Pool) int {
	t.Helper()
	var n int
	if err := pool.QueryRow(t.Context(), `SELECT count(*) FROM schema_migrations`).Scan(&n); err != nil {
		t.Fatalf("count schema_migrations: %v", err)
	}
	return n
}

// appliedRowCountSQLite counts the recorded migrations in a SQLite database.
func appliedRowCountSQLite(t *testing.T, db *sql.DB) int {
	t.Helper()
	var n int
	if err := db.QueryRowContext(t.Context(), `SELECT count(*) FROM schema_migrations`).Scan(&n); err != nil {
		t.Fatalf("count schema_migrations: %v", err)
	}
	return n
}
