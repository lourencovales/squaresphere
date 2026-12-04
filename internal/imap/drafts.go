package imap

import (
	"context"
	"fmt"

	goimap "github.com/emersion/go-imap/v2"
	"github.com/emersion/go-imap/v2/imapclient"
)

// DraftMarkerHeader is the header the compose UI stamps on every draft it
// saves. Its value is the account name. ReplaceDraft searches for it to find
// and remove the previous draft, so repeated saves do not accumulate copies in
// \Drafts.
const DraftMarkerHeader = "X-Webmail-Draft"

// ReplaceDraft saves raw as the account's sole marker-tagged draft. It resolves
// the \Drafts mailbox through SPECIAL-USE discovery, deletes any message
// carrying marker in DraftMarkerHeader, then appends raw with the \Draft flag.
// The connection is left with \Drafts selected.
//
// Scoping and residual risk: the marker is a plain account name, so it is not
// secret. A message that arrived by mail and was later moved into \Drafts
// carrying this header could be matched and expunged. Two properties keep that
// narrow: a message cannot enter \Drafts without a user action (mail is
// delivered to INBOX, not \Drafts), and both the search and the expunge are
// confined to the selected \Drafts mailbox — the transaction never touches
// INBOX or any other mailbox. Inbound mail therefore cannot be hit without the
// user moving it into \Drafts first. A per-save nonce would remove the
// ambiguity but must be persisted between saves; the app stores no such state,
// so it is deliberately deferred.
func (c *Conn) ReplaceDraft(ctx context.Context, raw []byte, marker string) (DraftExpunge, error) {
	folder, ok := c.specialUseFolder(ctx, SpecialUseDrafts)
	if !ok {
		return DraftExpunge{}, fmt.Errorf("imap: no \\Drafts folder discovered")
	}
	sel, err := c.Select(ctx, folder)
	if err != nil {
		return DraftExpunge{}, fmt.Errorf("imap: select drafts %q: %w", folder, err)
	}
	uids, err := c.deleteMarkedDrafts(ctx, marker)
	if err != nil {
		return DraftExpunge{}, err
	}
	if err := c.appendDraft(ctx, folder, raw); err != nil {
		return DraftExpunge{}, err
	}
	return DraftExpunge{Folder: folder, UIDValidity: sel.UIDValidity, UIDs: uids}, nil
}

// DraftExpunge reports the drafts one draft operation expunged: the \Drafts
// folder they left, that folder's UIDVALIDITY and their UIDs. The caller drops
// the matching envelope-cache rows through DropExpunged, so a draft the app
// saved and then sent leaves no row for a later open to fetch — the row would
// name a message the server no longer has, and the open would answer "message
// not found" for a message the list still shows.
type DraftExpunge struct {
	Folder      string
	UIDValidity uint32
	UIDs        []goimap.UID
}

// Empty reports whether the operation expunged nothing, the case a caller can
// skip the cache write for.
func (e DraftExpunge) Empty() bool { return len(e.UIDs) == 0 }

// DefaultDraftBytes caps how much of a saved draft LoadDraft buffers when the
// caller does not choose a limit. It matches the compose message cap's order of
// magnitude: a draft is one composed message, and reading a pathological one
// whole must not exhaust memory.
const DefaultDraftBytes int64 = 32 << 20

// LoadDraft returns the raw bytes of the account's newest marker-tagged draft,
// nil when the account has none, and an error when the server cannot be asked.
// It is ReplaceDraft's read side: the compose form resumes the draft the last
// save wrote. maxBytes caps the bytes buffered; zero selects DefaultDraftBytes,
// and a draft that fills the cap is reported rather than returned truncated.
func (c *Conn) LoadDraft(ctx context.Context, marker string, maxBytes int64) ([]byte, error) {
	if maxBytes <= 0 {
		maxBytes = DefaultDraftBytes
	}
	folder, ok := c.specialUseFolder(ctx, SpecialUseDrafts)
	if !ok {
		return nil, nil
	}
	if _, err := c.Select(ctx, folder); err != nil {
		return nil, fmt.Errorf("imap: select drafts %q: %w", folder, err)
	}
	uids, err := c.markedDraftUIDs(ctx, marker)
	if err != nil {
		return nil, err
	}
	if len(uids) == 0 {
		return nil, nil
	}
	// A replace leaves exactly one marked draft; if an interrupted save left
	// more, the highest UID is the newest save and so the one to resume.
	raw, err := c.fetchWholeMessage(ctx, uids[len(uids)-1], maxBytes)
	if err != nil {
		return nil, err
	}
	if int64(len(raw)) >= maxBytes {
		return nil, fmt.Errorf("imap: draft exceeds %d bytes", maxBytes)
	}
	return raw, nil
}

// fetchWholeMessage fetches one message's complete RFC 822 bytes, capped at
// maxBytes.
func (c *Conn) fetchWholeMessage(ctx context.Context, uid goimap.UID, maxBytes int64) ([]byte, error) {
	section := &goimap.FetchItemBodySection{
		Peek:    true,
		Partial: &goimap.SectionPartial{Offset: 0, Size: maxBytes},
	}
	bufs, err := boundedValue(ctx, c.pool.commandTimeout, c.client, func() ([]*imapclient.FetchMessageBuffer, error) {
		return c.client.c.Fetch(goimap.UIDSetNum(uid), &goimap.FetchOptions{
			UID:         true,
			BodySection: []*goimap.FetchItemBodySection{section},
		}).Collect()
	})
	if err != nil {
		return nil, fmt.Errorf("imap: fetch draft body: %w", err)
	}
	for _, buf := range bufs {
		for _, s := range buf.BodySection {
			if s.Section.Specifier == goimap.PartSpecifierNone && len(s.Section.Part) == 0 {
				return s.Bytes, nil
			}
		}
	}
	return nil, nil
}

