package integration

import (
	"context"
	"log/slog"
	"strings"
	"sync"
	"testing"
	"time"

	goimap "github.com/emersion/go-imap/v2"
	"github.com/emersion/go-imap/v2/imapclient"

	"git.assilvestrar.club/lourenco/squaresphere/internal/imap"
	"git.assilvestrar.club/lourenco/squaresphere/internal/updates"
)

// TestWatcherStopIsProtocolClean hammers the watcher's stop path against the
// real server while a second session generates unsolicited traffic in the
// watched mailbox. The production symptom is a desynchronised response stream
// surfacing at watcher stop —
//
//	imap: close <host>: in response: cannot read tag: imapwire: expected atom, got "("
//
// — which go-imap's Client.Close reports from its reader goroutine after the
// stream left a response half-read. This loop is red-capable on exactly that:
// any cycle whose Stop error, or whose watcher-side reconnect error, carries
// the desync fails the test.
//
// Temporary diagnostic (2026-12-09, watcher-stop desync); remove with the
// diagnosis or keep as the regression test, per the outcome.
func TestWatcherStopIsProtocolClean(t *testing.T) {
	if devEnv("SQUARESPHERE_IMAP_HOST") == "" {
		t.Skip("dev IMAP server not configured")
	}
	host, port, user, pass := syncAccountEnv(t)

	// The watcher's own logger is slog.Default (NewWatcher takes none), so the
	// desync a mid-run reconnect reports is captured here rather than read from
	// the test log after the fact.
	var mu sync.Mutex
	var desyncs []string
	recorder := slog.New(&desyncCapture{mu: &mu, sink: &desyncs})
	prev := slog.Default()
	slog.SetDefault(recorder)
	t.Cleanup(func() { slog.SetDefault(prev) })

	const cycles = 200
	for i := 0; i < cycles; i++ {
		mailbox := scratchName("StopClean")
		seed := syncDial(t, host, port, user, pass)
		syncSeedMailbox(t, seed, mailbox, time.Now(), 1)

		bus := updates.NewBus()
		sub := bus.Subscribe(64)
		w, err := imap.NewWatcher(imap.Config{Host: host, Port: port}, user, pass, mailbox, bus, imap.WatcherOptions{
			IdleReissue: 150 * time.Millisecond,
			BackoffMin:  50 * time.Millisecond,
			BackoffMax:  500 * time.Millisecond,
		})
		if err != nil {
			t.Fatalf("cycle %d: NewWatcher: %v", i, err)
		}
		w.Start(context.Background())

		// Unsolicited traffic while the watcher idles: APPEND grows the mailbox
		// and the second session expunges, so EXISTS and EXPUNGE unilateral
		// responses arrive at moments the stop path does not pick.
		trafficCtx, cancelTraffic := context.WithCancel(context.Background())
		var trafficWG sync.WaitGroup
		for lane := 0; lane < 2; lane++ {
			trafficWG.Add(1)
			go func(lane int) {
				defer trafficWG.Done()
				for trafficCtx.Err() == nil {
					c := syncDial(t, host, port, user, pass)
					appendIdleMessage(t, c, mailbox, time.Now())
					syncRemoveMailboxMessage(t, c, mailbox)
					c.Logout()
					select {
					case <-trafficCtx.Done():
					case <-time.After(time.Duration(20+lane*25) * time.Millisecond):
					}
				}
			}(lane)
		}

		// Stop at a varying moment inside the traffic, like a user closing the
		// tab does.
		time.Sleep(time.Duration(100+i*17%500) * time.Millisecond)
		stopErr := w.Stop()
		cancelTraffic()
		trafficWG.Wait()
		sub.Unsubscribe()
		bus.Close()
		syncRemoveMailbox(t, host, port, user, pass, mailbox)

		if stopErr != nil && strings.Contains(stopErr.Error(), "cannot read tag") {
			t.Fatalf("cycle %d: watcher stop surfaced the desync: %v", i, stopErr)
		}
		mu.Lock()
		if len(desyncs) > 0 {
			t.Fatalf("cycle %d: the watcher's run surfaced the desync: %v", i, desyncs)
		}
		mu.Unlock()
		seed.Logout()
	}
}

// syncRemoveMailboxMessage marks every message in mailbox \Deleted and
// expunges, so the watcher's IDLE sees an EXPUNGE unilateral response.
func syncRemoveMailboxMessage(t *testing.T, c *imapclient.Client, mailbox string) {
	t.Helper()
	// The scratch mailbox holds only what the traffic loop appended, so 1:*
	// after the SELECT covers it all.
	if _, err := c.Select(mailbox, nil).Wait(); err != nil {
		t.Logf("traffic: select %s: %v", mailbox, err)
		return
	}
	var all goimap.UIDSet
	all.AddRange(1, 0) // 1:* — every message
	if _, err := c.Store(all, &goimap.StoreFlags{Op: goimap.StoreFlagsAdd, Silent: true, Flags: []goimap.Flag{goimap.FlagDeleted}}, nil).Collect(); err != nil {
		t.Logf("traffic: store deleted: %v", err)
		return
	}
	if _, err := c.UIDExpunge(all).Collect(); err != nil {
		t.Logf("traffic: expunge: %v", err)
	}
}

// desyncCapture is a slog handler that records every record whose message or
// error text carries the desync signature.
type desyncCapture struct {
	mu   *sync.Mutex
	sink *[]string
}

func (h *desyncCapture) Enabled(_ context.Context, _ slog.Level) bool { return true }
func (h *desyncCapture) Handle(_ context.Context, r slog.Record) error {
	if strings.Contains(r.Message, "cannot read tag") {
		h.mu.Lock()
		*h.sink = append(*h.sink, r.Message)
		h.mu.Unlock()
	}
	r.Attrs(func(a slog.Attr) bool {
		if a.Value.Kind() == slog.KindString && strings.Contains(a.Value.String(), "cannot read tag") {
			h.mu.Lock()
			*h.sink = append(*h.sink, r.Message+": "+a.Value.String())
			h.mu.Unlock()
		}
		return true
	})
	return nil
}
func (h *desyncCapture) WithAttrs(attrs []slog.Attr) slog.Handler { return h }
func (h *desyncCapture) WithGroup(name string) slog.Handler       { return h }
