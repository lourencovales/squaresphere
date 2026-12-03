package server

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"regexp"
	"strings"
	"testing"

	goimap "github.com/emersion/go-imap/v2"

	"git.assilvestrar.club/lourenco/webmail/internal/imap"
	"git.assilvestrar.club/lourenco/webmail/internal/undo"
)

// fakeUndoMover is the UndoMover seam stand-in: it records the inverse moves the
// handler asked for, and can be told to fail.
type fakeUndoMover struct {
	calls []UndoMove
	err   error
}

func (f *fakeUndoMover) MoveBack(_ context.Context, u UndoMove) error {
	f.calls = append(f.calls, u)
	return f.err
}

// undoTestServer builds the moved-to server with the undo seam wired, so a
// reversible move announces itself with the toast that offers its undo.
func undoTestServer(t *testing.T, store MessageStore, bulk BulkActions, mover UndoMover) *Server {
	t.Helper()
	s := bulkMoveTestServer(t, store, bulk, moveFolders(), &fakeMoveProbe{available: true})
	if mover != nil {
		WithUndoMover(mover)(s)
	}
	return s
}

// undoRequest builds the toast's POST: the CSRF token, the list to re-render
// (folder, page, quick filter) and nothing else — the id is in the path, because
// the entry it names is the whole identity of the action.
func undoRequest(t *testing.T, target string, form url.Values) *http.Request {
	t.Helper()
	req := actionRequest(t, target, form)
	id := strings.TrimPrefix(target, undoURL)
	req.SetPathValue("id", id)
	return req
}

// undoURLPattern finds the undo endpoint the toast offers.
var undoURLPattern = regexp.MustCompile(`action="(/undo/[^"]+)"`)

// TestBulkMoveOffersUndoInAToast proves a reversible move answers with the toast
// out of band: the moved action's own sentence, and a real form post to the undo
// route carrying the CSRF token and the list to come back to.
func TestBulkMoveOffersUndoInAToast(t *testing.T) {
	store := &fakeMessageStore{rows: []MailMessage{{UID: 5, Subject: "survivor"}}}
	bulk := &fakeBulkActions{destUIDs: []uint32{41, 42}}
	s := undoTestServer(t, store, bulk, &fakeUndoMover{})

	rec := bulkBody(t, s, s.handleMailBulkMove,
		actionRequest(t, "/mail/bulk/move", bulkMoveForm("csrf-1", "Trash", "2", "5")))

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", rec.Code)
	}
	body := rec.Body.String()
	for _, want := range []string{
		`id="toast"`,
		`class="toast-region"`,
		`role="status"`,
		`aria-live="polite"`,
		`hx-swap-oob="true"`,
		`class="toast"`,
		"Moved 2 messages to Trash.",
		`name="csrf_token" value="csrf-1"`,
		`name="folder" value="INBOX"`,
		`name="page" value="2"`,
	} {
		if !strings.Contains(body, want) {
			t.Errorf("the move response is missing %q:\n%s", want, body)
		}
	}
	if !undoURLPattern.MatchString(body) {
		t.Errorf("the toast carries no undo form post:\n%s", body)
	}
	// The toast takes the place of the status line: one sentence, in one place.
	if strings.Contains(body, `class="message-status"`) {
		t.Errorf("the move rendered both a status line and a toast:\n%s", body)
	}
}

