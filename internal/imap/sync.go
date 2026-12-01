// This file implements mailbox sync: the cold initial sync that pages every
// message's list metadata into the envelope cache, and the reopen path that
// decides through the validation ladder how much of that cache survives. Neither
// path fetches a message body — a list is served entirely from the header fetch.
//
// The persistence it writes through is taken as the narrow EnvelopeWriter and
// IndexStore seams, so the protocol package stays free of Postgres types and
// tests can inject fakes. internal/cache's repositories are adapted to these
// interfaces by the caller (see NewSyncer).
package imap

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"time"

	goimap "github.com/emersion/go-imap/v2"
	"github.com/emersion/go-imap/v2/imapclient"
)

// DefaultSyncPageSize is the number of message rows sync fetches per page when
// the caller does not choose one.
const DefaultSyncPageSize = 50

// FetchedMessage is one message's list metadata as decoded from a UID FETCH. It
// carries no body content.
type FetchedMessage struct {
	UID          goimap.UID
	Flags        int32
	ModSeq       uint64
	Size         int64
	InternalDate time.Time
	Envelope     []byte // JSONB document for envelope_cache.envelope
	// DecodeErr is non-empty when the message's header block would not parse and
	// was salvaged: it describes what was dropped. It is a fact recorded about a
	// degraded message, not a fetch failure — the message still yields a row.
	DecodeErr string
}

// DecodeStateDegraded is the envelope_cache.decode_state value of a row whose
// header block had to be salvaged. Zero means the block parsed as it stood.
const DecodeStateDegraded int16 = 1

// EnvelopeRecord is one envelope_cache row sync writes: the message key, its
// decoded list metadata and the flag bitmask.
type EnvelopeRecord struct {
	UserID       int64
	Mailbox      string
	UIDValidity  uint32
	UID          uint32
	Flags        int32
	Envelope     []byte
	ModSeq       uint64
	Size         int64
	InternalDate time.Time
	// DecodeState, DecodeErr and DecodeAttempts record a degraded decode: the
	// state is DecodeStateDegraded, the error says what was dropped, and the
	// attempt count says the row is the product of a decode that did not fully
	// succeed (0 means a readable message). The store keeps a recorded mark
	// across a later write that carries none, so a resync cannot erase it.
	DecodeState    int16
	DecodeErr      string
	DecodeAttempts int32
}

// MailboxState is the mailbox_index bookkeeping sync records once a cold sync
// completes: the values the validation ladder compares against on reconnect.
type MailboxState struct {
	UserID        int64
	Mailbox       string
	UIDValidity   uint32
	UIDNext       uint32
	HighestModSeq uint64
	Exists        uint32
	// Syncing is true while a progressive cold sync is still filling older
	// pages. A syncing mailbox has a partial cache: a reopen rebuilds it rather
	// than trusting the ladder's valid/patch rungs, and a list serves it with a
	// progress signal rather than the not-yet-synced sentinel.
	Syncing bool
}

// EnvelopeWriter persists message list metadata. internal/cache's
// EnvelopeRepository is the production store; the caller adapts it to this
// narrow seam.
type EnvelopeWriter interface {
	Upsert(ctx context.Context, record EnvelopeRecord) error
	// UpsertBatch persists a whole fetched page in one transaction, issuing the
	// same per-row conflict handling as Upsert. Cold sync uses it so the cost of
	// populating a mailbox is one commit per page, not one per message. An empty
	// slice is a no-op.
	UpsertBatch(ctx context.Context, records []EnvelopeRecord) error
	// DeleteMailbox removes every cached envelope for (userID, mailbox) and
	// returns the number deleted. Sync calls it before a rebuild and after a
	// UIDVALIDITY change, so a row never outlives the UIDVALIDITY it was keyed
	// to.
	DeleteMailbox(ctx context.Context, userID int64, mailbox string) (int64, error)
}

// ErrNotIndexed reports that a mailbox has no index row yet, so sync must treat
// it as a first, cold sync. internal/cache maps its ErrNotFound to this value.
var ErrNotIndexed = errors.New("imap: mailbox not indexed")

