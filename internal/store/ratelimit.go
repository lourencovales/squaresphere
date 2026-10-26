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

// ReleaseFailure undoes one reserved failure slot for key in the window
// beginning at windowStart. A reservation is released when the attempt never
// reached the mail server (an unreachable server), so an outage neither counts
// toward a lockout nor locks a client out. The whole release is a single atomic
// statement: the guarded decrement lets concurrent releases each subtract
// exactly one — a delete-then-decrement pair could read the same count twice and
// lose a release — never takes the counter below zero, and is a no-op when the
// window has no row. Releasing the last reservation leaves the row at zero,
// which FailureCount still reports as zero.
func (s *Store) ReleaseFailure(ctx context.Context, key string, windowStart time.Time) error {
	const query = `UPDATE rate_limit SET count = count - 1 WHERE key = $1 AND window_start = $2 AND count > 0`
	if _, err := s.pool.Exec(ctx, query, key, windowStart); err != nil {
		return fmt.Errorf("release failure counter %q: %w", key, err)
	}
	return nil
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

// DefaultStaleFailureBatch bounds one PurgeStaleFailures call when the caller
// passes a non-positive limit.
const DefaultStaleFailureBatch = 1000

// PurgeStaleFailures deletes up to limit rate_limit rows whose window began
// before cutoff and returns the number deleted. The LIMIT keeps each call's
// lock footprint and write volume bounded, so a sweep is never one
// table-wide, lock-heavy operation: the caller repeats until the returned
// count is below limit. Only windows that began before cutoff are eligible, so
// passing a cutoff newer than the current window never removes a counter that
// is still enforcing a lockout.
func (s *Store) PurgeStaleFailures(ctx context.Context, cutoff time.Time, limit int) (int64, error) {
	if limit <= 0 {
		limit = DefaultStaleFailureBatch
	}
	// The subquery walks the window_start index with the LIMIT, so each call
	// touches at most limit rows and the ctid delete never scans the table.
	const query = `
DELETE FROM rate_limit
WHERE ctid IN (
	SELECT ctid FROM rate_limit
	WHERE window_start < $1
	ORDER BY window_start
	LIMIT $2
)`
	tag, err := s.pool.Exec(ctx, query, cutoff, limit)
	if err != nil {
		return 0, fmt.Errorf("purge stale failure counters before %s: %w", cutoff.UTC().Format(time.RFC3339), err)
	}
	return tag.RowsAffected(), nil
}
