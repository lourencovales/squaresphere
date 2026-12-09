package server

import (
	"context"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"git.assilvestrar.club/lourenco/squaresphere"
	"git.assilvestrar.club/lourenco/squaresphere/internal/imap"
	"git.assilvestrar.club/lourenco/squaresphere/internal/mailparse"
	"git.assilvestrar.club/lourenco/squaresphere/internal/web"
)

// fakeMessageActions is the MessageActions seam stand-in: it records the delete
// and flag calls the handlers made and can be told to fail.
type fakeMessageActions struct {
	deleted   []MessageOpenQuery
	flagCalls []flagActionCall
	deleteErr error
	flagErr   error
}

type flagActionCall struct {
	query   MessageOpenQuery
	flagged bool
}

func (f *fakeMessageActions) DeleteMessage(_ context.Context, q MessageOpenQuery) error {
	f.deleted = append(f.deleted, q)
	return f.deleteErr
}

func (f *fakeMessageActions) SetFlagged(_ context.Context, q MessageOpenQuery, flagged bool) error {
	f.flagCalls = append(f.flagCalls, flagActionCall{query: q, flagged: flagged})
	return f.flagErr
}

// actionTestServer builds the real templates over fake list, open and action
// seams. A nil actions leaves the delete/star controls unrendered.
func actionTestServer(t *testing.T, store MessageStore, src MessageSource, acts MessageActions) *Server {
	t.Helper()
	ren, err := web.New(squaresphere.Templates())
	if err != nil {
		t.Fatalf("web.New: %v", err)
	}
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	opts := []Option{WithMessages(store), WithMessageSource(src)}
	if acts != nil {
		opts = append(opts, WithMessageActions(acts))
	}
	return New(logger, ren, nil, opts...)
}

// actionRequest builds an authenticated POST with a form body and the user's
// CSRF token, as requireAuth leaves it.
func actionRequest(t *testing.T, target string, form url.Values) *http.Request {
	t.Helper()
	req := httptest.NewRequest(http.MethodPost, target, strings.NewReader(form.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	ctx := context.WithValue(t.Context(), authUserKey{}, &AuthUser{
		ID: 7, Username: "test1@example.test", Password: "s3cret", CSRFToken: "csrf-1",
	})
	return req.WithContext(ctx)
}

// TestDeleteActionRejectsBadCSRF proves a delete POST without the user's CSRF
// token is refused before any IMAP work.
func TestDeleteActionRejectsBadCSRF(t *testing.T) {
	acts := &fakeMessageActions{}
	s := actionTestServer(t, &fakeMessageStore{}, &fakeMessageSource{}, acts)
	rec := httptest.NewRecorder()
	s.handleMailDelete(rec, actionRequest(t, "/mail/message/delete?folder=INBOX&uid=2", url.Values{"csrf_token": {"wrong"}}))

	if rec.Code != http.StatusForbidden {
		t.Fatalf("status = %d, want 403", rec.Code)
	}
	if len(acts.deleted) != 0 {
		t.Errorf("delete called %d times, want 0", len(acts.deleted))
	}
}

// TestDeleteActionDeletesAndRendersList proves a confirmed delete reaches the
// seam with the right identity and re-renders the folder's list fragment at the
// page the user came from.
func TestDeleteActionDeletesAndRendersList(t *testing.T) {
	store := &fakeMessageStore{rows: []MailMessage{{UID: 1, Subject: "survivor"}}}
	acts := &fakeMessageActions{}
	s := actionTestServer(t, store, &fakeMessageSource{}, acts)

	rec := httptest.NewRecorder()
	s.handleMailDelete(rec, actionRequest(t, "/mail/message/delete?folder=INBOX&page=2&uid=2", url.Values{"csrf_token": {"csrf-1"}}))

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", rec.Code)
	}
	if len(acts.deleted) != 1 {
		t.Fatalf("delete called %d times, want 1", len(acts.deleted))
	}
	q := acts.deleted[0]
	if q.UserID != 7 || q.Username != "test1@example.test" || q.Password != "s3cret" {
		t.Errorf("delete query identity = %+v, want the authenticated user", q)
	}
	if q.Mailbox != "INBOX" || q.UID != 2 {
		t.Errorf("delete query mailbox/uid = %q/%d, want INBOX/2", q.Mailbox, q.UID)
	}
	if store.lastQuery().Page != 2 {
		t.Errorf("list page = %d, want 2 (the page the control was on)", store.lastQuery().Page)
	}
	if body := rec.Body.String(); !strings.Contains(body, `class="message-list"`) {
		t.Errorf("delete response is not the list fragment:\n%s", body)
	}
}

// TestDeleteActionReportsFailure proves a failed delete renders the list with
// an error notice instead of a misleading success.
func TestDeleteActionReportsFailure(t *testing.T) {
	acts := &fakeMessageActions{deleteErr: context.DeadlineExceeded}
	s := actionTestServer(t, &fakeMessageStore{}, &fakeMessageSource{}, acts)

	rec := httptest.NewRecorder()
	s.handleMailDelete(rec, actionRequest(t, "/mail/message/delete?folder=INBOX&uid=2", url.Values{"csrf_token": {"csrf-1"}}))

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", rec.Code)
	}
	if body := rec.Body.String(); !strings.Contains(body, "could not be deleted") {
		t.Errorf("failed delete did not surface an error:\n%s", body)
	}
}