// IndexStore reads and writes a mailbox's sync bookkeeping: the values the
// validation ladder compares on reconnect.
type IndexStore interface {
	Get(ctx context.Context, userID int64, mailbox string) (MailboxState, error)
	Update(ctx context.Context, state MailboxState) error
}

// MailboxConn is the connection sync runs on: the subset of Conn (and thus
// Lease) that listing a mailbox, paging its metadata and patching its changes
// needs. It is an interface so sync can be unit-tested without a server.
type MailboxConn interface {
	Select(ctx context.Context, mailbox string) (*goimap.SelectData, error)
	ListUIDs(ctx context.Context) ([]goimap.UID, error)
	FetchListMetadata(uids []goimap.UID) ([]FetchedMessage, error)
	// FetchChangedListMetadata fetches list metadata for every message whose
	// mod-sequence is greater than since, via CONDSTORE's CHANGEDSINCE. It is
	// the patch path's only fetch, so only changed messages cross the wire.
	FetchChangedListMetadata(since uint64) ([]FetchedMessage, error)
}

// SyncBranch is the rung of the validation ladder a sync took, so a caller and
// its tests can tell whether work was skipped, patched, rebuilt or wiped.
type SyncBranch int

const (
	// BranchRebuild re-fetched the whole mailbox: no usable prior index existed,
	// or the UIDNEXT/EXISTS bookkeeping could not be patched.
	BranchRebuild SyncBranch = iota
	// BranchValid left the cache untouched: HIGHESTMODSEQ was unchanged.
	BranchValid
	// BranchPatch applied the CONDSTORE CHANGEDSINCE delta: no message had been
	// expunged, so only messages whose state changed were fetched.
	BranchPatch
	// BranchWipe cleared the mailbox after its UIDVALIDITY changed, then rebuilt.
	BranchWipe
)

// String renders the branch for logs and test failures.
func (b SyncBranch) String() string {
	switch b {
	case BranchRebuild:
		return "rebuild"
	case BranchValid:
		return "valid"
	case BranchPatch:
		return "patch"
	case BranchWipe:
		return "wipe"
	default:
		return fmt.Sprintf("SyncBranch(%d)", int(b))
	}
}

// SyncResult summarises a completed sync.
type SyncResult struct {
	// UIDValidity is the mailbox's UIDVALIDITY when it was synced.
	UIDValidity uint32
	// Exists is the message count the server reported.
	Exists uint32
	// Cached is the number of envelope rows written by this sync.
	Cached int
	// Branch is the validation-ladder branch this sync took.
	Branch SyncBranch
	// Rung is the ladder condition that decided Branch. It is RungNoIndex for a
	// cold sync, which has no cached index to validate.
	Rung Rung
}

// Syncer runs syncs of a mailbox through the injected cache seams.
type Syncer struct {
	envelopes EnvelopeWriter
	index     IndexStore
	logger    *slog.Logger
}

// NewSyncer returns a Syncer that writes message metadata through envelopes and
// mailbox bookkeeping through index. Its log records go to slog.Default();
// NewSyncerWithLogger sends them elsewhere.
func NewSyncer(envelopes EnvelopeWriter, index IndexStore) *Syncer {
	return NewSyncerWithLogger(envelopes, index, slog.Default())
}

// NewSyncerWithLogger is NewSyncer with an explicit logger.
func NewSyncerWithLogger(envelopes EnvelopeWriter, index IndexStore, logger *slog.Logger) *Syncer {
	return &Syncer{envelopes: envelopes, index: index, logger: logger}
}

// logLadderBranch records which rung of the validation ladder the sync took. A
// miss — a rebuild or a wipe — costs a whole mailbox of fetches, so it is the one
// line per folder an operator sees at info; the cheap rungs (valid, patch) are a
// per-folder re-validate and stay at debug, where per-entry work belongs.
func (s *Syncer) logLadderBranch(ctx context.Context, userID int64, mailbox string, branch SyncBranch, rung Rung, hasIndex bool) {
	level := slog.LevelDebug
	switch branch {
	case BranchRebuild, BranchWipe:
		level = slog.LevelInfo
	}
	s.logger.Log(ctx, level, "imap: sync ladder branch",
		"user_id", userID, "mailbox", mailbox, "branch", branch, "rung", rung, "indexed", hasIndex)
}

