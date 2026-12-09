package store

import (
	"database/sql"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	_ "modernc.org/sqlite"

	"git.assilvestrar.club/lourenco/squaresphere/migrations"
)

// openSQLite opens db for the SQLite runner tests. The DSN follows the shape
// the SQLite driver will use (ticket 03): WAL is not needed for a short-lived
// test database, but foreign_keys and an immediate transaction lock are.
func openSQLite(t *testing.T, dsn string) *sql.DB {
	t.Helper()
	db, err := sql.Open("sqlite", dsn)
	if err != nil {
		t.Fatalf("open sqlite: %v", err)
	}
	// A single connection keeps an in-memory database alive and makes the
	// migration transaction the only writer.
	db.SetMaxOpenConns(1)
	db.SetMaxIdleConns(1)
	t.Cleanup(func() { db.Close() })
	if err := db.PingContext(t.Context()); err != nil {
		t.Fatalf("ping sqlite: %v", err)
	}
	return db
}

// sqliteFileDSN returns a file-backed DSN for a fresh database in a temp dir.
func sqliteFileDSN(t *testing.T) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "squaresphere.sqlite3")
	return "file:" + path + "?_pragma=foreign_keys(1)&_txlock=immediate"
}

// sqliteMemoryDSN returns a private in-memory DSN for the test.
func sqliteMemoryDSN(t *testing.T) string {
	t.Helper()
	return "file:" + t.Name() + "?mode=memory&cache=shared&_pragma=foreign_keys(1)&_txlock=immediate"
}

// sqliteTables lists the database's ordinary tables. It ignores SQLite's
// internal tables and any virtual/shadow tables — notably the FTS5 search
// index and its shadow tables — so the enumerated app schema is the schema the
// migrations describe. pragma_table_list reports each object's type, so a
// second FTS index would need no change here.
func sqliteTables(t *testing.T, db *sql.DB) []string {
	t.Helper()
	rows, err := db.QueryContext(t.Context(),
		`SELECT name FROM pragma_table_list WHERE type = 'table' AND name NOT LIKE 'sqlite_%' ORDER BY name`)
	if err != nil {
		t.Fatalf("list sqlite tables: %v", err)
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil {
			t.Fatalf("scan table name: %v", err)
		}
		out = append(out, name)
	}
	if err := rows.Err(); err != nil {
		t.Fatalf("list sqlite tables: %v", err)
	}
	return out
}

// sqliteColumns returns the columns of table in declaration order.
func sqliteColumns(t *testing.T, db *sql.DB, table string) []string {
	t.Helper()
	rows, err := db.QueryContext(t.Context(), `SELECT name FROM pragma_table_info(?)`, table)
	if err != nil {
		t.Fatalf("read columns of %s: %v", table, err)
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil {
			t.Fatalf("scan column name: %v", err)
		}
		out = append(out, name)
	}
	if err := rows.Err(); err != nil {
		t.Fatalf("read columns of %s: %v", table, err)
	}
	return out
}

// sqlitePrimaryKey returns the primary-key columns of table, in key order.
func sqlitePrimaryKey(t *testing.T, db *sql.DB, table string) []string {
	t.Helper()
	rows, err := db.QueryContext(t.Context(),
		`SELECT name FROM pragma_table_info(?) WHERE pk > 0 ORDER BY pk`, table)
	if err != nil {
		t.Fatalf("read primary key of %s: %v", table, err)
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil {
			t.Fatalf("scan primary key column: %v", err)
		}
		out = append(out, name)
	}
	if err := rows.Err(); err != nil {
		t.Fatalf("read primary key of %s: %v", table, err)
	}
	return out
}

