package server

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"

	"git.assilvestrar.club/lourenco/webmail"
	"git.assilvestrar.club/lourenco/webmail/internal/mailparse"
	"git.assilvestrar.club/lourenco/webmail/internal/web"
)

// fakeMessageSource is the MessageSource seam stand-in: it records the query
// the handler opened through and returns canned model or error.
type fakeMessageSource struct {
	opened    *OpenedMessage
	err       error
	calls     int
	lastQuery MessageOpenQuery
}

func (f *fakeMessageSource) OpenMessage(_ context.Context, q MessageOpenQuery) (*OpenedMessage, error) {
	f.calls++
	f.lastQuery = q
	return f.opened, f.err
}

// messageViewServer builds the real templates over a fake message store and a
// fake message source.
func messageViewServer(t *testing.T, store MessageStore, src MessageSource) *Server {
	t.Helper()
	ren, err := web.New(webmail.Templates())
	if err != nil {
		t.Fatalf("web.New: %v", err)
	}
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	return New(logger, ren, nil, WithMessages(store), WithMessageSource(src))
}

// viewRequest builds an authenticated GET request, as requireAuth leaves it.
func viewRequest(t *testing.T, target string) *http.Request {
	t.Helper()
	ctx := context.WithValue(t.Context(), authUserKey{}, &AuthUser{
		ID:       7,
		Username: "test1@example.test",
		Password: "s3cret",
	})
	return httptest.NewRequest(http.MethodGet, target, nil).WithContext(ctx)
}

// renderMessageView drives handleMailMessage and asserts a 200, returning the
// fragment body.
func renderMessageView(t *testing.T, s *Server, target string) string {
	t.Helper()
	rec := httptest.NewRecorder()
	s.handleMailMessage(rec, viewRequest(t, target))
	if rec.Code != http.StatusOK {
		t.Fatalf("handleMailMessage(%s) status = %d, want 200", target, rec.Code)
	}
	return rec.Body.String()
}

// TestMessageViewRendersHeadersAndPlainBody covers the ticket's core render:
// decoded headers, the plain body, and the query handed to the source.
func TestMessageViewRendersHeadersAndPlainBody(t *testing.T) {
	src := &fakeMessageSource{opened: &OpenedMessage{UID: 2, Message: &mailparse.Message{
		Header: mailparse.Header{
			Subject: "Quarterly report",
			From:    []mailparse.Address{{Name: "Alice", Mailbox: "alice", Host: "example.test"}},
			To:      []mailparse.Address{{Mailbox: "bob", Host: "example.test"}},
			Cc:      []mailparse.Address{{Name: "Carol", Mailbox: "carol", Host: "example.test"}},
			Date:    time.Date(2026, 3, 4, 5, 6, 0, 0, time.UTC),
		},
		Plain: "Hello\nplain body",
	}}}
	store := &fakeMessageStore{rows: []MailMessage{{UID: 3}, {UID: 2}, {UID: 1}}}
	s := messageViewServer(t, store, src)

	body := renderMessageView(t, s, "/mail/message?folder=INBOX&page=1&uid=2")

	for _, want := range []string{
		`class="message-view"`,
		`<h2 class="message-subject" id="message-subject">Quarterly report</h2>`,
		"Alice &lt;alice@example.test&gt;",
		"bob@example.test",
		"Carol &lt;carol@example.test&gt;",
		"2026-03-04 05:06",
		"Hello\nplain body",
	} {
		if !strings.Contains(body, want) {
			t.Errorf("message view missing %q:\n%s", want, body)
		}
	}

	if src.calls != 1 {
		t.Fatalf("source calls = %d, want 1", src.calls)
	}
	q := src.lastQuery
	if q.UserID != 7 || q.Username != "test1@example.test" || q.Password != "s3cret" {
		t.Errorf("source query identity = %+v, want the authenticated user", q)
	}
	if q.Mailbox != "INBOX" || q.UID != 2 {
		t.Errorf("source query mailbox/uid = %q/%d, want INBOX/2", q.Mailbox, q.UID)
	}
}

// TestMessageViewHTMLFallbackSanitized covers the fallback: a message that
// carries only HTML renders it sanitized rather than as converted text. Remote
// content is rewritten by policy; this input carries none.
func TestMessageViewHTMLFallbackSanitized(t *testing.T) {
	src := &fakeMessageSource{opened: &OpenedMessage{UID: 1, Message: &mailparse.Message{
		Header: mailparse.Header{Subject: "HTML only"},
		HTML:   `<p>Hello <b>HTML</b> world</p><br>second line<script>alert(1)</script>`,
	}}}
	s := messageViewServer(t, &fakeMessageStore{}, src)

	body := renderMessageView(t, s, "/mail/message?folder=INBOX&uid=1")

	frame := frameDoc(body)
	for _, want := range []string{"Hello", "world", "second line", "<b>HTML</b>"} {
		if !strings.Contains(frame, want) {
			t.Errorf("HTML fallback missing %q:\n%s", want, body)
		}
	}
	if strings.Contains(frame, "script") || strings.Contains(frame, "alert(1)") {
		t.Errorf("HTML fallback leaked script content:\n%s", body)
	}
}