// SyncPlan is the validation ladder's verdict for one mailbox together with the
// state it was decided from. Plan returns it without fetching or writing
// anything, so a caller can tell how much work the branch implies before any of
// it runs: a valid or patch branch finishes inside a request, while a rebuild is
// a whole-mailbox fetch that belongs to the progressive path.
type SyncPlan struct {
	// Branch is the ladder's verdict for this mailbox.
	Branch SyncBranch
	// Rung names the condition that decided Branch.
	Rung Rung
	prev MailboxState
	sel  *goimap.SelectData
}

// Plan selects mailbox and applies the validation ladder: one SELECT and one
// index read, no fetch and no write. conn is borrowed and never released.
func (s *Syncer) Plan(ctx context.Context, conn MailboxConn, userID int64, mailbox string) (SyncPlan, error) {
	sel, err := conn.Select(ctx, mailbox)
	if err != nil {
		return SyncPlan{}, fmt.Errorf("imap: sync %q: select: %w", mailbox, err)
	}
	prev, err := s.index.Get(ctx, userID, mailbox)
	if err != nil && !errors.Is(err, ErrNotIndexed) {
		return SyncPlan{}, fmt.Errorf("imap: sync %q: read index: %w", mailbox, err)
	}
	hasIndex := err == nil

	branch, rung := BranchRebuild, RungNoIndex
	if hasIndex {
		branch, rung = chooseBranch(prev, sel)
	}
	s.logLadderBranch(ctx, userID, mailbox, branch, rung, hasIndex)
	return SyncPlan{Branch: branch, Rung: rung, prev: prev, sel: sel}, nil
}

// Execute carries out plan on conn, which must be the connection the plan was
// made on: the branch was decided from that connection's SELECT data. A rebuild
// or wipe fills the whole mailbox on ctx, so a caller that must not pay for it
// uses StartColdSync/FillColdSync instead and lets the ladder's Plan decide
// whether to.
func (s *Syncer) Execute(ctx context.Context, conn MailboxConn, userID int64, mailbox string, pageSize int, plan SyncPlan) (SyncResult, error) {
	if pageSize <= 0 {
		pageSize = DefaultSyncPageSize
	}

	switch plan.Branch {
	case BranchValid:
		// Nothing changed, but refresh EXISTS/UIDNEXT so the index stays current.
		if err := s.index.Update(ctx, stateFrom(userID, mailbox, plan.sel)); err != nil {
			return SyncResult{}, fmt.Errorf("imap: sync %q: update index: %w", mailbox, err)
		}
		return SyncResult{
			UIDValidity: plan.sel.UIDValidity, Exists: plan.sel.NumMessages,
			Branch: BranchValid, Rung: plan.Rung,
		}, nil
	case BranchPatch:
		return s.patch(ctx, conn, userID, mailbox, plan.sel, plan.prev)
	}

	// Rebuild and wipe both re-fetch the whole mailbox; they differ only in
	// why. startColdSync clears the cache first so stale rows never survive:
	// not rows cached under the old UIDVALIDITY, and not rows a prior cold sync
	// left behind if it crashed before recording its index row.
	cs, err := s.startColdSync(ctx, conn, userID, mailbox, pageSize, plan.Branch, plan.sel)
	if err != nil {
		return SyncResult{}, err
	}
	for !cs.complete {
		if _, _, err := s.FillColdSync(ctx, conn, cs); err != nil {
			return SyncResult{}, err
		}
	}
	return SyncResult{
		UIDValidity: cs.uidValidity, Exists: cs.exists, Cached: cs.cached,
		Branch: cs.branch, Rung: plan.Rung,
	}, nil
}

