package sqlite

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"
	"unicode/utf8"

	"git.assilvestrar.club/lourenco/squaresphere/internal/cache"
)

// IndexRepository is the SQLite implementation of cache.IndexStore: the
// mailbox_index sync bookkeeping. Queries are unqualified; the database is
// single-schema.
type IndexRepository struct {
	db *sql.DB
}

// NewIndexRepository returns an IndexRepository backed by db.
func NewIndexRepository(db *DB) *IndexRepository { return &IndexRepository{db: db.sql()} }

// Get loads the mailbox index for (userID, mailbox). An unsynced mailbox
// returns cache.ErrNotFound.
func (r *IndexRepository) Get(ctx context.Context, userID int64, mailbox string) (cache.MailboxState, error) {
	const query = `
SELECT user_id, mailbox, uidvalidity, uidnext, highestmodseq, exists_count, syncing
FROM mailbox_index WHERE user_id = ? AND mailbox = ?`
	var s cache.MailboxState
	err := r.db.QueryRowContext(ctx, query, userID, mailbox).Scan(
		&s.UserID, &s.Mailbox, &s.UIDValidity, &s.UIDNext, &s.HighestModSeq, &s.Exists, &s.Syncing,
	)
	if errors.Is(err, sql.ErrNoRows) {
		return cache.MailboxState{}, cache.ErrNotFound
	}
	if err != nil {
		return cache.MailboxState{}, fmt.Errorf("get mailbox index %d/%q: %w", userID, mailbox, err)
	}
	return s, nil
}

// Update writes the mailbox index for s, inserting it when the mailbox has not
// been synced yet and replacing the sync values when it has. Columns owned by
// later sync stages are left at their defaults or untouched.
func (r *IndexRepository) Update(ctx context.Context, s cache.MailboxState) error {
	const query = `
INSERT INTO mailbox_index (user_id, mailbox, uidvalidity, uidnext, highestmodseq, exists_count, syncing)
VALUES (?, ?, ?, ?, ?, ?, ?)
ON CONFLICT (user_id, mailbox) DO UPDATE SET
	uidvalidity   = excluded.uidvalidity,
	uidnext       = excluded.uidnext,
	highestmodseq = excluded.highestmodseq,
	exists_count  = excluded.exists_count,
	syncing       = excluded.syncing`
	if _, err := r.db.ExecContext(ctx, query,
		s.UserID, s.Mailbox, s.UIDValidity, s.UIDNext, s.HighestModSeq, s.Exists, s.Syncing,
	); err != nil {
		return fmt.Errorf("update mailbox index %d/%q: %w", s.UserID, s.Mailbox, err)
	}
	return nil
}

// Invalidate deletes the mailbox index row for (userID, mailbox), so the next
// open cold-syncs the folder and learns its UIDVALIDITY and UIDNEXT from the
// server. A move changes both without telling the cache which UIDs the
// destination now holds. Deleting a row that is not there is not an error.
func (r *IndexRepository) Invalidate(ctx context.Context, userID int64, mailbox string) error {
	const query = `DELETE FROM mailbox_index WHERE user_id = ? AND mailbox = ?`
	if _, err := r.db.ExecContext(ctx, query, userID, mailbox); err != nil {
		return fmt.Errorf("invalidate mailbox index %d/%q: %w", userID, mailbox, err)
	}
	return nil
}

// EnvelopeRepository is the SQLite implementation of cache.EnvelopeStore: the
// envelope_cache list metadata, including search.
type EnvelopeRepository struct {
	db *sql.DB
}

// NewEnvelopeRepository returns an EnvelopeRepository backed by db.
func NewEnvelopeRepository(db *DB) *EnvelopeRepository { return &EnvelopeRepository{db: db.sql()} }

// envelopeColumns is the projection every read shares, in scan order.
const envelopeColumns = `user_id, mailbox, uidvalidity, uid, flags, envelope, modseq, size, internaldate, snippet`

