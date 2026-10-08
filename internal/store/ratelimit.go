package store

import (
	"context"
	"fmt"
	"time"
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