// Sync brings the envelope cache for mailbox in line with the server, choosing
// how much work to do with the validation ladder. On a first sync (no index
// row) it rebuilds cold; on a reopen it may leave the cache valid, patch only
// the CONDSTORE delta, wipe after a UIDVALIDITY change, or rebuild. Only the
// patch and rebuild branches fetch anything, and a message body is never
// fetched.
//
// Sync is Plan followed by Execute, on this context throughout: a caller that
// must not pay for a rebuild on its own context calls Plan first and hands the
// rebuild to the progressive cold-sync path instead.
//
// conn is borrowed; the caller owns it and must Release it. Sync never closes or
// re-acquires it.
func (s *Syncer) Sync(ctx context.Context, conn MailboxConn, userID int64, mailbox string, pageSize int) (SyncResult, error) {
	plan, err := s.Plan(ctx, conn, userID, mailbox)
	if err != nil {
		return SyncResult{}, err
	}
	return s.Execute(ctx, conn, userID, mailbox, pageSize, plan)
}

// ColdSync is a progressive cold sync of one mailbox. StartColdSync writes the
// newest page and returns a ColdSync positioned before the remaining, older
// pages, which FillColdSync writes one at a time. It lets a list render page 1
// from a partial cache before the whole mailbox is populated, while a
// background worker finishes the rest.
type ColdSync struct {
	userID        int64
	mailbox       string
	branch        SyncBranch
	uidValidity   uint32
	uidNext       uint32
	highestModSeq uint64
	exists        uint32
	uids          []goimap.UID
	pageSize      int
	nextStart     int
	cached        int
	complete      bool
}

// Done reports whether every page has been written and the mailbox index is
// marked complete.
func (cs *ColdSync) Done() bool { return cs.complete }

// Exists is the message count the server reported when the cold sync started.
func (cs *ColdSync) Exists() uint32 { return cs.exists }

// Cached is the number of envelope rows this cold sync has written so far.
func (cs *ColdSync) Cached() int { return cs.cached }

// StartColdSync begins a progressive cold sync: it wipes any cached rows for
// mailbox, records the mailbox as syncing, then fetches and batch-writes the
// newest page (ListUIDs is newest-first, so this is its head). It returns a
// ColdSync to advance through the older pages with FillColdSync; when the whole
// mailbox fits one page, the returned ColdSync is already Done.
//
// A mailbox left "syncing" by a crashed worker is rebuilt from the start.
func (s *Syncer) StartColdSync(ctx context.Context, conn MailboxConn, userID int64, mailbox string, pageSize int, branch SyncBranch) (*ColdSync, error) {
	sel, err := conn.Select(ctx, mailbox)
	if err != nil {
		return nil, fmt.Errorf("imap: sync %q: select: %w", mailbox, err)
	}
	return s.startColdSync(ctx, conn, userID, mailbox, pageSize, branch, sel)
}

// startColdSync is StartColdSync taking SELECT data the caller already fetched,
// so the synchronous ladder does not issue a second SELECT.
//
// The two index writes are ordered so the cache never describes a complete
// folder over no rows: the folder is marked syncing first, then its rows are
// wiped. A reader between the two sees "syncing" and, because a failure after
// the mark leaves it set, the next request re-enters the progressive path
// instead of trusting an index whose rows are gone.
func (s *Syncer) startColdSync(ctx context.Context, conn MailboxConn, userID int64, mailbox string, pageSize int, branch SyncBranch, sel *goimap.SelectData) (*ColdSync, error) {
	if pageSize <= 0 {
		pageSize = DefaultSyncPageSize
	}
	cs := &ColdSync{
		userID:        userID,
		mailbox:       mailbox,
		branch:        branch,
		uidValidity:   sel.UIDValidity,
		uidNext:       uint32(sel.UIDNext),
		highestModSeq: sel.HighestModSeq,
		exists:        sel.NumMessages,
		pageSize:      pageSize,
	}
	// Record the mailbox as syncing before the wipe, so a reader in the gap sees
	// a partial cache (and a progress signal) rather than a complete folder over
	// no rows. Every failure below returns with the mark still set.
	if err := s.index.Update(ctx, cs.state(true)); err != nil {
		return nil, fmt.Errorf("imap: sync %q: mark syncing: %w", mailbox, err)
	}
	if _, err := s.envelopes.DeleteMailbox(ctx, userID, mailbox); err != nil {
		return nil, fmt.Errorf("imap: sync %q: wipe cache: %w", mailbox, err)
	}
	uids, err := conn.ListUIDs(ctx)
	if err != nil {
		return nil, fmt.Errorf("imap: sync %q: list uids: %w", mailbox, err)
	}
	cs.uids = uids
	if _, _, err := s.writeNextPage(ctx, conn, cs); err != nil {
		return nil, err
	}
	return cs, nil
}

