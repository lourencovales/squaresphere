package server

import (
	"bufio"
	"context"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"git.assilvestrar.club/lourenco/squaresphere"
	"git.assilvestrar.club/lourenco/squaresphere/internal/updates"
	"git.assilvestrar.club/lourenco/squaresphere/internal/web"
)

// realtimeTestServer builds the real templates over the fake seams and the
// watcher manager, as an authenticated stream sees them.
func realtimeTestServer(t *testing.T, store MessageStore, src FolderSource, mgr *WatcherManager) *Server {
	t.Helper()
	ren, err := web.New(squaresphere.Templates())
	if err != nil {
		t.Fatalf("web.New: %v", err)
	}
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	opts := []Option{WithMessages(store)}
	if src != nil {
		opts = append(opts, WithFolders(src))
	}
	if mgr != nil {
		opts = append(opts, WithRealtime(mgr))
	}
	return New(logger, ren, nil, opts...)
}

// liveBusFactory is a fakeWatcherFactory whose started channel the test reads
// to learn the user's bus, so it can publish an event.
func liveBusFactory() *fakeWatcherFactory {
	return &fakeWatcherFactory{started: make(chan *updates.Bus, 1)}
}

// awaitReceive returns the next value on ch, or fails the test at the test
// binary's own deadline. A stream's whole job is to wait, so every wait here is
// bounded by the suite's -timeout rather than by a number chosen on an idle
// machine: a busy machine cannot fail the wait, and a handler that never
// answers is reported when the whole package gives up, with a stack. A wait
// sized for an unloaded machine is the flake this replaced: these tests failed
// in a full `go test ./...` run while other packages loaded the machine and
// passed in isolation, which is no evidence either way.
func awaitReceive[T any](t *testing.T, ch <-chan T, failure string) T {
	t.Helper()
	deadline, ok := t.Deadline()
	if !ok {
		deadline = time.Now().Add(10 * time.Minute)
	}
	timer := time.NewTimer(time.Until(deadline))
	defer timer.Stop()
	select {
	case v := <-ch:
		return v
	case <-timer.C:
		t.Fatal(failure)
		var zero T
		return zero
	}
}

// sseStream opens /mail/events for one folder on a real HTTP server, so a test
// reads frames as they arrive instead of after the handler returns. The auth
// user the middleware would attach is injected directly, exactly as the
// deadline test does. The server must have been built with
// withRealtimeHeartbeat: asserting the absence of an event is bounded by the
// first heartbeat, and the production 15 s would make every such assertion
// wait it out.
func sseStream(t *testing.T, s *Server, folder string, extraHeaders map[string]string) (*http.Response, *bufio.Reader) {
	t.Helper()
	if s.realtimeWait == 0 {
		t.Fatal("sseStream requires a test heartbeat; apply withRealtimeHeartbeat")
	}
	hs := &http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ctx := context.WithValue(r.Context(), authUserKey{}, &AuthUser{
			ID: 7, Username: "test1@example.test", Password: "s3cret",
		})
		q := url.Values{}
		q.Set("folder", folder)
		r.URL.RawQuery = q.Encode()
		for k, v := range extraHeaders {
			r.Header.Set(k, v)
		}
		s.handleMailEvents(w, r.WithContext(ctx))
	})}
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen: %v", err)
	}
	serveErr := make(chan error, 1)
	go func() { serveErr <- hs.Serve(ln) }()
	t.Cleanup(func() {
		_ = hs.Close()
		<-serveErr
	})

	u := url.URL{Scheme: "http", Host: ln.Addr().String()}
	req, err := http.NewRequest(http.MethodGet, u.String(), nil)
	if err != nil {
		t.Fatalf("request: %v", err)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("open stream: %v", err)
	}
	t.Cleanup(func() { resp.Body.Close() })
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("stream status = %d, want 200", resp.StatusCode)
	}
	if ct := resp.Header.Get("Content-Type"); ct != "text/event-stream" {
		t.Fatalf("content type = %q, want text/event-stream", ct)
	}
	if resp.Header.Get("X-Accel-Buffering") != "no" {
		t.Error("stream does not tell a reverse proxy not to buffer it")
	}
	return resp, bufio.NewReader(resp.Body)
}

