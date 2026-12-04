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
	// Snippet is the row's plain-text preview, the first line of the body the
	// message-open path decoded. It is empty until a message has been opened:
	// the envelope cache never fetches a body of its own, so an unopened row is
	// subject-only.
	Snippet string
}

// ListFilter narrows a cached message list without leaving the envelope
// cache. Text matches the decoded Subject or any From display name or
// mailbox@host, case-insensitively — the quick filter's one field. HasFlags
// requires every bit in the mask; NotFlags requires every bit clear.
//
// Attachments is its own criterion rather than a flag bit: has_attachment is a
// verdict this app derives from BODYSTRUCTURE, not an IMAP flag, so it lives in
// the envelope document (read back as envelope->>'has_attachment') and the
// flags column stays a faithful decode of the server's flag set. Folded into
// HasFlags the chip could never match, because nothing writes that bit.
type ListFilter struct {
	Text        string
	HasFlags    int32
	NotFlags    int32
	Attachments bool
}

// EnvelopePage is one page of a filtered list together with the number of rows
// the same predicates select. The two arrive from one statement, because a
// filtered list otherwise scans the table twice — once for the page and once
// for its count — and on a large mailbox that second scan is the whole cost of
// rendering the header.
//
// Matching is the number of matches, not len(Envelopes): a page past the end
// has no rows but still reports the true total, and a page with no matches at
// all reports 0 rather than an absent value.
type EnvelopePage struct {
	Envelopes []Envelope
	Matching  int
}

// EnvelopeStore is the envelope_cache surface the server's message list,
// search, and sync path read and write through. *EnvelopeRepository is the
// Postgres implementation; a second backend supplies its own.
type EnvelopeStore interface {
	Upsert(ctx context.Context, e Envelope) error
	UpsertBatch(ctx context.Context, records []Envelope) error
	List(ctx context.Context, userID int64, mailbox string, uidValidity uint32, limit, offset int) ([]Envelope, error)
	ListFiltered(ctx context.Context, userID int64, mailbox string, uidValidity uint32, f ListFilter, limit, offset int) ([]Envelope, error)
	// ListFilteredPage returns one page of matching envelopes and the total
	// number of matches in a single pass, so a filtered list costs one scan
	// rather than a page scan plus a count scan.
	ListFilteredPage(ctx context.Context, userID int64, mailbox string, uidValidity uint32, f ListFilter, limit, offset int) (EnvelopePage, error)
	Count(ctx context.Context, userID int64, mailbox string, uidValidity uint32) (int, error)
	CountFiltered(ctx context.Context, userID int64, mailbox string, uidValidity uint32, f ListFilter) (int, error)
	Search(ctx context.Context, userID int64, mailbox string, uidValidity uint32, f SearchFilter, limit, offset int) ([]Envelope, error)
	// SearchAll is Search across every mailbox cached for userID. Each row
	// carries its own Mailbox; the same criteria and total order apply.
	SearchAll(ctx context.Context, userID int64, f SearchFilter, limit, offset int) ([]Envelope, error)
	SetFlag(ctx context.Context, userID int64, mailbox string, uidValidity, uid uint32, flag int32, on bool) error
	// SetSnippet backfills the row's preview line from a body the caller has
	// already decoded, and reports how many rows it changed: a write whose value
	// the row already holds changes none, which is what keeps a repeat open from
	// taking the write lock. A UID with no row is not an error, for the same
	// reason SetFlag tolerates one.
	SetSnippet(ctx context.Context, userID int64, mailbox string, uidValidity, uid uint32, snippet string) (int64, error)
	// SetFlags applies the same change to a whole UID set in one write and
	// reports how many cached rows it matched, so a batch action's status line
	// counts the messages the cache actually holds rather than the UIDs asked
	// for — a UID expunged elsewhere since the list rendered has no row.
	SetFlags(ctx context.Context, userID int64, mailbox string, uidValidity uint32, uids []uint32, flag int32, on bool) (int64, error)
	Delete(ctx context.Context, userID int64, mailbox string, uidValidity, uid uint32) error
	DeleteMailbox(ctx context.Context, userID int64, mailbox string) (int64, error)
}