// FillColdSync writes the next older page of cs and reports whether the whole
// mailbox is now populated. conn may be a different connection from the one
// StartColdSync used, so the caller can run the fill on a detached background
// lease. On the final page it marks the mailbox index complete.
func (s *Syncer) FillColdSync(ctx context.Context, conn MailboxConn, cs *ColdSync) (int, bool, error) {
	if cs.complete {
		return 0, true, nil
	}
	return s.writeNextPage(ctx, conn, cs)
}

// writeNextPage fetches and batch-writes the page of uids at cs.nextStart,
// advancing the cursor. When the mailbox is exhausted it records the index as
// complete and marks cs done.
func (s *Syncer) writeNextPage(ctx context.Context, conn MailboxConn, cs *ColdSync) (int, bool, error) {
	if err := ctx.Err(); err != nil {
		return 0, false, err
	}
	if cs.nextStart >= len(cs.uids) {
		if err := s.index.Update(ctx, cs.state(false)); err != nil {
			return 0, false, fmt.Errorf("imap: sync %q: complete index: %w", cs.mailbox, err)
		}
		cs.complete = true
		return 0, true, nil
	}

	end := min(cs.nextStart+cs.pageSize, len(cs.uids))
	pageUIDs := cs.uids[cs.nextStart:end]
	hasNext := end < len(cs.uids)
	// Fetch one past the page: a lookahead UID proves another page follows.
	window := pageUIDs
	if hasNext {
		window = cs.uids[cs.nextStart : end+1]
	}
	fetched, err := conn.FetchListMetadata(window)
	if err != nil {
		return 0, false, fmt.Errorf("imap: sync %q: fetch uids %d..%d: %w", cs.mailbox, window[0], window[len(window)-1], err)
	}
	// The server answers in ascending UID order, not the requested order, so
	// write exactly the page's UIDs and ignore the lookahead's row.
	pageSet := goimap.UIDSetNum(pageUIDs...)
	records := make([]EnvelopeRecord, 0, len(pageUIDs))
	for _, m := range fetched {
		if !pageSet.Contains(m.UID) {
			continue
		}
		records = append(records, envelopeRecord(cs.userID, cs.mailbox, cs.uidValidity, m))
	}
	if err := s.envelopes.UpsertBatch(ctx, records); err != nil {
		return 0, false, fmt.Errorf("imap: sync %q: cache uids %d..%d: %w", cs.mailbox, pageUIDs[0], pageUIDs[len(pageUIDs)-1], err)
	}
	for _, r := range records {
		s.logDegradedDecode(ctx, cs.mailbox, r, slog.LevelWarn)
	}
	cs.cached += len(records)
	cs.nextStart = end
	if hasNext {
		return len(records), false, nil
	}
	if err := s.index.Update(ctx, cs.state(false)); err != nil {
		return 0, false, fmt.Errorf("imap: sync %q: complete index: %w", cs.mailbox, err)
	}
	cs.complete = true
	return len(records), true, nil
}

// state maps the cold sync's captured SELECT data to an index row, with the
// syncing marker set for as long as older pages remain.
func (cs *ColdSync) state(syncing bool) MailboxState {
	return MailboxState{
		UserID:        cs.userID,
		Mailbox:       cs.mailbox,
		UIDValidity:   cs.uidValidity,
		UIDNext:       cs.uidNext,
		HighestModSeq: cs.highestModSeq,
		Exists:        cs.exists,
		Syncing:       syncing,
	}
}

