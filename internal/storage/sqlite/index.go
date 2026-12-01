// This file holds the mailbox_index write the delete and move paths need beyond
// the repository's read/update/invalidate block in cache.go: the count
// adjustment that keeps the validation ladder patching after a local expunge.
package sqlite

import (
	"context"
	"fmt"
)

// RecordExpunged subtracts n from the mailbox's cached message count, so the
// count describes the folder the app left behind rather than the one it found.
// The delete and move paths drop the envelope rows themselves and call this so
// the next validation ladder's append-only rung still holds: without it the
// server's smaller EXISTS fails that rung and the whole folder is rebuilt.
//
// MAX here is SQLite's two-argument max, the floor the Postgres half spells
// GREATEST, so a batch that overlaps an expunge the cache already recorded
// cannot wrap the column. A mailbox with no index row is untouched, which is not
// an error — the next sync rebuilds it from nothing.
func (r *IndexRepository) RecordExpunged(ctx context.Context, userID int64, mailbox string, n uint32) error {
	if n == 0 {
		return nil
	}
	const query = `
UPDATE mailbox_index SET exists_count = MAX(exists_count - ?, 0)
WHERE user_id = ? AND mailbox = ?`
	if _, err := r.db.ExecContext(ctx, query, int64(n), userID, mailbox); err != nil {
		return fmt.Errorf("record expunge in mailbox index %d/%q: %w", userID, mailbox, err)
	}
	return nil
}