// EnvelopeRepository reads and writes the envelope_cache table.
type EnvelopeRepository struct {
	pool *pgxpool.Pool
}

// NewEnvelopeRepository returns an EnvelopeRepository backed by pool.
func NewEnvelopeRepository(pool *pgxpool.Pool) *EnvelopeRepository {
	return &EnvelopeRepository{pool: pool}
}

// envelopeColumns is the projection every read shares, in scan order.
const envelopeColumns = `user_id, mailbox, uidvalidity, uid, flags, envelope, modseq, size, internaldate, snippet`

// envelopeOrder is the total order every paging read returns: newest internal
// date first, with the UID breaking ties so the order is stable across pages.
// Rows with no INTERNALDATE (SQL NULL) sort after every dated row. It is the
// order ticket 09's index is built against, so it is written once.
const envelopeOrder = `ORDER BY internaldate DESC NULLS LAST, uid DESC`

// limitOffset is the page-bounds clause closing a paging read: its two
// placeholders are numbered after the n bind arguments already collected.
func limitOffset(n int) string {
	return fmt.Sprintf("LIMIT $%d OFFSET $%d", n+1, n+2)
}

// upsertEnvelope is the single-row upsert shared by Upsert and UpsertBatch.
//
// A plain resync — a message whose metadata was fetched again unchanged — keeps
// the snippet already on the row instead of blanking it: the envelope carries no
// body, so a write is not evidence the preview is stale.
const upsertEnvelope = `
INSERT INTO envelope_cache (user_id, mailbox, uidvalidity, uid, flags, envelope, modseq, size, internaldate)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9)
ON CONFLICT (user_id, mailbox, uidvalidity, uid) DO UPDATE SET
	flags        = EXCLUDED.flags,
	envelope     = EXCLUDED.envelope,
	modseq       = EXCLUDED.modseq,
	size         = EXCLUDED.size,
	internaldate = EXCLUDED.internaldate`

// upsertEnvelopeArgs lists the upsert's bind arguments in placeholder order.
func upsertEnvelopeArgs(e Envelope) []any {
	return []any{
		e.UserID, e.Mailbox, e.UIDValidity, e.UID, e.Flags, e.Envelope,
		e.ModSeq, e.Size, nullableTime(e.InternalDate),
	}
}

// Upsert stores e, inserting a first-seen message and replacing the cached
// metadata of one already present under the same
// (user_id, mailbox, uidvalidity, uid) key. A zero InternalDate is stored as
// SQL NULL; a non-zero Envelope must be valid JSON for the jsonb column.
func (r *EnvelopeRepository) Upsert(ctx context.Context, e Envelope) error {
	if _, err := r.pool.Exec(ctx, upsertEnvelope, upsertEnvelopeArgs(e)...); err != nil {
		return fmt.Errorf("upsert envelope %d/%q/%d/%d: %w", e.UserID, e.Mailbox, e.UIDValidity, e.UID, err)
	}
	return nil
}

// UpsertBatch stores every envelope in records in one transaction, issuing the
// same per-row INSERT ... ON CONFLICT as Upsert. A cold sync writes one page per
// call, so this replaces one autocommit transaction and WAL flush per message
// with one commit per page. An empty batch is a no-op.
func (r *EnvelopeRepository) UpsertBatch(ctx context.Context, records []Envelope) error {
	if len(records) == 0 {
		return nil
	}
	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return fmt.Errorf("begin upsert batch: %w", err)
	}
	defer tx.Rollback(ctx) //nolint:errcheck // best-effort; Commit below is authoritative
	for _, e := range records {
		if _, err := tx.Exec(ctx, upsertEnvelope, upsertEnvelopeArgs(e)...); err != nil {
			return fmt.Errorf("upsert envelope %d/%q/%d/%d: %w", e.UserID, e.Mailbox, e.UIDValidity, e.UID, err)
		}
	}
	if err := tx.Commit(ctx); err != nil {
		return fmt.Errorf("commit upsert batch: %w", err)
	}
	return nil
}

// rowScanner is the scan surface *pgx.Rows satisfies, so every read path shares
// one projection and one scan order.
type rowScanner interface{ Scan(dest ...any) error }