// awaitFrame reads frames from the stream until one satisfies want, returning
// the whole frame block (its lines up to the blank line). The wait is bounded
// by the suite's -timeout like every other await here.
func awaitFrame(t *testing.T, r *bufio.Reader, want func(frame string) bool, failure string) string {
	t.Helper()
	deadline, ok := t.Deadline()
	if !ok {
		deadline = time.Now().Add(10 * time.Minute)
	}
	timer := time.NewTimer(time.Until(deadline))
	defer timer.Stop()

	var frame strings.Builder
	got := make(chan string, 1)
	go func() {
		for {
			line, err := r.ReadString('\n')
			if err != nil {
				return
			}
			frame.WriteString(line)
			if line == "\n" {
				block := frame.String()
				frame.Reset()
				if want(block) {
					got <- block
					return
				}
			}
		}
	}()
	select {
	case v := <-got:
		return v
	case <-timer.C:
		t.Fatal(failure)
		return ""
	}
}

// awaitChangeEvent returns the data payload of the next squaresphere:change frame.
func awaitChangeEvent(t *testing.T, r *bufio.Reader, failure string) string {
	t.Helper()
	frame := awaitFrame(t, r, func(block string) bool {
		return strings.Contains(block, "event: "+realtimeEvent+"\n")
	}, failure)
	for _, line := range strings.Split(frame, "\n") {
		if data, ok := strings.CutPrefix(line, "data: "); ok {
			return data
		}
	}
	t.Fatalf("change frame carries no data:\n%s", frame)
	return ""
}

// publishAfterSubscribe waits for the watcher factory to hand back the user's
// bus — the manager subscribes the session before it builds the watcher, so
// the bus is already listening — and publishes the given events on it.
// Publishing cannot be lost.
func publishAfterSubscribe(t *testing.T, factory *fakeWatcherFactory, evs ...updates.Event) {
	t.Helper()
	bus := awaitReceive(t, factory.started, "handler never subscribed to the update bus")
	for _, ev := range evs {
		bus.Publish(ev)
	}
}

// TestRealtimeStreamEmitsChangeEvents proves one bus event for a watched
// mailbox becomes one named change event on the stream carrying the mailbox
// that changed. The swaps are not in the stream: the page's own elements
// re-fetch their regions with the view state they carry.
func TestRealtimeStreamEmitsChangeEvents(t *testing.T) {
	store := &fakeMessageStore{rows: []MailMessage{{UID: 1, Subject: "live update"}}}
	src := &fakeFolderSource{folders: []*FolderNode{{Name: "INBOX", Unread: 2}}}
	factory := liveBusFactory()
	mgr := NewWatcherManager(factory.new, WatcherManagerOptions{IdleTimeout: -1, Logger: discardLogger()})
	t.Cleanup(mgr.Close)
	s := realtimeTestServer(t, store, src, mgr)
	withRealtimeHeartbeat(50 * time.Millisecond)(s)

	_, r := sseStream(t, s, "INBOX", nil)
	publishAfterSubscribe(t, factory, updates.Event{Mailbox: "INBOX", Kind: updates.KindNew, NumMessages: 3})

	if got := awaitChangeEvent(t, r, "no change event for the published event"); got != "INBOX" {
		t.Errorf("change event data = %q, want the mailbox that changed", got)
	}
}

