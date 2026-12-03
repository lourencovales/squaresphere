package server

import (
	"context"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"slices"
	"strings"
	"testing"

	goimap "github.com/emersion/go-imap/v2"

	"git.assilvestrar.club/lourenco/webmail"
	"git.assilvestrar.club/lourenco/webmail/internal/imap"
	"git.assilvestrar.club/lourenco/webmail/internal/web"
)

// fakeBulkActions is the BulkActions seam stand-in: it records the flag,
// delete and move calls the handlers made, reports a count back, and can be told
// to fail.
type fakeBulkActions struct {
	flagCalls   []bulkFlagCall
	deleteCalls []BulkQuery
	moveCalls   []bulkMoveCall
	flagErr     error
	deleteErr   error
	moveErr     error
	deleted     []uint32
	// moved overrides the UIDs MoveMany reports as moved, so a test can model an
	// UID MOVE that succeeded while the destination's invalidation failed. Nil
	// reports the whole selection.
	moved []uint32
	// destUIDs is what the server reports in COPYUID, and messageIDs what a move
	// without UIDPLUS captured: the two identities an undo resolves by.
	destUIDs   []uint32
	messageIDs []string
	// flagAffected overrides the count SetFlaggedMany reports, so a test can
	// prove the status line follows what the cache matched rather than the size
	// of the selection.
	flagAffected int
}

type bulkFlagCall struct {
	query   BulkQuery
	flagged bool
}

type bulkMoveCall struct {
	query BulkQuery
	dest  string
}

func (f *fakeBulkActions) SetFlaggedMany(_ context.Context, q BulkQuery, flagged bool) (int, error) {
	f.flagCalls = append(f.flagCalls, bulkFlagCall{query: q, flagged: flagged})
	if f.flagAffected != 0 {
		return f.flagAffected, f.flagErr
	}
	return len(q.UIDs), f.flagErr
}

func (f *fakeBulkActions) DeleteMany(_ context.Context, q BulkQuery) (imap.DeleteResult, error) {
	f.deleteCalls = append(f.deleteCalls, q)
	if f.deleteErr != nil {
		return imap.DeleteResult{}, f.deleteErr
	}
	expunged := f.deleted
	if expunged == nil {
		expunged = q.UIDs
	}
	out := imap.DeleteResult{Path: imap.ExpungeUIDPlus}
	for _, uid := range expunged {
		out.Expunged = append(out.Expunged, goimap.UID(uid))
	}
	return out, nil
}

// MoveMany records the move and reports the UIDs that reached the destination:
// the whole selection unless moved names another set, and none when the fake is
// told to fail without a partial result.
func (f *fakeBulkActions) MoveMany(_ context.Context, q BulkQuery, dest string) (imap.MoveResult, error) {
	f.moveCalls = append(f.moveCalls, bulkMoveCall{query: q, dest: dest})
	moved := f.moved
	if moved == nil && f.moveErr == nil {
		moved = q.UIDs
	}
	out := imap.MoveResult{MessageIDs: f.messageIDs}
	for _, uid := range moved {
		out.Moved = append(out.Moved, goimap.UID(uid))
	}
	for _, uid := range f.destUIDs {
		out.DestUIDs = append(out.DestUIDs, goimap.UID(uid))
	}
	return out, f.moveErr
}

// bulkTestServer builds the real templates over a fake message store and the
// fake bulk seam. A nil seam leaves the selection column and the action bar
// unrendered.
func bulkTestServer(t *testing.T, store MessageStore, bulk BulkActions) *Server {
	t.Helper()
	ren, err := web.New(webmail.Templates())
	if err != nil {
		t.Fatalf("web.New: %v", err)
	}
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	opts := []Option{WithMessages(store), WithMessageSource(&fakeMessageSource{})}
	if bulk != nil {
		opts = append(opts, WithBulkActions(bulk))
	}
	return New(logger, ren, nil, opts...)
}

