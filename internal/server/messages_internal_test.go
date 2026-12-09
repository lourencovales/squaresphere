package server

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"git.assilvestrar.club/lourenco/squaresphere"
	"git.assilvestrar.club/lourenco/squaresphere/internal/web"
)

// fakeMessageStore is the MessageStore seam stand-in. It records how often the
// handler reads the cache and syncs, so a test can prove a warm cache is served
// without ever touching the syncer, and it can report a partial cache that is
// still syncing.
// The realtime poll calls the store from the server's own goroutine while the
// test goroutine reads the same fake, so every field is behind mu and is reached
// through a method: a direct field read could slip past the lock. The fields
// below the mutex may be set in the composite literal, before any goroutine
// starts; after that, only the methods touch them.
type fakeMessageStore struct {
	mu sync.Mutex

	unsynced bool
	rows     []MailMessage
	listErr  error
	syncErr  error

	// syncing/cached/exists model a partial cache: the list is still being
	// filled, so the handler must show progress rather than an empty state.
	syncing bool
	cached  int
	exists  int
	matches int

	// syncChanged makes the fake report that a sync changed the cache, so a
	// test can drive the realtime poll's arm-time reconcile into pushing an
	// immediate OOB swap.
	syncChanged bool

	// forgetErr makes the ghost-row drop itself fail.
	forgetErr error

	// observed is what the fake recorded about the calls it served. It lives in
	// its own struct so that a test cannot read a counter or a last query
	// without the lock: the accessors below are the only way in.
	observed fakeMessageStoreObserved
}

// fakeMessageStoreObserved is the call log fakeMessageStore keeps.
type fakeMessageStoreObserved struct {
	listCalls  int
	syncCalls  int
	lastQuery  MessageQuery
	lastLimit  int
	lastOffset int

	// syncHadDeadline records whether the handler gave the sync a bounded
	// context, so a test can prove a huge first folder cannot hang the request.
	syncHadDeadline bool

	// forgetCalls and lastForgotten record the ghost rows the handler asked the
	// store to drop after an open answered "message not found".
	forgetCalls   int
	lastForgotten MessageOpenQuery
}

func (f *fakeMessageStore) ListMessages(_ context.Context, q MessageQuery, limit, offset int) (CachedPage, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.observed.listCalls++
	f.observed.lastQuery, f.observed.lastLimit, f.observed.lastOffset = q, limit, offset
	if f.unsynced {
		return CachedPage{}, ErrFolderNotSynced
	}
	// The page carries a copy: ForgetMessage deletes in place, and a reader of
	// the returned slice is not holding this lock.
	return CachedPage{
		Messages: slices.Clone(f.rows),
		Syncing:  f.syncing,
		Cached:   f.cached,
		Exists:   f.exists,
		Matches:  f.matches,
	}, f.listErr
}

// ForgetMessage records the row the handler dropped for a message the server no
// longer holds, and removes it from what a later list read serves, as the real
// store's cache delete does.
func (f *fakeMessageStore) ForgetMessage(_ context.Context, userID int64, mailbox string, uid uint32) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.observed.forgetCalls++
	f.observed.lastForgotten = MessageOpenQuery{UserID: userID, Mailbox: mailbox, UID: uid}
	if f.forgetErr != nil {
		return f.forgetErr
	}
	f.rows = slices.DeleteFunc(f.rows, func(m MailMessage) bool { return m.UID == uid })
	return nil
}

func (f *fakeMessageStore) SyncFolder(ctx context.Context, q MessageQuery) (bool, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.observed.syncCalls++
	f.observed.lastQuery = q
	if _, ok := ctx.Deadline(); ok {
		f.observed.syncHadDeadline = true
	}
	if f.syncErr != nil {
		return false, f.syncErr
	}
	f.unsynced = false
	return f.syncChanged, nil
}

// The accessors below are how a test reads what the fake observed, so no read
// of the record happens outside mu.

func (f *fakeMessageStore) syncCount() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.observed.syncCalls
}