// TestRealtimeReconcilesOnConnect proves the stream reconciles the watched
// folder when the watcher behind it was just started: a page load after a
// restart sees mail the cache missed while no watcher was live, announced
// immediately rather than waiting for the next IDLE event.
func TestRealtimeReconcilesOnConnect(t *testing.T) {
	store := &fakeMessageStore{
		rows:        []MailMessage{{UID: 9, Subject: "arrived while down"}},
		syncChanged: true,
	}
	src := &fakeFolderSource{folders: []*FolderNode{{Name: "INBOX"}}}
	factory := liveBusFactory()
	mgr := NewWatcherManager(factory.new, WatcherManagerOptions{IdleTimeout: -1, Logger: discardLogger()})
	t.Cleanup(mgr.Close)
	s := realtimeTestServer(t, store, src, mgr)
	withRealtimeHeartbeat(50 * time.Millisecond)(s)

	_, r := sseStream(t, s, "INBOX", nil)

	if got := awaitChangeEvent(t, r, "no change event after the connect-time reconcile"); got != "INBOX" {
		t.Errorf("connect-time event data = %q, want INBOX", got)
	}
	if store.syncCount() != 1 {
		t.Errorf("sync calls = %d, want 1 (the connect-time reconcile)", store.syncCount())
	}
}

// TestRealtimeEventsNameTheirMailbox proves the stream announces every watched
// mailbox's change with the mailbox named, and does not swallow one because a
// different folder is connected: the pinned INBOX watcher reports INBOX
// changes while the browser views Sent, and the client decides what to
// refresh from each named event.
func TestRealtimeEventsNameTheirMailbox(t *testing.T) {
	store := &fakeMessageStore{rows: []MailMessage{{UID: 1, Subject: "inbox row"}}}
	src := &fakeFolderSource{folders: []*FolderNode{{Name: "INBOX"}, {Name: "Sent"}}}
	factory := liveBusFactory()
	mgr := NewWatcherManager(factory.new, WatcherManagerOptions{IdleTimeout: -1, Logger: discardLogger()})
	t.Cleanup(mgr.Close)
	s := realtimeTestServer(t, store, src, mgr)
	withRealtimeHeartbeat(50 * time.Millisecond)(s)

	_, r := sseStream(t, s, "INBOX", nil)
	publishAfterSubscribe(t, factory,
		updates.Event{Mailbox: "Sent", Kind: updates.KindNew},
		updates.Event{Mailbox: "INBOX", Kind: updates.KindNew},
	)

	if got := awaitChangeEvent(t, r, "no event for the Sent change"); got != "Sent" {
		t.Errorf("first change event = %q, want Sent", got)
	}
	if got := awaitChangeEvent(t, r, "no event for the INBOX change"); got != "INBOX" {
		t.Errorf("second change event = %q, want INBOX", got)
	}
}

// TestRealtimeStreamWithoutAuthRedirects proves the stream endpoint fails
// closed on an unauthenticated request: no subscription, no watcher, no
// frames — the redirect a signed-out page would follow to /login. The route
// guard (requireAuth) is the authority in production; this pins the handler's
// own defence, which is what runs if a route is ever registered unguarded.
func TestRealtimeStreamWithoutAuthRedirects(t *testing.T) {
	s := realtimeTestServer(t, &fakeMessageStore{}, nil, nil)

	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/mail/events?folder=INBOX", nil)
	s.handleMailEvents(rec, req)

	if rec.Code != http.StatusSeeOther {
		t.Fatalf("status = %d, want 303 to /login", rec.Code)
	}
	if loc := rec.Header().Get("Location"); loc != "/login" {
		t.Errorf("redirect = %q, want /login", loc)
	}
}

// TestRealtimeWithoutManagerHoldsSilentStream proves a server with no
// realtime lifecycle wired serves an open, silent stream instead of an error:
// an error status would put the extension into a reconnect backoff for a
// condition that never changes, while a silent stream costs one parked
// connection and no loop.
func TestRealtimeWithoutManagerHoldsSilentStream(t *testing.T) {
	s := realtimeTestServer(t, &fakeMessageStore{}, nil, nil)
	withRealtimeHeartbeat(50 * time.Millisecond)(s)

	resp, r := sseStream(t, s, "INBOX", nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status = %d, want 200", resp.StatusCode)
	}

	// No change event may arrive before the first heartbeat: the stream is
	// silent because there is nothing to announce.
	frame := awaitFrame(t, r, func(block string) bool {
		return strings.Contains(block, ": keepalive")
	}, "no heartbeat arrived on the watcher-less stream")
	if strings.Contains(frame, "event:") {
		t.Errorf("watcher-less stream emitted an event:\n%s", frame)
	}
}