// bulkFlagForm builds the form the action bar posts: the folder, page, CSRF
// token, the repeated uid fields and the clicked button's action value.
func bulkFlagForm(csrf, action string, uids ...string) url.Values {
	form := url.Values{"folder": {"INBOX"}, "page": {"2"}, "csrf_token": {csrf}}
	if action != "" {
		form.Set("action", action)
	}
	for _, uid := range uids {
		form.Add("uid", uid)
	}
	return form
}

// bulkListRequest is a message-list request for the bulk render tests, carrying
// the CSRF token the action bar's form renders into the fragment.
func bulkListRequest(t *testing.T, target string) *http.Request {
	t.Helper()
	ctx := context.WithValue(t.Context(), authUserKey{}, &AuthUser{
		ID: 7, Username: "test1@example.test", Password: "s3cret", CSRFToken: "csrf-1",
	})
	return httptest.NewRequest(http.MethodGet, target, nil).WithContext(ctx)
}

// renderBulkList drives handleMailMessages and asserts a 200, returning the
// list region's markup out of the mailbox document it now answers with.
func renderBulkList(t *testing.T, s *Server, target string) string {
	t.Helper()
	rec := httptest.NewRecorder()
	s.handleMailMessages(rec, bulkListRequest(t, target))
	if rec.Code != http.StatusOK {
		t.Fatalf("handleMailMessages(%s) status = %d, want 200", target, rec.Code)
	}
	return messageListMarkup(t, rec.Body.String())
}

// bulkBody renders one bulk request through the given handler and returns the
// recorded response.
func bulkBody(t *testing.T, s *Server, handle http.HandlerFunc, req *http.Request) *httptest.ResponseRecorder {
	t.Helper()
	rec := httptest.NewRecorder()
	handle(rec, req)
	return rec
}

func TestBulkFlagRejectsBadCSRF(t *testing.T) {
	bulk := &fakeBulkActions{}
	s := bulkTestServer(t, &fakeMessageStore{}, bulk)

	rec := bulkBody(t, s, s.handleMailBulkFlag,
		actionRequest(t, "/mail/bulk/flag", bulkFlagForm("wrong", "flag", "2", "5")))

	if rec.Code != http.StatusForbidden {
		t.Fatalf("status = %d, want 403", rec.Code)
	}
	if len(bulk.flagCalls) != 0 {
		t.Errorf("bulk flag called %d times before CSRF passed, want 0", len(bulk.flagCalls))
	}
}

// TestBulkFlagSetsFlaggedOnTheSet proves one flag request reaches the seam once
// with the whole selection and re-renders the list saying what happened.
func TestBulkFlagSetsFlaggedOnTheSet(t *testing.T) {
	store := &fakeMessageStore{rows: []MailMessage{{UID: 2, Subject: "a"}, {UID: 5, Subject: "b"}}}
	bulk := &fakeBulkActions{}
	s := bulkTestServer(t, store, bulk)

	rec := bulkBody(t, s, s.handleMailBulkFlag,
		actionRequest(t, "/mail/bulk/flag", bulkFlagForm("csrf-1", "flag", "2", "5")))

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", rec.Code)
	}
	if len(bulk.flagCalls) != 1 {
		t.Fatalf("bulk flag called %d times, want 1", len(bulk.flagCalls))
	}
	call := bulk.flagCalls[0]
	if !call.flagged {
		t.Error("flagged = false, want true (the Flag control was activated)")
	}
	if call.query.UserID != 7 || call.query.Username != "test1@example.test" || call.query.Password != "s3cret" {
		t.Errorf("bulk query identity = %+v, want the authenticated user", call.query)
	}
	if call.query.Mailbox != "INBOX" || call.query.Page != 2 {
		t.Errorf("bulk query mailbox/page = %q/%d, want INBOX/2", call.query.Mailbox, call.query.Page)
	}
	if !slices.Equal(call.query.UIDs, []uint32{2, 5}) {
		t.Errorf("bulk query uids = %v, want [2 5]", call.query.UIDs)
	}
	body := rec.Body.String()
	if !strings.Contains(body, `class="message-list"`) {
		t.Errorf("bulk flag response is not the list fragment:\n%s", body)
	}
	if !strings.Contains(body, "Flagged 2 messages") {
		t.Errorf("list does not report what the flag did:\n%s", body)
	}
	if store.lastQuery().Page != 2 {
		t.Errorf("list re-rendered page = %d, want 2", store.lastQuery().Page)
	}
}

