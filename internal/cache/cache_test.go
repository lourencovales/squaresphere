package cache

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"reflect"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"git.assilvestrar.club/lourenco/squaresphere/internal/store"
)

// testPool returns a pool whose connections resolve unqualified names to a
// private schema on the dev database, freshly migrated. Tests skip when the
// dev DSN is absent so the suite stays green without Postgres.
func testPool(t testing.TB) *pgxpool.Pool {
	t.Helper()
	dsn := devEnv("SQUARESPHERE_POSTGRES_DSN")
	if dsn == "" {
		t.Skip("SQUARESPHERE_POSTGRES_DSN is not set; skipping Postgres-backed cache tests")
	}
	ctx := t.Context()
	schema := fmt.Sprintf("cache_test_%d", time.Now().UnixNano())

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

	cfg, err := pgxpool.ParseConfig(dsn)
	if err != nil {
		t.Fatalf("parse dsn: %v", err)
	}
	cfg.ConnConfig.RuntimeParams["search_path"] = schema
	pool, err := pgxpool.NewWithConfig(ctx, cfg)
	if err != nil {
		t.Fatalf("connect test pool: %v", err)
	}
	t.Cleanup(pool.Close)

	if err := store.New(pool).Migrate(ctx); err != nil {
		t.Fatalf("migrate: %v", err)
	}
	return pool
}

// createUser inserts a user and returns its id.
func createUser(t testing.TB, pool *pgxpool.Pool, username string) int64 {
	t.Helper()
	var id int64
	if err := pool.QueryRow(t.Context(),
		`INSERT INTO users (username) VALUES ($1) RETURNING id`, username).Scan(&id); err != nil {
		t.Fatalf("insert user %q: %v", username, err)
	}
	return id
}

// assertSameJSON compares two JSONB documents for equal structure, since
// Postgres normalizes jsonb (key order and whitespace are not preserved).
func assertSameJSON(t *testing.T, got, want []byte) {
	t.Helper()
	var g, w any
	if err := json.Unmarshal(got, &g); err != nil {
		t.Fatalf("unmarshal stored envelope %q: %v", got, err)
	}
	if err := json.Unmarshal(want, &w); err != nil {
		t.Fatalf("unmarshal want envelope %q: %v", want, err)
	}
	if !reflect.DeepEqual(g, w) {
		t.Errorf("envelope = %s, want %s", got, want)
	}
}

// devEnv reads a dev-environment variable under its SQUARESPHERE_ name and
// falls back to the WEBMAIL_ spelling the outside-the-repo dev environment
// still carries (ADR-0034). The fallback ends at v2.1, when the dev
// environment itself is renamed; until then tests pass on either prefix.
func devEnv(name string) string {
	if v, ok := os.LookupEnv(name); ok {
		return v
	}
	const cur = "SQUARESPHERE_"
	if len(name) > len(cur) && name[:len(cur)] == cur {
		return os.Getenv("WEBMAIL_" + name[len(cur):])
	}
	return ""
}
