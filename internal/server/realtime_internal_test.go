package server

import (
	"context"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"git.assilvestrar.club/lourenco/webmail"
	"git.assilvestrar.club/lourenco/webmail/internal/updates"
	"git.assilvestrar.club/lourenco/webmail/internal/web"
)

// realtimeTestServer builds the real templates over the fake seams and the
// watcher manager, as an authenticated long poll sees them.
func realtimeTestServer(t *testing.T, store MessageStore, src FolderSource, mgr *WatcherManager) *Server {
	t.Helper()
	ren, err := web.New(webmail.Templates())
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
// binary's own deadline. A long poll's whole job is to wait, so every wait here
// is bounded by the suite's -timeout rather than by a number chosen on an idle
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

// awaitEvent runs handleMailUpdates in the background, waits for the watcher to
// subscribe, publishes one event, and returns once the handler has answered.
func awaitEvent(t *testing.T, s *Server, req *http.Request, factory *fakeWatcherFactory, evs ...updates.Event) *httptest.ResponseRecorder {
	t.Helper()
	rec := httptest.NewRecorder()
	done := make(chan struct{})
	go func() {
		s.handleMailUpdates(rec, req)
		close(done)
	}()

	// The manager subscribes the session to the user's bus before it builds the
	// watcher, so the bus this channel yields is already subscribed: publishing
	// on it cannot be lost.
	bus := awaitReceive(t, factory.started, "handler never subscribed to the update bus")
	for _, ev := range evs {
		bus.Publish(ev)
	}
	awaitReceive(t, done, "handler did not answer the event")
	return rec
}

// TestRealtimeRendersOOBRefreshForMatchingEvent proves one bus event for the
// selected mailbox re-syncs the folder and renders OOB swaps that refresh both
// the message list and the folder badges, with the poller re-armed.
func TestRealtimeRendersOOBRefreshForMatchingEvent(t *testing.T) {
	store := &fakeMessageStore{rows: []MailMessage{{UID: 1, Subject: "live update"}}}
	src := &fakeFolderSource{folders: []*FolderNode{{Name: "INBOX", Unread: 2}}}
	factory := liveBusFactory()
	mgr := NewWatcherManager(factory.new, WatcherManagerOptions{IdleTimeout: -1, Logger: discardLogger()})
	t.Cleanup(mgr.Close)
	s := realtimeTestServer(t, store, src, mgr)

	req := messageRequest(t, "/mail/updates?folder=INBOX&page=1")
	req.Header.Set("HX-Request", "true")
	rec := awaitEvent(t, s, req, factory, updates.Event{Mailbox: "INBOX", Kind: updates.KindNew, NumMessages: 3})

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", rec.Code)
	}
	body := rec.Body.String()
	for _, want := range []string{
		`id="realtime"`,
		`hx-trigger="load"`,
		`hx-get="/mail/updates?folder=INBOX&amp;page=1"`,
		`hx-swap-oob="true"`,
		`id="message-list"`,
		`data-folder="INBOX"`,
		`id="folder-list"`,
		`live update`,
		`class="unread-badge">2<`,
	} {
		if !strings.Contains(body, want) {
			t.Errorf("realtime swap missing %q:\n%s", want, body)
		}
	}
	if store.syncCount() != 2 {
		t.Errorf("sync calls = %d, want 2 (one arm-time reconcile plus the event sync)", store.syncCount())
	}
}

// TestRealtimeReconcilesOnArm proves the poll reconciles the watched folder
// when it arms, before any event: a page load after a restart sees mail the
// cache missed while no watcher was live. A changed cache is answered with OOB
// swaps immediately rather than waiting for the next IDLE event.
func TestRealtimeReconcilesOnArm(t *testing.T) {
	store := &fakeMessageStore{
		rows:        []MailMessage{{UID: 9, Subject: "arrived while down"}},
		syncChanged: true,
	}
	src := &fakeFolderSource{folders: []*FolderNode{{Name: "INBOX"}}}
	factory := liveBusFactory()
	mgr := NewWatcherManager(factory.new, WatcherManagerOptions{IdleTimeout: -1, Logger: discardLogger()})
	t.Cleanup(mgr.Close)
	s := realtimeTestServer(t, store, src, mgr)

	req := messageRequest(t, "/mail/updates?folder=INBOX&page=1")
	req.Header.Set("HX-Request", "true")
	rec := httptest.NewRecorder()
	done := make(chan struct{})
	go func() { s.handleMailUpdates(rec, req); close(done) }()
	awaitReceive(t, done, "poll did not answer the arm-time reconcile with a swap")

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", rec.Code)
	}
	body := rec.Body.String()
	for _, want := range []string{`id="realtime"`, `hx-trigger="load"`, `id="message-list"`, `arrived while down`} {
		if !strings.Contains(body, want) {
			t.Errorf("arm-time swap missing %q:\n%s", want, body)
		}
	}
	if store.syncCount() != 1 {
		t.Errorf("sync calls = %d, want 1 (the arm-time reconcile)", store.syncCount())
	}
}