// DeleteDraft selects the account's \Drafts special-use folder and expunges
// every message carrying DraftMarkerHeader == marker, without appending a
// replacement. It is the send path's counterpart to ReplaceDraft: once the
// message has been sent, the saved draft must go. An account with no \Drafts
// folder has no draft to clear, so it is not an error.
func (c *Conn) DeleteDraft(ctx context.Context, marker string) (DraftExpunge, error) {
	folder, ok := c.specialUseFolder(ctx, SpecialUseDrafts)
	if !ok {
		return DraftExpunge{}, nil
	}
	sel, err := c.Select(ctx, folder)
	if err != nil {
		return DraftExpunge{}, fmt.Errorf("imap: select drafts %q: %w", folder, err)
	}
	uids, err := c.deleteMarkedDrafts(ctx, marker)
	if err != nil {
		return DraftExpunge{}, err
	}
	return DraftExpunge{Folder: folder, UIDValidity: sel.UIDValidity, UIDs: uids}, nil
}

// specialUseFolder lists the account's mailboxes and returns the name of the
// one with the given special-use role, resolved through LIST discovery (the
// server's SPECIAL-USE attributes, else the name heuristics).
//
// It goes through the bounded Conn.ListFolders, not the raw client: this runs in
// the draft-save and send paths, so an unbounded LIST here would hang those
// requests on a server that accepts the command and stalls — the same failure
// the folder pane's listing was fixed for.
func (c *Conn) specialUseFolder(ctx context.Context, use SpecialUse) (string, bool) {
	folders, err := c.ListFolders(ctx)
	if err != nil {
		return "", false
	}
	return findSpecialUseFolder(folders, use)
}

// findSpecialUseFolder returns the full name of the first folder with the given
// role, searching the whole tree parent-first.
func findSpecialUseFolder(folders []*Folder, use SpecialUse) (string, bool) {
	for _, f := range folders {
		if f.SpecialUse == use {
			return f.Name, true
		}
		if name, ok := findSpecialUseFolder(f.Children, use); ok {
			return name, true
		}
	}
	return "", false
}

// markedDraftUIDs searches the selected mailbox for messages carrying
// DraftMarkerHeader == marker and returns their UIDs, oldest first. The search
// is bounded by ctx as well as the pool's command timeout, so a compose save the
// browser abandoned stops holding a pooled connection.
func (c *Conn) markedDraftUIDs(ctx context.Context, marker string) ([]goimap.UID, error) {
	criteria := &goimap.SearchCriteria{
		Header: []goimap.SearchCriteriaHeaderField{{Key: DraftMarkerHeader, Value: marker}},
	}
	var uids []goimap.UID
	if err := c.runCommand(ctx, func() error {
		data, err := c.client.c.UIDSearch(criteria, nil).Wait()
		if err != nil {
			return err
		}
		uids = data.AllUIDs()
		return nil
	}); err != nil {
		return nil, fmt.Errorf("imap: search previous drafts: %w", err)
	}
	return uids, nil
}

// deleteMarkedDrafts expunges every message in the selected mailbox whose
// DraftMarkerHeader equals marker. UID EXPUNGE (UIDPLUS) limits the expunge to
// exactly the marked messages, so an unrelated \Deleted flag is left alone.
func (c *Conn) deleteMarkedDrafts(ctx context.Context, marker string) ([]goimap.UID, error) {
	uids, err := c.markedDraftUIDs(ctx, marker)
	if err != nil {
		return nil, err
	}
	if len(uids) == 0 {
		return nil, nil
	}
	set := goimap.UIDSetNum(uids...)
	if err := c.runCommand(ctx, func() error {
		return c.client.c.Store(set, &goimap.StoreFlags{
			Op:     goimap.StoreFlagsAdd,
			Flags:  []goimap.Flag{goimap.FlagDeleted},
			Silent: true,
		}, nil).Close()
	}); err != nil {
		return nil, fmt.Errorf("imap: mark previous drafts deleted: %w", err)
	}
	if err := c.runCommand(ctx, func() error { return c.client.c.UIDExpunge(set).Close() }); err != nil {
		return nil, fmt.Errorf("imap: expunge previous drafts: %w", err)
	}
	return uids, nil
}

// appendDraft APPENDs raw to folder with the \Draft flag.
func (c *Conn) appendDraft(ctx context.Context, folder string, raw []byte) error {
	if err := c.appendTo(ctx, folder, raw, goimap.FlagDraft); err != nil {
		return fmt.Errorf("imap: append draft to %q: %w", folder, err)
	}
	return nil
}

// appendTo APPENDs raw to folder with flags. The exchange runs under ctx and the
// pool's command timeout, so neither a stalled server nor a caller that gave up
// can hold the connection.
func (c *Conn) appendTo(ctx context.Context, folder string, raw []byte, flags ...goimap.Flag) error {
	return c.runCommand(ctx, func() error {
		cmd := c.client.c.Append(folder, int64(len(raw)), &goimap.AppendOptions{Flags: flags})
		if _, err := cmd.Write(raw); err != nil {
			_ = cmd.Close()
			return err
		}
		if err := cmd.Close(); err != nil {
			return err
		}
		_, err := cmd.Wait()
		return err
	})
}

// runCommand runs fn, a blocking IMAP exchange, under ctx and the pool's command
// timeout, whichever ends first. A caller that gave up abandons the command, and
// the connection is discarded rather than pooled (see boundedWait).
func (c *Conn) runCommand(ctx context.Context, fn func() error) error {
	return boundedWait(ctx, c.pool.commandTimeout, c.client, fn)
}