// upsertEnvelope is the single-row upsert shared by Upsert and UpsertBatch.
//
// A plain resync — a message whose metadata was fetched again unchanged — keeps
// the snippet already on the row instead of blanking it: the envelope carries no
// body, so a write is not evidence the preview is stale.
const upsertEnvelope = `
INSERT INTO envelope_cache (user_id, mailbox, uidvalidity, uid, flags, envelope, modseq, size, internaldate)
VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)
ON CONFLICT (user_id, mailbox, uidvalidity, uid) DO UPDATE SET
	flags        = excluded.flags,
	envelope     = excluded.envelope,
	modseq       = excluded.modseq,
	size         = excluded.size,
	internaldate = excluded.internaldate`

// upsertEnvelopeArgs lists the upsert's arguments in placeholder order.
func upsertEnvelopeArgs(e cache.Envelope) []any {
	return []any{
		e.UserID, e.Mailbox, e.UIDValidity, e.UID, e.Flags, string(e.Envelope),
		e.ModSeq, e.Size, nullableUnix(e.InternalDate),
	}
}

// Upsert stores e, replacing the cached metadata of a row already present under
// the same (user_id, mailbox, uidvalidity, uid) key. A zero InternalDate is
// stored as SQL NULL.
func (r *EnvelopeRepository) Upsert(ctx context.Context, e cache.Envelope) error {
	if _, err := r.db.ExecContext(ctx, upsertEnvelope, upsertEnvelopeArgs(e)...); err != nil {
		return fmt.Errorf("upsert envelope %d/%q/%d/%d: %w", e.UserID, e.Mailbox, e.UIDValidity, e.UID, err)
	}
	return nil
}

// UpsertBatch stores every envelope in records in one transaction, issuing the
// same per-row upsert as Upsert. An empty batch is a no-op.
func (r *EnvelopeRepository) UpsertBatch(ctx context.Context, records []cache.Envelope) error {
	if len(records) == 0 {
		return nil
	}
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("begin upsert batch: %w", err)
	}
	defer tx.Rollback() //nolint:errcheck // rollback after commit is a no-op
	for _, e := range records {
		if _, err := tx.ExecContext(ctx, upsertEnvelope, upsertEnvelopeArgs(e)...); err != nil {
			return fmt.Errorf("upsert envelope %d/%q/%d/%d: %w", e.UserID, e.Mailbox, e.UIDValidity, e.UID, err)
		}
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("commit upsert batch: %w", err)
	}
	return nil
}

// List returns up to limit envelopes for (userID, mailbox, uidValidity), newest
// internal date first with the UID breaking ties. Rows with a NULL INTERNALDATE
// sort last, which SQLite's default NULL ordering already does for DESC. offset
// skips that many leading rows.
func (r *EnvelopeRepository) List(ctx context.Context, userID int64, mailbox string, uidValidity uint32, limit, offset int) ([]cache.Envelope, error) {
	if limit < 1 {
		return nil, fmt.Errorf("list envelopes %d/%q: limit must be at least 1, got %d", userID, mailbox, limit)
	}
	if offset < 0 {
		return nil, fmt.Errorf("list envelopes %d/%q: offset must not be negative, got %d", userID, mailbox, offset)
	}
	query := `SELECT ` + envelopeColumns + `
FROM envelope_cache
WHERE user_id = ? AND mailbox = ? AND uidvalidity = ?
ORDER BY internaldate DESC NULLS LAST, uid DESC
LIMIT ? OFFSET ?`
	rows, err := r.db.QueryContext(ctx, query, userID, mailbox, uidValidity, limit, offset)
	if err != nil {
		return nil, fmt.Errorf("list envelopes %d/%q/%d: %w", userID, mailbox, uidValidity, err)
	}
	defer rows.Close()

	out, err := scanEnvelopes(rows)
	if err != nil {
		return nil, fmt.Errorf("list envelopes %d/%q/%d: %w", userID, mailbox, uidValidity, err)
	}
	return out, nil
}