// TestRealtimeIgnoresOtherMailboxEvents proves an event for a mailbox the page
// is not showing does not answer the poll: the handler waits for its own
// mailbox, so the response still targets INBOX after a Sent event.
func TestRealtimeIgnoresOtherMailboxEvents(t *testing.T) {
	store := &fakeMessageStore{rows: []MailMessage{{UID: 1, Subject: "inbox row"}}}
	src := &fakeFolderSource{folders: []*FolderNode{{Name: "INBOX"}, {Name: "Sent"}}}
	factory := liveBusFactory()
	mgr := NewWatcherManager(factory.new, WatcherManagerOptions{IdleTimeout: -1, Logger: discardLogger()})
	t.Cleanup(mgr.Close)
	s := realtimeTestServer(t, store, src, mgr)

	req := messageRequest(t, "/mail/updates?folder=INBOX&page=1")
	req.Header.Set("HX-Request", "true")
	rec := awaitEvent(t, s, req, factory,
		updates.Event{Mailbox: "Sent", Kind: updates.KindNew},
		updates.Event{Mailbox: "INBOX", Kind: updates.KindNew},
	)

	body := rec.Body.String()
	if !strings.Contains(body, `hx-get="/mail/updates?folder=INBOX&amp;page=1"`) {
		t.Errorf("response did not stay scoped to INBOX:\n%s", body)
	}
	if !strings.Contains(body, "inbox row") {
		t.Errorf("response did not render the INBOX list:\n%s", body)
	}
}

// TestRealtimeComposeInProgressIsNotClobbered proves a request made while a
// compose form owns the message pane gets no OOB swaps: only the poller is
// re-armed, so the in-progress draft is left untouched.
func TestRealtimeComposeInProgressIsNotClobbered(t *testing.T) {
	store := &fakeMessageStore{rows: []MailMessage{{UID: 1, Subject: "live update"}}}
	src := &fakeFolderSource{folders: []*FolderNode{{Name: "INBOX", Unread: 2}}}
	factory := liveBusFactory()
	mgr := NewWatcherManager(factory.new, WatcherManagerOptions{IdleTimeout: -1, Logger: discardLogger()})
	t.Cleanup(mgr.Close)
	s := realtimeTestServer(t, store, src, mgr)

	req := messageRequest(t, "/mail/updates?folder=INBOX&page=1")
	req.Header.Set("HX-Request", "true")
	req.Header.Set(composingHeader, "1")
	rec := awaitEvent(t, s, req, factory, updates.Event{Mailbox: "INBOX", Kind: updates.KindNew})

	body := rec.Body.String()
	if !strings.Contains(body, `id="realtime"`) || !strings.Contains(body, `hx-trigger="load"`) {
		t.Errorf("compose poll did not re-arm the poller:\n%s", body)
	}
	if strings.Contains(body, "hx-swap-oob") {
		t.Errorf("compose poll emitted OOB swaps that could clobber the draft:\n%s", body)
	}
	if strings.Contains(body, "live update") || strings.Contains(body, "unread-badge") {
		t.Errorf("compose poll included refreshed pane content:\n%s", body)
	}
	if store.syncCount() != 0 {
		t.Errorf("sync calls = %d while composing, want 0", store.syncCount())
	}
}

// TestRealtimeWithoutManagerReturnsNoContent proves a server with no realtime
// lifecycle wired degrades cleanly instead of looping.
func TestRealtimeWithoutManagerReturnsNoContent(t *testing.T) {
	s := realtimeTestServer(t, &fakeMessageStore{}, nil, nil)
	req := messageRequest(t, "/mail/updates?folder=INBOX&page=1")
	req.Header.Set("HX-Request", "true")
	rec := httptest.NewRecorder()
	s.handleMailUpdates(rec, req)
	if rec.Code != http.StatusNoContent {
		t.Fatalf("status = %d, want 204", rec.Code)
	}
}

// TestMailPageRendersRealtimePoller proves the mail page carries the poller,
// scoped to the selected folder and page, so a browser subscribes on load.
func TestMailPageRendersRealtimePoller(t *testing.T) {
	store := &fakeMessageStore{rows: []MailMessage{{UID: 1, Subject: "hello"}}}
	src := &fakeFolderSource{folders: []*FolderNode{{Name: "INBOX"}}}
	s := realtimeTestServer(t, store, src, nil)

	body := renderMessages(t, s, "/mail/messages?folder=INBOX") // warm path: no poller here
	if strings.Contains(body, `id="realtime"`) {
		t.Errorf("message-list fragment must not carry the poller:\n%s", body)
	}

	mail := renderMail(t, s, "/mail?folder=INBOX", true)
	if !strings.Contains(mail, `id="realtime"`) {
		t.Errorf("mail page missing the realtime poller:\n%s", mail)
	}
	if !strings.Contains(mail, `hx-get="/mail/updates?folder=INBOX&amp;page=1"`) {
		t.Errorf("mail page poller not scoped to the folder/page:\n%s", mail)
	}
}

