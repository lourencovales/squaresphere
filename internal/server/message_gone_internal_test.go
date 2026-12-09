package server

import (
	"errors"
	"fmt"
	"strings"
	"testing"

	"git.assilvestrar.club/lourenco/squaresphere/internal/cache"
	"git.assilvestrar.club/lourenco/squaresphere/internal/imap"
)

// goneNotice is the plain sentence the view shows in place of the body when the
// server no longer holds the message the envelope row describes.
const goneNotice = "This message is no longer in the mailbox."

// TestMessageViewSaysWhenTheMessageIsGoneAndDropsTheRow is the degradation half
// of the ghost-row fix: an open that answers "message not found" — a draft
// another client expunged, whose row a warm folder never re-validates — must tell
// the reader plainly that the message is gone and drop the stale row through the
// store, so the folder's next render stops listing it. It must not show the hard
// "could not be loaded" failure forever.
func TestMessageViewSaysWhenTheMessageIsGoneAndDropsTheRow(t *testing.T) {
	store := &fakeMessageStore{rows: []MailMessage{{UID: 67}}}
	src := &fakeMessageSource{err: fmt.Errorf("imap: open uid 67: %w", imap.ErrMessageNotFound)}
	s := messageViewServer(t, store, src)

	body := renderMessageView(t, s, "/mail/message?folder=Drafts&page=1&uid=67")

	if !strings.Contains(body, goneNotice) {
		t.Errorf("the view does not say %q:\n%s", goneNotice, body)
	}
	if strings.Contains(body, "This message could not be loaded.") {
		t.Errorf("a message the server no longer has is still a hard failure:\n%s", body)
	}
	if store.forgetCount() != 1 {
		t.Fatalf("forget calls = %d, want 1", store.forgetCount())
	}
	if got := store.lastForgottenQuery(); got.UserID != 7 || got.Mailbox != "Drafts" || got.UID != 67 {
		t.Errorf("dropped row = %+v, want user 7, Drafts, uid 67", got)
	}
}

// TestMessageViewStillFailsWhenTheOpenFailsOtherwise is the distinction the fix
// rests on: a timeout, a broken connection or a permission error is not a gone
// message, so it keeps the existing hard failure and drops no row. A handler that
// called every error "no longer in the mailbox" would lie about broken IMAP.
func TestMessageViewStillFailsWhenTheOpenFailsOtherwise(t *testing.T) {
	for _, openErr := range []error{
		errors.New("imap: open uid 67: fetch body structure: connection reset by peer"),
		fmt.Errorf("imap: select %q: %w", "Drafts", errors.New("NO permission denied")),
	} {
		store := &fakeMessageStore{rows: []MailMessage{{UID: 67}}}
		src := &fakeMessageSource{err: openErr}
		s := messageViewServer(t, store, src)

		body := renderMessageView(t, s, "/mail/message?folder=Drafts&page=1&uid=67")

		if !strings.Contains(body, "This message could not be loaded.") {
			t.Errorf("%v did not surface as a failure:\n%s", openErr, body)
		}
		if strings.Contains(body, goneNotice) {
			t.Errorf("%v was reported as a gone message:\n%s", openErr, body)
		}
		if store.forgetCount() != 0 {
			t.Errorf("%v dropped %d cached rows, want none", openErr, store.forgetCount())
		}
	}
}

// TestForgetMessageDropsTheRowUnderTheCachedUIDValidity proves the store's half:
// the stale row leaves the envelope cache through DropExpunged, keyed by the
// folder's cached UIDVALIDITY (the open that found the ghost failed before it
// could report one), and the folder's cached count shrinks by it — the same two
// writes a delete makes, not a second deletion route.
func TestForgetMessageDropsTheRowUnderTheCachedUIDValidity(t *testing.T) {
	envelopes := &fakeEnvelopes{}
	index := &fakeIndexRepo{state: cache.MailboxState{UserID: 1, Mailbox: "Drafts", UIDValidity: 1791439469}}
	store := NewCachedMessageStore(nil, index, envelopes)

	if err := store.ForgetMessage(t.Context(), 1, "Drafts", 67); err != nil {
		t.Fatalf("ForgetMessage: %v", err)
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