// Count returns the number of envelope rows cached for (userID, mailbox,
// uidValidity).
func (r *EnvelopeRepository) Count(ctx context.Context, userID int64, mailbox string, uidValidity uint32) (int, error) {
	const query = `SELECT count(*) FROM envelope_cache WHERE user_id = ? AND mailbox = ? AND uidvalidity = ?`
	var n int
	if err := r.db.QueryRowContext(ctx, query, userID, mailbox, uidValidity).Scan(&n); err != nil {
		return 0, fmt.Errorf("count envelopes %d/%q/%d: %w", userID, mailbox, uidValidity, err)
	}
	return n, nil
}

// ListFiltered returns one page of cached envelopes matching f, newest first,
// with the same total order as List. The text criterion matches the Subject or
// any From display name/mailbox@host; the two are ORed so the quick filter is
// one field. It uses the trigram index for terms long enough to have one and
// the JSON scan otherwise, exactly as Search does.
func (r *EnvelopeRepository) ListFiltered(ctx context.Context, userID int64, mailbox string, uidValidity uint32, f cache.ListFilter, limit, offset int) ([]cache.Envelope, error) {
	if limit < 1 {
		return nil, fmt.Errorf("list filtered envelopes %d/%q: limit must be at least 1, got %d", userID, mailbox, limit)
	}
	if offset < 0 {
		return nil, fmt.Errorf("list filtered envelopes %d/%q: offset must not be negative, got %d", userID, mailbox, offset)
	}

	conds, args := listFilterConds(userID, mailbox, uidValidity, f)
	query := `SELECT ` + envelopeColumns + `
FROM envelope_cache
WHERE ` + strings.Join(conds, "\n  AND ") + `
ORDER BY internaldate DESC NULLS LAST, uid DESC
LIMIT ? OFFSET ?`
	args = append(args, limit, offset)

	rows, err := r.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("list filtered envelopes %d/%q/%d: %w", userID, mailbox, uidValidity, err)
	}
	defer rows.Close()

	out, err := scanEnvelopes(rows)
	if err != nil {
		return nil, fmt.Errorf("list filtered envelopes %d/%q/%d: %w", userID, mailbox, uidValidity, err)
	}
	return out, nil
}

// ListFilteredPage returns one page of cached envelopes matching f, newest
// first, together with the number of rows f selects — both from one statement.
// count(*) OVER () is evaluated over the predicate's whole result set, before
// LIMIT and OFFSET narrow the rows, so the total is the match count rather than
// the page size. A page past the end carries no window value at all, so the
// true total is read with a count query instead; an empty page still reports 0.
func (r *EnvelopeRepository) ListFilteredPage(ctx context.Context, userID int64, mailbox string, uidValidity uint32, f cache.ListFilter, limit, offset int) (cache.EnvelopePage, error) {
	if limit < 1 {
		return cache.EnvelopePage{}, fmt.Errorf("list filtered page %d/%q: limit must be at least 1, got %d", userID, mailbox, limit)
	}
	if offset < 0 {
		return cache.EnvelopePage{}, fmt.Errorf("list filtered page %d/%q: offset must not be negative, got %d", userID, mailbox, offset)
	}

	conds, args := listFilterConds(userID, mailbox, uidValidity, f)
	query := `SELECT ` + envelopeColumns + `, count(*) OVER () AS matching
FROM envelope_cache
WHERE ` + strings.Join(conds, "\n  AND ") + `
ORDER BY internaldate DESC NULLS LAST, uid DESC
LIMIT ? OFFSET ?`
	args = append(args, limit, offset)

	rows, err := r.db.QueryContext(ctx, query, args...)
	if err != nil {
		return cache.EnvelopePage{}, fmt.Errorf("list filtered page %d/%q/%d: %w", userID, mailbox, uidValidity, err)
	}
	defer rows.Close()

	page, err := scanEnvelopePage(rows)
	if err != nil {
		return cache.EnvelopePage{}, fmt.Errorf("list filtered page %d/%q/%d: %w", userID, mailbox, uidValidity, err)
	}
	if len(page.Envelopes) == 0 {
		n, err := r.CountFiltered(ctx, userID, mailbox, uidValidity, f)
		if err != nil {
			return cache.EnvelopePage{}, err
		}
		page.Matching = n
	}
	return page, nil
}