// scanEnvelope reads one projected row. internaldate is nullable and pgx cannot
// scan SQL NULL into a plain time.Time, so it is read through a pointer and left
// zero when the row has no INTERNALDATE; snippet is nullable for the same reason.
//
// extra holds projection columns appended after the envelope's own, such as the
// windowed match count a paged filtered read carries alongside each row.
func scanEnvelope(row rowScanner, extra ...any) (Envelope, error) {
	var (
		e            Envelope
		internalDate *time.Time
		snippet      *string
	)
	dest := []any{
		&e.UserID, &e.Mailbox, &e.UIDValidity, &e.UID, &e.Flags, &e.Envelope,
		&e.ModSeq, &e.Size, &internalDate, &snippet,
	}
	dest = append(dest, extra...)
	if err := row.Scan(dest...); err != nil {
		return Envelope{}, err
	}
	if internalDate != nil {
		e.InternalDate = *internalDate
	}
	if snippet != nil {
		e.Snippet = *snippet
	}
	return e, nil
}

// List returns up to limit envelopes for (userID, mailbox, uidValidity) in the
// order message lists page through them: newest internal date first, with the
// UID breaking ties so the order is total and stable across pages. Rows with no
// INTERNALDATE (SQL NULL) sort after every dated row, since "newest first" says
// nothing useful about them. offset skips that many leading rows. limit must be
// at least 1.
func (r *EnvelopeRepository) List(ctx context.Context, userID int64, mailbox string, uidValidity uint32, limit, offset int) ([]Envelope, error) {
	if limit < 1 {
		return nil, fmt.Errorf("list envelopes %d/%q: limit must be at least 1, got %d", userID, mailbox, limit)
	}
	if offset < 0 {
		return nil, fmt.Errorf("list envelopes %d/%q: offset must not be negative, got %d", userID, mailbox, offset)
	}
	query := `SELECT ` + envelopeColumns + `
FROM envelope_cache
WHERE user_id = $1 AND mailbox = $2 AND uidvalidity = $3
` + envelopeOrder + `
LIMIT $4 OFFSET $5`
	rows, err := r.pool.Query(ctx, query, userID, mailbox, uidValidity, limit, offset)
	if err != nil {
		return nil, fmt.Errorf("list envelopes %d/%q/%d: %w", userID, mailbox, uidValidity, err)
	}
	defer rows.Close()

	var out []Envelope
	for rows.Next() {
		e, err := scanEnvelope(rows)
		if err != nil {
			return nil, fmt.Errorf("scan envelope %d/%q/%d: %w", userID, mailbox, uidValidity, err)
		}
		out = append(out, e)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("list envelopes %d/%q/%d: %w", userID, mailbox, uidValidity, err)
	}
	return out, nil
}

// Count returns the number of envelope rows cached for (userID, mailbox,
// uidValidity). A progressive cold sync reads it to report how many of the
// server's messages are cached so far (the N of "Syncing… N of M").
func (r *EnvelopeRepository) Count(ctx context.Context, userID int64, mailbox string, uidValidity uint32) (int, error) {
	const query = `SELECT count(*) FROM envelope_cache WHERE user_id = $1 AND mailbox = $2 AND uidvalidity = $3`
	var n int
	if err := r.pool.QueryRow(ctx, query, userID, mailbox, uidValidity).Scan(&n); err != nil {
		return 0, fmt.Errorf("count envelopes %d/%q/%d: %w", userID, mailbox, uidValidity, err)
	}
	return n, nil
}