// TestUndoMovesTheMessagesBack proves the toast's button works: the entry's id
// reaches the stack, the inverse move names the folder the messages are in and
// the one they came from, and the response re-renders the list with the toast
// region emptied.
func TestUndoMovesTheMessagesBack(t *testing.T) {
	store := &fakeMessageStore{rows: []MailMessage{{UID: 5, Subject: "survivor"}}}
	bulk := &fakeBulkActions{destUIDs: []uint32{41, 42}}
	mover := new(fakeUndoMover)
	s := undoTestServer(t, store, bulk, mover)

	moved := bulkBody(t, s, s.handleMailBulkMove,
		actionRequest(t, "/mail/bulk/move", bulkMoveForm("csrf-1", "Trash", "2", "5")))
	undoPath := undoURLPattern.FindStringSubmatch(moved.Body.String())
	if undoPath == nil {
		t.Fatalf("the move response offers no undo:\n%s", moved.Body.String())
	}

	form := url.Values{"csrf_token": {"csrf-1"}, "folder": {"INBOX"}, "page": {"2"}}
	rec := bulkBody(t, s, s.handleMailUndo, undoRequest(t, undoPath[1], form))

	if rec.Code != http.StatusOK {
		t.Fatalf("undo status = %d, want 200", rec.Code)
	}
	if len(mover.calls) != 1 {
		t.Fatalf("MoveBack called %d times, want 1", len(mover.calls))
	}
	call := mover.calls[0]
	if call.Mailbox != "Trash" || call.Origin != "INBOX" {
		t.Errorf("MoveBack mailbox/origin = %q/%q, want Trash/INBOX", call.Mailbox, call.Origin)
	}
	if len(call.UIDs) != 2 || call.UIDs[0] != 41 || call.UIDs[1] != 42 {
		t.Errorf("MoveBack UIDs = %v, want the COPYUID answer [41 42]", call.UIDs)
	}
	if call.UserID != 7 || call.Username != "test1@example.test" || call.Password != "s3cret" {
		t.Errorf("MoveBack identity = %+v, want the authenticated user", call)
	}

	body := rec.Body.String()
	if !strings.Contains(body, `class="message-list"`) {
		t.Errorf("the undo response does not re-render the list:\n%s", body)
	}
	if !strings.Contains(body, "Moved back to INBOX.") {
		t.Errorf("the undo response does not say what it did:\n%s", body)
	}
	if !strings.Contains(body, `id="toast"`) || strings.Contains(body, `class="toast"`) {
		t.Errorf("the undo response does not empty the toast region:\n%s", body)
	}
	if store.lastQuery().Mailbox != "INBOX" || store.lastQuery().Page != 2 {
		t.Errorf("re-rendered list = %q page %d, want INBOX page 2", store.lastQuery().Mailbox, store.lastQuery().Page)
	}
}

// TestUndoResolvesByMessageIDWithoutCopyUID proves the fallback identity reaches
// the mover: a move that recorded Message-IDs instead of destination UIDs undoes
// through them.
func TestUndoResolvesByMessageIDWithoutCopyUID(t *testing.T) {
	bulk := &fakeBulkActions{messageIDs: []string{"abc@example.test"}}
	mover := new(fakeUndoMover)
	s := undoTestServer(t, &fakeMessageStore{}, bulk, mover)

	moved := bulkBody(t, s, s.handleMailBulkMove,
		actionRequest(t, "/mail/bulk/move", bulkMoveForm("csrf-1", "Trash", "2")))
	match := undoURLPattern.FindStringSubmatch(moved.Body.String())
	if match == nil {
		t.Fatalf("the move response offers no undo:\n%s", moved.Body.String())
	}

	form := url.Values{"csrf_token": {"csrf-1"}, "folder": {"INBOX"}, "page": {"2"}}
	bulkBody(t, s, s.handleMailUndo, undoRequest(t, match[1], form))

	if len(mover.calls) != 1 {
		t.Fatalf("MoveBack called %d times, want 1", len(mover.calls))
	}
	if got := mover.calls[0].MessageIDs; len(got) != 1 || got[0] != "abc@example.test" {
		t.Errorf("MoveBack MessageIDs = %v, want the captured id", got)
	}
	if len(mover.calls[0].UIDs) != 0 {
		t.Errorf("MoveBack UIDs = %v, want none without COPYUID", mover.calls[0].UIDs)
	}
}

