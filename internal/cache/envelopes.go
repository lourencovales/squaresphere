package cache

import (
	"context"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
)

// Envelope is one envelope_cache row: the list metadata for a message
// (decoded headers, flags, size, internal date) so a message list renders
// without contacting IMAP.
//
// A row is identified by (userID, mailbox, uidValidity, uid). The UID is
// stable only within one UIDVALIDITY, and IMAP sequence numbers are never part
// of the key (ADR-0002).
type Envelope struct {
	UserID       int64
	Mailbox      string
	UIDValidity  uint32
	UID          uint32
	Flags        int32
	Envelope     []byte // JSONB document holding the decoded headers and list metadata
	ModSeq       uint64
	Size         int64
	InternalDate time.Time // zero stores SQL NULL
}

// EnvelopeRepository reads and writes the envelope_cache table.
type EnvelopeRepository struct {
	pool *pgxpool.Pool
}

// NewEnvelopeRepository returns an EnvelopeRepository backed by pool.
func NewEnvelopeRepository(pool *pgxpool.Pool) *EnvelopeRepository {
	return &EnvelopeRepository{pool: pool}
}

// Upsert stores e, inserting a first-seen message and replacing the cached
// metadata of one already present under the same
// (user_id, mailbox, uidvalidity, uid) key. A zero InternalDate is stored as
// SQL NULL; a non-zero Envelope must be valid JSON for the jsonb column.
func (r *EnvelopeRepository) Upsert(ctx context.Context, e Envelope) error {
	const query = `
INSERT INTO envelope_cache (user_id, mailbox, uidvalidity, uid, flags, envelope, modseq, size, internaldate)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9)
ON CONFLICT (user_id, mailbox, uidvalidity, uid) DO UPDATE SET
	flags        = EXCLUDED.flags,
	envelope     = EXCLUDED.envelope,
	modseq       = EXCLUDED.modseq,
	size         = EXCLUDED.size,
	internaldate = EXCLUDED.internaldate`
	if _, err := r.pool.Exec(ctx, query,
		e.UserID, e.Mailbox, e.UIDValidity, e.UID, e.Flags, e.Envelope,
		e.ModSeq, e.Size, nullableTime(e.InternalDate),
	); err != nil {
		return fmt.Errorf("upsert envelope %d/%q/%d/%d: %w", e.UserID, e.Mailbox, e.UIDValidity, e.UID, err)
	}
	return nil
}

// List returns up to limit envelopes for (userID, mailbox, uidValidity) in the
// order message lists page through them: newest internal date first, with the
// UID breaking ties so the order is total and stable across pages. offset
// skips that many leading rows. limit must be at least 1.
func (r *EnvelopeRepository) List(ctx context.Context, userID int64, mailbox string, uidValidity uint32, limit, offset int) ([]Envelope, error) {
	if limit < 1 {
		return nil, fmt.Errorf("list envelopes %d/%q: limit must be at least 1, got %d", userID, mailbox, limit)
	}
	if offset < 0 {
		return nil, fmt.Errorf("list envelopes %d/%q: offset must not be negative, got %d", userID, mailbox, offset)
	}
	const query = `
SELECT user_id, mailbox, uidvalidity, uid, flags, envelope, modseq, size, internaldate
FROM envelope_cache
WHERE user_id = $1 AND mailbox = $2 AND uidvalidity = $3
ORDER BY internaldate DESC, uid DESC
LIMIT $4 OFFSET $5`
	rows, err := r.pool.Query(ctx, query, userID, mailbox, uidValidity, limit, offset)
	if err != nil {
		return nil, fmt.Errorf("list envelopes %d/%q/%d: %w", userID, mailbox, uidValidity, err)
	}
	defer rows.Close()

	var out []Envelope
	for rows.Next() {
		var e Envelope
		if err := rows.Scan(
			&e.UserID, &e.Mailbox, &e.UIDValidity, &e.UID, &e.Flags, &e.Envelope,
			&e.ModSeq, &e.Size, &e.InternalDate,
		); err != nil {
			return nil, fmt.Errorf("scan envelope %d/%q/%d: %w", userID, mailbox, uidValidity, err)
		}
		out = append(out, e)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("list envelopes %d/%q/%d: %w", userID, mailbox, uidValidity, err)
	}
	return out, nil
}

// Delete removes the envelope keyed by (userID, mailbox, uidValidity, uid). It
// is idempotent: a row that is already gone is not an error, so an expunge and
// a wipe may race safely.
func (r *EnvelopeRepository) Delete(ctx context.Context, userID int64, mailbox string, uidValidity, uid uint32) error {
	const query = `DELETE FROM envelope_cache WHERE user_id = $1 AND mailbox = $2 AND uidvalidity = $3 AND uid = $4`
	if _, err := r.pool.Exec(ctx, query, userID, mailbox, uidValidity, uid); err != nil {
		return fmt.Errorf("delete envelope %d/%q/%d/%d: %w", userID, mailbox, uidValidity, uid, err)
	}
	return nil
}

// DeleteMailbox removes every cached envelope for (userID, mailbox) and
// returns the number deleted. It ignores UIDVALIDITY on purpose: a UIDVALIDITY
// change invalidates the whole mailbox, so rows cached under the old value —
// and any written under a new one before the wipe ran — must all go.
func (r *EnvelopeRepository) DeleteMailbox(ctx context.Context, userID int64, mailbox string) (int64, error) {
	const query = `DELETE FROM envelope_cache WHERE user_id = $1 AND mailbox = $2`
	tag, err := r.pool.Exec(ctx, query, userID, mailbox)
	if err != nil {
		return 0, fmt.Errorf("delete mailbox envelopes %d/%q: %w", userID, mailbox, err)
	}
	return tag.RowsAffected(), nil
}

// nullableTime returns t as a SQL NULL when it is the zero time, so a message
// with no reported INTERNALDATE stores NULL rather than year 1.
func nullableTime(t time.Time) any {
	if t.IsZero() {
		return nil
	}
	return t
}