func (f *fakeMessageStore) listCount() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.observed.listCalls
}

func (f *fakeMessageStore) forgetCount() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.observed.forgetCalls
}

func (f *fakeMessageStore) lastQuery() MessageQuery {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.observed.lastQuery
}

func (f *fakeMessageStore) lastListLimit() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.observed.lastLimit
}

func (f *fakeMessageStore) lastListOffset() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.observed.lastOffset
}

func (f *fakeMessageStore) lastForgottenQuery() MessageOpenQuery {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.observed.lastForgotten
}

func (f *fakeMessageStore) sawSyncDeadline() bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.observed.syncHadDeadline
}

// messageTestServer builds the real templates over a fake message store.
func messageTestServer(t *testing.T, store MessageStore) *Server {
	t.Helper()
	ren, err := web.New(squaresphere.Templates())
	if err != nil {
		t.Fatalf("web.New: %v", err)
	}
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	return New(logger, ren, nil, WithMessages(store))
}

// messageRequest builds an authenticated GET request with a user id, as
// requireAuth leaves it.
func messageRequest(t *testing.T, target string) *http.Request {
	t.Helper()
	ctx := context.WithValue(t.Context(), authUserKey{}, &AuthUser{
		ID:       7,
		Username: "test1@example.test",
		Password: "s3cret",
	})
	return httptest.NewRequest(http.MethodGet, target, nil).WithContext(ctx)
}

// renderMessages drives handleMailMessages and asserts a 200, returning the
// list region's markup. The route answers every entry path with the mailbox
// document (v2.0 ticket 04), so these list tests read the element a swap's
// hx-select picks out of it, not the whole page.
func renderMessages(t *testing.T, s *Server, target string) string {
	t.Helper()
	rec := httptest.NewRecorder()
	s.handleMailMessages(rec, messageRequest(t, target))
	if rec.Code != http.StatusOK {
		t.Fatalf("handleMailMessages(%s) status = %d, want 200", target, rec.Code)
	}
	return messageListMarkup(t, rec.Body.String())
}

// messageListMarkup returns the #message-list element's markup from a rendered
// list page, byte for byte: the route answers every entry path with the mailbox
// document (v2.0 ticket 04), and a swap's hx-select picks this element out of
// it. Re-rendering a parsed node would rewrite attributes, so the element is cut
// from the response instead.
func messageListMarkup(t *testing.T, body string) string {
	t.Helper()
	id := strings.Index(body, `id="message-list"`)
	if id < 0 {
		t.Fatalf("the rendered page has no #message-list region:\n%s", body)
	}
	start := strings.LastIndex(body[:id], "<div")
	if start < 0 {
		t.Fatalf("#message-list is not a div:\n%s", body)
	}
	depth := 0
	for i := start; i < len(body); {
		open := strings.Index(body[i:], "<div")
		close := strings.Index(body[i:], "</div>")
		if close < 0 {
			break
		}
		if open >= 0 && open < close {
			depth++
			i += open + len("<div")
			continue
		}
		depth--
		i += close + len("</div>")
		if depth == 0 {
			return body[start:i]
		}
	}
	t.Fatalf("#message-list is not closed:\n%s", body)
	return ""
}