// CountFiltered counts the cached envelopes matching f, using the same
// predicates as ListFiltered so a page and its match count cannot disagree.
func (r *EnvelopeRepository) CountFiltered(ctx context.Context, userID int64, mailbox string, uidValidity uint32, f cache.ListFilter) (int, error) {
	conds, args := listFilterConds(userID, mailbox, uidValidity, f)
	query := `SELECT count(*) FROM envelope_cache WHERE ` + strings.Join(conds, "\n  AND ")
	var n int
	if err := r.db.QueryRowContext(ctx, query, args...).Scan(&n); err != nil {
		return 0, fmt.Errorf("count filtered envelopes %d/%q/%d: %w", userID, mailbox, uidValidity, err)
	}
	return n, nil
}

// listFilterConds builds the shared WHERE predicates and arguments for a
// filtered list and its count, so the two cannot drift.
func listFilterConds(userID int64, mailbox string, uidValidity uint32, f cache.ListFilter) ([]string, []any) {
	conds := []string{"user_id = ?", "mailbox = ?", "uidvalidity = ?"}
	args := []any{userID, mailbox, uidValidity}
	if f.Text != "" {
		if phrase, ok := ftsPhrase(f.Text); ok {
			conds = append(conds, "envelope_cache.rowid IN (SELECT rowid FROM envelope_fts WHERE envelope_fts MATCH ?)")
			args = append(args, "(subject : "+phrase+" OR {from_names from_addrs} : "+phrase+")")
		} else {
			conds = append(conds, "(instr(lower(json_extract(envelope, '$.subject')), lower(?)) > 0 OR "+addressScanCond("$.from")+")")
			args = append(args, f.Text, f.Text, f.Text)
		}
	}
	conds = append(conds, "(flags & ?) = ?", "(flags & ?) = 0")
	args = append(args, f.HasFlags, f.HasFlags, f.NotFlags)
	// has_attachment is the app's own BODYSTRUCTURE verdict stored in the
	// envelope document, not an IMAP flag, so it is read from the JSON: a row
	// without the key extracts NULL and fails the comparison.
	attachment := 0
	if f.Attachments {
		attachment = 1
	}
	conds = append(conds, "(? = 0 OR json_extract(envelope, '$.has_attachment') = 1)")
	args = append(args, attachment)
	return conds, args
}

// Search returns up to limit envelopes for (userID, mailbox, uidValidity) that
// match f, in the same order List pages them.
//
// A text criterion is answered by the envelope_fts trigram index when the term
// is three or more characters long, and by the JSON scan otherwise. The trigram
// tokenizer indexes overlapping three-character windows, so an indexed MATCH is
// the same case-insensitive substring match the scan computes with
// instr(lower(...), lower(...)); it is not re-checked, because it is not a
// whole-token match the way the default tokenizer would be. A term shorter than
// three characters has no trigram to look up, so its criterion falls back to
// the scan — see ftsPhrase, which also quotes the term so FTS5's operators and
// punctuation stay literal. An address list joins its entries with char(31),
// the ASCII unit separator, so a multi-word term matches a substring of one
// address rather than spanning two; the conformance suite pins that. A crafted
// term (an IMAP literal or a %1F URL) could embed the separator, but the
// residual is adversarial-only and false-positive-only.
func (r *EnvelopeRepository) Search(ctx context.Context, userID int64, mailbox string, uidValidity uint32, f cache.SearchFilter, limit, offset int) ([]cache.Envelope, error) {
	if limit < 1 {
		return nil, fmt.Errorf("search envelopes %d/%q: limit must be at least 1, got %d", userID, mailbox, limit)
	}
	if offset < 0 {
		return nil, fmt.Errorf("search envelopes %d/%q: offset must not be negative, got %d", userID, mailbox, offset)
	}

	conds, args := searchConds(userID, mailbox, uidValidity, f)
	query := `SELECT ` + envelopeColumns + `
FROM envelope_cache
WHERE ` + strings.Join(conds, "\n  AND ") + `
ORDER BY internaldate DESC NULLS LAST, uid DESC
LIMIT ? OFFSET ?`
	args = append(args, limit, offset)

	rows, err := r.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("search envelopes %d/%q/%d: %w", userID, mailbox, uidValidity, err)
	}
	defer rows.Close()

	out, err := scanEnvelopes(rows)
	if err != nil {
		return nil, fmt.Errorf("search envelopes %d/%q/%d: %w", userID, mailbox, uidValidity, err)
	}
	return out, nil
}