// TestUndoOfAnUnclaimableIDRendersTheErrorPartial proves an id the stack cannot
// claim — one that never existed, one already used, and (internal/undo's own
// test) one that expired — renders the standard error partial and runs nothing.
func TestUndoOfAnUnclaimableIDRendersTheErrorPartial(t *testing.T) {
	bulk := &fakeBulkActions{destUIDs: []uint32{41}}
	mover := new(fakeUndoMover)
	s := undoTestServer(t, &fakeMessageStore{}, bulk, mover)

	form := url.Values{"csrf_token": {"csrf-1"}, "folder": {"INBOX"}, "page": {"1"}}
	unknown := bulkBody(t, s, s.handleMailUndo, undoRequest(t, undoURL+"/unknown", form))
	if unknown.Code != http.StatusNotFound {
		t.Errorf("unknown id status = %d, want 404", unknown.Code)
	}
	if body := unknown.Body.String(); !strings.Contains(body, `class="error"`) || !strings.Contains(body, undoExpiredError) {
		t.Errorf("unknown id did not render the error partial:\n%s", body)
	}
	if len(mover.calls) != 0 {
		t.Errorf("MoveBack called %d times for an unknown id, want 0", len(mover.calls))
	}

	// A real entry, claimed once: the second claim is the same unclaimable id.
	moved := bulkBody(t, s, s.handleMailBulkMove,
		actionRequest(t, "/mail/bulk/move", bulkMoveForm("csrf-1", "Trash", "2")))
	match := undoURLPattern.FindStringSubmatch(moved.Body.String())
	if match == nil {
		t.Fatalf("the move response offers no undo:\n%s", moved.Body.String())
	}
	if rec := bulkBody(t, s, s.handleMailUndo, undoRequest(t, match[1], form)); rec.Code != http.StatusOK {
		t.Fatalf("first undo status = %d, want 200", rec.Code)
	}
	replay := bulkBody(t, s, s.handleMailUndo, undoRequest(t, match[1], form))
	if replay.Code != http.StatusNotFound {
		t.Errorf("replayed undo status = %d, want 404", replay.Code)
	}
	if body := replay.Body.String(); !strings.Contains(body, `class="error"`) {
		t.Errorf("replayed undo did not render the error partial:\n%s", body)
	}
	if len(mover.calls) != 1 {
		t.Errorf("MoveBack called %d times, want exactly the first undo", len(mover.calls))
	}
}

// TestUndoRefusesAnotherAccountsEntry proves the id is not a capability anyone
// can use: an entry pushed for one account cannot be claimed by another, so a
// leaked id cannot move a stranger's mail.
func TestUndoRefusesAnotherAccountsEntry(t *testing.T) {
	mover := new(fakeUndoMover)
	s := undoTestServer(t, &fakeMessageStore{}, &fakeBulkActions{}, mover)
	s.undo = undo.NewStack(undo.DefaultMaxSize, undo.DefaultTimeout)
	entry := s.undo.Push(99, "Moved 1 message to Trash.", func(context.Context) error {
		t.Error("the undo command ran for another account")
		return nil
	})

	form := url.Values{"csrf_token": {"csrf-1"}, "folder": {"INBOX"}, "page": {"1"}}
	rec := bulkBody(t, s, s.handleMailUndo, undoRequest(t, undoURL+entry.ID, form))

	if rec.Code != http.StatusNotFound {
		t.Errorf("status = %d, want 404", rec.Code)
	}
	if len(mover.calls) != 0 {
		t.Errorf("MoveBack called %d times, want 0", len(mover.calls))
	}
}

// TestUndoRejectsBadCSRF proves the undo is a write like every other: a POST
// without the session's token is refused before the stack is asked.
func TestUndoRejectsBadCSRF(t *testing.T) {
	mover := new(fakeUndoMover)
	s := undoTestServer(t, &fakeMessageStore{}, &fakeBulkActions{}, mover)
	entry := s.undo.Push(7, "Moved 1 message to Trash.", func(context.Context) error {
		t.Error("the undo command ran before the CSRF token was checked")
		return nil
	})

	form := url.Values{"csrf_token": {"wrong"}, "folder": {"INBOX"}, "page": {"1"}}
	rec := bulkBody(t, s, s.handleMailUndo, undoRequest(t, undoURL+entry.ID, form))

	if rec.Code != http.StatusForbidden {
		t.Errorf("status = %d, want 403", rec.Code)
	}
	if len(mover.calls) != 0 {
		t.Errorf("MoveBack called %d times, want 0", len(mover.calls))
	}
}

