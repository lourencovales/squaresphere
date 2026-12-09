package server

import (
	"context"
	"testing"

	goimap "github.com/emersion/go-imap/v2"

	"git.assilvestrar.club/lourenco/squaresphere/internal/imap"
)

// The draft path expunges the previous marked draft on the server, so the rows
// that describe it must leave the envelope cache with it: a surviving row puts
// the message in the \Drafts list, and opening it answers "message not found".
// These tests cover the two links of that chain — the store dropping the named
// rows, and each draft operation forwarding what it expunged.

// TestForgetDraftsDropsNamedRowsAndCount proves the store removes exactly the
// rows the expunge named, under the UIDVALIDITY they were cached with, and tells
// the mailbox index the folder shrank by that many messages — the same two
// writes the delete and move paths make through DropExpunged.
func TestForgetDraftsDropsNamedRowsAndCount(t *testing.T) {
	envelopes := &fakeEnvelopes{}
	index := &fakeIndexRepo{}
	store := NewCachedMessageStore(nil, index, envelopes)

	expunge := imap.DraftExpunge{
		Folder:      "Drafts",
		UIDValidity: 1791439469,
		UIDs:        []goimap.UID{67},
	}
	if err := store.ForgetDrafts(t.Context(), 1, expunge); err != nil {
		t.Fatalf("ForgetDrafts: %v", err)
	}

	if len(envelopes.deletedRows) != 1 {
		t.Fatalf("deleted rows = %v, want one", envelopes.deletedRows)
	}
	want := deletedEnvelopeRow{userID: 1, mailbox: "Drafts", uidValidity: 1791439469, uid: 67}
	if got := envelopes.deletedRows[0]; got != want {
		t.Errorf("deleted row = %+v, want %+v", got, want)
	}
	if len(index.expunged) != 1 || index.expunged[0] != (expungedCount{mailbox: "Drafts", n: 1}) {
		t.Errorf("recorded expunges = %v, want one of Drafts/1", index.expunged)
	}
}

// TestForgetDraftsNoopWhenNothingExpunged proves a draft operation that removed
// nothing writes nothing: the store must not delete rows or touch the cached
// count for an expunge that named no messages.
func TestForgetDraftsNoopWhenNothingExpunged(t *testing.T) {
	envelopes := &fakeEnvelopes{}
	index := &fakeIndexRepo{}
	store := NewCachedMessageStore(nil, index, envelopes)

	if err := store.ForgetDrafts(t.Context(), 1, imap.DraftExpunge{Folder: "Drafts"}); err != nil {
		t.Fatalf("ForgetDrafts: %v", err)
	}
	if len(envelopes.deletedRows) != 0 || len(index.expunged) != 0 {
		t.Errorf("empty expunge wrote %v rows and %v counts, want neither",
			envelopes.deletedRows, index.expunged)
	}
}

// TestDiscardDraftForgetsExpungedRows proves the discard path hands the cache the
// user, folder, UIDVALIDITY and UIDs the expunge reported, so the store drops the
// rows under the key they were cached with.
func TestDiscardDraftForgetsExpungedRows(t *testing.T) {
	expunge := imap.DraftExpunge{
		Folder:      "Drafts",
		UIDValidity: 1791439469,
		UIDs:        []goimap.UID{67},
	}
	conn := &forgetDraftConn{expunge: expunge}
	forgetter := &recordingForgetter{}
	saver := &PoolDraftSaver{
		borrower:  forgetBorrower{conn: conn},
		forgetter: forgetter,
	}

	if err := saver.DiscardDraft(t.Context(), 7, "alice", "s3cret"); err != nil {
		t.Fatalf("DiscardDraft: %v", err)
	}
	if len(forgetter.calls) != 1 {
		t.Fatalf("forget calls = %v, want one", forgetter.calls)
	}
	got := forgetter.calls[0]
	if got.userID != 7 {
		t.Errorf("forget userID = %d, want 7", got.userID)
	}
	if got.expunge.Folder != "Drafts" || got.expunge.UIDValidity != 1791439469 || len(got.expunge.UIDs) != 1 || got.expunge.UIDs[0] != 67 {
		t.Errorf("forget expunge = %+v, want Drafts/1791439469/[67]", got.expunge)
	}
	if !conn.discarded {
		t.Error("DiscardDraft did not delete the draft on the connection")
	}
}