// TestFlagActionRejectsBadCSRF proves the star toggle is CSRF-guarded too.
func TestFlagActionRejectsBadCSRF(t *testing.T) {
	acts := &fakeMessageActions{}
	s := actionTestServer(t, &fakeMessageStore{}, &fakeMessageSource{}, acts)
	rec := httptest.NewRecorder()
	s.handleMailFlag(rec, actionRequest(t, "/mail/message/flag?folder=INBOX&uid=5", url.Values{"csrf_token": {"wrong"}, "flagged": {"1"}}))

	if rec.Code != http.StatusForbidden {
		t.Fatalf("status = %d, want 403", rec.Code)
	}
	if len(acts.flagCalls) != 0 {
		t.Errorf("flag called %d times, want 0", len(acts.flagCalls))
	}
}

// TestFlagActionSetsFlagged proves flagging posts the desired state to the seam
// and re-renders the message view showing the star set.
func TestFlagActionSetsFlagged(t *testing.T) {
	src := &fakeMessageSource{opened: &OpenedMessage{UID: 5, Flags: imap.FlagFlagged, Message: &mailparse.Message{
		Header: mailparse.Header{Subject: "Star me"},
	}}}
	acts := &fakeMessageActions{}
	s := actionTestServer(t, &fakeMessageStore{}, src, acts)

	rec := httptest.NewRecorder()
	s.handleMailFlag(rec, actionRequest(t, "/mail/message/flag?folder=INBOX&page=1&uid=5", url.Values{
		"csrf_token": {"csrf-1"}, "flagged": {"1"},
	}))

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", rec.Code)
	}
	if len(acts.flagCalls) != 1 {
		t.Fatalf("flag called %d times, want 1", len(acts.flagCalls))
	}
	call := acts.flagCalls[0]
	if !call.flagged {
		t.Errorf("flagged = false, want true (form asked to set the star)")
	}
	if call.query.UID != 5 || call.query.Mailbox != "INBOX" {
		t.Errorf("flag query = %+v, want uid 5 in INBOX", call.query)
	}
	body := rec.Body.String()
	if !strings.Contains(body, `aria-pressed="true"`) || !strings.Contains(body, ">Unflag<") {
		t.Errorf("message view does not show the flag set:\n%s", body)
	}
}

// TestFlagActionClearsFlagged proves clearing the star posts flagged=false and
// re-renders the view showing it unset.
func TestFlagActionClearsFlagged(t *testing.T) {
	src := &fakeMessageSource{opened: &OpenedMessage{UID: 5, Message: &mailparse.Message{
		Header: mailparse.Header{Subject: "Unstar me"},
	}}}
	acts := &fakeMessageActions{}
	s := actionTestServer(t, &fakeMessageStore{}, src, acts)

	rec := httptest.NewRecorder()
	s.handleMailFlag(rec, actionRequest(t, "/mail/message/flag?folder=INBOX&page=1&uid=5", url.Values{
		"csrf_token": {"csrf-1"}, "flagged": {"0"},
	}))

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", rec.Code)
	}
	if len(acts.flagCalls) != 1 || acts.flagCalls[0].flagged {
		t.Fatalf("flag calls = %+v, want one clear call", acts.flagCalls)
	}
	if body := rec.Body.String(); !strings.Contains(body, `aria-pressed="false"`) || !strings.Contains(body, ">Flag<") {
		t.Errorf("message view does not show the flag cleared:\n%s", body)
	}
}

