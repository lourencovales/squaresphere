package store

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"
	"testing"
	"testing/fstest"
	"time"

	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"

	"git.assilvestrar.club/lourenco/squaresphere/migrations"
)

// testSchema creates a private schema on the dev database and returns its DSN
// and name. The schema is dropped on cleanup, so tests never touch the shared
// public tables and can run alongside other worktrees.
func testSchema(t *testing.T) (dsn, schema string) {
	t.Helper()
	dsn = devEnv("SQUARESPHERE_POSTGRES_DSN")
	if dsn == "" {
		t.Skip("SQUARESPHERE_POSTGRES_DSN is not set; skipping Postgres-backed store tests")
	}
	ctx := t.Context()
	schema = fmt.Sprintf("store_test_%d", time.Now().UnixNano())

	admin, err := pgxpool.New(ctx, dsn)
	if err != nil {
		t.Fatalf("connect admin pool: %v", err)
	}
	if _, err := admin.Exec(ctx, "CREATE SCHEMA "+schema); err != nil {
		admin.Close()
		t.Fatalf("create schema %s: %v", schema, err)
	}

	t.Cleanup(func() {
		dropCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		if _, err := admin.Exec(dropCtx, "DROP SCHEMA "+schema+" CASCADE"); err != nil {
			t.Errorf("drop schema %s: %v", schema, err)
		}
		admin.Close()
	})
	return dsn, schema
}

// testPool opens a pool whose connections resolve unqualified names to schema.
func testPool(t *testing.T, dsn, schema string) *pgxpool.Pool {
	t.Helper()
	ctx := t.Context()
	cfg, err := pgxpool.ParseConfig(dsn)
	if err != nil {
		t.Fatalf("parse dsn: %v", err)
	}
	cfg.ConnConfig.RuntimeParams["search_path"] = schema
	pool, err := pgxpool.NewWithConfig(ctx, cfg)
	if err != nil {
		t.Fatalf("connect test pool: %v", err)
	}
	if err := pool.Ping(ctx); err != nil {
		pool.Close()
		t.Fatalf("ping test pool: %v", err)
	}
	t.Cleanup(pool.Close)
	return pool
}

// testStore returns a Store whose connections resolve unqualified names to a
// private, freshly created schema.
func testStore(t *testing.T) *Store {
	t.Helper()
	dsn, schema := testSchema(t)
	return New(testPool(t, dsn, schema))
}

// tableExists reports whether table exists in the schema the pool resolves to.
func tableExists(t *testing.T, pool *pgxpool.Pool, table string) bool {
	t.Helper()
	var reg *string
	if err := pool.QueryRow(t.Context(), `SELECT to_regclass($1)::text`, table).Scan(&reg); err != nil {
		t.Fatalf("look up table %s: %v", table, err)
	}
	return reg != nil
}

func TestLoadMigrationsOrdered(t *testing.T) {
	ms, err := loadMigrationsFrom(migrations.Postgres())
	if err != nil {
		t.Fatalf("loadMigrationsFrom: %v", err)
	}
	if len(ms) == 0 {
		t.Fatal("no migrations embedded")
	}
	for i := 1; i < len(ms); i++ {
		if ms[i-1].version >= ms[i].version {
			t.Fatalf("migrations not in ascending version order: %d then %d", ms[i-1].version, ms[i].version)
		}
	}
	if ms[0].version != 1 || ms[0].name != "init" {
		t.Fatalf("first migration = %04d_%s, want 0001_init", ms[0].version, ms[0].name)
	}
}

func TestLoadMigrationsFromOrdersByVersion(t *testing.T) {
	fsys := fstest.MapFS{
		"0002_second.sql": {Data: []byte("select 2;")},
		"0001_init.sql":   {Data: []byte("select 1;")},
		"0010_tenth.sql":  {Data: []byte("select 10;")},
	}
	ms, err := loadMigrationsFrom(fsys)
	if err != nil {
		t.Fatalf("loadMigrationsFrom: %v", err)
	}
	var gotVersions []int64
	for _, m := range ms {
		gotVersions = append(gotVersions, m.version)
	}
	if want := []int64{1, 2, 10}; !slices.Equal(gotVersions, want) {
		t.Errorf("versions = %v, want %v in ascending order", gotVersions, want)
	}
}

func TestLoadMigrationsFromRejectsMalformedFilename(t *testing.T) {
	fsys := fstest.MapFS{
		"0001_init.sql": {Data: []byte("select 1;")},
		"init.sql":      {Data: []byte("select 2;")},
	}
	_, err := loadMigrationsFrom(fsys)
	if err == nil {
		t.Fatal("loadMigrationsFrom: want an error for a malformed filename, got nil")
	}
	if !strings.Contains(err.Error(), "init.sql") {
		t.Errorf("error = %v, want it to name the offending file", err)
	}
}