// TestMessageListRendersCachedRows pins the rows and the unread and flagged
// states, all read from the store without a sync.
func TestMessageListRendersCachedRows(t *testing.T) {
	date := time.Now().Add(-3 * time.Hour)
	store := &fakeMessageStore{rows: []MailMessage{
		{UID: 42, From: "Alice Example", Subject: "Hello there", Date: date, Size: 2048, Unread: true, Flagged: true, HasAttachment: true},
		{UID: 41, From: "bob@example.test", Subject: "Re: Hello", Date: date, Size: 512},
	}}
	s := messageTestServer(t, store)

	body := renderMessages(t, s, "/mail/messages?folder=INBOX")

	for _, want := range []string{
		`<div class="message-row unread" data-message-row="42">`,
		`<span class="message-from" title="Alice Example">Alice Example</span>`,
		`<span class="message-from" title="bob@example.test">bob@example.test</span>`,
		`Hello there`,
		`Re: Hello`,
		`<span class="message-date">3h</span>`,
		`class="message-unread-dot" aria-hidden="true"`,
		`class="message-glyph message-glyph-flag" role="img" aria-label="Flagged"`,
	} {
		if !strings.Contains(body, want) {
			t.Errorf("message list missing %q:\n%s", want, body)
		}
	}

	// Only the first message is unread.
	if got := strings.Count(body, `class="message-row unread"`); got != 1 {
		t.Errorf("unread row count = %d, want 1", got)
	}

	// The unread dot marks the unread row alone; the read row has none.
	if got := strings.Count(body, `class="message-unread-dot"`); got != 1 {
		t.Errorf("unread dot count = %d, want 1", got)
	}
}

// TestMessageListWarmCacheRevalidatesOnceAndRenders is the warm-folder
// assertion, rewritten: a folder whose cache is warm is served from the store
// and revalidated once on select — never left unasked, and never synced per
// row — so a change another client made does not stay invisible forever, and a
// revalidation that changed nothing does not pay for a second read.
func TestMessageListWarmCacheRevalidatesOnceAndRenders(t *testing.T) {
	store := &fakeMessageStore{rows: []MailMessage{{UID: 1, Subject: "from cache"}}}
	s := messageTestServer(t, store)

	body := renderMessages(t, s, "/mail/messages?folder=INBOX")

	if !strings.Contains(body, "from cache") {
		t.Errorf("warm list did not render the cached row:\n%s", body)
	}
	if store.syncCount() != 1 {
		t.Errorf("warm cache triggered %d sync(s), want 1 revalidation", store.syncCount())
	}
	if store.listCount() != 1 {
		t.Errorf("warm cache read the store %d time(s), want 1 (the revalidation changed nothing, so no re-read)", store.listCount())
	}
}

// TestMessageListColdCacheSyncsThenRenders covers the cold path: the store
// reports an unsynced folder, the handler syncs once, and the re-read renders.
func TestMessageListColdCacheSyncsThenRenders(t *testing.T) {
	store := &fakeMessageStore{unsynced: true, rows: []MailMessage{{UID: 9, Subject: "synced row"}}}
	s := messageTestServer(t, store)

	body := renderMessages(t, s, "/mail/messages?folder=INBOX")

	if store.syncCount() != 1 {
		t.Errorf("cold cache triggered %d sync(s), want 1", store.syncCount())
	}
	if store.listCount() != 2 {
		t.Errorf("cold cache read the store %d time(s), want 2 (before and after sync)", store.listCount())
	}
	if !strings.Contains(body, "synced row") {
		t.Errorf("list after cold sync is missing the synced row:\n%s", body)
	}
}

// TestMessageListColdSyncUsesBoundedContext proves the handler bounds the cold
// sync with a deadline, so a huge first folder cannot hang the request.
func TestMessageListColdSyncUsesBoundedContext(t *testing.T) {
	store := &fakeMessageStore{unsynced: true, rows: []MailMessage{{UID: 9}}}
	s := messageTestServer(t, store)

	renderMessages(t, s, "/mail/messages?folder=INBOX")

	if store.syncCount() != 1 {
		t.Fatalf("cold cache triggered %d sync(s), want 1", store.syncCount())
	}
	if !store.sawSyncDeadline() {
		t.Error("cold sync context has no deadline; a huge first folder could hang the request")
	}
}

// TestMessageListColdSyncFailureRendersError keeps a failed sync from failing
// the page.
func TestMessageListColdSyncFailureRendersError(t *testing.T) {
	store := &fakeMessageStore{unsynced: true, syncErr: errors.New("imap unavailable")}
	s := messageTestServer(t, store)

	body := renderMessages(t, s, "/mail/messages?folder=INBOX")

	if store.syncCount() != 1 {
		t.Errorf("sync attempts = %d, want 1", store.syncCount())
	}
	if !strings.Contains(body, `class="message-error status status-error"`) {
		t.Errorf("failed sync is missing the error notice:\n%s", body)
	}
}