// TestRealtimeSecondPollDoesNotReconcile proves the reconcile gate end-to-end:
// the first poll, which starts the watcher, reconciles and answers with a swap;
// a second poll that reuses the live watcher must not reconcile, so it blocks
// instead of re-answering immediately (the hot-loop regression).
func TestRealtimeSecondPollDoesNotReconcile(t *testing.T) {
	store := &fakeMessageStore{rows: []MailMessage{{UID: 1, Subject: "x"}}, syncChanged: true}
	src := &fakeFolderSource{folders: []*FolderNode{{Name: "INBOX"}}}
	factory := liveBusFactory()
	// A positive grace, as production uses, keeps the watcher live across polls.
	mgr := NewWatcherManager(factory.new, WatcherManagerOptions{IdleTimeout: time.Minute, Logger: discardLogger()})
	t.Cleanup(mgr.Close)
	s := realtimeTestServer(t, store, src, mgr)

	rec1 := httptest.NewRecorder()
	done1 := make(chan struct{})
	go func() {
		s.handleMailUpdates(rec1, messageRequest(t, "/mail/updates?folder=INBOX&page=1"))
		close(done1)
	}()
	awaitReceive(t, done1, "first poll did not answer the arm-time reconcile")
	if store.syncCount() != 1 {
		t.Fatalf("after poll #1 syncCalls = %d, want 1", store.syncCount())
	}

	// Poll #2 reuses the live watcher: it must block, not reconcile-and-swap.
	ctx, cancel := context.WithCancel(context.WithValue(t.Context(), authUserKey{}, &AuthUser{
		ID: 7, Username: "test1@example.test", Password: "s3cret",
	}))
	rec2 := httptest.NewRecorder()
	done2 := make(chan struct{})
	go func() {
		s.handleMailUpdates(rec2, httptest.NewRequest(http.MethodGet, "/mail/updates?folder=INBOX&page=1", nil).WithContext(ctx))
		close(done2)
	}()
	// The window is the assertion, not a schedule: a poll against a live watcher
	// can only return inside it by reconciling, which no amount of load can
	// cause, so the busy machine this suite runs on cannot make it fail.
	select {
	case <-done2:
		t.Fatal("second poll returned immediately; it reconciled instead of waiting for a live watcher")
	case <-time.After(500 * time.Millisecond):
	}
	cancel()
	awaitReceive(t, done2, "second poll did not return after the request context was cancelled")
	if store.syncCount() != 1 {
		t.Errorf("after poll #2 syncCalls = %d, want 1 (no reconcile on a live watcher)", store.syncCount())
	}
}

// TestRealtimePollURLCarriesTheQuickFilter proves the poller subscribes to the
// list the user is looking at, filter included: a swap that forgot the filter
// would widen a narrowed list on the next delivered message.
func TestRealtimePollURLCarriesTheQuickFilter(t *testing.T) {
	store := &fakeMessageStore{rows: []MailMessage{{UID: 1, Subject: "invoice"}}}
	s := messageTestServer(t, store)

	rec := httptest.NewRecorder()
	s.handleMail(rec, messageRequest(t, "/mail?folder=INBOX&q=invoice&unread=1"))
	if rec.Code != http.StatusOK {
		t.Fatalf("handleMail status = %d, want 200", rec.Code)
	}
	want := `hx-get="/mail/updates?folder=INBOX&amp;page=1&amp;q=invoice&amp;unread=1"`
	if !strings.Contains(rec.Body.String(), want) {
		t.Errorf("poller does not carry the quick filter (%q):\n%s", want, rec.Body.String())
	}
}

