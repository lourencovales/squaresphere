// This file exercises the IDLE watcher (internal/imap/watcher.go) and the update
// bus against the in-process fake server: it watches INBOX, APPENDs a message
// through a second connection, and asserts the watcher publishes a new-mail
// event. IDLE is established asynchronously, so the test re-APPENDs until the
// event arrives rather than assuming a fixed instant.
package faketier

import (
	"testing"
	"time"

	webimap "git.assilvestrar.club/lourenco/squaresphere/internal/imap"
	"git.assilvestrar.club/lourenco/squaresphere/internal/updates"
)

// TestIdleWatcherPublishesNewMail proves an external append reaches a subscriber
// through the IDLE watcher and the update bus.
func TestIdleWatcherPublishesNewMail(t *testing.T) {
	fake := startFakeIMAP(t)

	seed := fake.dialClient(t)
	base := time.Date(2026, 2, 28, 12, 0, 0, 0, time.UTC)

	bus := updates.NewBus()
	defer bus.Close()
	sub := bus.Subscribe(8)
	defer sub.Unsubscribe()

	w, err := webimap.NewWatcher(fake.config(), fakeUser, fakePass, "INBOX", bus, webimap.WatcherOptions{
		BackoffMin: 50 * time.Millisecond,
		BackoffMax: 500 * time.Millisecond,
	})
	if err != nil {
		t.Fatalf("NewWatcher: %v", err)
	}
	w.Start(t.Context())
	defer func() { _ = w.Stop() }()

	deadline := time.Now().Add(15 * time.Second)
	for i := 0; ; i++ {
		raw := syncMessage(i, base.Add(time.Duration(i)*time.Minute))
		fake.appendMessage(t, seed, "INBOX", base, raw)

		select {
		case got := <-sub.Events():
			if got.Mailbox != "INBOX" {
				t.Fatalf("event mailbox = %q, want INBOX", got.Mailbox)
			}
			if got.Kind != updates.KindNew {
				t.Fatalf("event kind = %q, want %q", got.Kind, updates.KindNew)
			}
			return
		case <-time.After(500 * time.Millisecond):
			if time.Now().After(deadline) {
				t.Fatal("watcher never published a new-mail event after an external append")
			}
		}
	}
}
