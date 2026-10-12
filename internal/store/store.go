// Package store is the Postgres persistence layer for webmail: the pgxpool
// connection wrapper and the migration runner. The runner applies either
// embedded migration set — Store.Migrate the Postgres one over pgx, and
// MigrateSQLite the SQLite one over database/sql — from shared ordering and
// schema_migrations logic.
//
// Table names are unqualified and resolve through the connection's search_path,
// which lets tests run against a private schema without touching shared data.
package store

import (
	"context"
	"fmt"

	"github.com/jackc/pgx/v5/pgxpool"
)

// Store wraps a pgx connection pool. It is safe for concurrent use.
type Store struct {
	pool *pgxpool.Pool
}

// Config holds the Postgres connection settings
// from config.Postgres.
// A zero MaxConns or MinConns leaves pgx's default for that setting.
type Config struct {
	DSN      string
	MaxConns int32
	MinConns int32
}

// Open creates a pool for dsn and verifies connectivity before returning.
// It is OpenWithConfig with the connection limits left at their defaults.
func Open(ctx context.Context, dsn string) (*Store, error) {
	return OpenWithConfig(ctx, Config{DSN: dsn})
}

// OpenWithConfig creates a pool from cfg, applies the connection limits, and
// verifies connectivity before returning.
func OpenWithConfig(ctx context.Context, cfg Config) (*Store, error) {
	poolCfg, err := pgxpool.ParseConfig(cfg.DSN)
	if err != nil {
		return nil, fmt.Errorf("parse postgres dsn: %w", err)
	}
	if cfg.MaxConns > 0 {
		poolCfg.MaxConns = cfg.MaxConns
	}
	if cfg.MinConns > 0 {
		poolCfg.MinConns = cfg.MinConns
	}
	pool, err := pgxpool.NewWithConfig(ctx, poolCfg)
	if err != nil {
		return nil, fmt.Errorf("open postgres pool: %w", err)
	}
	if err := pool.Ping(ctx); err != nil {
		pool.Close()
		return nil, fmt.Errorf("ping postgres: %w", err)
	}
	return New(pool), nil
}

// New wraps an existing pool. The caller retains ownership of pool and is
// responsible for closing it; Store methods only borrow it. Tests use this to
// supply a pool with a private search_path.
func New(pool *pgxpool.Pool) *Store {
	return &Store{pool: pool}
}

// Pool returns the underlying connection pool so other persistence packages
// (internal/session, internal/cache) can run their own queries. The caller
// borrows the pool and must not close it.
func (s *Store) Pool() *pgxpool.Pool {
	return s.pool
}

// Close releases the underlying pool.
func (s *Store) Close() {
	s.pool.Close()
}