// TestUndoReportsAFailedInverseMove proves a move that cannot be taken back is
// reported in the list it came from, and that the entry is spent either way — an
// undo is attempted once, not retried by replaying the form.
func TestUndoReportsAFailedInverseMove(t *testing.T) {
	bulk := &fakeBulkActions{destUIDs: []uint32{41}}
	mover := &fakeUndoMover{err: errors.New("IMAP is unreachable")}
	s := undoTestServer(t, &fakeMessageStore{}, bulk, mover)

	moved := bulkBody(t, s, s.handleMailBulkMove,
		actionRequest(t, "/mail/bulk/move", bulkMoveForm("csrf-1", "Trash", "2")))
	match := undoURLPattern.FindStringSubmatch(moved.Body.String())
	if match == nil {
		t.Fatalf("the move response offers no undo:\n%s", moved.Body.String())
	}

	form := url.Values{"csrf_token": {"csrf-1"}, "folder": {"INBOX"}, "page": {"1"}}
	rec := bulkBody(t, s, s.handleMailUndo, undoRequest(t, match[1], form))

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200 with the failure reported in the list", rec.Code)
	}
	if body := rec.Body.String(); !strings.Contains(body, undoFailedError) {
		t.Errorf("the list does not report the failed undo:\n%s", body)
	}
	if again := bulkBody(t, s, s.handleMailUndo, undoRequest(t, match[1], form)); again.Code != http.StatusNotFound {
		t.Errorf("replayed undo status = %d, want 404: the entry is spent", again.Code)
	}
	if len(mover.calls) != 1 {
		t.Errorf("MoveBack called %d times, want 1", len(mover.calls))
	}
}

// TestAttentionMoveOffersUndoInAToast proves the second move surface carries the
// same toast: Reply Later and Set Aside are reversible moves too.
func TestAttentionMoveOffersUndoInAToast(t *testing.T) {
	bulk := &fakeBulkActions{destUIDs: []uint32{41}}
	s := attentionTestServer(t, &fakeMessageStore{}, bulk, moveFolders(), &fakeMoveProbe{available: true},
		&fakeAttentionFolders{source: moveFolders()})
	WithUndoMover(new(fakeUndoMover))(s)

	rec := bulkBody(t, s, s.handleMailAttention,
		actionRequest(t, "/mail/attention?which=reply-later", attentionForm(attentionReplyLaterParam, "csrf-1", "2")))

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", rec.Code)
	}
	body := rec.Body.String()
	if !strings.Contains(body, `id="toast"`) || !strings.Contains(body, `hx-swap-oob="true"`) {
		t.Errorf("the attention move carried no toast:\n%s", body)
	}
	if !undoURLPattern.MatchString(body) {
		t.Errorf("the attention toast carries no undo form post:\n%s", body)
	}
	if !strings.Contains(body, "Moved 1 message to "+AttentionReplyLater+".") {
		t.Errorf("the attention toast does not name the move:\n%s", body)
	}
}

// TestMoveWithoutUndoMoverRendersNoToast proves the toast is not advertised when
// it cannot be honoured: a server built without the undo seam keeps the status
// line it had, and no button appears.
func TestMoveWithoutUndoMoverRendersNoToast(t *testing.T) {
	bulk := &fakeBulkActions{destUIDs: []uint32{41}}
	s := bulkMoveTestServer(t, &fakeMessageStore{}, bulk, moveFolders(), &fakeMoveProbe{available: true})

	rec := bulkBody(t, s, s.handleMailBulkMove,
		actionRequest(t, "/mail/bulk/move", bulkMoveForm("csrf-1", "Trash", "2")))

	body := rec.Body.String()
	if strings.Contains(body, `class="toast"`) || strings.Contains(body, "hx-swap-oob") {
		t.Errorf("a server without the undo seam rendered a toast:\n%s", body)
	}
	if !strings.Contains(body, "Moved 1 message to Trash.") {
		t.Errorf("the move lost its status line:\n%s", body)
	}
}

