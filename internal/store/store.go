// Package store is the Postgres persistence layer for webmail: the pgxpool
// connection wrapper and the migration runner that applies the embedded schema.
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

// Open creates a pool for dsn and verifies connectivity before returning.
func Open(ctx context.Context, dsn string) (*Store, error) {
	pool, err := pgxpool.New(ctx, dsn)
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

// Close releases the underlying pool.
func (s *Store) Close() {
	s.pool.Close()
}