// TestRealtimeSwapKeepsTheQuickFilter proves an OOB list refresh answers with the
// filtered page and its match count, not the whole folder.
func TestRealtimeSwapKeepsTheQuickFilter(t *testing.T) {
	store := &fakeMessageStore{
		exists:  9,
		matches: 2,
		rows:    []MailMessage{{UID: 1, Subject: "invoice"}},
	}
	src := &fakeFolderSource{folders: []*FolderNode{{Name: "INBOX"}}}
	factory := liveBusFactory()
	mgr := NewWatcherManager(factory.new, WatcherManagerOptions{IdleTimeout: -1, Logger: discardLogger()})
	t.Cleanup(mgr.Close)
	s := realtimeTestServer(t, store, src, mgr)

	req := messageRequest(t, "/mail/updates?folder=INBOX&page=1&q=invoice&flagged=1")
	req.Header.Set("HX-Request", "true")
	rec := awaitEvent(t, s, req, factory, updates.Event{Mailbox: "INBOX", Kind: updates.KindNew, NumMessages: 3})

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", rec.Code)
	}
	if !store.lastQuery().Filtering {
		t.Fatal("realtime swap rebuilt the list without the filter")
	}
	if store.lastQuery().Filter.Text != "invoice" {
		t.Errorf("realtime swap filter text = %q, want %q", store.lastQuery().Filter.Text, "invoice")
	}
	body := rec.Body.String()
	for _, want := range []string{
		`hx-get="/mail/updates?flagged=1&amp;folder=INBOX&amp;page=1&amp;q=invoice"`,
		`<span class="mail-count-matches">2 matches</span>`,
	} {
		if !strings.Contains(body, want) {
			t.Errorf("realtime swap missing %q:\n%s", want, body)
		}
	}
}

// TestRealtimeFilterResetsThePolledPage proves the poll follows the list
// handler's page rule: a filtered list is page 1, so the re-armed poll cannot
// ask for a page the filter never shows.
func TestRealtimeFilterResetsThePolledPage(t *testing.T) {
	store := &fakeMessageStore{rows: []MailMessage{{UID: 1, Subject: "invoice"}}}
	src := &fakeFolderSource{folders: []*FolderNode{{Name: "INBOX"}}}
	factory := liveBusFactory()
	mgr := NewWatcherManager(factory.new, WatcherManagerOptions{IdleTimeout: -1, Logger: discardLogger()})
	t.Cleanup(mgr.Close)
	s := realtimeTestServer(t, store, src, mgr)

	req := messageRequest(t, "/mail/updates?folder=INBOX&page=4&q=invoice")
	req.Header.Set("HX-Request", "true")
	rec := awaitEvent(t, s, req, factory, updates.Event{Mailbox: "INBOX", Kind: updates.KindNew, NumMessages: 3})

	want := `hx-get="/mail/updates?folder=INBOX&amp;page=1&amp;q=invoice"`
	if !strings.Contains(rec.Body.String(), want) {
		t.Errorf("re-armed poll does not reset the page (%q):\n%s", want, rec.Body.String())
	}
}

// TestRealtimeReconcilesAFolderTheWatcherCapLeftUnwatched proves the fallback
// that keeps a folder past the watcher cap current: it has no IDLE connection,
// so no event can ever arrive for it, and every poll reconciles it at arm time
// instead of blocking on an event that will not come. Without this the second
// open folder would stop updating entirely, which is a worse bug than the
// watcher churn the cap's eviction caused.
func TestRealtimeReconcilesAFolderTheWatcherCapLeftUnwatched(t *testing.T) {
	store := &fakeMessageStore{
		rows:        []MailMessage{{UID: 4, Subject: "unwatched but current"}},
		syncChanged: true,
	}
	factory := &fakeWatcherFactory{}
	mgr := NewWatcherManager(factory.new, WatcherManagerOptions{
		// A grace longer than one poll, as production runs: the pinned INBOX
		// watcher survives between re-arms, so the second poll must not dial again.
		IdleTimeout:        time.Minute,
		MaxWatchersPerUser: 1, // INBOX only, so every other folder is left unwatched
		Logger:             discardLogger(),
	})
	t.Cleanup(mgr.Close)
	s := realtimeTestServer(t, store, nil, mgr)

	for poll := 1; poll <= 2; poll++ {
		req := messageRequest(t, "/mail/updates?folder=Sent&page=1")
		req.Header.Set("HX-Request", "true")
		rec := httptest.NewRecorder()
		done := make(chan struct{})
		go func() { s.handleMailUpdates(rec, req); close(done) }()
		awaitReceive(t, done, fmt.Sprintf("poll %d blocked: an unwatched folder must reconcile at arm time, not wait for an event that cannot arrive", poll))
		if rec.Code != http.StatusOK {
			t.Fatalf("poll %d: status = %d, want 200", poll, rec.Code)
		}
		if body := rec.Body.String(); !strings.Contains(body, "unwatched but current") {
			t.Fatalf("poll %d: response does not carry the reconciled list:\n%s", poll, body)
		}
		if got := store.syncCount(); got != poll {
			t.Fatalf("poll %d: sync calls = %d, want %d (every poll reconciles an unwatched folder)", poll, got, poll)
		}
	}
	if got := factory.count(); got != 1 {
		t.Errorf("watchers created = %d, want 1 (the pinned INBOX only)", got)
	}
}