// TestMessageListEmptyState covers a synced folder with no messages.
func TestMessageListEmptyState(t *testing.T) {
	s := messageTestServer(t, &fakeMessageStore{})

	body := renderMessages(t, s, "/mail/messages?folder=INBOX")

	if !strings.Contains(body, `class="panel empty-state"`) {
		t.Errorf("empty folder is missing the empty state:\n%s", body)
	}
	if strings.Contains(body, `class="message-rows"`) {
		t.Errorf("empty folder rendered rows:\n%s", body)
	}
}

// TestMessageListLoadingState pins the htmx loading indicator: an in-flight
// request reveals the indicator the htmx request class targets.
func TestMessageListLoadingState(t *testing.T) {
	s := messageTestServer(t, &fakeMessageStore{})

	body := renderMessages(t, s, "/mail/messages?folder=INBOX")

	for _, want := range []string{
		`id="message-list-loading"`,
		`class="message-loading htmx-indicator"`,
		`hx-indicator="#message-list-loading"`,
		`role="status"`,
	} {
		if !strings.Contains(body, want) {
			t.Errorf("message list missing the loading state %q:\n%s", want, body)
		}
	}
}

// TestMessageListPaginationIssuesHTMXRequest covers the pager: on page 2 of a
// longer folder the newer and older links swap only the list fragment.
func TestMessageListPaginationIssuesHTMXRequest(t *testing.T) {
	store := &fakeMessageStore{rows: make([]MailMessage, defaultMessagePageSize+1)}
	s := messageTestServer(t, store)

	body := renderMessages(t, s, "/mail/messages?folder=INBOX&page=2")

	for _, want := range []string{
		`hx-get="/mail/messages?focus=list&amp;folder=INBOX&amp;page=3"`,
		`hx-get="/mail/messages?focus=list&amp;folder=INBOX&amp;page=1"`,
		`hx-target="#message-list"`,
		`hx-swap="outerHTML"`,
		`Page 2`,
	} {
		if !strings.Contains(body, want) {
			t.Errorf("pager missing %q:\n%s", want, body)
		}
	}
	if strings.Contains(body, "pager-newer") == false || strings.Contains(body, "pager-older") == false {
		t.Errorf("pager is missing a newer or older link:\n%s", body)
	}
}

// TestMessageListPageNoNextLinkOnLastPage keeps the older link off the final
// page: a short page is the last one.
func TestMessageListPageNoNextLinkOnLastPage(t *testing.T) {
	store := &fakeMessageStore{rows: []MailMessage{{UID: 1}}}
	s := messageTestServer(t, store)

	body := renderMessages(t, s, "/mail/messages?folder=INBOX&page=2")

	if strings.Contains(body, "pager-older") {
		t.Errorf("last page rendered an older link:\n%s", body)
	}
	if !strings.Contains(body, "pager-newer") {
		t.Errorf("page 2 is missing its newer link:\n%s", body)
	}
}

// TestMessageListQueryPassedToStore pins the paging arithmetic and the account
// key handed to the store.
func TestMessageListQueryPassedToStore(t *testing.T) {
	store := &fakeMessageStore{}
	s := messageTestServer(t, store)

	renderMessages(t, s, "/mail/messages?folder=Sent&page=3")

	if store.lastQuery().UserID != 7 {
		t.Errorf("store user id = %d, want 7", store.lastQuery().UserID)
	}
	if store.lastQuery().Mailbox != "Sent" {
		t.Errorf("store mailbox = %q, want Sent", store.lastQuery().Mailbox)
	}
	if store.lastListLimit() != defaultMessagePageSize+1 {
		t.Errorf("store limit = %d, want page size + lookahead (%d)", store.lastListLimit(), defaultMessagePageSize+1)
	}
	if want := 2 * defaultMessagePageSize; store.lastListOffset() != want {
		t.Errorf("store offset = %d, want %d", store.lastListOffset(), want)
	}
}

