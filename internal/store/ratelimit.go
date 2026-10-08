package store

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
)

// IncrementFailure atomically increments the fixed-window failure counter for
// key in the window beginning at windowStart, creating the row on first sight,
// and returns the new count. The (key, window_start) primary key and the single
// upsert make concurrent failures accumulate without a lost update. Backoff and
// thresholds are ticket 38; this only advances the counter.
func (s *Store) IncrementFailure(ctx context.Context, key string, windowStart time.Time) (int, error) {
	const query = `
INSERT INTO rate_limit (key, window_start, count) VALUES ($1, $2, 1)
ON CONFLICT (key, window_start) DO UPDATE SET count = rate_limit.count + 1
RETURNING count`
	var count int
	if err := s.pool.QueryRow(ctx, query, key, windowStart).Scan(&count); err != nil {
		return 0, fmt.Errorf("increment failure counter %q: %w", key, err)
	}
	return count, nil
}

// FailureCount returns the failures recorded for key in the window beginning at
// windowStart, or zero when that window has no row. It lets the login handler
// enforce a lockout threshold without changing the counter.
func (s *Store) FailureCount(ctx context.Context, key string, windowStart time.Time) (int, error) {
	const query = `SELECT count FROM rate_limit WHERE key = $1 AND window_start = $2`
	var count int
	err := s.pool.QueryRow(ctx, query, key, windowStart).Scan(&count)
	if errors.Is(err, pgx.ErrNoRows) {
		return 0, nil
	}
	if err != nil {
		return 0, fmt.Errorf("read failure counter %q: %w", key, err)
	}
	return count, nil
}

// ClearFailures removes every failure window recorded for key, so a successful
// login starts the client from a clean slate.
func (s *Store) ClearFailures(ctx context.Context, key string) error {
	if _, err := s.pool.Exec(ctx, `DELETE FROM rate_limit WHERE key = $1`, key); err != nil {
		return fmt.Errorf("clear failure counter %q: %w", key, err)
	}
	return nil
}
