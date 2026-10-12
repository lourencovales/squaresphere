package imap

import (
	"context"
	"fmt"

	"github.com/emersion/go-imap/v2"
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
func (c *Conn) ReplaceDraft(ctx context.Context, raw []byte, marker string) error {
	folder, ok := c.specialUseFolder(ctx, SpecialUseDrafts)
	if !ok {
		return fmt.Errorf("imap: no \\Drafts folder discovered")
	}
	if _, err := c.Select(ctx, folder); err != nil {
		return fmt.Errorf("imap: select drafts %q: %w", folder, err)
	}
	if err := c.deleteMarkedDrafts(marker); err != nil {
		return err
	}
	return c.appendDraft(folder, raw)
}

// DeleteDraft selects the account's \Drafts special-use folder and expunges
// every message carrying DraftMarkerHeader == marker, without appending a
// replacement. It is the send path's counterpart to ReplaceDraft: once the
// message has been sent, the saved draft must go. An account with no \Drafts
// folder has no draft to clear, so it is not an error.
func (c *Conn) DeleteDraft(ctx context.Context, marker string) error {
	folder, ok := c.specialUseFolder(ctx, SpecialUseDrafts)
	if !ok {
		return nil
	}
	if _, err := c.Select(ctx, folder); err != nil {
		return fmt.Errorf("imap: select drafts %q: %w", folder, err)
	}
	return c.deleteMarkedDrafts(marker)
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

// deleteMarkedDrafts expunges every message in the selected mailbox whose
// DraftMarkerHeader equals marker. UID EXPUNGE (UIDPLUS) limits the expunge to
// exactly the marked messages, so an unrelated \Deleted flag is left alone.
func (c *Conn) deleteMarkedDrafts(marker string) error {
	criteria := &imap.SearchCriteria{
		Header: []imap.SearchCriteriaHeaderField{{Key: DraftMarkerHeader, Value: marker}},
	}
	var uids []imap.UID
	if err := c.runCommand(func() error {
		data, err := c.client.c.UIDSearch(criteria, nil).Wait()
		if err != nil {
			return err
		}
		uids = data.AllUIDs()
		return nil
	}); err != nil {
		return fmt.Errorf("imap: search previous drafts: %w", err)
	}
	if len(uids) == 0 {
		return nil
	}
	set := imap.UIDSetNum(uids...)
	if err := c.runCommand(func() error {
		return c.client.c.Store(set, &imap.StoreFlags{
			Op:     imap.StoreFlagsAdd,
			Flags:  []imap.Flag{imap.FlagDeleted},
			Silent: true,
		}, nil).Close()
	}); err != nil {
		return fmt.Errorf("imap: mark previous drafts deleted: %w", err)
	}
	if err := c.runCommand(func() error { return c.client.c.UIDExpunge(set).Close() }); err != nil {
		return fmt.Errorf("imap: expunge previous drafts: %w", err)
	}
	return nil
}

// appendDraft APPENDs raw to folder with the \Draft flag.
func (c *Conn) appendDraft(folder string, raw []byte) error {
	if err := c.appendTo(folder, raw, imap.FlagDraft); err != nil {
		return fmt.Errorf("imap: append draft to %q: %w", folder, err)
	}
	return nil
}

// appendTo APPENDs raw to folder with flags. The exchange runs under the pool's
// command timeout so a stalled server cannot hang the caller.
func (c *Conn) appendTo(folder string, raw []byte, flags ...imap.Flag) error {
	return c.runCommand(func() error {
		cmd := c.client.c.Append(folder, int64(len(raw)), &imap.AppendOptions{Flags: flags})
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

// runCommand runs fn, a blocking IMAP exchange, under the pool's command
// timeout so a stalled server cannot hang the caller.
func (c *Conn) runCommand(fn func() error) error {
	return boundedWait(context.Background(), c.pool.commandTimeout, c.client, fn)
}