func TestMigrateSQLiteAppliesSchemaToFile(t *testing.T) {
	db := openSQLite(t, sqliteFileDSN(t))
	ctx := t.Context()
	if err := MigrateSQLite(ctx, db); err != nil {
		t.Fatalf("migrate: %v", err)
	}

	want := []string{
		"calendar_prefs", "envelope_cache", "identities", "mailbox_index",
		"message_render", "push_subscriptions", "rate_limit", "schema_migrations", "sessions",
		"user_settings", "users",
	}
	if got := sqliteTables(t, db); !slices.Equal(got, want) {
		t.Errorf("tables = %v, want %v", got, want)
	}

	for _, table := range []string{
		"users", "sessions", "mailbox_index", "envelope_cache", "rate_limit",
		"user_settings", "message_render", "identities", "calendar_prefs",
	} {
		if cols := sqliteColumns(t, db, table); len(cols) == 0 {
			t.Errorf("table %s has no columns", table)
		}
	}
}

func TestMigrateSQLiteRecordsVersions(t *testing.T) {
	db := openSQLite(t, sqliteFileDSN(t))
	ctx := t.Context()
	if err := MigrateSQLite(ctx, db); err != nil {
		t.Fatalf("first migrate: %v", err)
	}

	ms, err := loadMigrationsFrom(migrations.SQLite())
	if err != nil {
		t.Fatalf("load SQLite migrations: %v", err)
	}
	if len(ms) == 0 {
		t.Fatal("no SQLite migrations embedded")
	}
	var applied int
	if err := db.QueryRowContext(ctx, `SELECT count(*) FROM schema_migrations`).Scan(&applied); err != nil {
		t.Fatalf("count schema_migrations: %v", err)
	}
	if applied != len(ms) {
		t.Errorf("schema_migrations rows = %d, want %d", applied, len(ms))
	}

	// A second run applies nothing.
	if err := MigrateSQLite(ctx, db); err != nil {
		t.Fatalf("second migrate: %v", err)
	}
	var reapplied int
	if err := db.QueryRowContext(ctx, `SELECT count(*) FROM schema_migrations`).Scan(&reapplied); err != nil {
		t.Fatalf("count schema_migrations after re-run: %v", err)
	}
	if reapplied != applied {
		t.Errorf("schema_migrations rows = %d after re-run, want %d", reapplied, applied)
	}
}

func TestMigrateSQLiteInMemory(t *testing.T) {
	db := openSQLite(t, sqliteMemoryDSN(t))
	if err := MigrateSQLite(t.Context(), db); err != nil {
		t.Fatalf("migrate in-memory database: %v", err)
	}
	if got := sqliteTables(t, db); !slices.Contains(got, "sessions") {
		t.Errorf("tables = %v, want it to include sessions", got)
	}
}

func TestMigrateSQLiteSessionColumns(t *testing.T) {
	db := openSQLite(t, sqliteFileDSN(t))
	if err := MigrateSQLite(t.Context(), db); err != nil {
		t.Fatalf("migrate: %v", err)
	}
	if got, want := sqliteColumns(t, db, "sessions"), []string{
		"id", "user_id", "encrypted_password", "key_id", "csrf_token",
		"ip", "user_agent", "created_at", "expires_at", "last_seen",
	}; !slices.Equal(got, want) {
		t.Errorf("sessions columns = %v, want %v", got, want)
	}
	if got, want := sqlitePrimaryKey(t, db, "envelope_cache"), []string{"user_id", "mailbox", "uidvalidity", "uid"}; !slices.Equal(got, want) {
		t.Errorf("envelope_cache primary key = %v, want %v", got, want)
	}
}