// TestMessageListClampsOverflowingPage proves a huge page value is clamped so
// Offset cannot overflow negative and render an error page instead of an empty
// one.
func TestMessageListClampsOverflowingPage(t *testing.T) {
	store := &fakeMessageStore{}
	s := messageTestServer(t, store)

	renderMessages(t, s, "/mail/messages?folder=INBOX&page=9000000000000000000")

	if store.lastQuery().Page != maxMessagePage {
		t.Errorf("page = %d, want clamped to %d", store.lastQuery().Page, maxMessagePage)
	}
	if store.lastListOffset() < 0 {
		t.Errorf("offset = %d, want a non-negative row the store accepts", store.lastListOffset())
	}
}

// TestMailPageRendersMessageListForSelectedFolder proves the full mail page
// carries the list, and that an unknown ?folder= falls back to INBOX for both
// the tree and the list.
func TestMailPageRendersMessageListForSelectedFolder(t *testing.T) {
	store := &fakeMessageStore{rows: []MailMessage{{UID: 1, Subject: "in page"}}}
	s := messageTestServer(t, store)

	rec := httptest.NewRecorder()
	s.handleMail(rec, messageRequest(t, "/mail"))
	if rec.Code != http.StatusOK {
		t.Fatalf("handleMail status = %d, want 200", rec.Code)
	}
	body := rec.Body.String()
	if !strings.Contains(body, `id="mail-pane"`) || !strings.Contains(body, "in page") {
		t.Errorf("full mail page is missing the message list:\n%s", body)
	}
	if store.lastQuery().Mailbox != "INBOX" {
		t.Errorf("mail page listed %q, want INBOX", store.lastQuery().Mailbox)
	}
}

// TestMessagePageSizeClampsStoredValue proves a stored page size outside the
// accepted range is clamped before it reaches the store, so a value that
// bypassed the settings form cannot drive an unbounded list (review-37).
func TestMessagePageSizeClampsStoredValue(t *testing.T) {
	if got := messagePageSize(&AuthUser{PageSize: maxSettingsPageSize + 100}); got != maxSettingsPageSize {
		t.Errorf("messagePageSize(over max) = %d, want clamped to %d", got, maxSettingsPageSize)
	}
	if got := messagePageSize(&AuthUser{}); got != defaultMessagePageSize {
		t.Errorf("messagePageSize(unset) = %d, want the default %d", got, defaultMessagePageSize)
	}
}

// TestMessageListSyncingShowsProgressNotEmpty proves a partially populated
// folder renders an honest progress signal instead of a phantom empty state.
func TestMessageListSyncingShowsProgressNotEmpty(t *testing.T) {
	store := &fakeMessageStore{syncing: true, cached: 7, exists: 200}
	s := messageTestServer(t, store)

	body := renderMessages(t, s, "/mail/messages?folder=INBOX")

	for _, want := range []string{
		`class="message-syncing"`,
		`role="status"`,
		"Syncing… 7 of 200",
	} {
		if !strings.Contains(body, want) {
			t.Errorf("syncing list missing %q:\n%s", want, body)
		}
	}
	if strings.Contains(body, `class="panel empty-state"`) {
		t.Errorf("syncing folder rendered a phantom empty state:\n%s", body)
	}
}

// TestMessageListSyncingRendersCachedRowsWithProgress proves the partial rows
// and the progress line coexist while older pages are still being filled.
func TestMessageListSyncingRendersCachedRowsWithProgress(t *testing.T) {
	store := &fakeMessageStore{
		syncing: true, cached: 51, exists: 200,
		rows: []MailMessage{{UID: 1, Subject: "partial row"}},
	}
	s := messageTestServer(t, store)

	body := renderMessages(t, s, "/mail/messages?folder=INBOX")

	if !strings.Contains(body, "partial row") {
		t.Errorf("syncing list dropped its cached rows:\n%s", body)
	}
	if !strings.Contains(body, "Syncing… 51 of 200") {
		t.Errorf("syncing list is missing its progress line:\n%s", body)
	}
}