// TestUndoRouteIsPostOnlyAndAuthGuarded proves the route is registered as a POST
// — the mux refuses the other methods — and that a request without a session is
// sent to login instead of acting.
// requireAuth resolves the user from the session cookie, so a handler test
// cannot carry one through the mux; the id's path capture is what undoRequest's
// SetPathValue reproduces.
func TestUndoRouteIsPostOnlyAndAuthGuarded(t *testing.T) {
	s := undoTestServer(t, &fakeMessageStore{}, &fakeBulkActions{}, new(fakeUndoMover))

	got := httptest.NewRecorder()
	s.mux.ServeHTTP(got, httptest.NewRequest(http.MethodGet, undoURL+"whatever", nil))
	if got.Code != http.StatusMethodNotAllowed && got.Code != http.StatusNotFound {
		t.Errorf("GET %s* status = %d, want the route to refuse the method", undoURL, got.Code)
	}

	anonymous := httptest.NewRecorder()
	anon := httptest.NewRequest(http.MethodPost, undoURL+"whatever", strings.NewReader("csrf_token=csrf-1"))
	anon.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	s.mux.ServeHTTP(anonymous, anon)
	if anonymous.Code != http.StatusSeeOther {
		t.Fatalf("anonymous POST status = %d, want a redirect to login", anonymous.Code)
	}
	if got := anonymous.Header().Get("Location"); got != "/login" {
		t.Errorf("anonymous POST Location = %q, want /login", got)
	}

}

// TestUndoDoesNotStoreThePassword proves L1: the undo stack must not hold the
// plaintext IMAP password for the life of its entries. The push-time credential
// is not what the undo uses — the inverse move is authenticated with the
// password the session's own request re-derived from the vault — and an entry
// whose session is gone moves nothing instead of reaching into a stale
// credential.
func TestUndoDoesNotStoreThePassword(t *testing.T) {
	mover := new(fakeUndoMover)
	s := undoTestServer(t, &fakeMessageStore{}, &fakeBulkActions{}, mover)
	user := &AuthUser{ID: 7, Username: "alice", Password: "push-time-secret", CSRFToken: "tok"}

	push := func() string {
		t.Helper()
		toast := s.pushUndoMove(user, BulkQuery{Mailbox: "INBOX"}, "Archive", imap.MoveResult{DestUIDs: []goimap.UID{4}})
		if toast == nil {
			t.Fatal("pushUndoMove = nil, want a toast")
		}
		return strings.TrimPrefix(toast.UndoURL, undoURL)
	}

	gone := push()
	entry, err := s.undo.Take(gone, user.ID)
	if err != nil {
		t.Fatalf("Take: %v", err)
	}
	// A context with no session user is what an expired session leaves behind.
	if err := entry.Undo(t.Context()); !errors.Is(err, errUndoSessionGone) {
		t.Errorf("Undo without a live session = %v, want errUndoSessionGone", err)
	}
	if len(mover.calls) != 0 {
		t.Errorf("moved %d times without a live session, want 0", len(mover.calls))
	}

	id := push()
	entry, err = s.undo.Take(id, user.ID)
	if err != nil {
		t.Fatalf("Take: %v", err)
	}
	live := context.WithValue(t.Context(), authUserKey{},
		&AuthUser{ID: user.ID, Username: user.Username, Password: "session-secret"})
	if err := entry.Undo(live); err != nil {
		t.Fatalf("Undo with a live session = %v, want nil", err)
	}
	if len(mover.calls) != 1 {
		t.Fatalf("moved %d times, want 1", len(mover.calls))
	}
	if got := mover.calls[0].Password; got != "session-secret" {
		t.Errorf("MoveBack password = %q, want the session's re-derived password", got)
	}
}