// SearchAll is Search across every mailbox cached for userID: the same criteria
// and the same newest-first order, with the mailbox breaking the tie the UID
// cannot break across folders so paging stays total. Each row carries its own
// Mailbox, so a cross-folder result can label and link the folder it came from.
func (r *EnvelopeRepository) SearchAll(ctx context.Context, userID int64, f cache.SearchFilter, limit, offset int) ([]cache.Envelope, error) {
	if limit < 1 {
		return nil, fmt.Errorf("search all envelopes %d: limit must be at least 1, got %d", userID, limit)
	}
	if offset < 0 {
		return nil, fmt.Errorf("search all envelopes %d: offset must not be negative, got %d", userID, offset)
	}

	conds, args := searchConds(userID, "", 0, f)
	query := `SELECT ` + envelopeColumns + `
FROM envelope_cache
WHERE ` + strings.Join(conds, "\n  AND ") + `
ORDER BY internaldate DESC NULLS LAST, uid DESC, mailbox ASC
LIMIT ? OFFSET ?`
	args = append(args, limit, offset)

	rows, err := r.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("search all envelopes %d: %w", userID, err)
	}
	defer rows.Close()

	out, err := scanEnvelopes(rows)
	if err != nil {
		return nil, fmt.Errorf("search all envelopes %d: %w", userID, err)
	}
	return out, nil
}

// searchConds builds the WHERE predicates and arguments the folder search and
// the cross-mailbox search share, so the two cannot drift apart. An empty
// mailbox scopes the query to every cached mailbox for userID.
func searchConds(userID int64, mailbox string, uidValidity uint32, f cache.SearchFilter) ([]string, []any) {
	conds := []string{"user_id = ?"}
	args := []any{userID}
	if mailbox != "" {
		conds = append(conds, "mailbox = ?", "uidvalidity = ?")
		args = append(args, mailbox, uidValidity)
	}
	addText := func(term, ftsColumns, scanCond string, scanArgs ...any) {
		if term == "" {
			return
		}
		if phrase, ok := ftsPhrase(term); ok {
			conds = append(conds, "envelope_cache.rowid IN (SELECT rowid FROM envelope_fts WHERE envelope_fts MATCH ?)")
			args = append(args, ftsColumns+" : "+phrase)
			return
		}
		conds = append(conds, scanCond)
		args = append(args, scanArgs...)
	}
	addText(f.Subject, "subject",
		"instr(lower(json_extract(envelope, '$.subject')), lower(?)) > 0", f.Subject)
	addText(f.From, "{from_names from_addrs}", addressScanCond("$.from"), f.From, f.From)
	addText(f.To, "{to_names to_addrs}", addressScanCond("$.to"), f.To, f.To)

	if !f.Since.IsZero() {
		conds = append(conds, "internaldate >= ?")
		args = append(args, unixSeconds(f.Since))
	}
	if !f.Before.IsZero() {
		conds = append(conds, "internaldate < ?")
		args = append(args, unixSeconds(f.Before))
	}
	conds = append(conds, "(flags & ?) = ?", "(flags & ?) = 0")
	args = append(args, f.HasFlags, f.HasFlags, f.NotFlags)
	return conds, args
}

// ftsPhrase returns term as an FTS5 phrase and reports whether the trigram
// index can answer it. The trigram tokenizer indexes three-character windows,
// so a term shorter than three characters has no trigram to match and the
// caller must use the JSON scan instead. Quoting the term makes FTS5 treat its
// punctuation and operator words (AND, OR, NOT, NEAR, *) literally, with an
// embedded double quote escaped by doubling it.
func ftsPhrase(term string) (string, bool) {
	if utf8.RuneCountInString(term) < 3 {
		return "", false
	}
	return `"` + strings.ReplaceAll(term, `"`, `""`) + `"`, true
}