// TestBulkFlagReportsTheAffectedCount proves the status line counts the messages
// the cache actually matched, not the size of the selection: a UID that vanished
// between the list render and the request is not reported as flagged.
func TestBulkFlagReportsTheAffectedCount(t *testing.T) {
	bulk := &fakeBulkActions{flagAffected: 1}
	s := bulkTestServer(t, &fakeMessageStore{}, bulk)

	rec := bulkBody(t, s, s.handleMailBulkFlag,
		actionRequest(t, "/mail/bulk/flag", bulkFlagForm("csrf-1", "flag", "2", "5")))

	body := rec.Body.String()
	if !strings.Contains(body, "Flagged 1 message") {
		t.Errorf("the list does not report the affected count:\n%s", body)
	}
	if strings.Contains(body, "Flagged 2 messages") {
		t.Errorf("the list claims a count the cache did not match:\n%s", body)
	}
}

// TestBulkFlagClearsFlagged proves the Unflag control posts the opposite state
// and the list reports it.
func TestBulkFlagClearsFlagged(t *testing.T) {
	bulk := &fakeBulkActions{}
	s := bulkTestServer(t, &fakeMessageStore{}, bulk)

	rec := bulkBody(t, s, s.handleMailBulkFlag,
		actionRequest(t, "/mail/bulk/flag", bulkFlagForm("csrf-1", "unflag", "9")))

	if len(bulk.flagCalls) != 1 || bulk.flagCalls[0].flagged {
		t.Fatalf("bulk flag calls = %+v, want one clear call", bulk.flagCalls)
	}
	if body := rec.Body.String(); !strings.Contains(body, "Unflagged 1 message") {
		t.Errorf("list does not report the cleared flag:\n%s", body)
	}
}

// TestBulkFlagRejectsAnEmptySet proves a request with no usable uid is refused
// before IMAP and that the refusal is visible in the list.
func TestBulkFlagRejectsAnEmptySet(t *testing.T) {
	bulk := &fakeBulkActions{}
	s := bulkTestServer(t, &fakeMessageStore{}, bulk)

	rec := bulkBody(t, s, s.handleMailBulkFlag,
		actionRequest(t, "/mail/bulk/flag", bulkFlagForm("csrf-1", "flag")))

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200 (a list error fragment)", rec.Code)
	}
	if len(bulk.flagCalls) != 0 {
		t.Errorf("bulk flag called %d times for an empty set, want 0", len(bulk.flagCalls))
	}
	if body := rec.Body.String(); !strings.Contains(body, "No messages were selected.") {
		t.Errorf("the list does not explain the refusal:\n%s", body)
	}
}

// TestBulkFlagRejectsAnOversizedSet proves a selection larger than one page is
// refused rather than sent to IMAP.
func TestBulkFlagRejectsAnOversizedSet(t *testing.T) {
	bulk := &fakeBulkActions{}
	s := bulkTestServer(t, &fakeMessageStore{}, bulk)

	form := url.Values{"folder": {"INBOX"}, "page": {"1"}, "csrf_token": {"csrf-1"}, "action": {"flag"}}
	for uid := range maxBulkUIDs + 1 {
		form.Add("uid", fmt.Sprint(uid+1))
	}
	rec := bulkBody(t, s, s.handleMailBulkFlag, actionRequest(t, "/mail/bulk/flag", form))

	if len(bulk.flagCalls) != 0 {
		t.Errorf("bulk flag called %d times for an oversized set, want 0", len(bulk.flagCalls))
	}
	if body := rec.Body.String(); !strings.Contains(body, fmt.Sprintf("at most %d messages", maxBulkUIDs)) {
		t.Errorf("the list does not explain the cap:\n%s", body)
	}
}