// logDegradedDecode records one message whose header block had to be salvaged.
// A rebuild wipes the mailbox's rows before it writes, so a degraded row there
// is that row's first decode attempt and warrants the warn tier: the one line
// that says this folder carries a message the app could not fully read. The
// patch path cannot tell a first attempt from a repeat without reading the row
// back, and per-message work belongs at debug anyway, so it logs there — never
// repeating a warning about a folder the operator was already told about.
func (s *Syncer) logDegradedDecode(ctx context.Context, mailbox string, r EnvelopeRecord, level slog.Level) {
	if r.DecodeErr == "" {
		return
	}
	s.logger.Log(ctx, level, "imap: degraded message metadata",
		"user_id", r.UserID, "mailbox", mailbox, "uid", r.UID, "decode_error", r.DecodeErr)
}

// envelopeRecord maps one fetched message to the cache row sync writes.
// envelopeRecord maps one fetched message to the cache row sync writes. A
// message whose header block was salvaged carries the degraded mark, so its row
// records the failure instead of looking like a message with an empty subject.
func envelopeRecord(userID int64, mailbox string, uidValidity uint32, m FetchedMessage) EnvelopeRecord {
	r := EnvelopeRecord{
		UserID:       userID,
		Mailbox:      mailbox,
		UIDValidity:  uidValidity,
		UID:          uint32(m.UID),
		Flags:        m.Flags,
		Envelope:     m.Envelope,
		ModSeq:       m.ModSeq,
		Size:         m.Size,
		InternalDate: m.InternalDate,
	}
	if m.DecodeErr != "" {
		r.DecodeState = DecodeStateDegraded
		r.DecodeErr = m.DecodeErr
		r.DecodeAttempts = 1
	}
	return r
}

// stateFrom maps fresh SELECT data to the mailbox index row sync records.
func stateFrom(userID int64, mailbox string, sel *goimap.SelectData) MailboxState {
	return MailboxState{
		UserID:        userID,
		Mailbox:       mailbox,
		UIDValidity:   sel.UIDValidity,
		UIDNext:       uint32(sel.UIDNext),
		HighestModSeq: sel.HighestModSeq,
		Exists:        sel.NumMessages,
	}
}

// ListUIDs returns every message's UID in the selected mailbox, newest first.
// It prefers server-side SORT (ARRIVAL) when the server advertises SORT, and
// otherwise falls back to UID SEARCH ALL, whose ascending arrival order it
// reverses. Neither path fetches message data. The capability probe is bounded
// by ctx and the pool's command timeout; the SORT or SEARCH it selects is
// bounded by the command timeout alone (Conn.runBounded). A server that answers
// LOGIN and then stalls on CAPABILITY therefore cannot hold the sync that
// borrowed the connection.
func (c *Conn) ListUIDs(ctx context.Context) ([]goimap.UID, error) {
	if sortable, err := c.supportsSort(ctx); err != nil {
		return nil, err
	} else if sortable {
		return c.uidSortByArrival()
	}
	return c.uidSearchAll()
}

// supportsSort reports whether the server advertises the SORT extension. The
// probe is bounded like every other pooled command (see Conn.capability).
func (c *Conn) supportsSort(ctx context.Context) (bool, error) {
	caps, err := c.capability(ctx)
	if err != nil {
		return false, err
	}
	return caps.Has(goimap.CapSort), nil
}

// uidSortByArrival asks the server to sort by arrival, newest first.
func (c *Conn) uidSortByArrival() ([]goimap.UID, error) {
	var nums []uint32
	err := c.runBounded(func() error {
		var serr error
		nums, serr = c.client.c.UIDSort(&imapclient.SortOptions{
			SearchCriteria: new(goimap.SearchCriteria),
			SortCriteria:   []imapclient.SortCriterion{{Key: imapclient.SortKeyArrival, Reverse: true}},
		}).Wait()
		return serr
	})
	if err != nil {
		return nil, fmt.Errorf("imap: sort uids: %w", err)
	}
	uids := make([]goimap.UID, len(nums))
	for i, n := range nums {
		uids[i] = goimap.UID(n)
	}
	return uids, nil
}