// addressScanCond is the JSON-scan condition for a from/to criterion: a
// substring of any address's display name or mailbox@host, guarded by json_type
// so a legacy scalar address is skipped rather than failing the search. field is
// the envelope JSON path, "$.from" or "$.to".
func addressScanCond(field string) string {
	return `EXISTS (
        SELECT 1 FROM json_each(CASE WHEN json_type(envelope, '` + field + `') = 'array' THEN json_extract(envelope, '` + field + `') ELSE '[]' END) AS a
        WHERE instr(lower(coalesce(json_extract(a.value, '$.name'), '')), lower(?)) > 0
           OR instr(lower(coalesce(json_extract(a.value, '$.mailbox'), '') || '@' || coalesce(json_extract(a.value, '$.host'), '')), lower(?)) > 0)`
}

// SetFlag sets or clears the bits in flag on the envelope keyed by
// (userID, mailbox, uidValidity, uid). A missing row is not an error.
func (r *EnvelopeRepository) SetFlag(ctx context.Context, userID int64, mailbox string, uidValidity, uid uint32, flag int32, on bool) error {
	const query = `
UPDATE envelope_cache
SET flags = CASE WHEN ? THEN flags | ? ELSE flags & ~? END
WHERE user_id = ? AND mailbox = ? AND uidvalidity = ? AND uid = ?`
	if _, err := r.db.ExecContext(ctx, query, on, flag, flag, userID, mailbox, uidValidity, uid); err != nil {
		return fmt.Errorf("set envelope flag %d/%q/%d/%d: %w", userID, mailbox, uidValidity, uid, err)
	}
	return nil
}

// SetFlags is SetFlag for a whole selection: it sets or clears the bits in flag
// on every envelope in uids in one statement, and returns how many rows the
// statement matched. A UID with no row is not an error and is not counted, and
// an empty set is a no-op.
func (r *EnvelopeRepository) SetFlags(ctx context.Context, userID int64, mailbox string, uidValidity uint32, uids []uint32, flag int32, on bool) (int64, error) {
	if len(uids) == 0 {
		return 0, nil
	}
	placeholders := make([]string, len(uids))
	args := make([]any, 0, 5+len(uids))
	args = append(args, on, flag, flag, userID, mailbox, uidValidity)
	for i, uid := range uids {
		placeholders[i] = "?"
		args = append(args, int64(uid))
	}
	query := `
UPDATE envelope_cache
SET flags = CASE WHEN ? THEN flags | ? ELSE flags & ~? END
WHERE user_id = ? AND mailbox = ? AND uidvalidity = ? AND uid IN (` + strings.Join(placeholders, ", ") + `)`
	result, err := r.db.ExecContext(ctx, query, args...)
	if err != nil {
		return 0, fmt.Errorf("set envelope flags %d/%q/%d (%d uids): %w", userID, mailbox, uidValidity, len(uids), err)
	}
	return result.RowsAffected()
}