// TestMessageViewMalformedHTMLStaysClean re-scopes review-19's FIX 1: the
// original html2text error fallback is gone (ticket 25 replaced it with
// sanitize.RenderBody), so this covers the same concern on the current path. A
// malformed HTML-only message must still render through the sanitizer with no
// raw or unsafe tag surviving — the fragment is clean, not escaped markup.
func TestMessageViewMalformedHTMLStaysClean(t *testing.T) {
	src := &fakeMessageSource{opened: &OpenedMessage{UID: 1, Message: &mailparse.Message{
		Header: mailparse.Header{Subject: "Malformed HTML"},
		// Unclosed tags, a stray end tag and a javascript: URL: the shapes that
		// made the old html2text parser error out before ticket 25.
		HTML: `<p>Broken <b>bold</b></span>` +
			`<script>alert(1)</script>` +
			`<img src=x onerror="alert(2)">` +
			`<a href="javascript:alert(3)">link`,
	}}}
	s := messageViewServer(t, &fakeMessageStore{}, src)

	body := renderMessageView(t, s, "/mail/message?folder=INBOX&uid=1")

	// The app layout carries its own scripts, so scope the raw-tag check to the
	// rendered message body itself.
	start := strings.Index(body, `class="message-body`)
	if start < 0 {
		t.Fatalf("message body missing:\n%s", body)
	}
	frag := body[start:]

	for _, raw := range []string{"<script", "alert(1)", "alert(2)", "alert(3)", "onerror", "javascript:"} {
		if strings.Contains(frag, raw) {
			t.Errorf("malformed HTML leaked %q:\n%s", raw, frag)
		}
	}
	for _, want := range []string{"Broken", "bold", "link"} {
		if !strings.Contains(frag, want) {
			t.Errorf("malformed HTML dropped %q:\n%s", want, frag)
		}
	}
}

// TestMessageViewPrefersPlainOverHTML pins ADR-0008: when both bodies exist the
// decoded plain part is shown.
func TestMessageViewPrefersPlainOverHTML(t *testing.T) {
	src := &fakeMessageSource{opened: &OpenedMessage{UID: 1, Message: &mailparse.Message{
		Plain: "the plain part",
		HTML:  "<p>the html part</p>",
	}}}
	s := messageViewServer(t, &fakeMessageStore{}, src)

	body := renderMessageView(t, s, "/mail/message?folder=INBOX&uid=1")

	if !strings.Contains(body, "the plain part") {
		t.Errorf("plain part missing:\n%s", body)
	}
	if strings.Contains(body, "the html part") {
		t.Errorf("HTML part rendered even though plain was present:\n%s", body)
	}
}

// TestMessageViewSurfacesTruncation keeps a capped body from being swallowed.
func TestMessageViewSurfacesTruncation(t *testing.T) {
	src := &fakeMessageSource{opened: &OpenedMessage{UID: 1, Message: &mailparse.Message{
		Plain:          "cut off here",
		Truncated:      true,
		PlainTruncated: true,
	}}}
	s := messageViewServer(t, &fakeMessageStore{}, src)

	body := renderMessageView(t, s, "/mail/message?folder=INBOX&uid=1")

	if !strings.Contains(body, `class="message-notice message-truncated"`) {
		t.Errorf("truncation notice missing:\n%s", body)
	}
	if !strings.Contains(body, "cut off here") {
		t.Errorf("truncated body missing:\n%s", body)
	}
}

// TestMessageViewSurfacesParseErrors keeps per-part decode failures visible.
func TestMessageViewSurfacesParseErrors(t *testing.T) {
	src := &fakeMessageSource{opened: &OpenedMessage{UID: 1, Message: &mailparse.Message{
		Plain: "body",
		Errors: []mailparse.PartError{
			{Section: []int{2}, Err: errors.New("bad charset")},
			{Err: errors.New("corrupt stream")},
		},
	}}}
	s := messageViewServer(t, &fakeMessageStore{}, src)

	body := renderMessageView(t, s, "/mail/message?folder=INBOX&uid=1")

	if !strings.Contains(body, `class="message-notice message-parse-error"`) {
		t.Errorf("parse-error notice missing:\n%s", body)
	}
	if !strings.Contains(body, "part 2: bad charset") {
		t.Errorf("sectioned parse error missing:\n%s", body)
	}
	if !strings.Contains(body, "corrupt stream") {
		t.Errorf("unsectioned parse error missing:\n%s", body)
	}
}

