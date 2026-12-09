package server

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"git.assilvestrar.club/lourenco/squaresphere/internal/imap"
)

// TestRealtimeStreamCarriesADroppedGhostRow is the list half of the ghost-row
// fix: opening a row the server no longer holds drops it from the envelope
// cache, but an SSE stream only announces what the update bus publishes, and
// no IMAP IDLE event exists for a row this server dropped itself. Without a
// published change the folder list keeps its old count and the dead row until
// the page is re-rendered by hand. So the drop must reach the stream the way
// every other mailbox change does — through the user's bus — and the refresh
// it triggers must no longer list the dropped row.
func TestRealtimeStreamCarriesADroppedGhostRow(t *testing.T) {
	store := &fakeMessageStore{rows: []MailMessage{
		{UID: 67, Subject: "ghost draft"},
		{UID: 66, Subject: "still here"},
	}}
	src := &fakeMessageSource{err: fmt.Errorf("imap: open uid 67: %w", imap.ErrMessageNotFound)}
	factory := liveBusFactory()
	mgr := NewWatcherManager(factory.new, WatcherManagerOptions{IdleTimeout: -1, Logger: discardLogger()})
	t.Cleanup(mgr.Close)
	s := messageViewServer(t, store, src, WithRealtime(mgr))
	withRealtimeHeartbeat(50 * time.Millisecond)(s)

	// The list page holds this stream open, exactly as the mail page does.
	_, r := sseStream(t, s, "Drafts", nil)

	// The reader opens the ghost from that list page and the open drops its row.
	renderMessageView(t, s, "/mail/message?folder=Drafts&page=1&uid=67")

	if got := awaitChangeEvent(t, r, "dropping a ghost row published no mailbox change, so the stream never announced it: the folder list keeps its stale count and its dead row until the next list render"); got != "Drafts" {
		t.Fatalf("ghost-row drop event = %q, want Drafts", got)
	}

	// The refresh the event triggers is the page's own GET, and the list it
	// re-renders must have dropped the row: read the list through the same
	// render path the client's refresh takes.
	body := renderMessages(t, s, "/mail/messages?folder=Drafts")
	if strings.Contains(body, "ghost draft") {
		t.Errorf("the refreshed list still lists the dropped row:\n%s", body)
	}
	if !strings.Contains(body, "still here") {
		t.Errorf("the refreshed list lost the row that is still there:\n%s", body)
	}
}
