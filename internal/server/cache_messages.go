package server

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"

	goimap "github.com/emersion/go-imap/v2"

	"git.assilvestrar.club/lourenco/webmail/internal/cache"
	"git.assilvestrar.club/lourenco/webmail/internal/imap"
)

// CachedMessageStore is the production MessageStore: it reads the ticket-13
// envelope cache and cold-syncs a folder through the ticket-14 Syncer over the
// ticket-44 connection registry.
type CachedMessageStore struct {
	registry  *imap.Registry
	index     *cache.IndexRepository
	envelopes *cache.EnvelopeRepository
}

// NewCachedMessageStore wires the connection registry and the cache
// repositories into the MessageStore seam.
func NewCachedMessageStore(registry *imap.Registry, index *cache.IndexRepository, envelopes *cache.EnvelopeRepository) *CachedMessageStore {
	return &CachedMessageStore{registry: registry, index: index, envelopes: envelopes}
}

// ListMessages reads one page of cached envelope rows for q's folder. It
// reports ErrFolderNotSynced when the folder has no mailbox-index row, so the
// handler can decide to cold-sync once.
func (s *CachedMessageStore) ListMessages(ctx context.Context, q MessageQuery, limit, offset int) ([]MailMessage, error) {
	state, err := s.index.Get(ctx, q.UserID, q.Mailbox)
	if errors.Is(err, cache.ErrNotFound) {
		return nil, ErrFolderNotSynced
	}
	if err != nil {
		return nil, err
	}
	rows, err := s.envelopes.List(ctx, q.UserID, q.Mailbox, state.UIDValidity, limit, offset)
	if err != nil {
		return nil, err
	}
	return mailMessages(rows)
}

// SyncFolder cold-syncs q's folder on a pooled connection, populating the
// envelope cache and the mailbox index.
func (s *CachedMessageStore) SyncFolder(ctx context.Context, q MessageQuery) error {
	lease, err := s.registry.Acquire(ctx, q.Username, q.Password)
	if err != nil {
		return err
	}
	defer lease.Release()
	syncer := imap.NewSyncer(envelopeWriter{repo: s.envelopes}, indexWriter{repo: s.index})
	_, err = syncer.Sync(ctx, lease, q.UserID, q.Mailbox, imap.DefaultSyncPageSize)
	return err
}

// envelopeWriter adapts the ticket-13 envelope repository to the Syncer's
// EnvelopeWriter seam.
type envelopeWriter struct{ repo *cache.EnvelopeRepository }

// Upsert stores one synced message's list metadata in the envelope cache.
func (w envelopeWriter) Upsert(ctx context.Context, r imap.EnvelopeRecord) error {
	return w.repo.Upsert(ctx, cache.Envelope{
		UserID:       r.UserID,
		Mailbox:      r.Mailbox,
		UIDValidity:  r.UIDValidity,
		UID:          r.UID,
		Flags:        r.Flags,
		Envelope:     r.Envelope,
		ModSeq:       r.ModSeq,
		Size:         r.Size,
		InternalDate: r.InternalDate,
	})
}

// DeleteMailbox drops every cached envelope for a mailbox, so a rebuild or a
// UIDVALIDITY change cannot leave rows keyed to a stale UIDVALIDITY.
func (w envelopeWriter) DeleteMailbox(ctx context.Context, userID int64, mailbox string) (int64, error) {
	return w.repo.DeleteMailbox(ctx, userID, mailbox)
}

// indexWriter adapts the ticket-13 index repository to the Syncer's IndexStore
// seam.
type indexWriter struct{ repo *cache.IndexRepository }

// Update records a mailbox's sync bookkeeping in the mailbox index.
func (w indexWriter) Update(ctx context.Context, s imap.MailboxState) error {
	return w.repo.Update(ctx, cache.MailboxState{
		UserID:        s.UserID,
		Mailbox:       s.Mailbox,
		UIDValidity:   s.UIDValidity,
		UIDNext:       s.UIDNext,
		HighestModSeq: s.HighestModSeq,
		Exists:        s.Exists,
	})
}

