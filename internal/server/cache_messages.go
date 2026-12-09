package server

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"time"

	goimap "github.com/emersion/go-imap/v2"

	"git.assilvestrar.club/lourenco/squaresphere/internal/cache"
	"git.assilvestrar.club/lourenco/squaresphere/internal/imap"
	"git.assilvestrar.club/lourenco/squaresphere/internal/mailbox"
)

// backgroundSyncTimeout bounds the detached worker that fills a cold folder's
// older pages after page 1 has painted. It is generous because it is not tied
// to any request: a huge mailbox may legitimately take minutes, and each IMAP
// command inside it is separately bounded by the pool's command timeout.
const backgroundSyncTimeout = 10 * time.Minute

// mailboxLease is a pooled connection checked out for one account: the
// MailboxConn, DeleteConn and FlagConn surfaces the store drives plus the
// Release that returns it to the pool. *imap.Lease satisfies it; the store
// holds the interface so its progressive sync can be exercised without a live
// server.
type mailboxLease interface {
	imap.MailboxConn
	imap.DeleteConn
	imap.FlagConn
	imap.MoveConn
	Release()
}

// leaseAcquirer checks out the pooled connection for one account. It is the
// registry seam; registryAcquirer adapts the concrete Registry to it.
type leaseAcquirer interface {
	Acquire(ctx context.Context, username, password string) (mailboxLease, error)
}

// registryAcquirer adapts the concrete connection Registry to leaseAcquirer.
type registryAcquirer struct{ registry *imap.Registry }

// Acquire checks out a lease and widens it to the mailboxLease the store holds.
func (a registryAcquirer) Acquire(ctx context.Context, username, password string) (mailboxLease, error) {
	lease, err := a.registry.Acquire(ctx, username, password)
	if err != nil {
		return nil, err
	}
	return lease, nil
}

// folderSyncer is the sync command surface the store drives over one lease.
// *imap.Syncer satisfies it; a test injects a fake to observe that the
// background fill is detached from the request context and shared by
// single flight. Plan is the ladder's verdict on its own, so the store can hand
// a rebuild to the progressive path instead of paying for it on the request.
type folderSyncer interface {
	Plan(ctx context.Context, conn imap.MailboxConn, userID int64, mailbox string) (imap.SyncPlan, error)
	Execute(ctx context.Context, conn imap.MailboxConn, userID int64, mailbox string, pageSize int, plan imap.SyncPlan) (imap.SyncResult, error)
	StartColdSync(ctx context.Context, conn imap.MailboxConn, userID int64, mailbox string, pageSize int, branch imap.SyncBranch) (*imap.ColdSync, error)
	FillColdSync(ctx context.Context, conn imap.MailboxConn, cs *imap.ColdSync) (int, bool, error)
}

// CachedMessageStore is the production MessageStore: it reads the ticket-13
// envelope cache and syncs a folder through the ticket-14 Syncer over the
// ticket-44 connection registry. A cold folder is populated progressively:
// the newest page is written on the request, then a single detached worker
// fills older pages while concurrent requests share it through flight.
type CachedMessageStore struct {
	leases    leaseAcquirer
	index     cache.IndexStore
	envelopes cache.EnvelopeStore
	flight    *singleFlight
	syncer    folderSyncer
	log       *slog.Logger
}

// NewCachedMessageStore wires the connection registry and the cache
// repositories into the MessageStore seam.
func NewCachedMessageStore(registry *imap.Registry, index cache.IndexStore, envelopes cache.EnvelopeStore) *CachedMessageStore {
	return &CachedMessageStore{
		leases:    registryAcquirer{registry: registry},
		index:     index,
		envelopes: envelopes,
		flight:    newSingleFlight(),
		syncer:    imap.NewSyncer(envelopeWriter{repo: envelopes}, indexWriter{repo: index}),
		log:       slog.Default(),
	}
}