// TestMailPageRendersRealtimeStream proves the mail page carries the stream
// connection scoped to the selected folder, so a browser subscribes on load,
// and that the message-list fragment — which an in-place refresh re-renders —
// carries none.
func TestMailPageRendersRealtimeStream(t *testing.T) {
	store := &fakeMessageStore{rows: []MailMessage{{UID: 1, Subject: "hello"}}}
	src := &fakeFolderSource{folders: []*FolderNode{{Name: "INBOX"}}}
	s := realtimeTestServer(t, store, src, nil)

	body := renderMessages(t, s, "/mail/messages?folder=INBOX") // warm path: no stream here
	if strings.Contains(body, `id="realtime"`) {
		t.Errorf("message-list fragment must not carry the stream connection:\n%s", body)
	}

	mail := renderMail(t, s, "/mail?folder=INBOX", true)
	if !strings.Contains(mail, `id="realtime"`) {
		t.Errorf("mail page missing the stream connection:\n%s", mail)
	}
	if !strings.Contains(mail, `hx-sse:connect="/mail/events?folder=INBOX"`) {
		t.Errorf("stream connection not scoped to the folder:\n%s", mail)
	}
}

// TestRealtimeSecondStreamDoesNotReconcile proves the reconcile gate
// end-to-end: the first connection, which starts the watcher, reconciles and
// announces; a second connection reusing the live watcher must not reconcile,
// so it stays silent until a real event (the hot-loop regression).
func TestRealtimeSecondStreamDoesNotReconcile(t *testing.T) {
	store := &fakeMessageStore{rows: []MailMessage{{UID: 1, Subject: "x"}}, syncChanged: true}
	src := &fakeFolderSource{folders: []*FolderNode{{Name: "INBOX"}}}
	factory := liveBusFactory()
	// A positive grace, as production uses, keeps the watcher live across
	// connections.
	mgr := NewWatcherManager(factory.new, WatcherManagerOptions{IdleTimeout: time.Minute, Logger: discardLogger()})
	t.Cleanup(mgr.Close)
	s := realtimeTestServer(t, store, src, mgr)
	withRealtimeHeartbeat(50 * time.Millisecond)(s)

	_, r1 := sseStream(t, s, "INBOX", nil)
	awaitChangeEvent(t, r1, "first stream did not announce the connect-time reconcile")
	if store.syncCount() != 1 {
		t.Fatalf("after stream #1 syncCalls = %d, want 1", store.syncCount())
	}

	// Stream #2 reuses the live watcher: it must stay silent — no event before
	// the first heartbeat — rather than reconcile-and-announce again.
	_, r2 := sseStream(t, s, "INBOX", nil)
	frame := awaitFrame(t, r2, func(block string) bool {
		return strings.Contains(block, ": keepalive")
	}, "second stream never reached its first heartbeat")
	if strings.Contains(frame, "event: ") {
		t.Errorf("second stream announced without reconciling cause:\n%s", frame)
	}
	if store.syncCount() != 1 {
		t.Errorf("after stream #2 syncCalls = %d, want 1 (no reconcile on a live watcher)", store.syncCount())
	}
}