// uidSearchAll lists every UID and reverses it into newest-first order, since
// UID SEARCH reports ascending arrival.
func (c *Conn) uidSearchAll() ([]goimap.UID, error) {
	var uids []goimap.UID
	err := c.runBounded(func() error {
		data, serr := c.client.c.UIDSearch(new(goimap.SearchCriteria), &goimap.SearchOptions{ReturnAll: true}).Wait()
		if serr != nil {
			return serr
		}
		uids = data.AllUIDs()
		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("imap: search uids: %w", err)
	}
	slices.Reverse(uids)
	return uids, nil
}

// FetchListMetadata issues one batched UID FETCH for uids and returns each
// message's decoded list metadata. It fetches BODY.PEEK[HEADER.FIELDS (...)]
// plus BODYSTRUCTURE, FLAGS, INTERNALDATE and RFC822.SIZE — never a body — so a
// list never transfers message content. When the server advertises CONDSTORE it
// also fetches MODSEQ, so each envelope row carries a real mod-sequence for the
// incremental ladder; without CONDSTORE the option is left off (the server
// would reject it) and the row keeps a zero modseq, which the ladder treats as
// untrackable and rebuilds from.
func (c *Conn) FetchListMetadata(uids []goimap.UID) ([]FetchedMessage, error) {
	if len(uids) == 0 {
		return nil, nil
	}

	opts := listMetadataOptions()
	// No caller context on this path: the probe is bounded by the pool's command
	// timeout alone, exactly like the FETCH below it (see Conn.runBounded).
	condStore, err := c.supportsCondStore(context.Background())
	if err != nil {
		return nil, fmt.Errorf("imap: fetch list metadata: %w", err)
	}
	opts.ModSeq = condStore

	var bufs []*imapclient.FetchMessageBuffer
	err = c.runBounded(func() error {
		var serr error
		bufs, serr = c.client.c.Fetch(goimap.UIDSetNum(uids...), opts).Collect()
		return serr
	})
	if err != nil {
		return nil, fmt.Errorf("imap: fetch list metadata: %w", err)
	}
	return decodeListMetadata(bufs), nil
}

// listMetadataOptions is the FETCH item set shared by the cold and incremental
// paths: the headers a message list renders, the body structure that decides
// the attachment marker, and the flags, date and size — but no body. Callers
// may add the CONDSTORE items (MODSEQ, CHANGEDSINCE).
func listMetadataOptions() *goimap.FetchOptions {
	return &goimap.FetchOptions{
		UID:           true,
		Flags:         true,
		InternalDate:  true,
		RFC822Size:    true,
		BodyStructure: &goimap.FetchItemBodyStructure{Extended: true},
		BodySection: []*goimap.FetchItemBodySection{{
			Specifier:    goimap.PartSpecifierHeader,
			HeaderFields: listHeaderFields,
			Peek:         true,
		}},
	}
}

// decodeListMetadata turns collected FETCH buffers into list metadata, decoding
// each message's envelope JSON from its header section. A message that cannot be
// decoded is carried with DecodeErr set, so one unreadable message costs its own
// metadata rather than the whole page: only a wire or Collect failure is fatal,
// and that happens before this point.
func decodeListMetadata(bufs []*imapclient.FetchMessageBuffer) []FetchedMessage {
	out := make([]FetchedMessage, 0, len(bufs))
	for _, buf := range bufs {
		envelope, decodeErr := decodeEnvelope(headerBytes(buf), hasAttachment(buf.BodyStructure))
		out = append(out, FetchedMessage{
			UID:          buf.UID,
			Flags:        flagsBitmask(buf.Flags),
			ModSeq:       buf.ModSeq,
			Size:         buf.RFC822Size,
			InternalDate: buf.InternalDate,
			Envelope:     envelope,
			DecodeErr:    decodeErr,
		})
	}
	return out
}

// headerBytes returns the raw header section from a collected FETCH buffer.
func headerBytes(buf *imapclient.FetchMessageBuffer) []byte {
	for _, section := range buf.BodySection {
		if len(section.Bytes) > 0 {
			return section.Bytes
		}
	}
	return nil
}

// runBounded runs fn, which blocks on a server reply, under the pool's command
// timeout so a stalled server cannot hang sync. On timeout the connection is
// closed; the pool reconnects on the next Acquire.
func (c *Conn) runBounded(fn func() error) error {
	return boundedWait(context.Background(), c.pool.commandTimeout, c.client, fn)
}