// TestSaveDraftForgetsReplacedDraftRows proves a save drops the rows of the draft
// it replaced, not just the send: every save leaves one expunged draft behind.
func TestSaveDraftForgetsReplacedDraftRows(t *testing.T) {
	conn := &forgetDraftConn{expunge: imap.DraftExpunge{
		Folder:      "Drafts",
		UIDValidity: 1791439469,
		UIDs:        []goimap.UID{66},
	}}
	forgetter := &recordingForgetter{}
	saver := &PoolDraftSaver{borrower: forgetBorrower{conn: conn}, forgetter: forgetter}

	if err := saver.SaveDraft(t.Context(), 7, "alice", "s3cret", []byte("Subject: hi")); err != nil {
		t.Fatalf("SaveDraft: %v", err)
	}
	if len(forgetter.calls) != 1 || forgetter.calls[0].expunge.UIDs[0] != 66 {
		t.Fatalf("forget calls = %v, want one naming uid 66", forgetter.calls)
	}
}

// TestFileSentForgetsExpungedDraftRows proves the send path drops the saved
// draft's row after the server-side expunge, so a sent message does not stay in
// the \Drafts list.
func TestFileSentForgetsExpungedDraftRows(t *testing.T) {
	conn := &forgetSentConn{expunge: imap.DraftExpunge{
		Folder:      "Drafts",
		UIDValidity: 1791439469,
		UIDs:        []goimap.UID{67},
	}}
	forgetter := &recordingForgetter{}
	filer := &PoolSentFiler{borrower: forgetSentBorrower{conn: conn}, forgetter: forgetter}

	if err := filer.FileSent(t.Context(), 7, "alice", "s3cret", []byte("raw")); err != nil {
		t.Fatalf("FileSent: %v", err)
	}
	if len(forgetter.calls) != 1 || forgetter.calls[0].userID != 7 {
		t.Fatalf("forget calls = %v, want one for user 7", forgetter.calls)
	}
	if got := forgetter.calls[0].expunge.UIDs; len(got) != 1 || got[0] != 67 {
		t.Errorf("forget expunge uids = %v, want [67]", got)
	}
}

// forgetCall is one recorded Forgetting of an expunge.
type forgetCall struct {
	userID  int64
	expunge imap.DraftExpunge
}

// recordingForgetter records the expunges the draft path hands the cache.
type recordingForgetter struct{ calls []forgetCall }

func (f *recordingForgetter) ForgetDrafts(_ context.Context, userID int64, expunge imap.DraftExpunge) error {
	f.calls = append(f.calls, forgetCall{userID: userID, expunge: expunge})
	return nil
}

// forgetDraftConn is a draft connection whose expunges are what the test says.
type forgetDraftConn struct {
	expunge   imap.DraftExpunge
	discarded bool
}

func (c *forgetDraftConn) ReplaceDraft(context.Context, []byte, string) (imap.DraftExpunge, error) {
	return c.expunge, nil
}

func (c *forgetDraftConn) LoadDraft(context.Context, string, int64) ([]byte, error) {
	return nil, nil
}

func (c *forgetDraftConn) DeleteDraft(context.Context, string) (imap.DraftExpunge, error) {
	c.discarded = true
	return c.expunge, nil
}

func (c *forgetDraftConn) Release() {}

// forgetBorrower hands out the one draft connection the test built.
type forgetBorrower struct{ conn draftConn }

func (b forgetBorrower) Borrow(context.Context, string, string) (draftConn, error) {
	return b.conn, nil
}

// forgetSentConn is a sent connection whose draft expunge is what the test says.
type forgetSentConn struct{ expunge imap.DraftExpunge }

func (c *forgetSentConn) AppendSent(context.Context, []byte) error { return nil }

func (c *forgetSentConn) DeleteDraft(context.Context, string) (imap.DraftExpunge, error) {
	return c.expunge, nil
}

func (c *forgetSentConn) Release() {}

// forgetSentBorrower hands out the one sent connection the test built.
type forgetSentBorrower struct{ conn sentConn }

func (b forgetSentBorrower) Borrow(context.Context, string, string) (sentConn, error) {
	return b.conn, nil
}