// TestBulkFlagDeduplicatesUIDs proves a repeated uid acts once: the set that
// reaches IMAP and the cache is a set, not a multiset.
func TestBulkFlagDeduplicatesUIDs(t *testing.T) {
	bulk := &fakeBulkActions{}
	s := bulkTestServer(t, &fakeMessageStore{}, bulk)

	bulkBody(t, s, s.handleMailBulkFlag,
		actionRequest(t, "/mail/bulk/flag", bulkFlagForm("csrf-1", "flag", "4", "4", "7", "4")))

	if len(bulk.flagCalls) != 1 {
		t.Fatalf("bulk flag called %d times, want 1", len(bulk.flagCalls))
	}
	if got := bulk.flagCalls[0].query.UIDs; !slices.Equal(got, []uint32{4, 7}) {
		t.Errorf("bulk query uids = %v, want [4 7]", got)
	}
}

// TestBulkFlagReportsFailure proves a failed batch flag renders the list with an
// error rather than a misleading success.
func TestBulkFlagReportsFailure(t *testing.T) {
	bulk := &fakeBulkActions{flagErr: context.DeadlineExceeded}
	s := bulkTestServer(t, &fakeMessageStore{}, bulk)

	rec := bulkBody(t, s, s.handleMailBulkFlag,
		actionRequest(t, "/mail/bulk/flag", bulkFlagForm("csrf-1", "flag", "2")))

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", rec.Code)
	}
	if body := rec.Body.String(); !strings.Contains(body, "could not be updated") {
		t.Errorf("failed batch flag did not surface an error:\n%s", body)
	}
	if strings.Contains(rec.Body.String(), "Flagged 1 message") {
		t.Errorf("failed batch flag still reported success:\n%s", rec.Body.String())
	}
}

// TestBulkDeleteConfirmNamesTheCountAndFolder proves the confirmation names what
// is about to go, carries the UID set through to the POST, and offers a way back.
func TestBulkDeleteConfirmNamesTheCountAndFolder(t *testing.T) {
	bulk := &fakeBulkActions{}
	s := bulkTestServer(t, &fakeMessageStore{}, bulk)

	req := viewRequest(t, "/mail/bulk/delete/confirm?folder=Archive&page=3&uid=11&uid=12")
	rec := bulkBody(t, s, s.handleMailBulkDeleteConfirm, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", rec.Code)
	}
	body := rec.Body.String()
	for _, want := range []string{
		`id="bulk-delete-confirm"`,
		`data-focus-after-swap`,
		"Delete 2 messages?",
		"2 messages in Archive will be permanently deleted",
		`name="uid" value="11"`,
		`name="uid" value="12"`,
		`action="/mail/bulk/delete"`,
		`hx-post="/mail/bulk/delete"`,
		`name="csrf_token"`,
		`name="folder" value="Archive"`,
		`name="page" value="3"`,
		`href="/mail?folder=Archive&amp;page=3"`,
	} {
		if !strings.Contains(body, want) {
			t.Errorf("bulk delete confirmation missing %q:\n%s", want, body)
		}
	}
	if len(bulk.deleteCalls) != 0 {
		t.Errorf("the confirmation expunged %d times, want 0 until it is confirmed", len(bulk.deleteCalls))
	}
}

// TestBulkDeleteConfirmRejectsAnEmptySet proves the confirmation refuses to ask
// about nothing.
func TestBulkDeleteConfirmRejectsAnEmptySet(t *testing.T) {
	s := bulkTestServer(t, &fakeMessageStore{}, &fakeBulkActions{})

	rec := bulkBody(t, s, s.handleMailBulkDeleteConfirm,
		viewRequest(t, "/mail/bulk/delete/confirm?folder=INBOX&page=1"))

	if rec.Code != http.StatusBadRequest {
		t.Fatalf("status = %d, want 400", rec.Code)
	}
	if body := rec.Body.String(); !strings.Contains(body, "No messages were selected.") {
		t.Errorf("the error does not explain the refusal:\n%s", body)
	}
}

