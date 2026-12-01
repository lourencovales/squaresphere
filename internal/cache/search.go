package cache

import (
	"context"
	"fmt"
	"strings"
	"time"
)

// SearchFilter is the subset of message-search criteria the envelope cache can
// evaluate, mapped onto the cached envelope JSON and the flag bitmask. A
// zero-value field is unset and matches everything. It is deliberately limited
// to what the cache indexes: a criterion the cache does not index (message
// bodies) must be answered by IMAP SEARCH instead.
type SearchFilter struct {
	// Subject matches a case-insensitive substring of the decoded Subject.
	Subject string
	// From matches a case-insensitive substring of any From address's display
	// name or mailbox@host.
	From string
	// To matches a case-insensitive substring of any To address's display name
	// or mailbox@host.
	To string
	// Since includes messages whose INTERNALDATE is on or after it; zero is
	// unset. A message with no INTERNALDATE is excluded.
	Since time.Time
	// Before includes messages whose INTERNALDATE is strictly before it; zero
	// is unset. A message with no INTERNALDATE is excluded.
	Before time.Time
	// HasFlags requires every bit in the mask to be set in the row's flag
	// bitmask; zero requires nothing.
	HasFlags int32
	// NotFlags requires every bit in the mask to be clear in the row's flag
	// bitmask; zero forbids nothing.
	NotFlags int32
}

// Search returns up to limit envelopes for (userID, mailbox, uidValidity) that
// match f, in the same order List pages through them: newest internal date
// first, with the UID breaking ties so the order is total and stable across
// pages. offset skips that many leading rows. limit must be at least 1 and
// offset must not be negative.
//
// Matching is substring and case-insensitive, agreeing with how IMAP SEARCH
// matches a string. An address criterion reads the JSONB from/to arrays with a
// type guard, so a legacy scalar value is skipped rather than failing the whole
// search. A criterion left at its zero value is not applied.
func (r *EnvelopeRepository) Search(ctx context.Context, userID int64, mailbox string, uidValidity uint32, f SearchFilter, limit, offset int) ([]Envelope, error) {
	if limit < 1 {
		return nil, fmt.Errorf("search envelopes %d/%q: limit must be at least 1, got %d", userID, mailbox, limit)
	}
	if offset < 0 {
		return nil, fmt.Errorf("search envelopes %d/%q: offset must not be negative, got %d", userID, mailbox, offset)
	}
	conds, args := searchConds(userID, mailbox, uidValidity, f)
	query := `SELECT ` + envelopeColumns + `
FROM envelope_cache
WHERE ` + conds + `
` + envelopeOrder + `
` + limitOffset(len(args))
	args = append(args, limit, offset)
	rows, err := r.pool.Query(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("search envelopes %d/%q/%d: %w", userID, mailbox, uidValidity, err)
	}
	defer rows.Close()

	var out []Envelope
	for rows.Next() {
		e, err := scanEnvelope(rows)
		if err != nil {
			return nil, fmt.Errorf("scan searched envelope %d/%q/%d: %w", userID, mailbox, uidValidity, err)
		}
		out = append(out, e)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("search envelopes %d/%q/%d: %w", userID, mailbox, uidValidity, err)
	}
	return out, nil
}

// SearchAll returns up to limit envelopes cached for userID across every
// mailbox, narrowed by the same criteria Search applies within one mailbox and
// in the same order: newest internal date first, with the UID and then the
// mailbox breaking ties, so the order is total across folders and stable across
// pages. offset skips that many leading rows. limit must be at least 1 and
// offset must not be negative.
//
// Each row carries its own Mailbox, which is what lets a cross-folder search
// label the folder a result came from and link to the message in it. The cache
// is keyed by UIDVALIDITY as well, but a mailbox that is renumbered has every
// row removed by DeleteMailbox, so rows for a stale UIDVALIDITY do not
// accumulate here.
func (r *EnvelopeRepository) SearchAll(ctx context.Context, userID int64, f SearchFilter, limit, offset int) ([]Envelope, error) {
	if limit < 1 {
		return nil, fmt.Errorf("search all envelopes %d: limit must be at least 1, got %d", userID, limit)
	}
	if offset < 0 {
		return nil, fmt.Errorf("search all envelopes %d: offset must not be negative, got %d", userID, offset)
	}
	conds, args := searchConds(userID, "", 0, f)
	query := `SELECT ` + envelopeColumns + `
FROM envelope_cache
WHERE ` + conds + `
` + envelopeOrder + `, mailbox ASC
` + limitOffset(len(args))
	args = append(args, limit, offset)
	rows, err := r.pool.Query(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("search all envelopes %d: %w", userID, err)
	}
	defer rows.Close()

	var out []Envelope
	for rows.Next() {
		e, err := scanEnvelope(rows)
		if err != nil {
			return nil, fmt.Errorf("scan searched envelope of user %d: %w", userID, err)
		}
		out = append(out, e)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("search all envelopes %d: %w", userID, err)
	}
	return out, nil
}

// searchConds returns the WHERE body the folder search and the cross-mailbox
// search share, and its bind arguments in placeholder order, so the two cannot
// drift apart. An empty mailbox scopes the body to every mailbox cached for
// userID. Each criterion is guarded in SQL rather than omitted, so a zero field
// sends the same statement a set one does.
func searchConds(userID int64, mailbox string, uidValidity uint32, f SearchFilter) (string, []any) {
	conds := []string{"user_id = $1"}
	args := []any{userID}
	if mailbox != "" {
		conds[0] = "user_id = $1 AND mailbox = $2 AND uidvalidity = $3"
		args = append(args, mailbox, uidValidity)
	}
	// add formats one predicate, numbering its placeholder %[1]d at the
	// argument it is about to reserve.
	add := func(format string, val any) {
		conds = append(conds, fmt.Sprintf(format, len(args)+1))
		args = append(args, val)
	}

	add("($%[1]d = '' OR strpos(lower(envelope->>'subject'), lower($%[1]d)) > 0)", f.Subject)
	add(`($%[1]d = '' OR EXISTS (
        SELECT 1 FROM jsonb_array_elements(CASE WHEN jsonb_typeof(envelope->'from') = 'array' THEN envelope->'from' ELSE '[]'::jsonb END) AS a
        WHERE strpos(lower(coalesce(a->>'name', '')), lower($%[1]d)) > 0
           OR strpos(lower(coalesce(a->>'mailbox', '') || '@' || coalesce(a->>'host', '')), lower($%[1]d)) > 0))`, f.From)
	add(`($%[1]d = '' OR EXISTS (
        SELECT 1 FROM jsonb_array_elements(CASE WHEN jsonb_typeof(envelope->'to') = 'array' THEN envelope->'to' ELSE '[]'::jsonb END) AS a
        WHERE strpos(lower(coalesce(a->>'name', '')), lower($%[1]d)) > 0
           OR strpos(lower(coalesce(a->>'mailbox', '') || '@' || coalesce(a->>'host', '')), lower($%[1]d)) > 0))`, f.To)
	add("($%[1]d::timestamptz IS NULL OR internaldate >= $%[1]d)", nullableTime(f.Since))
	add("($%[1]d::timestamptz IS NULL OR internaldate < $%[1]d)", nullableTime(f.Before))
	add("(flags & $%[1]d) = $%[1]d", f.HasFlags)
	add("(flags & $%[1]d) = 0", f.NotFlags)

	return strings.Join(conds, "\n  AND "), args
}