// ListFiltered returns one page of cached envelopes matching f, newest first,
// with the same total order as List. Text matches the Subject or any From
// display name/mailbox@host, case-insensitively; the two are ORed so the quick
// filter is one field rather than two criteria.
func (r *EnvelopeRepository) ListFiltered(ctx context.Context, userID int64, mailbox string, uidValidity uint32, f ListFilter, limit, offset int) ([]Envelope, error) {
	if limit < 1 {
		return nil, fmt.Errorf("list filtered envelopes %d/%q: limit must be at least 1, got %d", userID, mailbox, limit)
	}
	if offset < 0 {
		return nil, fmt.Errorf("list filtered envelopes %d/%q: offset must not be negative, got %d", userID, mailbox, offset)
	}
	conds, args := listFilterConds(userID, mailbox, uidValidity, f)
	query := `SELECT ` + envelopeColumns + `
FROM envelope_cache
WHERE ` + conds + `
` + envelopeOrder + `
` + limitOffset(len(args))
	args = append(args, limit, offset)
	rows, err := r.pool.Query(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("list filtered envelopes %d/%q/%d: %w", userID, mailbox, uidValidity, err)
	}
	defer rows.Close()

	var out []Envelope
	for rows.Next() {
		e, err := scanEnvelope(rows)
		if err != nil {
			return nil, fmt.Errorf("scan filtered envelope %d/%q/%d: %w", userID, mailbox, uidValidity, err)
		}
		out = append(out, e)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("list filtered envelopes %d/%q/%d: %w", userID, mailbox, uidValidity, err)
	}
	return out, nil
}

// ListFilteredPage returns one page of cached envelopes matching f, newest
// first, together with the number of rows f selects. Both come from one
// statement: count(*) OVER () is evaluated over the predicate's whole result
// set, before LIMIT and OFFSET narrow the rows, so the total is the match count
// and not the page size. A page past the end returns no rows, and the true
// total is read with a count query instead — an empty page carries no window
// value at all, and a header reporting NULL or 0 there would be a lie.
func (r *EnvelopeRepository) ListFilteredPage(ctx context.Context, userID int64, mailbox string, uidValidity uint32, f ListFilter, limit, offset int) (EnvelopePage, error) {
	if limit < 1 {
		return EnvelopePage{}, fmt.Errorf("list filtered page %d/%q: limit must be at least 1, got %d", userID, mailbox, limit)
	}
	if offset < 0 {
		return EnvelopePage{}, fmt.Errorf("list filtered page %d/%q: offset must not be negative, got %d", userID, mailbox, offset)
	}
	conds, args := listFilterConds(userID, mailbox, uidValidity, f)
	query := `SELECT ` + envelopeColumns + `, count(*) OVER () AS matching
FROM envelope_cache
WHERE ` + conds + `
` + envelopeOrder + `
` + limitOffset(len(args))
	args = append(args, limit, offset)
	rows, err := r.pool.Query(ctx, query, args...)
	if err != nil {
		return EnvelopePage{}, fmt.Errorf("list filtered page %d/%q/%d: %w", userID, mailbox, uidValidity, err)
	}
	defer rows.Close()

	var (
		out      []Envelope
		matching int64
	)
	for rows.Next() {
		e, err := scanEnvelope(rows, &matching)
		if err != nil {
			return EnvelopePage{}, fmt.Errorf("scan filtered page envelope %d/%q/%d: %w", userID, mailbox, uidValidity, err)
		}
		out = append(out, e)
	}
	if err := rows.Err(); err != nil {
		return EnvelopePage{}, fmt.Errorf("list filtered page %d/%q/%d: %w", userID, mailbox, uidValidity, err)
	}
	if len(out) == 0 {
		matching, err = r.countFiltered(ctx, userID, mailbox, uidValidity, f)
		if err != nil {
			return EnvelopePage{}, err
		}
	}
	return EnvelopePage{Envelopes: out, Matching: int(matching)}, nil
}

// countFiltered is the shared body of CountFiltered and the empty-page
// fallback in ListFilteredPage.
func (r *EnvelopeRepository) countFiltered(ctx context.Context, userID int64, mailbox string, uidValidity uint32, f ListFilter) (int64, error) {
	conds, args := listFilterConds(userID, mailbox, uidValidity, f)
	query := `
SELECT count(*)
FROM envelope_cache
WHERE ` + conds
	var n int64
	if err := r.pool.QueryRow(ctx, query, args...).Scan(&n); err != nil {
		return 0, fmt.Errorf("count filtered envelopes %d/%q/%d: %w", userID, mailbox, uidValidity, err)
	}
	return n, nil
}

// CountFiltered counts the cached envelopes matching f, using the same
// predicates as ListFiltered so a page and its match count cannot disagree.
func (r *EnvelopeRepository) CountFiltered(ctx context.Context, userID int64, mailbox string, uidValidity uint32, f ListFilter) (int, error) {
	n, err := r.countFiltered(ctx, userID, mailbox, uidValidity, f)
	return int(n), err
}

