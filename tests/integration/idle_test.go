// This file exercises the IDLE watcher (internal/imap/watcher.go) and the
// update bus (internal/updates) end to end against the provided mail server:
// it watches a scratch mailbox, APPENDs a message through a second IMAP
// connection, and asserts the watcher publishes a new-mail event.
//
// The watcher connects asynchronously, so the test APPENDs until a change is
// observed rather than assuming IDLE is established at a fixed instant — that
// keeps it non-flaky without reaching into the watcher's internals. It reuses
// the shared dev-environment loaders in sync_test.go and skips cleanly when the
// dev environment is absent. It uses the test2 lane and a scratch mailbox, so it
// never disturbs INBOX.
package integration

import (
	"fmt"
	"testing"
	"time"

	goimap "github.com/emersion/go-imap/v2"
	"github.com/emersion/go-imap/v2/imapclient"

	"git.assilvestrar.club/lourenco/squaresphere/internal/imap"
	"git.assilvestrar.club/lourenco/squaresphere/internal/server"
	"git.assilvestrar.club/lourenco/squaresphere/internal/updates"
)

// idleMailbox is a scratch mailbox this test creates and removes.
var idleMailbox = scratchName("IdleTest")

// idleSecondMailbox is a second scratch mailbox the manager watches alongside
// INBOX, to prove per-user+mailbox watchers.
var idleSecondMailbox = scratchName("IdleSecondTest")

// TestIdleWatcherPublishesNewMail proves an external append reaches a subscriber
// through the IDLE watcher and the update bus.
func TestIdleWatcherPublishesNewMail(t *testing.T) {
	host, port, user, pass := syncAccountEnv(t)

	seed := syncDial(t, host, port, user, pass)
	syncSeedMailbox(t, seed, idleMailbox, time.Now(), 0)
	t.Cleanup(func() { syncRemoveMailbox(t, host, port, user, pass, idleMailbox) })

	bus := updates.NewBus()
	defer bus.Close()
	sub := bus.Subscribe(8)
	defer sub.Unsubscribe()

	w, err := imap.NewWatcher(imap.Config{Host: host, Port: port}, user, pass, idleMailbox, bus, imap.WatcherOptions{
		BackoffMin: 50 * time.Millisecond,
		BackoffMax: 500 * time.Millisecond,
	})
	if err != nil {
		t.Fatalf("NewWatcher: %v", err)
	}
	w.Start(t.Context())
	defer func() {
		if err := w.Stop(); err != nil {
			t.Logf("watcher stop: %v", err)
		}
	}()

	// IDLE is established asynchronously; APPEND and re-APPEND until the watcher
	// (which SELECTs the mailbox before IDLE) reports the change.
	deadline := time.Now().Add(15 * time.Second)
	for {
		appendIdleMessage(t, seed, idleMailbox, time.Now())

		select {
		case got := <-sub.Events():
			if got.Mailbox != idleMailbox {
				t.Fatalf("event mailbox = %q, want %q", got.Mailbox, idleMailbox)
			}
			if got.Kind != updates.KindNew {
				t.Fatalf("event kind = %q, want %q", got.Kind, updates.KindNew)
			}
			return
		case <-time.After(time.Second):
			if time.Now().After(deadline) {
				t.Fatal("watcher never published a new-mail event after an external append")
			}
		}
	}
}

// TestWatcherManagerPublishesFromSecondMailbox proves the per-user+mailbox
// manager runs a live watcher for a second mailbox alongside INBOX, so an
// external append to that second mailbox reaches the subscriber live rather
// than only on the next fetch.
func TestWatcherManagerPublishesFromSecondMailbox(t *testing.T) {
	host, port, user, pass := syncAccountEnv(t)

	seed := syncDial(t, host, port, user, pass)
	syncSeedMailbox(t, seed, idleSecondMailbox, time.Now(), 0)
	t.Cleanup(func() { syncRemoveMailbox(t, host, port, user, pass, idleSecondMailbox) })

	mgr := server.NewWatcherManager(
		server.NewIMAPWatcherFactory(imap.Config{Host: host, Port: port}, imap.WatcherOptions{
			BackoffMin: 50 * time.Millisecond,
			BackoffMax: 500 * time.Millisecond,
		}),
		server.WatcherManagerOptions{IdleTimeout: -1},
	)
	t.Cleanup(mgr.Close)

	if _, _, err := mgr.Acquire(user, pass, "INBOX"); err != nil {
		t.Fatalf("Acquire INBOX: %v", err)
	}
	sub, _, err := mgr.Acquire(user, pass, idleSecondMailbox)
	if err != nil {
		t.Fatalf("Acquire %s: %v", idleSecondMailbox, err)
	}

	// IDLE on the second mailbox is established asynchronously; APPEND and
	// re-APPEND until the manager reports the change.
	deadline := time.Now().Add(15 * time.Second)
	for {
		appendIdleMessage(t, seed, idleSecondMailbox, time.Now())

		select {
		case got := <-sub.Events():
			if got.Mailbox != idleSecondMailbox {
				continue // an INBOX watcher event; keep waiting for the second mailbox
			}
			if got.Kind != updates.KindNew {
				t.Fatalf("event kind = %q, want %q", got.Kind, updates.KindNew)
			}
			return
		case <-time.After(time.Second):
			if time.Now().After(deadline) {
				t.Fatal("manager never published an event from the second watched mailbox")
			}
		}
	}
}

// appendIdleMessage APPENDs one message to mailbox over the seed connection.
func appendIdleMessage(t *testing.T, c *imapclient.Client, mailbox string, now time.Time) {
	t.Helper()
	raw := fmt.Appendf(nil,
		"From: Sender <sender@example.test>\r\n"+
			"To: test2@assilvestrar.club\r\n"+
			"Subject: IDLE probe %s\r\n"+
			"Date: %s\r\n"+
			"Message-ID: <idle-%d@example.test>\r\n"+
			"\r\n"+
			"body\r\n",
		now.Format(time.RFC3339Nano), now.Format(time.RFC1123Z), now.UnixNano())

	cmd := c.Append(mailbox, int64(len(raw)), &goimap.AppendOptions{Time: now})
	if _, err := cmd.Write(raw); err != nil {
		t.Fatalf("append: %v", err)
	}
	if err := cmd.Close(); err != nil {
		t.Fatalf("append close: %v", err)
	}
	if _, err := cmd.Wait(); err != nil {
		t.Fatalf("append wait: %v", err)
	}
}