// ListMessages reads one page of cached envelope rows for q's folder together
// with the folder's sync progress. It reports ErrFolderNotSynced only when the
// folder has no mailbox-index row at all; a folder that is still syncing returns
// its partial rows with Syncing set, so the handler renders a progress signal
// rather than a phantom empty state.
func (s *CachedMessageStore) ListMessages(ctx context.Context, q MessageQuery, limit, offset int) (CachedPage, error) {
	state, err := s.index.Get(ctx, q.UserID, q.Mailbox)
	if errors.Is(err, cache.ErrNotFound) {
		return CachedPage{}, ErrFolderNotSynced
	}
	if err != nil {
		return CachedPage{}, err
	}
	rows, matches, err := s.list(ctx, q, state.UIDValidity, limit, offset)
	if err != nil {
		return CachedPage{}, err
	}
	msgs, err := mailMessages(rows)
	if err != nil {
		return CachedPage{}, err
	}
	page := CachedPage{Messages: msgs, Syncing: state.Syncing, Exists: int(state.Exists)}
	if state.Syncing {
		cached, err := s.envelopes.Count(ctx, q.UserID, q.Mailbox, state.UIDValidity)
		if err != nil {
			return CachedPage{}, err
		}
		page.Cached = cached
	} else {
		// A complete folder caches exactly the server's message count.
		page.Cached = int(state.Exists)
	}
	if q.Filtering {
		// The match count arrives with the page: one statement answers both, so
		// a filtered list costs one table scan instead of a page scan plus a
		// count scan, and the header cannot report a number the rows disagree
		// with.
		page.Matches = matches
	}
	return page, nil
}

// list reads one page of cached rows for mailbox uidValidity, taking the
// filtered query when q carries a quick filter and the plain one otherwise,
// and reporting the number of matching rows when the query was filtered. An
// unfiltered page has no match count to report: the folder's own message count
// is the header's denominator there, and it is already on the index row.
func (s *CachedMessageStore) list(ctx context.Context, q MessageQuery, uidValidity uint32, limit, offset int) ([]cache.Envelope, int, error) {
	if q.Filtering {
		page, err := s.envelopes.ListFilteredPage(ctx, q.UserID, q.Mailbox, uidValidity, q.Filter, limit, offset)
		if err != nil {
			return nil, 0, err
		}
		return page.Envelopes, page.Matching, nil
	}
	rows, err := s.envelopes.List(ctx, q.UserID, q.Mailbox, uidValidity, limit, offset)
	return rows, 0, err
}

// SyncFolder brings q's folder up to date. A complete folder takes the
// validation ladder on this request's context — valid and patch are cheap
// enough — while a rebuild, a wipe, an unsynced folder or one still syncing goes
// through the progressive path: newest page first, older pages filled by one
// detached background worker that concurrent requests share.
func (s *CachedMessageStore) SyncFolder(ctx context.Context, q MessageQuery) (bool, error) {
	state, err := s.index.Get(ctx, q.UserID, q.Mailbox)
	switch {
	case err == nil && !state.Syncing:
		return s.incrementalSync(ctx, q)
	case err == nil, errors.Is(err, cache.ErrNotFound):
		// A syncing mailbox has a partial cache; a missing row has none. Both
		// are populated progressively.
	default:
		return false, err
	}
	return false, s.progressiveSync(ctx, q, imap.BranchRebuild)
}

// progressiveSync populates q's folder newest page first through the single
// flight: page 1 is written on this request, the older pages by one detached
// worker on the won't-cancel background context. branch is why the folder is
// being filled — a cold start, a UIDVALIDITY wipe or a ladder rebuild — and is
// carried to the result so a caller can tell them apart.
//
// It reports no change: the list render path already syncs and re-renders a
// folder that needs it, so an arm-time swap is unnecessary. It must not report
// one either — a still-filling folder would re-arm the poll immediately and
// hot-loop until the background fill finished.
func (s *CachedMessageStore) progressiveSync(ctx context.Context, q MessageQuery, branch imap.SyncBranch) error {
	var cs *imap.ColdSync
	key := syncKey{userID: q.UserID, mailbox: q.Mailbox}
	return s.flight.do(ctx, key,
		func(ctx context.Context) error {
			var cerr error
			cs, cerr = s.beginColdSync(ctx, q, branch)
			return cerr
		},
		func() { s.fillColdSync(ctx, q, cs) },
	)
}