// TestMessageListSyncingResumesFill proves a folder already marked syncing is
// handed back to the store to keep filling, not just the very first unsynced
// read, so a crashed partial sync restarts.
func TestMessageListSyncingResumesFill(t *testing.T) {
	store := &fakeMessageStore{syncing: true, cached: 1, exists: 200, rows: []MailMessage{{UID: 1}}}
	s := messageTestServer(t, store)

	renderMessages(t, s, "/mail/messages?folder=INBOX")

	if store.syncCount() != 1 {
		t.Errorf("syncing folder triggered %d sync(s), want 1", store.syncCount())
	}
	if store.listCount() != 2 {
		t.Errorf("syncing folder read the store %d time(s), want 2 (before and after sync)", store.listCount())
	}
}

// TestMessageListNextOnlyAsDeepAsCacheFilled proves Next is offered only once a
// lookahead row is cached, so a partial cache never serves shifted offsets from
// a page whose successor is not there yet.
func TestMessageListNextOnlyAsDeepAsCacheFilled(t *testing.T) {
	onePage := &fakeMessageStore{
		syncing: true, cached: defaultMessagePageSize, exists: 200,
		rows: make([]MailMessage, defaultMessagePageSize),
	}
	body := renderMessages(t, messageTestServer(t, onePage), "/mail/messages?folder=INBOX")
	if strings.Contains(body, "pager-older") {
		t.Errorf("Next offered with only one page cached:\n%s", body)
	}

	deeper := &fakeMessageStore{
		syncing: true, cached: defaultMessagePageSize + 1, exists: 200,
		rows: make([]MailMessage, defaultMessagePageSize+1),
	}
	body = renderMessages(t, messageTestServer(t, deeper), "/mail/messages?folder=INBOX")
	if !strings.Contains(body, "pager-older") {
		t.Errorf("Next withheld though a lookahead row is cached:\n%s", body)
	}
}

// TestMessageLinksPushHistoryAndCarryTheirOrigin proves opening a message is a
// deliberate history entry: the row link pushes the message URL, and the URL
// carries the list page it came from so Back can return to it.
func TestMessageLinksPushHistoryAndCarryTheirOrigin(t *testing.T) {
	store := &fakeMessageStore{rows: []MailMessage{{UID: 42, Subject: "Hello there"}}}
	s := messageTestServer(t, store)

	body := renderMessages(t, s, "/mail/messages?folder=INBOX&page=2")

	for _, want := range []string{
		`hx-push-url="true"`,
		`back=%2Fmail%3Ffolder%3DINBOX%26page%3D2`,
	} {
		if !strings.Contains(body, want) {
			t.Errorf("message row missing %q:\n%s", want, body)
		}
	}
}

// TestMessageListFocusesAfterBackOrPaging proves the list takes focus only when
// the swap removed its trigger: a Back or pager request carries focus=list, a
// quick-filter swap does not and keeps focus in its input.
func TestMessageListFocusesAfterBackOrPaging(t *testing.T) {
	store := &fakeMessageStore{rows: make([]MailMessage, defaultMessagePageSize+1)}
	s := messageTestServer(t, store)

	focused := renderMessages(t, s, "/mail/messages?folder=INBOX&page=1&focus=list")
	for _, want := range []string{
		`id="message-list"`,
		`data-focus-after-swap data-focus-target`,
		`id="message-pager-older"`,
	} {
		if !strings.Contains(focused, want) {
			t.Errorf("focused list missing %q:\n%s", want, focused)
		}
	}

	plain := renderMessages(t, s, "/mail/messages?folder=INBOX&page=1")
	if strings.Contains(plain, "data-focus-after-swap") {
		t.Errorf("an ordinary list render would steal focus from the quick filter:\n%s", plain)
	}
}
