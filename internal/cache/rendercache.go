package cache

import (
	"context"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// RenderEntry is one persisted render: the sanitized message body and whether
// remote images were blocked for it. It mirrors sanitize.RenderEntry on the
// in-memory first-level cache.
type RenderEntry struct {
	Body    string
	Blocked bool
}

// RenderKey identifies one persisted render. The message identity is
// (UserID, Mailbox, UID); UID must be the stable IMAP UID, never a sequence
// number (ADR-0002). SanitizeVersion is the policy generation that produced the
// body, so a bump makes every older row a miss; ImagesAllowed separates the
// blocked body from one rendered with remote images loaded.
//
// UIDVALIDITY is deliberately not a field: the repository resolves the
// mailbox's current UIDVALIDITY from the mailbox index and folds it into the
// stored key, so a UIDVALIDITY change makes every older row unreachable
// without the caller having to track it.
type RenderKey struct {
	UserID          int64
	Mailbox         string
	UID             uint32
	SanitizeVersion int
	ImagesAllowed   bool
}

// RenderRepository reads and writes the message_render table, the persisted
// second-level render cache.
type RenderRepository struct {
	pool *pgxpool.Pool
}

// NewRenderRepository returns a RenderRepository backed by pool.
func NewRenderRepository(pool *pgxpool.Pool) *RenderRepository {
	return &RenderRepository{pool: pool}
}

// Get loads the cached render for key under the mailbox's current UIDVALIDITY.
// It reports ok=false when there is no row, or when the mailbox has no index
// row yet (so its UIDVALIDITY is unknown and no persisted render can be
// trusted). A row written under an older SanitizeVersion or a different
// images_allowed never matches.
func (r *RenderRepository) Get(ctx context.Context, key RenderKey) (RenderEntry, bool, error) {
	const query = `
SELECT r.body, r.blocked
FROM message_render r
WHERE r.user_id = $1
  AND r.mailbox = $2
  AND r.uid = $3
  AND r.sanitize_version = $4
  AND r.images_allowed = $5
  AND r.uidvalidity = (
      SELECT m.uidvalidity FROM mailbox_index m
      WHERE m.user_id = $1 AND m.mailbox = $2
  )`
	var e RenderEntry
	err := r.pool.QueryRow(ctx, query, key.UserID, key.Mailbox, key.UID, key.SanitizeVersion, key.ImagesAllowed).
		Scan(&e.Body, &e.Blocked)
	if errors.Is(err, pgx.ErrNoRows) {
		return RenderEntry{}, false, nil
	}
	if err != nil {
		return RenderEntry{}, false, fmt.Errorf("get render %d/%q/%d: %w", key.UserID, key.Mailbox, key.UID, err)
	}
	return e, true, nil
}

// Put stores e for key under the mailbox's current UIDVALIDITY, replacing any
// render already cached under the same key. It is a no-op when the mailbox has
// no index row: without a current UIDVALIDITY there is no key to write, and a
// guessed one could later serve a body for a reassigned UID.
func (r *RenderRepository) Put(ctx context.Context, key RenderKey, e RenderEntry) error {
	const query = `
INSERT INTO message_render (user_id, mailbox, uidvalidity, uid, sanitize_version, images_allowed, body, blocked)
SELECT $1, $2, m.uidvalidity, $3, $4, $5, $6, $7
FROM mailbox_index m
WHERE m.user_id = $1 AND m.mailbox = $2
ON CONFLICT (user_id, mailbox, uidvalidity, uid, sanitize_version, images_allowed) DO UPDATE SET
	body       = EXCLUDED.body,
	blocked    = EXCLUDED.blocked,
	updated_at = now()`
	if _, err := r.pool.Exec(ctx, query,
		key.UserID, key.Mailbox, key.UID, key.SanitizeVersion, key.ImagesAllowed, e.Body, e.Blocked,
	); err != nil {
		return fmt.Errorf("put render %d/%q/%d: %w", key.UserID, key.Mailbox, key.UID, err)
	}
	return nil
}