// incrementalSync runs the validation ladder on a complete folder. It asks for
// the ladder's verdict first, because the verdict decides where the work runs: a
// valid or patch branch finishes here on the request's context, while a rebuild
// or a wipe is a whole-mailbox fetch that goes to the progressive path, so no
// request is ever held for a folder's every header. Its boolean reports whether
// the cache changed, so a caller can decide whether a re-read is worthwhile; a
// rebuild reports no change, because it is handed off unfinished.
func (s *CachedMessageStore) incrementalSync(ctx context.Context, q MessageQuery) (bool, error) {
	lease, err := s.leases.Acquire(ctx, q.Username, q.Password)
	if err != nil {
		return false, err
	}
	plan, err := s.syncer.Plan(ctx, lease, q.UserID, q.Mailbox)
	if err != nil {
		lease.Release()
		return false, err
	}
	if plan.Branch == imap.BranchRebuild || plan.Branch == imap.BranchWipe {
		lease.Release()
		return false, s.progressiveSync(ctx, q, plan.Branch)
	}
	defer lease.Release()
	res, err := s.syncer.Execute(ctx, lease, q.UserID, q.Mailbox, imap.DefaultSyncPageSize, plan)
	if err != nil {
		return false, err
	}
	return res.Branch != imap.BranchValid, nil
}

// beginColdSync writes q's newest page and returns the handle the background
// worker advances. It runs on the request's bounded context so page 1 cannot
// hang the request.
func (s *CachedMessageStore) beginColdSync(ctx context.Context, q MessageQuery, branch imap.SyncBranch) (*imap.ColdSync, error) {
	lease, err := s.leases.Acquire(ctx, q.Username, q.Password)
	if err != nil {
		return nil, err
	}
	defer lease.Release()
	return s.syncer.StartColdSync(ctx, lease, q.UserID, q.Mailbox, imap.DefaultSyncPageSize, branch)
}

// fillColdSync writes the older pages of cs on a context detached from the
// request, so the worker keeps going after the response that started it. A
// failure leaves the mailbox marked syncing, so the next list request restarts
// it; both failures are logged at error because a broken pass is a degraded
// folder, not a message the app carried on with, and a silent return would hide
// a folder truncated at page 1.
func (s *CachedMessageStore) fillColdSync(ctx context.Context, q MessageQuery, cs *imap.ColdSync) {
	bg, cancel := context.WithTimeout(context.WithoutCancel(ctx), backgroundSyncTimeout)
	defer cancel()
	lease, err := s.leases.Acquire(bg, q.Username, q.Password)
	if err != nil {
		s.logger().ErrorContext(bg, "background folder fill could not acquire a connection",
			"user_id", q.UserID, "mailbox", q.Mailbox, "error", err)
		return
	}
	defer lease.Release()
	for {
		if _, done, err := s.syncer.FillColdSync(bg, lease, cs); err != nil {
			s.logger().ErrorContext(bg, "background folder fill failed",
				"user_id", q.UserID, "mailbox", q.Mailbox, "error", err)
			return
		} else if done {
			return
		}
	}
}

// logger is the store's logger, defaulting when the store was built as a bare
// value (as the read-path tests do): a sync failure must never be silent, so a
// store with no logger of its own still reports one.
func (s *CachedMessageStore) logger() *slog.Logger {
	if s.log == nil {
		return slog.Default()
	}
	return s.log
}

// envelopeWriter adapts the ticket-13 envelope repository to the Syncer's
// EnvelopeWriter seam.
type envelopeWriter struct{ repo cache.EnvelopeStore }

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