// TestMessageViewRendersDeleteAndStarControls proves the opened message exposes
// both controls: the star posts to its route, while Delete links to the
// server-rendered confirmation instead of posting straight away.
func TestMessageViewRendersDeleteAndStarControls(t *testing.T) {
	src := &fakeMessageSource{opened: &OpenedMessage{UID: 5, Message: &mailparse.Message{
		Header: mailparse.Header{Subject: "Actions"},
	}}}
	s := actionTestServer(t, &fakeMessageStore{rows: []MailMessage{{UID: 5}}}, src, &fakeMessageActions{})

	body := renderMessageView(t, s, "/mail/message?folder=INBOX&page=1&uid=5")

	for _, want := range []string{
		`data-shortcut-action="delete"`,
		`data-shortcut-action="flag"`,
		`href="/mail/message/delete/confirm?folder=INBOX&amp;page=1&amp;uid=5"`,
		`hx-get="/mail/message/delete/confirm?folder=INBOX&amp;page=1&amp;uid=5"`,
		`hx-post="/mail/message/flag?folder=INBOX&amp;page=1&amp;uid=5"`,
		`name="csrf_token"`,
		`name="flagged"`,
	} {
		if !strings.Contains(body, want) {
			t.Errorf("message view missing %q:\n%s", want, body)
		}
	}
	if strings.Contains(body, "hx-confirm") {
		t.Errorf("message view still asks for confirmation on the control itself:\n%s", body)
	}
}

// TestDeleteConfirmNamesTheMessage proves the delete confirmation fragment names
// the message that would be expunged, submits to the unchanged POST route, and
// offers a cancel back to the message view.
func TestDeleteConfirmNamesTheMessage(t *testing.T) {
	src := &fakeMessageSource{opened: &OpenedMessage{UID: 5, Message: &mailparse.Message{
		Header: mailparse.Header{
			Subject: "Quarterly report",
			From:    []mailparse.Address{{Name: "Ada Example", Mailbox: "ada", Host: "example.test"}},
		},
	}}}
	s := actionTestServer(t, &fakeMessageStore{}, src, &fakeMessageActions{})

	rec := httptest.NewRecorder()
	s.handleMailDeleteConfirm(rec, viewRequest(t, "/mail/message/delete/confirm?folder=INBOX&page=2&uid=5"))

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", rec.Code)
	}
	body := rec.Body.String()
	for _, want := range []string{
		`id="message-delete-confirm"`,
		`data-focus-after-swap`,
		"Delete this message?",
		"Quarterly report",
		"Ada Example",
		`action="/mail/message/delete?folder=INBOX&amp;page=2&amp;uid=5"`,
		`hx-post="/mail/message/delete?folder=INBOX&amp;page=2&amp;uid=5"`,
		`href="/mail/message?folder=INBOX&amp;page=2&amp;uid=5"`,
		`name="csrf_token"`,
	} {
		if !strings.Contains(body, want) {
			t.Errorf("delete confirmation missing %q:\n%s", want, body)
		}
	}
	if src.calls != 1 || src.lastQuery.Mailbox != "INBOX" || src.lastQuery.UID != 5 {
		t.Errorf("opener calls = %d, last query = %+v, want one open of INBOX/5", src.calls, src.lastQuery)
	}
}

// TestMessageViewHidesActionsWithoutSeam proves a server with no MessageActions
// renders neither control, so the view never offers an action it cannot perform.
func TestMessageViewHidesActionsWithoutSeam(t *testing.T) {
	src := &fakeMessageSource{opened: &OpenedMessage{UID: 5, Message: &mailparse.Message{
		Header: mailparse.Header{Subject: "No actions"},
	}}}
	s := actionTestServer(t, &fakeMessageStore{rows: []MailMessage{{UID: 5}}}, src, nil)

	body := renderMessageView(t, s, "/mail/message?folder=INBOX&page=1&uid=5")
	for _, unwanted := range []string{`data-shortcut-action="delete"`, `data-shortcut-action="flag"`} {
		if strings.Contains(body, unwanted) {
			t.Errorf("message view without a seam still rendered %q:\n%s", unwanted, body)
		}
	}
}