func TestMigrateSQLiteForeignKeysCascade(t *testing.T) {
	db := openSQLite(t, sqliteFileDSN(t))
	if err := MigrateSQLite(t.Context(), db); err != nil {
		t.Fatalf("migrate: %v", err)
	}
	rows, err := db.QueryContext(t.Context(),
		`SELECT "table", "from", on_delete FROM pragma_foreign_key_list(?)`, "sessions")
	if err != nil {
		t.Fatalf("read foreign keys: %v", err)
	}
	defer rows.Close()
	if !rows.Next() {
		t.Fatal("sessions has no foreign key to users")
	}
	var refTable, refColumn, onDelete string
	if err := rows.Scan(&refTable, &refColumn, &onDelete); err != nil {
		t.Fatalf("scan foreign key: %v", err)
	}
	if refTable != "users" || refColumn != "user_id" || onDelete != "CASCADE" {
		t.Errorf("sessions foreign key = %s(%s) ON DELETE %s, want users(user_id) ON DELETE CASCADE",
			refTable, refColumn, onDelete)
	}
}

func TestMigrateSQLiteEnvelopeDateIndexDescending(t *testing.T) {
	db := openSQLite(t, sqliteFileDSN(t))
	if err := MigrateSQLite(t.Context(), db); err != nil {
		t.Fatalf("migrate: %v", err)
	}
	var ddl string
	if err := db.QueryRowContext(t.Context(),
		`SELECT sql FROM sqlite_master WHERE type = 'index' AND name = 'envelope_cache_date_idx'`).Scan(&ddl); err != nil {
		t.Fatalf("read envelope_cache_date_idx: %v", err)
	}
	if !strings.Contains(strings.ToUpper(ddl), "INTERNALDATE DESC") {
		t.Errorf("envelope_cache_date_idx = %q, want internaldate DESC", ddl)
	}
}

// TestMigrateSQLiteEnvelopeSnippetColumn pins the v1.9 preview column: the
// migrations add a nullable snippet to envelope_cache, so a row written by the
// sync has no preview until a message is opened, and the backfill can store one
// afterwards.
func TestMigrateSQLiteEnvelopeSnippetColumn(t *testing.T) {
	db := openSQLite(t, sqliteFileDSN(t))
	ctx := t.Context()
	if err := MigrateSQLite(ctx, db); err != nil {
		t.Fatalf("migrate: %v", err)
	}
	if cols := sqliteColumns(t, db, "envelope_cache"); !slices.Contains(cols, "snippet") {
		t.Fatalf("envelope_cache columns = %v, want one named snippet", cols)
	}
	var notNull int
	if err := db.QueryRowContext(ctx,
		`SELECT "notnull" FROM pragma_table_info('envelope_cache') WHERE name = 'snippet'`).Scan(&notNull); err != nil {
		t.Fatalf("read snippet nullability: %v", err)
	}
	if notNull != 0 {
		t.Error("envelope_cache.snippet is NOT NULL; an unopened row must be able to have no preview")
	}

	if _, err := db.ExecContext(ctx, `INSERT INTO users (username) VALUES ('alice')`); err != nil {
		t.Fatalf("insert user: %v", err)
	}
	var userID int64
	if err := db.QueryRowContext(ctx, `SELECT id FROM users WHERE username = 'alice'`).Scan(&userID); err != nil {
		t.Fatalf("read user id: %v", err)
	}
	const insert = `INSERT INTO envelope_cache (user_id, mailbox, uidvalidity, uid, envelope, size)
		VALUES (?, 'INBOX', 1, 10, '{}', 0)`
	if _, err := db.ExecContext(ctx, insert, userID); err != nil {
		t.Fatalf("insert envelope without a snippet: %v", err)
	}
	var snippet sql.NullString
	if err := db.QueryRowContext(ctx,
		`SELECT snippet FROM envelope_cache WHERE user_id = ? AND uid = 10`, userID).Scan(&snippet); err != nil {
		t.Fatalf("read snippet: %v", err)
	}
	if snippet.Valid {
		t.Errorf("snippet = %q on a freshly synced row, want NULL", snippet.String)
	}
	if _, err := db.ExecContext(ctx,
		`UPDATE envelope_cache SET snippet = 'a preview line' WHERE user_id = ? AND uid = 10`, userID); err != nil {
		t.Fatalf("write a snippet: %v", err)
	}
}