// UpsertBatch stores a whole fetched page in one transaction.
func (w envelopeWriter) UpsertBatch(ctx context.Context, records []imap.EnvelopeRecord) error {
	batch := make([]cache.Envelope, 0, len(records))
	for _, r := range records {
		batch = append(batch, cache.Envelope{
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
	return w.repo.UpsertBatch(ctx, batch)
}

// DeleteMailbox drops every cached envelope for a mailbox, so a rebuild or a
// UIDVALIDITY change cannot leave rows keyed to a stale UIDVALIDITY.
func (w envelopeWriter) DeleteMailbox(ctx context.Context, userID int64, mailbox string) (int64, error) {
	return w.repo.DeleteMailbox(ctx, userID, mailbox)
}

// indexWriter adapts the ticket-13 index repository to the Syncer's IndexStore
// seam.
type indexWriter struct{ repo cache.IndexStore }

// Update records a mailbox's sync bookkeeping in the mailbox index.
func (w indexWriter) Update(ctx context.Context, s imap.MailboxState) error {
	return w.repo.Update(ctx, cache.MailboxState{
		UserID:        s.UserID,
		Mailbox:       s.Mailbox,
		UIDValidity:   s.UIDValidity,
		UIDNext:       s.UIDNext,
		HighestModSeq: s.HighestModSeq,
		Exists:        s.Exists,
		Syncing:       s.Syncing,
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
		Syncing:       s.Syncing,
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
			Snippet:       e.Snippet,
			Date:          date,
			Size:          e.Size,
			Unread:        e.Flags&imap.FlagSeen == 0,
			Flagged:       e.Flags&imap.FlagFlagged != 0,
			HasAttachment: env.HasAttachment,
		})
	}
	return out, nil
}

// mailMessagesFromFolders is mailMessages for a search that spans folders: each
// row also carries the mailbox the cache found it in, so the search page can
// label the folder and link the message inside it. mailMessages emits exactly
// one message per row, and the length check keeps that pairing honest rather
// than mislabelling rows if it ever changes.
func mailMessagesFromFolders(rows []cache.Envelope) ([]MailMessage, error) {
	msgs, err := mailMessages(rows)
	if err != nil {
		return nil, err
	}
	if len(msgs) != len(rows) {
		return nil, fmt.Errorf("cross-folder search decoded %d rows into %d messages", len(rows), len(msgs))
	}
	for i := range msgs {
		msgs[i].Folder = rows[i].Mailbox
	}
	return msgs, nil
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
	lease, err := s.leases.Acquire(ctx, q.Username, q.Password)
	if err != nil {
		return err
	}
	defer lease.Release()
	_, err = imap.NewDeleter(s.envelopes, s.index).DeleteMany(ctx, lease, q.UserID, q.Mailbox, []goimap.UID{goimap.UID(q.UID)})
	return err
}

// ForgetMessage drops the cached row of one message the server no longer holds,
// through the same DropExpunged machinery a delete, a move and the draft path
// use rather than a second deletion route. The list reads the envelope cache, so
// dropping the row is what stops the folder listing a message that cannot be
// opened; a warm folder never re-validates, so a ghost created by another
// client's expunge would otherwise stay listed until the folder went cold. The
// row is keyed by the folder's cached UIDVALIDITY, read here because the open
// that found the ghost failed before it could report one.
func (s *CachedMessageStore) ForgetMessage(ctx context.Context, userID int64, mailbox string, uid uint32) error {
	state, err := s.index.Get(ctx, userID, mailbox)
	if errors.Is(err, cache.ErrNotFound) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("forget message %q uid %d: read mailbox state: %w", mailbox, uid, err)
	}
	return imap.DropExpunged(ctx, s.envelopes, s.index, userID, mailbox, state.UIDValidity, []goimap.UID{goimap.UID(uid)})
}

// ForgetDrafts drops the cached rows of the drafts a compose save or a send
// expunged on the server, and subtracts them from the folder's cached count. The
// draft path expunges by UID EXPUNGE outside the Deleter, so it has to say what
// it removed; without this the \Drafts list keeps showing the saved-then-sent
// draft, and opening that ghost answers "message not found" (Drafts uid 67 on the
// reference instance, still listed against a server-side EXISTS of 0).
func (s *CachedMessageStore) ForgetDrafts(ctx context.Context, userID int64, expunge imap.DraftExpunge) error {
	if expunge.Empty() {
		return nil
	}
	return imap.DropExpunged(ctx, s.envelopes, s.index, userID, expunge.Folder, expunge.UIDValidity, expunge.UIDs)
}

// SetFlagged sets or clears \Flagged on one message through the internal/imap
// Flagger, which issues UID STORE and updates the cached flag bit so the list
// reflects the star without a resync.
func (s *CachedMessageStore) SetFlagged(ctx context.Context, q MessageOpenQuery, flagged bool) error {
	lease, err := s.leases.Acquire(ctx, q.Username, q.Password)
	if err != nil {
		return err
	}
	defer lease.Release()
	return imap.NewFlagger(s.envelopes).SetFlagged(ctx, lease, q.UserID, q.Mailbox, q.UID, flagged)
}

// SetFlaggedMany sets or clears \Flagged on a whole selection through the
// internal/imap Flagger, which issues one UID STORE for the set and updates
// every cached flag bit in one write, so the list shows the new state for all of
// them without a resync. The count is the cached rows the write matched, so a
// UID that vanished before the request is not reported as flagged.
func (s *CachedMessageStore) SetFlaggedMany(ctx context.Context, q BulkQuery, flagged bool) (int, error) {
	lease, err := s.leases.Acquire(ctx, q.Username, q.Password)
	if err != nil {
		return 0, err
	}
	defer lease.Release()
	n, err := imap.NewFlagger(s.envelopes).SetFlaggedMany(ctx, lease, q.UserID, q.Mailbox, q.UIDs, flagged)
	if err != nil {
		return 0, err
	}
	return int(n), nil
}

// DeleteMany expunges a whole selection through the internal/imap Deleter: one
// UID STORE, one UID EXPUNGE (or the search-diff fallback), and the cached rows
// of every message that left the mailbox dropped. The list reads that same
// cache, so the deleted rows are gone on the next render.
func (s *CachedMessageStore) DeleteMany(ctx context.Context, q BulkQuery) (mailbox.DeleteResult, error) {
	lease, err := s.leases.Acquire(ctx, q.Username, q.Password)
	if err != nil {
		return mailbox.DeleteResult{}, err
	}
	defer lease.Release()
	uids := make([]goimap.UID, len(q.UIDs))
	for i, uid := range q.UIDs {
		uids[i] = goimap.UID(uid)
	}
	deleted, err := imap.NewDeleter(s.envelopes, s.index).DeleteMany(ctx, lease, q.UserID, q.Mailbox, uids)
	if err != nil {
		return mailbox.DeleteResult{}, err
	}
	return mailbox.DeleteResult{Expunged: uidsOf(deleted.Expunged)}, nil
}

// MoveMany moves a whole selection through the internal/imap Mover: one UID MOVE
// for the set, the moved rows dropped from the source's cache, and the
// destination's index row invalidated so its next open cold-syncs and learns the
// UIDs the server assigned. A move that succeeded but could not invalidate the
// destination reports both, so the caller can say what moved and that the
// destination still needs a refresh.
//
// The Mover's cache-cleanup warnings go to the default logger: this adapter has
// none of its own, and the warnings are the only signal that a source row
// outlived its message until the next sync reconciles it.
func (s *CachedMessageStore) MoveMany(ctx context.Context, q BulkQuery, dest string) (mailbox.MoveResult, error) {
	lease, err := s.leases.Acquire(ctx, q.Username, q.Password)
	if err != nil {
		return mailbox.MoveResult{}, err
	}
	defer lease.Release()
	moved, err := imap.NewMover(s.envelopes, s.index, slog.Default()).Move(ctx, lease, q.UserID, q.Mailbox, q.UIDs, dest)
	result := mailbox.MoveResult{
		Moved:      uidsOf(moved.Moved),
		DestUIDs:   uidsOf(moved.DestUIDs),
		MessageIDs: moved.MessageIDs,
	}
	if err != nil {
		if errors.Is(err, imap.ErrMoveUnsupported) {
			// Hand the handler the app-level refusal; it wraps the transport one,
			// so a caller may compare against either.
			return result, fmt.Errorf("server: move %q to %q: %w", q.Mailbox, dest, mailbox.ErrMoveUnsupported)
		}
		return result, err
	}
	return result, nil
}

// uidsOf is the plain numbers a handler-facing result carries, or nil when
// there are none: the IMAP layer reports UIDs as its own type, and a handler
// has no business naming it.
func uidsOf(uids []goimap.UID) []uint32 {
	if len(uids) == 0 {
		return nil
	}
	out := make([]uint32, len(uids))
	for i, uid := range uids {
		out[i] = uint32(uid)
	}
	return out
}

// MoveBack moves the messages a completed move put in u.Mailbox back into
// u.Origin through the internal/imap Mover: one UID MOVE addressed by the
// destination UIDs the server reported, or, without COPYUID, by the Message-IDs
// the move captured. The cache bookkeeping runs the other way — the destination's
// moved rows are dropped and the origin's index is invalidated — so undoing a
// move leaves both folders consistent without either being re-synced.
func (s *CachedMessageStore) MoveBack(ctx context.Context, u UndoMove) error {
	lease, err := s.leases.Acquire(ctx, u.Username, u.Password)
	if err != nil {
		return err
	}
	defer lease.Release()
	uids := make([]goimap.UID, len(u.UIDs))
	for i, uid := range u.UIDs {
		uids[i] = goimap.UID(uid)
	}
	_, err = imap.NewMover(s.envelopes, s.index, slog.Default()).MoveBack(ctx, lease, u.UserID, u.Mailbox, uids, u.MessageIDs, u.Origin)
	return err
}

// Compile-time proof the adapter satisfies the seams.
var _ MessageStore = (*CachedMessageStore)(nil)
var _ MessageActions = (*CachedMessageStore)(nil)
var _ BulkActions = (*CachedMessageStore)(nil)
var _ UndoMover = (*CachedMessageStore)(nil)