func TestLoadMigrationsFromRejectsDuplicateVersion(t *testing.T) {
	fsys := fstest.MapFS{
		"0001_init.sql":  {Data: []byte("select 1;")},
		"0001_other.sql": {Data: []byte("select 2;")},
	}
	_, err := loadMigrationsFrom(fsys)
	if err == nil {
		t.Fatal("loadMigrationsFrom: want an error for a duplicate version, got nil")
	}
	if !strings.Contains(err.Error(), "duplicate") {
		t.Errorf("error = %v, want it to name the duplicate version", err)
	}
}

func TestMigrateCreatesSchema(t *testing.T) {
	st := testStore(t)
	ctx := t.Context()
	if err := st.Migrate(ctx); err != nil {
		t.Fatalf("migrate: %v", err)
	}
	for _, table := range []string{"users", "sessions", "mailbox_index", "envelope_cache", "rate_limit", "schema_migrations"} {
		if !tableExists(t, st.pool, table) {
			t.Errorf("table %s was not created", table)
		}
	}
}

func TestSessionColumns(t *testing.T) {
	st := testStore(t)
	ctx := t.Context()
	if err := st.Migrate(ctx); err != nil {
		t.Fatalf("migrate: %v", err)
	}
	want := map[string]string{
		"encrypted_password": "bytea",
		"key_id":             "text",
		"user_id":            "bigint",
		"expires_at":         "timestamp with time zone",
		"last_seen":          "timestamp with time zone",
	}
	for column, typ := range want {
		var got string
		err := st.pool.QueryRow(ctx, `
			SELECT data_type FROM information_schema.columns
			WHERE table_schema = current_schema() AND table_name = 'sessions' AND column_name = $1`,
			column).Scan(&got)
		if err != nil {
			t.Errorf("sessions.%s: %v", column, err)
			continue
		}
		if got != typ {
			t.Errorf("sessions.%s type = %q, want %q", column, got, typ)
		}
	}
}

func TestEnvelopeCacheCompositeKey(t *testing.T) {
	st := testStore(t)
	ctx := t.Context()
	if err := st.Migrate(ctx); err != nil {
		t.Fatalf("migrate: %v", err)
	}
	var userID int64
	if err := st.pool.QueryRow(ctx,
		`INSERT INTO users (username) VALUES ($1) RETURNING id`, "alice").Scan(&userID); err != nil {
		t.Fatalf("insert user: %v", err)
	}
	const insert = `INSERT INTO envelope_cache (user_id, mailbox, uidvalidity, uid, envelope, size)
		VALUES ($1, $2, $3, $4, '{}'::jsonb, 0)`
	if _, err := st.pool.Exec(ctx, insert, userID, "INBOX", 1, 10); err != nil {
		t.Fatalf("insert envelope uid=10: %v", err)
	}
	if _, err := st.pool.Exec(ctx, insert, userID, "INBOX", 1, 11); err != nil {
		t.Fatalf("insert envelope uid=11: %v", err)
	}
	_, err := st.pool.Exec(ctx, insert, userID, "INBOX", 1, 10)
	if pgErr, ok := errors.AsType[*pgconn.PgError](err); !ok || pgErr.Code != "23505" {
		t.Fatalf("duplicate (user, mailbox, uidvalidity, uid) error = %v, want unique violation", err)
	}
}

func TestMailboxIndexKeyedByUserAndMailbox(t *testing.T) {
	st := testStore(t)
	ctx := t.Context()
	if err := st.Migrate(ctx); err != nil {
		t.Fatalf("migrate: %v", err)
	}
	var userID int64
	if err := st.pool.QueryRow(ctx,
		`INSERT INTO users (username) VALUES ($1) RETURNING id`, "bob").Scan(&userID); err != nil {
		t.Fatalf("insert user: %v", err)
	}
	const insert = `INSERT INTO mailbox_index (user_id, mailbox, uidvalidity, uidnext, highestmodseq, exists_count)
		VALUES ($1, $2, 1, 5, 0, 4)`
	if _, err := st.pool.Exec(ctx, insert, userID, "INBOX"); err != nil {
		t.Fatalf("insert INBOX index: %v", err)
	}
	if _, err := st.pool.Exec(ctx, insert, userID, "Sent"); err != nil {
		t.Fatalf("insert Sent index: %v", err)
	}
	_, err := st.pool.Exec(ctx, insert, userID, "INBOX")
	if pgErr, ok := errors.AsType[*pgconn.PgError](err); !ok || pgErr.Code != "23505" {
		t.Fatalf("duplicate (user_id, mailbox) error = %v, want unique violation", err)
	}
}