func TestBulkDeleteRejectsBadCSRF(t *testing.T) {
	bulk := &fakeBulkActions{}
	s := bulkTestServer(t, &fakeMessageStore{}, bulk)

	rec := bulkBody(t, s, s.handleMailBulkDelete,
		actionRequest(t, "/mail/bulk/delete", bulkFlagForm("wrong", "", "2", "5")))

	if rec.Code != http.StatusForbidden {
		t.Fatalf("status = %d, want 403", rec.Code)
	}
	if len(bulk.deleteCalls) != 0 {
		t.Errorf("bulk delete called %d times before CSRF passed, want 0", len(bulk.deleteCalls))
	}
}

// TestBulkDeleteExpungesTheSetAndRendersList proves one confirmed delete reaches
// the seam once with the whole set and re-renders the list naming how many went.
func TestBulkDeleteExpungesTheSetAndRendersList(t *testing.T) {
	store := &fakeMessageStore{rows: []MailMessage{{UID: 8, Subject: "survivor"}}}
	bulk := &fakeBulkActions{deleted: []uint32{2, 5}}
	s := bulkTestServer(t, store, bulk)

	rec := bulkBody(t, s, s.handleMailBulkDelete,
		actionRequest(t, "/mail/bulk/delete", bulkFlagForm("csrf-1", "", "2", "5")))

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", rec.Code)
	}
	if len(bulk.deleteCalls) != 1 {
		t.Fatalf("bulk delete called %d times, want 1", len(bulk.deleteCalls))
	}
	if got := bulk.deleteCalls[0].UIDs; !slices.Equal(got, []uint32{2, 5}) {
		t.Errorf("bulk delete uids = %v, want [2 5]", got)
	}
	if bulk.deleteCalls[0].Mailbox != "INBOX" || bulk.deleteCalls[0].Page != 2 {
		t.Errorf("bulk delete mailbox/page = %q/%d, want INBOX/2",
			bulk.deleteCalls[0].Mailbox, bulk.deleteCalls[0].Page)
	}
	body := rec.Body.String()
	if !strings.Contains(body, `class="message-list"`) {
		t.Errorf("bulk delete response is not the list fragment:\n%s", body)
	}
	if !strings.Contains(body, "Deleted 2 messages") {
		t.Errorf("list does not report the delete:\n%s", body)
	}
}

// TestBulkDeleteReportsFailure proves a failed expunge renders the list with an
// error notice.
func TestBulkDeleteReportsFailure(t *testing.T) {
	bulk := &fakeBulkActions{deleteErr: context.DeadlineExceeded}
	s := bulkTestServer(t, &fakeMessageStore{}, bulk)

	rec := bulkBody(t, s, s.handleMailBulkDelete,
		actionRequest(t, "/mail/bulk/delete", bulkFlagForm("csrf-1", "", "2")))

	if body := rec.Body.String(); !strings.Contains(body, "could not be deleted") {
		t.Errorf("failed batch delete did not surface an error:\n%s", body)
	}
}