// listFilterConds returns the WHERE body a filtered list and its match count
// share, and its bind arguments in placeholder order, so the page and the count
// cannot disagree. A zero field is guarded in SQL rather than omitted, so both
// callers send one statement.
func listFilterConds(userID int64, mailbox string, uidValidity uint32, f ListFilter) (string, []any) {
	return `user_id = $1 AND mailbox = $2 AND uidvalidity = $3
  AND ($4 = '' OR strpos(lower(envelope->>'subject'), lower($4)) > 0 OR EXISTS (
        SELECT 1 FROM jsonb_array_elements(CASE WHEN jsonb_typeof(envelope->'from') = 'array' THEN envelope->'from' ELSE '[]'::jsonb END) AS a
        WHERE strpos(lower(coalesce(a->>'name', '')), lower($4)) > 0
           OR strpos(lower(coalesce(a->>'mailbox', '') || '@' || coalesce(a->>'host', '')), lower($4)) > 0))
  AND (flags & $5) = $5
  AND (flags & $6) = 0
  AND (NOT $7 OR envelope->>'has_attachment' = 'true')`,
		[]any{userID, mailbox, uidValidity, f.Text, f.HasFlags, f.NotFlags, f.Attachments}
}

// SetFlag sets or clears the bits in flag on the envelope keyed by
// (userID, mailbox, uidValidity, uid). A missing row is not an error: the
// message may have been expunged concurrently, and the authoritative IMAP
// STORE has already happened. The update is a single bitwise expression, so a
// concurrent flag change on another bit is preserved.
func (r *EnvelopeRepository) SetFlag(ctx context.Context, userID int64, mailbox string, uidValidity, uid uint32, flag int32, on bool) error {
	const query = `
UPDATE envelope_cache
SET flags = CASE WHEN $5 THEN flags | $6 ELSE flags & ~$6 END
WHERE user_id = $1 AND mailbox = $2 AND uidvalidity = $3 AND uid = $4`
	if _, err := r.pool.Exec(ctx, query, userID, mailbox, uidValidity, uid, on, flag); err != nil {
		return fmt.Errorf("set envelope flag %d/%q/%d/%d: %w", userID, mailbox, uidValidity, uid, err)
	}
	return nil
}

// SetFlags is SetFlag for a whole selection: it sets or clears the bits in flag
// on every envelope in uids, in one statement, so a batch flag change reaches
// the cache in one round trip rather than one per message. It returns how many
// rows the statement matched. A UID with no row is not an error, for the same
// reason SetFlag tolerates one, and it is simply not counted. An empty set is a
// no-op.
func (r *EnvelopeRepository) SetFlags(ctx context.Context, userID int64, mailbox string, uidValidity uint32, uids []uint32, flag int32, on bool) (int64, error) {
	if len(uids) == 0 {
		return 0, nil
	}
	ids := make([]int64, len(uids))
	for i, uid := range uids {
		ids[i] = int64(uid)
	}
	const query = `
UPDATE envelope_cache
SET flags = CASE WHEN $5 THEN flags | $6 ELSE flags & ~$6 END
WHERE user_id = $1 AND mailbox = $2 AND uidvalidity = $3 AND uid = ANY($4)`
	tag, err := r.pool.Exec(ctx, query, userID, mailbox, uidValidity, ids, on, flag)
	if err != nil {
		return 0, fmt.Errorf("set envelope flags %d/%q/%d (%d uids): %w", userID, mailbox, uidValidity, len(uids), err)
	}
	return tag.RowsAffected(), nil
}

