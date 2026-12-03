package server

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"git.assilvestrar.club/lourenco/webmail/internal/imap"
)

// TestRealtimePollCarriesADroppedGhostRow is the list half of the ghost-row
// fix: opening a row the server no longer holds drops it from the envelope
// cache, but a long poll waiting on the update bus only answers an event, and
// no IMAP IDLE event exists for a row this server dropped itself. Without a
// published change the folder list keeps its old count and the dead row until
// the page is re-rendered by hand. So the drop must reach the poll the way
// every other mailbox change does — through the user's bus — and the swaps the
// poll then returns must no longer list the dropped row.
func TestRealtimePollCarriesADroppedGhostRow(t *testing.T) {
	store := &fakeMessageStore{rows: []MailMessage{
		{UID: 67, Subject: "ghost draft"},
		{UID: 66, Subject: "still here"},
	}}
	src := &fakeMessageSource{err: fmt.Errorf("imap: open uid 67: %w", imap.ErrMessageNotFound)}
	factory := liveBusFactory()
	mgr := NewWatcherManager(factory.new, WatcherManagerOptions{IdleTimeout: -1, Logger: discardLogger()})
	t.Cleanup(mgr.Close)
	s := messageViewServer(t, store, src, WithRealtime(mgr))

	// The list page arms this poll and holds it, exactly as the mail page does.
	req := messageRequest(t, "/mail/updates?folder=Drafts&page=1")
	req.Header.Set("HX-Request", "true")
	rec := httptest.NewRecorder()
	done := make(chan struct{})
	go func() {
		s.handleMailUpdates(rec, req)
		close(done)
	}()
	select {
	case <-factory.started:
	case <-time.After(2 * time.Second):
		t.Fatal("the poll never subscribed to the update bus")
	}

	// The reader opens the ghost from that list page and the open drops its row.
	renderMessageView(t, s, "/mail/message?folder=Drafts&page=1&uid=67")

	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("dropping a ghost row published no mailbox change, so the armed poll never answered: the folder list keeps its stale count and its dead row until the next list render")
	}

	if rec.Code != http.StatusOK {
		t.Fatalf("poll status = %d, want 200", rec.Code)
	}
	body := rec.Body.String()
	if !strings.Contains(body, `id="message-list"`) {
		t.Fatalf("the poll did not answer with a list swap:\n%s", body)
	}
	if strings.Contains(body, "ghost draft") {
		t.Errorf("the poll's list payload still lists the dropped row:\n%s", body)
	}
	if !strings.Contains(body, "still here") {
		t.Errorf("the poll's list payload lost the row that is still there:\n%s", body)
	}
}
