package server

import (
	"testing"
	"time"
)

// TestMessageListRevalidatesAWarmFolderOnSelect is the drift half of the ghost
// fix: a folder that has been viewed once is served from the envelope cache, and
// nothing ever asked the server about it again, so a message another client
// expunged stayed listed indefinitely. Selecting the folder must revalidate it —
// but see the two tests below: only once per warmRevalidateInterval, not per
// view, because a sync on the hot path is an IMAP round trip per view.
func TestMessageListRevalidatesAWarmFolderOnSelect(t *testing.T) {
	store := &fakeMessageStore{rows: []MailMessage{{UID: 5, Subject: "warm row"}}}
	s := messageTestServer(t, store)

	renderMessages(t, s, "/mail?folder=Archive&page=1")

	if store.syncCount() != 1 {
		t.Errorf("sync calls = %d, want 1: a warm folder was served without ever asking the server whether its cache still matches", store.syncCount())
	}
}

// TestMessageListHoldsAWarmFolderInsideTheBackoff proves the interval is real: a
// second view inside the window costs no round trip.
func TestMessageListHoldsAWarmFolderInsideTheBackoff(t *testing.T) {
	store := &fakeMessageStore{rows: []MailMessage{{UID: 5, Subject: "warm row"}}}
	s := messageTestServer(t, store)
	now := time.Date(2026, 3, 4, 12, 0, 0, 0, time.UTC)
	s.nowFunc = func() time.Time { return now }

	renderMessages(t, s, "/mail?folder=Archive&page=1")
	now = now.Add(warmRevalidateInterval - time.Second)
	renderMessages(t, s, "/mail?folder=Archive&page=1")

	if store.syncCount() != 1 {
		t.Errorf("sync calls = %d after two views one second inside the %s backoff, want 1: viewing a folder again must not be an IMAP round trip", store.syncCount(), warmRevalidateInterval)
	}
}

// TestMessageListRevalidatesAWarmFolderPastTheBackoff proves the other edge: once
// the interval has passed, the next select does ask the server.
func TestMessageListRevalidatesAWarmFolderPastTheBackoff(t *testing.T) {
	store := &fakeMessageStore{rows: []MailMessage{{UID: 5, Subject: "warm row"}}}
	s := messageTestServer(t, store)
	now := time.Date(2026, 3, 4, 12, 0, 0, 0, time.UTC)
	s.nowFunc = func() time.Time { return now }

	renderMessages(t, s, "/mail?folder=Archive&page=1")
	now = now.Add(warmRevalidateInterval)
	renderMessages(t, s, "/mail?folder=Archive&page=1")

	if store.syncCount() != 2 {
		t.Errorf("sync calls = %d after a view %s later, want 2: a folder past the backoff must revalidate again", store.syncCount(), warmRevalidateInterval)
	}
}

// TestMessageListBackoffIsPerUserAndFolder proves the stamp is one folder's
// business: viewing one account's folder must not suppress another account's, and
// viewing one folder must not suppress another folder's.
func TestMessageListBackoffIsPerUserAndFolder(t *testing.T) {
	store := &fakeMessageStore{rows: []MailMessage{{UID: 5, Subject: "warm row"}}}
	s := messageTestServer(t, store)
	now := time.Date(2026, 3, 4, 12, 0, 0, 0, time.UTC)
	s.nowFunc = func() time.Time { return now }

	renderMessages(t, s, "/mail?folder=Archive&page=1")
	renderMessages(t, s, "/mail?folder=Sent&page=1")
	if store.syncCount() != 2 {
		t.Errorf("sync calls = %d after viewing two folders once each, want 2: one folder's stamp suppressed another folder's revalidation", store.syncCount())
	}
	if !s.warmRevalidateDue(8, "Archive") {
		t.Error("another user's view of Archive is inside this user's backoff: the stamp is not per user")
	}
}