// Get reads a mailbox's sync bookkeeping, mapping the cache's not-found to the
// Syncer's ErrNotIndexed so a first sync is treated as cold.
func (w indexWriter) Get(ctx context.Context, userID int64, mailbox string) (imap.MailboxState, error) {
	s, err := w.repo.Get(ctx, userID, mailbox)
	if errors.Is(err, cache.ErrNotFound) {
		return imap.MailboxState{}, imap.ErrNotIndexed
	}
	if err != nil {
		return imap.MailboxState{}, err
	}
	return imap.MailboxState{
		UserID:        s.UserID,
		Mailbox:       s.Mailbox,
		UIDValidity:   s.UIDValidity,
		UIDNext:       s.UIDNext,
		HighestModSeq: s.HighestModSeq,
		Exists:        s.Exists,
	}, nil
}

// mailMessages decodes cached envelope rows into list rows. A row's stored
// INTERNALDATE is preferred for the date column, falling back to the decoded
// Date header when the server reported none. Seen/flagged are read from the
// flag bitmask; an unseen message is unread.
func mailMessages(rows []cache.Envelope) ([]MailMessage, error) {
	if len(rows) == 0 {
		return nil, nil
	}
	out := make([]MailMessage, 0, len(rows))
	for _, e := range rows {
		var env imap.Envelope
		if len(e.Envelope) > 0 {
			if err := json.Unmarshal(e.Envelope, &env); err != nil {
				return nil, fmt.Errorf("decode cached envelope %d/%q/%d/%d: %w", e.UserID, e.Mailbox, e.UIDValidity, e.UID, err)
			}
		}
		date := e.InternalDate
		if date.IsZero() {
			date = env.Date
		}
		out = append(out, MailMessage{
			UID:           e.UID,
			From:          addressLabel(env.From),
			Subject:       env.Subject,
			Date:          date,
			Size:          e.Size,
			Unread:        e.Flags&imap.FlagSeen == 0,
			Flagged:       e.Flags&imap.FlagFlagged != 0,
			HasAttachment: env.HasAttachment,
		})
	}
	return out, nil
}

// addressLabel renders a From address list as the list's From column: the first
// address's display name, falling back to its mailbox@host.
func addressLabel(addrs []imap.Address) string {
	if len(addrs) == 0 {
		return ""
	}
	a := addrs[0]
	switch {
	case a.Name != "":
		return a.Name
	case a.Mailbox != "" && a.Host != "":
		return a.Mailbox + "@" + a.Host
	default:
		return a.Mailbox
	}
}

// DeleteMessage expunges one message on the user's pooled connection through
// the internal/imap Deleter, which marks it \Deleted, issues UID EXPUNGE (or
// the search-diff fallback) and drops its envelope-cache row. The list reads
// that same cache, so the deleted row is gone on the next render.
func (s *CachedMessageStore) DeleteMessage(ctx context.Context, q MessageOpenQuery) error {
	lease, err := s.registry.Acquire(ctx, q.Username, q.Password)
	if err != nil {
		return err
	}
	defer lease.Release()
	_, err = imap.NewDeleter(s.envelopes).Delete(ctx, lease, q.UserID, q.Mailbox, []goimap.UID{goimap.UID(q.UID)})
	return err
}

// SetFlagged sets or clears \Flagged on one message through the internal/imap
// Flagger, which issues UID STORE and updates the cached flag bit so the list
// reflects the star without a resync.
func (s *CachedMessageStore) SetFlagged(ctx context.Context, q MessageOpenQuery, flagged bool) error {
	lease, err := s.registry.Acquire(ctx, q.Username, q.Password)
	if err != nil {
		return err
	}
	defer lease.Release()
	return imap.NewFlagger(s.envelopes).SetFlagged(ctx, lease, q.UserID, q.Mailbox, q.UID, flagged)
}

// Compile-time proof the adapter satisfies the seams.
var _ MessageStore = (*CachedMessageStore)(nil)
var _ MessageActions = (*CachedMessageStore)(nil)
