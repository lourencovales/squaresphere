// Package cache is the Postgres cache layer that makes message lists fast: the
// per-mailbox sync bookkeeping in mailbox_index and the per-message list
// metadata in envelope_cache.
//
// Envelope rows are keyed by (user_id, mailbox, uidvalidity, uid) — never by
// IMAP sequence numbers, which are session-scoped and reshuffle on every
// EXPUNGE (RFC 2683, ADR-0002). Queries are unqualified so they resolve
// through the connection's search_path, which lets tests run against a private
// schema. Each repository borrows a pool owned by internal/store and never
// closes it.
package cache

import (
	"context"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// ErrNotFound reports that a cache row does not exist. The Get methods return
// it.
var ErrNotFound = errors.New("cache row not found")

// MailboxState is one mailbox_index row: the per-mailbox sync bookkeeping the
// validation ladder compares against a fresh IMAP STATUS. The field widths
// match IMAP's wire types — UIDVALIDITY, UIDNEXT and EXISTS are 32-bit, while
// HIGHESTMODSEQ (RFC 7162) is 64-bit.
type MailboxState struct {
	UserID        int64
	Mailbox       string
	UIDValidity   uint32
	UIDNext       uint32
	HighestModSeq uint64
	Exists        uint32
	// Syncing is true while a progressive cold sync is still filling older
	// pages. A syncing mailbox has a partial cache: it is neither unsynced nor
	// complete, so a list serves it with a progress signal and the sync is
	// restarted if the worker died.
	Syncing bool
}

// IndexStore is the mailbox_index surface the server's message list and sync
// path read and write through. *IndexRepository is the Postgres implementation;
// a second backend supplies its own.
type IndexStore interface {
	Get(ctx context.Context, userID int64, mailbox string) (MailboxState, error)
	Update(ctx context.Context, s MailboxState) error
	// Invalidate deletes the mailbox's index row, so the next open cold-syncs
	// and learns the mailbox's current UIDVALIDITY and UIDNEXT. A move assigns
	// the destination UIDs only the server knows, so its row is dropped rather
	// than patched. Invalidating a mailbox with no row is not an error.
	Invalidate(ctx context.Context, userID int64, mailbox string) error
	// RecordExpunged subtracts n from the mailbox's cached message count, so the
	// validation ladder's append-only predicate still reconciles the server's
	// smaller EXISTS with the index after the app itself expunged messages. The
	// count never goes below zero, and a mailbox with no row is not an error.
	RecordExpunged(ctx context.Context, userID int64, mailbox string, n uint32) error
}

// IndexRepository reads and writes the mailbox_index table.
type IndexRepository struct {
	pool *pgxpool.Pool
}

// NewIndexRepository returns an IndexRepository backed by pool.
func NewIndexRepository(pool *pgxpool.Pool) *IndexRepository {
	return &IndexRepository{pool: pool}
}

// Get loads the mailbox index for (userID, mailbox). An unsynced mailbox
// returns ErrNotFound.
func (r *IndexRepository) Get(ctx context.Context, userID int64, mailbox string) (MailboxState, error) {
	const query = `
SELECT user_id, mailbox, uidvalidity, uidnext, highestmodseq, exists_count, syncing
FROM mailbox_index WHERE user_id = $1 AND mailbox = $2`
	var s MailboxState
	err := r.pool.QueryRow(ctx, query, userID, mailbox).Scan(
		&s.UserID, &s.Mailbox, &s.UIDValidity, &s.UIDNext, &s.HighestModSeq, &s.Exists, &s.Syncing,
	)
	if errors.Is(err, pgx.ErrNoRows) {
		return MailboxState{}, ErrNotFound
	}
	if err != nil {
		return MailboxState{}, fmt.Errorf("get mailbox index %d/%q: %w", userID, mailbox, err)
	}
	return s, nil
}

// Update writes the mailbox index for s, inserting it when the mailbox has not
// been synced yet and replacing the sync values when it has. Columns owned by
// later sync stages (uid_list, sort_field, valid) are left at their defaults
// or untouched.
func (r *IndexRepository) Update(ctx context.Context, s MailboxState) error {
	const query = `
INSERT INTO mailbox_index (user_id, mailbox, uidvalidity, uidnext, highestmodseq, exists_count, syncing)
VALUES ($1, $2, $3, $4, $5, $6, $7)
ON CONFLICT (user_id, mailbox) DO UPDATE SET
	uidvalidity   = EXCLUDED.uidvalidity,
	uidnext       = EXCLUDED.uidnext,
	highestmodseq = EXCLUDED.highestmodseq,
	exists_count  = EXCLUDED.exists_count,
	syncing       = EXCLUDED.syncing`
	if _, err := r.pool.Exec(ctx, query,
		s.UserID, s.Mailbox, s.UIDValidity, s.UIDNext, s.HighestModSeq, s.Exists, s.Syncing,
	); err != nil {
		return fmt.Errorf("update mailbox index %d/%q: %w", s.UserID, s.Mailbox, err)
	}
	return nil
}

// RecordExpunged subtracts n from the mailbox's cached message count, so the
// count describes the folder the app left behind rather than the one it found.
// The delete and move paths drop the envelope rows themselves and call this so
// the next validation ladder's append-only rung still holds: without it the
// server's smaller EXISTS fails that rung and the whole folder is rebuilt.
//
// GREATEST floors the count at zero, so a batch that overlaps an expunge the
// cache already recorded cannot wrap the column; a mailbox with no index row is
// untouched, which is not an error — the next sync rebuilds it from nothing.
func (r *IndexRepository) RecordExpunged(ctx context.Context, userID int64, mailbox string, n uint32) error {
	if n == 0 {
		return nil
	}
	const query = `
UPDATE mailbox_index SET exists_count = GREATEST(exists_count - $3, 0)
WHERE user_id = $1 AND mailbox = $2`
	if _, err := r.pool.Exec(ctx, query, userID, mailbox, int64(n)); err != nil {
		return fmt.Errorf("record expunge in mailbox index %d/%q: %w", userID, mailbox, err)
	}
	return nil
}

// Invalidate deletes the mailbox index row for (userID, mailbox), so the next
// open cold-syncs the folder and learns its UIDVALIDITY and UIDNEXT from the
// server instead of trusting values the cache can no longer derive. A move
// changes both without telling the cache which UIDs the destination now holds.
// Deleting a row that is not there is not an error: the caller may invalidate a
// mailbox that was never synced.
func (r *IndexRepository) Invalidate(ctx context.Context, userID int64, mailbox string) error {
	const query = `DELETE FROM mailbox_index WHERE user_id = $1 AND mailbox = $2`
	if _, err := r.pool.Exec(ctx, query, userID, mailbox); err != nil {
		return fmt.Errorf("invalidate mailbox index %d/%q: %w", userID, mailbox, err)
	}
	return nil
}

// Compile-time proof the Postgres repository satisfies the seam.
var _ IndexStore = (*IndexRepository)(nil)