// TestMessageListRendersSelectionControls proves the list carries the checkbox
// column, the bulk form with its CSRF token, and the hidden action bar with one
// labelled control per action — and no Move control, because this server has no
// MOVE probe wired (D11: the control and the capability go together).
func TestMessageListRendersSelectionControls(t *testing.T) {
	store := &fakeMessageStore{rows: []MailMessage{
		{UID: 42, From: "Alice Example", Subject: "Hello"},
		{UID: 41, From: "bob@example.test", Subject: "Re: Hello"},
	}}
	s := bulkTestServer(t, store, &fakeBulkActions{})

	body := renderBulkList(t, s, "/mail/messages?folder=INBOX")

	for _, want := range []string{
		`<form id="bulk-form" class="bulk-form" method="post" action="/mail/bulk/flag"`,
		`hx-post="/mail/bulk/flag"`,
		`name="csrf_token" value="csrf-1"`,
		`name="folder" value="INBOX"`,
		`name="page" value="1"`,
		`<div class="message-rows" data-bulk>`,
		`<span class="message-select"><input type="checkbox" name="uid" value="42" form="bulk-form" aria-label="Select message from Alice Example"></span>`,
		`<span class="message-select"><input type="checkbox" name="uid" value="41" form="bulk-form" aria-label="Select message from bob@example.test"></span>`,
		`<div class="bulk-actions" data-bulk-actions hidden role="group" aria-label="Selected messages">`,
		`<p class="bulk-count" data-bulk-count>0 selected</p>`,
		`<button type="submit" class="bulk-flag" name="action" value="flag">Flag</button>`,
		`<button type="submit" class="bulk-unflag" name="action" value="unflag">Unflag</button>`,
		`hx-get="/mail/bulk/delete/confirm?folder=INBOX&amp;page=1"`,
		`hx-include="#bulk-form [name='uid']"`,
		`>Delete</button>`,
		`<button type="button" class="bulk-clear" data-bulk-clear>Clear</button>`,
	} {
		if !strings.Contains(body, want) {
			t.Errorf("message list missing %q:\n%s", want, body)
		}
	}
	if strings.Contains(body, "bulk-move") {
		t.Errorf("the action bar renders a Move control without MOVE:\n%s", body)
	}
}

// TestMessageListOmitsSelectionWithoutBulkSeam proves a server without the bulk
// seam renders no checkbox, no bulk form and no action bar, so the list never
// offers an action it cannot perform.
func TestMessageListOmitsSelectionWithoutBulkSeam(t *testing.T) {
	store := &fakeMessageStore{rows: []MailMessage{{UID: 42, Subject: "Hello"}}}
	s := bulkTestServer(t, store, nil)

	body := renderBulkList(t, s, "/mail/messages?folder=INBOX")

	for _, unwanted := range []string{
		`id="bulk-form"`,
		`class="message-select"`,
		`data-bulk>`,
		`data-bulk-actions`,
	} {
		if strings.Contains(body, unwanted) {
			t.Errorf("list without a bulk seam still rendered %q:\n%s", unwanted, body)
		}
	}
}

// TestMessageListKeysTheSelectionToTheFolder proves the list root carries the
// folder the selection belongs to (D14): static/selection.js reads it, so a UID
// is never acted on outside the mailbox it was selected in.
func TestMessageListKeysTheSelectionToTheFolder(t *testing.T) {
	store := &fakeMessageStore{rows: []MailMessage{{UID: 42, Subject: "Hello"}}}
	s := bulkTestServer(t, store, &fakeBulkActions{})

	body := renderBulkList(t, s, "/mail/messages?folder=Archive")

	if !strings.Contains(body, `class="message-list" id="message-list" data-folder="Archive"`) {
		t.Errorf("the list root does not name its folder:\n%s", body)
	}
}

// TestBulkFormCarriesTheQuickFilter proves the action bar's form posts the
// filter the list is showing, so Flag, Unflag and the delete confirmation come
// back to the same narrowed list instead of the whole folder.
func TestBulkFormCarriesTheQuickFilter(t *testing.T) {
	store := &fakeMessageStore{rows: []MailMessage{{UID: 42, Subject: "invoice"}}}
	s := bulkTestServer(t, store, &fakeBulkActions{})

	body := renderBulkList(t, s, "/mail/messages?folder=INBOX&q=invoice&unread=1&flagged=1&attachments=1")

	for _, want := range []string{
		`<input type="hidden" name="q" value="invoice">`,
		`<input type="hidden" name="unread" value="1">`,
		`<input type="hidden" name="flagged" value="1">`,
		`<input type="hidden" name="attachments" value="1">`,
		`hx-get="/mail/bulk/delete/confirm?attachments=1&amp;flagged=1&amp;folder=INBOX&amp;page=1&amp;q=invoice&amp;unread=1"`,
	} {
		if !strings.Contains(body, want) {
			t.Errorf("the bulk form does not carry the filter (%q missing):\n%s", want, body)
		}
	}
	// The action buttons carry the intent, the hidden fields carry the view; the
	// quick filter's `flagged` chip must not be the field the handler reads.
	if strings.Contains(body, `name="flagged" value="1">Flag`) {
		t.Errorf("the Flag control shares the filter chip's field name:\n%s", body)
	}
}