// SetSnippet writes the row's plain-text preview from a body the caller has
// already decoded; a row that has never been opened keeps NULL. A missing row is
// not an error, for the same reason SetFlag tolerates one.
func (r *EnvelopeRepository) SetSnippet(ctx context.Context, userID int64, mailbox string, uidValidity, uid uint32, snippet string) (int64, error) {
	const query = `
UPDATE envelope_cache
SET snippet = ?
WHERE user_id = ? AND mailbox = ? AND uidvalidity = ? AND uid = ?
  AND snippet IS NOT ?`
	res, err := r.db.ExecContext(ctx, query, snippet, userID, mailbox, uidValidity, uid, snippet)
	if err != nil {
		return 0, fmt.Errorf("set envelope snippet %d/%q/%d/%d: %w", userID, mailbox, uidValidity, uid, err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return 0, fmt.Errorf("set envelope snippet %d/%q/%d/%d: %w", userID, mailbox, uidValidity, uid, err)
	}
	return n, nil
}

// Delete removes the envelope keyed by (userID, mailbox, uidValidity, uid). It
// is idempotent.
func (r *EnvelopeRepository) Delete(ctx context.Context, userID int64, mailbox string, uidValidity, uid uint32) error {
	const query = `DELETE FROM envelope_cache WHERE user_id = ? AND mailbox = ? AND uidvalidity = ? AND uid = ?`
	if _, err := r.db.ExecContext(ctx, query, userID, mailbox, uidValidity, uid); err != nil {
		return fmt.Errorf("delete envelope %d/%q/%d/%d: %w", userID, mailbox, uidValidity, uid, err)
	}
	const renders = `DELETE FROM message_render WHERE user_id = ? AND mailbox = ? AND uidvalidity = ? AND uid = ?`
	if _, err := r.db.ExecContext(ctx, renders, userID, mailbox, uidValidity, uid); err != nil {
		return fmt.Errorf("delete renders %d/%q/%d/%d: %w", userID, mailbox, uidValidity, uid, err)
	}
	return nil
}

// DeleteMailbox removes every cached envelope for (userID, mailbox) and returns
// the number deleted. It ignores UIDVALIDITY on purpose: a UIDVALIDITY change
// invalidates the whole mailbox.
func (r *EnvelopeRepository) DeleteMailbox(ctx context.Context, userID int64, mailbox string) (int64, error) {
	const query = `DELETE FROM envelope_cache WHERE user_id = ? AND mailbox = ?`
	res, err := r.db.ExecContext(ctx, query, userID, mailbox)
	if err != nil {
		return 0, fmt.Errorf("delete mailbox envelopes %d/%q: %w", userID, mailbox, err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return 0, fmt.Errorf("delete mailbox envelopes %d/%q: %w", userID, mailbox, err)
	}
	const renders = `DELETE FROM message_render WHERE user_id = ? AND mailbox = ?`
	if _, err := r.db.ExecContext(ctx, renders, userID, mailbox); err != nil {
		return 0, fmt.Errorf("delete mailbox renders %d/%q: %w", userID, mailbox, err)
	}
	return n, nil
}

// RenderRepository is the SQLite implementation of storage.RenderStore: the
// persisted message_render second-level render cache.
type RenderRepository struct {
	db *sql.DB
}

// NewRenderRepository returns a RenderRepository backed by db.
func NewRenderRepository(db *DB) *RenderRepository { return &RenderRepository{db: db.sql()} }

// Get loads the cached render for key under the mailbox's current UIDVALIDITY.
// It reports ok=false when there is no row, or when the mailbox has no index row
// yet.
func (r *RenderRepository) Get(ctx context.Context, key cache.RenderKey) (cache.RenderEntry, bool, error) {
	const query = `
SELECT r.body, r.blocked
FROM message_render r
WHERE r.user_id = ?
  AND r.mailbox = ?
  AND r.uid = ?
  AND r.sanitize_version = ?
  AND r.images_allowed = ?
  AND r.uidvalidity = (
      SELECT m.uidvalidity FROM mailbox_index m
      WHERE m.user_id = ? AND m.mailbox = ?
  )`
	var e cache.RenderEntry
	err := r.db.QueryRowContext(ctx, query,
		key.UserID, key.Mailbox, key.UID, key.SanitizeVersion, key.ImagesAllowed,
		key.UserID, key.Mailbox,
	).Scan(&e.Body, &e.Blocked)
	if errors.Is(err, sql.ErrNoRows) {
		return cache.RenderEntry{}, false, nil
	}
	if err != nil {
		return cache.RenderEntry{}, false, fmt.Errorf("get render %d/%q/%d: %w", key.UserID, key.Mailbox, key.UID, err)
	}
	return e, true, nil
}

// Put stores e for key under the mailbox's current UIDVALIDITY, replacing any
// render already cached under the same key. It is a no-op when the mailbox has
// no index row.
func (r *RenderRepository) Put(ctx context.Context, key cache.RenderKey, e cache.RenderEntry) error {
	const query = `
INSERT INTO message_render (user_id, mailbox, uidvalidity, uid, sanitize_version, images_allowed, body, blocked)
SELECT ?, ?, m.uidvalidity, ?, ?, ?, ?, ?
FROM mailbox_index m
WHERE m.user_id = ? AND m.mailbox = ?
ON CONFLICT (user_id, mailbox, uidvalidity, uid, sanitize_version, images_allowed) DO UPDATE SET
	body       = excluded.body,
	blocked    = excluded.blocked,
	updated_at = unixepoch()`
	if _, err := r.db.ExecContext(ctx, query,
		key.UserID, key.Mailbox, key.UID, key.SanitizeVersion, key.ImagesAllowed, e.Body, e.Blocked,
		key.UserID, key.Mailbox,
	); err != nil {
		return fmt.Errorf("put render %d/%q/%d: %w", key.UserID, key.Mailbox, key.UID, err)
	}
	return nil
}

// PurgeOlderThan removes at most batch rows whose updated_at is before cutoff
// and reports how many it removed, mirroring the Postgres sweep in bounded
// statements. updated_at is the unix-seconds column the table already carries,
// so the cutoff binds as a Unix second.
func (r *RenderRepository) PurgeOlderThan(ctx context.Context, cutoff time.Time, batch int) (int64, error) {
	if batch < 1 {
		return 0, nil
	}
	const query = `
DELETE FROM message_render
WHERE rowid IN (
	SELECT rowid FROM message_render WHERE updated_at < ? LIMIT ?
)`
	res, err := r.db.ExecContext(ctx, query, unixSeconds(cutoff), batch)
	if err != nil {
		return 0, fmt.Errorf("purge renders older than %s: %w", cutoff.Format(time.RFC3339), err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return 0, fmt.Errorf("purge renders older than %s: %w", cutoff.Format(time.RFC3339), err)
	}
	return n, nil
}

// scanEnvelopes reads every row into a cache.Envelope. internaldate and snippet
// are nullable, so they are read through sql.Null and left empty when the row
// has no value.
func scanEnvelopes(rows *sql.Rows) ([]cache.Envelope, error) {
	var out []cache.Envelope
	for rows.Next() {
		var e cache.Envelope
		var internalDate sql.NullInt64
		var snippet sql.NullString
		if err := rows.Scan(
			&e.UserID, &e.Mailbox, &e.UIDValidity, &e.UID, &e.Flags, &e.Envelope,
			&e.ModSeq, &e.Size, &internalDate, &snippet,
		); err != nil {
			return nil, fmt.Errorf("scan envelope: %w", err)
		}
		if internalDate.Valid {
			e.InternalDate = timeFromUnix(internalDate.Int64)
		}
		if snippet.Valid {
			e.Snippet = snippet.String
		}
		out = append(out, e)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return out, nil
}

// scanEnvelopePage reads a paged filtered projection: the envelope columns plus
// the windowed match count appended after them.
func scanEnvelopePage(rows *sql.Rows) (cache.EnvelopePage, error) {
	var page cache.EnvelopePage
	for rows.Next() {
		var e cache.Envelope
		var internalDate sql.NullInt64
		var snippet sql.NullString
		var matching int
		if err := rows.Scan(
			&e.UserID, &e.Mailbox, &e.UIDValidity, &e.UID, &e.Flags, &e.Envelope,
			&e.ModSeq, &e.Size, &internalDate, &snippet, &matching,
		); err != nil {
			return cache.EnvelopePage{}, fmt.Errorf("scan envelope page: %w", err)
		}
		if internalDate.Valid {
			e.InternalDate = timeFromUnix(internalDate.Int64)
		}
		if snippet.Valid {
			e.Snippet = snippet.String
		}
		page.Envelopes = append(page.Envelopes, e)
		page.Matching = matching
	}
	if err := rows.Err(); err != nil {
		return cache.EnvelopePage{}, err
	}
	return page, nil
}

// Compile-time proof the SQLite cache repositories satisfy the seam interfaces.
var (
	_ cache.IndexStore    = (*IndexRepository)(nil)
	_ cache.EnvelopeStore = (*EnvelopeRepository)(nil)
)