func TestMigrateConcurrentRunnersApplyOnce(t *testing.T) {
	dsn, schema := testSchema(t)
	first := New(testPool(t, dsn, schema))
	second := New(testPool(t, dsn, schema))
	ctx := t.Context()

	errs := make([]error, 2)
	var wg sync.WaitGroup
	wg.Go(func() { errs[0] = first.Migrate(ctx) })
	wg.Go(func() { errs[1] = second.Migrate(ctx) })
	wg.Wait()

	for i, err := range errs {
		if err != nil {
			t.Fatalf("migrate on runner %d: %v", i, err)
		}
	}

	ms, err := loadMigrationsFrom(migrations.Postgres())
	if err != nil {
		t.Fatalf("loadMigrationsFrom: %v", err)
	}
	var applied int
	if err := first.pool.QueryRow(ctx, `SELECT count(*) FROM schema_migrations`).Scan(&applied); err != nil {
		t.Fatalf("count schema_migrations: %v", err)
	}
	if applied != len(ms) {
		t.Errorf("schema_migrations rows = %d, want %d (a migration was applied twice or not at all)", applied, len(ms))
	}
}

func TestMigrateIsIdempotent(t *testing.T) {
	st := testStore(t)
	ctx := t.Context()
	if err := st.Migrate(ctx); err != nil {
		t.Fatalf("first migrate: %v", err)
	}
	var firstCount int
	var firstApplied time.Time
	if err := st.pool.QueryRow(ctx, `SELECT count(*), max(applied_at) FROM schema_migrations`).Scan(&firstCount, &firstApplied); err != nil {
		t.Fatalf("read schema_migrations: %v", err)
	}
	if firstCount == 0 {
		t.Fatal("schema_migrations is empty after migrate")
	}

	if err := st.Migrate(ctx); err != nil {
		t.Fatalf("second migrate: %v", err)
	}
	var secondCount int
	var secondApplied time.Time
	if err := st.pool.QueryRow(ctx, `SELECT count(*), max(applied_at) FROM schema_migrations`).Scan(&secondCount, &secondApplied); err != nil {
		t.Fatalf("read schema_migrations after second run: %v", err)
	}
	if secondCount != firstCount {
		t.Errorf("schema_migrations rows = %d after re-run, want %d (migrations reapplied)", secondCount, firstCount)
	}
	if !secondApplied.Equal(firstApplied) {
		t.Errorf("applied_at changed from %v to %v; migrations were reapplied", firstApplied, secondApplied)
	}
}

// TestEnvelopeCacheSnippetColumn pins the v1.9 preview column on the Postgres
// set the way TestSessionColumns pins the session shape: the migrations add a
// nullable text column, so a row the sync writes has no preview until the
// message-open path backfills one.
func TestEnvelopeCacheSnippetColumn(t *testing.T) {
	st := testStore(t)
	ctx := t.Context()
	if err := st.Migrate(ctx); err != nil {
		t.Fatalf("migrate: %v", err)
	}
	var dataType, isNullable string
	if err := st.pool.QueryRow(ctx, `
		SELECT data_type, is_nullable FROM information_schema.columns
		WHERE table_schema = current_schema() AND table_name = 'envelope_cache' AND column_name = 'snippet'`,
	).Scan(&dataType, &isNullable); err != nil {
		t.Fatalf("envelope_cache.snippet: %v", err)
	}
	if dataType != "text" || isNullable != "YES" {
		t.Errorf("envelope_cache.snippet = %s %s, want a nullable text column", dataType, isNullable)
	}

	var userID int64
	if err := st.pool.QueryRow(ctx,
		`INSERT INTO users (username) VALUES ($1) RETURNING id`, "snippet-user").Scan(&userID); err != nil {
		t.Fatalf("insert user: %v", err)
	}
	const insert = `INSERT INTO envelope_cache (user_id, mailbox, uidvalidity, uid, envelope, size)
		VALUES ($1, 'INBOX', 1, 10, '{}'::jsonb, 0)`
	if _, err := st.pool.Exec(ctx, insert, userID); err != nil {
		t.Fatalf("insert envelope without a snippet: %v", err)
	}
	var snippet *string
	if err := st.pool.QueryRow(ctx,
		`SELECT snippet FROM envelope_cache WHERE user_id = $1 AND uid = 10`, userID).Scan(&snippet); err != nil {
		t.Fatalf("read snippet: %v", err)
	}
	if snippet != nil {
		t.Errorf("snippet = %q on a freshly synced row, want NULL", *snippet)
	}
}