// TestMessageViewPrevNextEdges pins navigation within the current folder page:
// the newest row has no previous and the oldest no next.
func TestMessageViewPrevNextEdges(t *testing.T) {
	// Newest first, as the envelope cache lists them.
	store := &fakeMessageStore{rows: []MailMessage{{UID: 3}, {UID: 2}, {UID: 1}}}

	cases := []struct {
		uid     uint32
		prevUID string
		nextUID string
		hasPrev bool
		hasNext bool
	}{
		{uid: 3, nextUID: "2", hasNext: true},
		{uid: 2, prevUID: "3", nextUID: "1", hasPrev: true, hasNext: true},
		{uid: 1, prevUID: "2", hasPrev: true},
	}
	for _, tc := range cases {
		src := &fakeMessageSource{opened: &OpenedMessage{UID: tc.uid, Message: &mailparse.Message{Plain: "body"}}}
		s := messageViewServer(t, store, src)
		body := renderMessageView(t, s, "/mail/message?folder=INBOX&page=2&uid="+strconv.FormatUint(uint64(tc.uid), 10))

		if got := strings.Contains(body, `class="message-prev"`); got != tc.hasPrev {
			t.Errorf("uid %d prev link present = %v, want %v:\n%s", tc.uid, got, tc.hasPrev, body)
		}
		if got := strings.Contains(body, `class="message-next"`); got != tc.hasNext {
			t.Errorf("uid %d next link present = %v, want %v:\n%s", tc.uid, got, tc.hasNext, body)
		}
		if tc.hasPrev {
			want := `hx-get="/mail/message?folder=INBOX&amp;page=2&amp;uid=` + tc.prevUID + `"`
			if !strings.Contains(body, want) {
				t.Errorf("uid %d prev link missing %q:\n%s", tc.uid, want, body)
			}
		}
		if tc.hasNext {
			want := `hx-get="/mail/message?folder=INBOX&amp;page=2&amp;uid=` + tc.nextUID + `"`
			if !strings.Contains(body, want) {
				t.Errorf("uid %d next link missing %q:\n%s", tc.uid, want, body)
			}
		}
	}
}

// TestMessageViewUIDNotFoundHasNoNeighbours: a UID absent from the cached page
// still opens, but the nav controls stay off rather than linking somewhere
// wrong.
func TestMessageViewUIDNotFoundHasNoNeighbours(t *testing.T) {
	store := &fakeMessageStore{rows: []MailMessage{{UID: 3}, {UID: 1}}}
	src := &fakeMessageSource{opened: &OpenedMessage{UID: 2, Message: &mailparse.Message{Plain: "body"}}}
	s := messageViewServer(t, store, src)

	body := renderMessageView(t, s, "/mail/message?folder=INBOX&page=1&uid=2")

	if strings.Contains(body, `class="message-prev"`) || strings.Contains(body, `class="message-next"`) {
		t.Errorf("unknown page position rendered a nav link:\n%s", body)
	}
	if !strings.Contains(body, `class="message-back"`) {
		t.Errorf("back link missing:\n%s", body)
	}
}

// TestMessageViewOpenFailureRendersError keeps a failed open from failing the
// request.
func TestMessageViewOpenFailureRendersError(t *testing.T) {
	src := &fakeMessageSource{err: errors.New("imap: connection lost")}
	s := messageViewServer(t, &fakeMessageStore{}, src)

	body := renderMessageView(t, s, "/mail/message?folder=INBOX&uid=1")

	if !strings.Contains(body, `class="message-error" role="alert"`) {
		t.Errorf("open failure notice missing:\n%s", body)
	}
	if strings.Contains(body, `class="message-body"`) {
		t.Errorf("failed open rendered a body:\n%s", body)
	}
}

// TestMessageViewMissingUIDDoesNotOpen: a request with no usable UID reports
// the problem without touching the source.
func TestMessageViewMissingUIDDoesNotOpen(t *testing.T) {
	src := &fakeMessageSource{opened: &OpenedMessage{}}
	s := messageViewServer(t, &fakeMessageStore{}, src)

	body := renderMessageView(t, s, "/mail/message?folder=INBOX")

	if src.calls != 0 {
		t.Errorf("source calls = %d, want 0 for a missing uid", src.calls)
	}
	if !strings.Contains(body, `class="message-error"`) {
		t.Errorf("missing-uid notice missing:\n%s", body)
	}
}

// TestMessageViewNoSourceConfigured reports an unavailable opener rather than
// panicking.
func TestMessageViewNoSourceConfigured(t *testing.T) {
	s := messageViewServer(t, &fakeMessageStore{}, nil)

	body := renderMessageView(t, s, "/mail/message?folder=INBOX&uid=1")

	if !strings.Contains(body, `class="message-error"`) {
		t.Errorf("unconfigured-source notice missing:\n%s", body)
	}
}

// TestMessageListRowsLinkToMessageView proves a list row links to its message,
// carrying the folder and page so prev/next stay on the same page.
func TestMessageListRowsLinkToMessageView(t *testing.T) {
	store := &fakeMessageStore{rows: []MailMessage{{UID: 42, Subject: "Hello there"}}}
	s := messageViewServer(t, store, &fakeMessageSource{})

	body := renderMessages(t, s, "/mail/messages?folder=INBOX&page=1")

	want := `href="/mail/message?folder=INBOX&amp;page=1&amp;uid=42"`
	if !strings.Contains(body, want) {
		t.Errorf("list row is missing its message link %q:\n%s", want, body)
	}
	if !strings.Contains(body, `hx-target="#mail-pane"`) {
		t.Errorf("list row link does not target the mail pane:\n%s", body)
	}
}