// TestRealtimeLastEventIDTriggersReconcile proves the replay contract: a
// client that reconnects and announces, through Last-Event-ID, that it
// received events before a disconnect gets a reconcile on connect, so the
// changes that happened while it was away are not waited out until the next
// IDLE event.
func TestRealtimeLastEventIDTriggersReconcile(t *testing.T) {
	store := &fakeMessageStore{rows: []MailMessage{{UID: 1, Subject: "x"}}, syncChanged: true}
	src := &fakeFolderSource{folders: []*FolderNode{{Name: "INBOX"}}}
	factory := liveBusFactory()
	mgr := NewWatcherManager(factory.new, WatcherManagerOptions{IdleTimeout: time.Minute, Logger: discardLogger()})
	t.Cleanup(mgr.Close)
	s := realtimeTestServer(t, store, src, mgr)
	withRealtimeHeartbeat(50 * time.Millisecond)(s)

	_, r1 := sseStream(t, s, "INBOX", nil)
	awaitChangeEvent(t, r1, "first stream did not announce")
	if store.syncCount() != 1 {
		t.Fatalf("after stream #1 syncCalls = %d, want 1", store.syncCount())
	}

	_, r2 := sseStream(t, s, "INBOX", map[string]string{"Last-Event-ID": "4"})
	awaitChangeEvent(t, r2, "a reconnecting client got no reconcile")
	if store.syncCount() != 2 {
		t.Errorf("after reconnect syncCalls = %d, want 2 (Last-Event-ID reconciles)", store.syncCount())
	}
}

// TestRealtimeRefreshURLCarriesTheViewState proves the list the page renders
// carries the refresh URL the realtime script will re-fetch: folder, page and
// the quick filter the user is looking at, so an incoming message re-renders
// the filtered list it arrived into rather than the whole folder.
func TestRealtimeRefreshURLCarriesTheViewState(t *testing.T) {
	store := &fakeMessageStore{rows: []MailMessage{{UID: 1, Subject: "invoice"}}}
	s := messageTestServer(t, store)

	rec := httptest.NewRecorder()
	s.handleMail(rec, messageRequest(t, "/mail?folder=INBOX&q=invoice&unread=1"))
	if rec.Code != http.StatusOK {
		t.Fatalf("handleMail status = %d, want 200", rec.Code)
	}
	want := `data-refresh-url="/mail?folder=INBOX&amp;page=1&amp;q=invoice&amp;unread=1"`
	if !strings.Contains(rec.Body.String(), want) {
		t.Errorf("message list does not carry its view state (%q):\n%s", want, rec.Body.String())
	}
}

// TestRealtimeReconcilesAFolderTheWatcherCapLeftUnwatched proves the fallback
// that keeps a folder past the watcher cap current: it has no IDLE connection,
// so no event can ever arrive for it, and every connection reconciles it
// instead of waiting on an event that will not come. Without this the second
// open folder would stop updating entirely, which is a worse bug than the
// watcher churn the cap's eviction caused.
func TestRealtimeReconcilesAFolderTheWatcherCapLeftUnwatched(t *testing.T) {
	store := &fakeMessageStore{
		rows:        []MailMessage{{UID: 4, Subject: "unwatched but current"}},
		syncChanged: true,
	}
	factory := &fakeWatcherFactory{}
	mgr := NewWatcherManager(factory.new, WatcherManagerOptions{
		// A grace longer than one connection, as production runs: the pinned
		// INBOX watcher survives between connects, so the second connect must
		// not dial again.
		IdleTimeout:        time.Minute,
		MaxWatchersPerUser: 1, // INBOX only, so every other folder is left unwatched
		Logger:             discardLogger(),
	})
	t.Cleanup(mgr.Close)
	s := realtimeTestServer(t, store, nil, mgr)
	withRealtimeHeartbeat(50 * time.Millisecond)(s)

	for connect := 1; connect <= 2; connect++ {
		_, r := sseStream(t, s, "Sent", nil)
		if got := awaitChangeEvent(t, r, fmt.Sprintf("connect %d blocked: an unwatched folder must reconcile at connect time, not wait for an event that cannot arrive", connect)); got != "Sent" {
			t.Fatalf("connect %d: event = %q, want Sent", connect, got)
		}
		if got := store.syncCount(); got != connect {
			t.Fatalf("connect %d: sync calls = %d, want %d (every connect reconciles an unwatched folder)", connect, got, connect)
		}
	}
	if got := factory.count(); got != 1 {
		t.Errorf("watchers created = %d, want 1 (the pinned INBOX only)", got)
	}
}