// SetSnippet writes the row's plain-text preview. The caller has already
// decoded the body, so this is the one write that fills a column the envelope
// cache cannot fill itself; a row that has never been opened keeps SQL NULL. A
// missing row is not an error: the message may have been expunged between the
// fetch and the write.
//
// The write is skipped when the row already holds the value, and the returned
// count is the rows the statement actually changed. Every open carries a decoded
// body, so an unconditional UPDATE took the SQLite write lock once per open for
// a preview that had not changed. IS DISTINCT FROM is the null-safe comparison
// Postgres needs here: a row that has never been opened holds NULL, and a bare
// <> against NULL is never true, so the guard would write on every open of an
// empty preview.
func (r *EnvelopeRepository) SetSnippet(ctx context.Context, userID int64, mailbox string, uidValidity, uid uint32, snippet string) (int64, error) {
	const query = `
UPDATE envelope_cache
SET snippet = $5
WHERE user_id = $1 AND mailbox = $2 AND uidvalidity = $3 AND uid = $4
  AND snippet IS DISTINCT FROM $5`
	tag, err := r.pool.Exec(ctx, query, userID, mailbox, uidValidity, uid, snippet)
	if err != nil {
		return 0, fmt.Errorf("set envelope snippet %d/%q/%d/%d: %w", userID, mailbox, uidValidity, uid, err)
	}
	return tag.RowsAffected(), nil
}

// Delete removes the envelope keyed by (userID, mailbox, uidValidity, uid) and
// the persisted renders of that message with it. It is idempotent: a row that is
// already gone is not an error, so an expunge and a wipe may race safely.
//
// The render delete belongs here rather than at the call sites because the cache
// must never outlive the message it describes, and this is the one seam every
// expunge and move reaches. A second delete path in the IMAP layer would drift.
// The two statements are not one transaction: if the render delete fails the
// message is still gone, and the sweep's age bound removes the leftover row.
func (r *EnvelopeRepository) Delete(ctx context.Context, userID int64, mailbox string, uidValidity, uid uint32) error {
	const query = `DELETE FROM envelope_cache WHERE user_id = $1 AND mailbox = $2 AND uidvalidity = $3 AND uid = $4`
	if _, err := r.pool.Exec(ctx, query, userID, mailbox, uidValidity, uid); err != nil {
		return fmt.Errorf("delete envelope %d/%q/%d/%d: %w", userID, mailbox, uidValidity, uid, err)
	}
	const renders = `DELETE FROM message_render WHERE user_id = $1 AND mailbox = $2 AND uidvalidity = $3 AND uid = $4`
	if _, err := r.pool.Exec(ctx, renders, userID, mailbox, uidValidity, uid); err != nil {
		return fmt.Errorf("delete renders %d/%q/%d/%d: %w", userID, mailbox, uidValidity, uid, err)
	}
	return nil
}

// DeleteMailbox removes every cached envelope for (userID, mailbox) and
// returns the number deleted. It ignores UIDVALIDITY on purpose: a UIDVALIDITY
// change invalidates the whole mailbox, so rows cached under the old value —
// and any written under a new one before the wipe ran — must all go.
//
// The folder's persisted renders go with it, by the same rule and with the same
// UIDVALIDITY blindness: once the server has rebuilt a mailbox, a body cached
// for an old UID describes a message that UID may no longer mean.
func (r *EnvelopeRepository) DeleteMailbox(ctx context.Context, userID int64, mailbox string) (int64, error) {
	const query = `DELETE FROM envelope_cache WHERE user_id = $1 AND mailbox = $2`
	tag, err := r.pool.Exec(ctx, query, userID, mailbox)
	if err != nil {
		return 0, fmt.Errorf("delete mailbox envelopes %d/%q: %w", userID, mailbox, err)
	}
	const renders = `DELETE FROM message_render WHERE user_id = $1 AND mailbox = $2`
	if _, err := r.pool.Exec(ctx, renders, userID, mailbox); err != nil {
		return 0, fmt.Errorf("delete mailbox renders %d/%q: %w", userID, mailbox, err)
	}
	return tag.RowsAffected(), nil
}

// Compile-time proof the Postgres repository satisfies the seam.
var _ EnvelopeStore = (*EnvelopeRepository)(nil)

// nullableTime returns t as a SQL NULL when it is the zero time, so a message
// with no reported INTERNALDATE stores NULL rather than year 1. It is kept
// (not redundant): pgx v5 encodes a zero time.Time as the literal timestamp
// 0001-01-01, not NULL, so removing this would put a bogus date in an undated
// row and break the NULLS LAST ordering's assumption that "no date" is NULL.
func nullableTime(t time.Time) any {
	if t.IsZero() {
		return nil
	}
	return t
}
