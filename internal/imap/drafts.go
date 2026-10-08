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
	folder, ok := c.draftsFolder()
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

// draftsFolder lists the account's mailboxes and returns the name of the one
// with the \Drafts special-use role.
func (c *Conn) draftsFolder() (string, bool) {
	folders, err := c.client.ListFolders()
	if err != nil {
		return "", false
	}
	return findSpecialUseFolder(folders, SpecialUseDrafts)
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
	if err := c.runCommand(func() error {
		cmd := c.client.c.Append(folder, int64(len(raw)), &imap.AppendOptions{Flags: []imap.Flag{imap.FlagDraft}})
		if _, err := cmd.Write(raw); err != nil {
			_ = cmd.Close()
			return err
		}
		if err := cmd.Close(); err != nil {
			return err
		}
		_, err := cmd.Wait()
		return err
	}); err != nil {
		return fmt.Errorf("imap: append draft to %q: %w", folder, err)
	}
	return nil
}

// runCommand runs fn, a blocking IMAP exchange, under the pool's command
// timeout so a stalled server cannot hang the caller.
func (c *Conn) runCommand(fn func() error) error {
	return boundedWait(context.Background(), c.pool.commandTimeout, c.client, fn)
}