// TestBulkFlagRendersTheFilteredList proves a flag change re-renders the list
// under the filter it was made in, rather than widening it to the folder.
func TestBulkFlagRendersTheFilteredList(t *testing.T) {
	store := &fakeMessageStore{rows: []MailMessage{{UID: 2, Subject: "invoice"}}}
	bulk := &fakeBulkActions{}
	s := bulkTestServer(t, store, bulk)

	form := bulkFlagForm("csrf-1", "flag", "2")
	form.Set("q", "invoice")
	form.Set("unread", "1")
	rec := bulkBody(t, s, s.handleMailBulkFlag, actionRequest(t, "/mail/bulk/flag", form))

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", rec.Code)
	}
	want := listFilter{Text: "invoice", Unread: true}
	if store.lastQuery().Filter != want.storeFilter() {
		t.Errorf("re-rendered list filter = %+v, want %+v", store.lastQuery().Filter, want.storeFilter())
	}
	if store.lastQuery().Filtering != true {
		t.Error("re-rendered list is not marked as filtered")
	}
	if body := rec.Body.String(); !strings.Contains(body, `<input type="hidden" name="q" value="invoice">`) {
		t.Errorf("the re-rendered list lost the filter:\n%s", body)
	}
}

// TestBulkDeleteRendersTheFilteredList proves a confirmed expunge re-renders the
// list with the filter, so the rows that survived the delete are the matching
// ones and not the whole folder.
func TestBulkDeleteRendersTheFilteredList(t *testing.T) {
	store := &fakeMessageStore{rows: []MailMessage{{UID: 8, Subject: "invoice"}}}
	bulk := &fakeBulkActions{deleted: []uint32{2}}
	s := bulkTestServer(t, store, bulk)

	form := bulkFlagForm("csrf-1", "", "2")
	form.Set("q", "invoice")
	form.Set("attachments", "1")
	rec := bulkBody(t, s, s.handleMailBulkDelete, actionRequest(t, "/mail/bulk/delete", form))

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", rec.Code)
	}
	want := listFilter{Text: "invoice", Attachments: true}
	if store.lastQuery().Filter != want.storeFilter() {
		t.Errorf("re-rendered list filter = %+v, want %+v", store.lastQuery().Filter, want.storeFilter())
	}
	if body := rec.Body.String(); !strings.Contains(body, `<input type="hidden" name="attachments" value="1">`) {
		t.Errorf("the re-rendered list lost the filter:\n%s", body)
	}
}

// TestBulkDeleteConfirmKeepsTheFilter proves the confirmation renders the filter
// as hidden fields and its Cancel goes back to the filtered list, so neither
// confirming nor backing out drops the quick filter.
func TestBulkDeleteConfirmKeepsTheFilter(t *testing.T) {
	s := bulkTestServer(t, &fakeMessageStore{}, &fakeBulkActions{})

	rec := bulkBody(t, s, s.handleMailBulkDeleteConfirm,
		viewRequest(t, "/mail/bulk/delete/confirm?folder=Archive&page=1&q=invoice&flagged=1&uid=11"))

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", rec.Code)
	}
	body := rec.Body.String()
	for _, want := range []string{
		`<input type="hidden" name="q" value="invoice">`,
		`<input type="hidden" name="flagged" value="1">`,
		`href="/mail?flagged=1&amp;folder=Archive&amp;page=1&amp;q=invoice"`,
	} {
		if !strings.Contains(body, want) {
			t.Errorf("bulk delete confirmation missing %q:\n%s", want, body)
		}
	}
}
