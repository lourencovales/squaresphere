package server

import (
	"context"
	"errors"
	"html"
	"io"
	"log/slog"
	"maps"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"strings"
	"testing"
	"time"

	"git.assilvestrar.club/lourenco/squaresphere"
	"git.assilvestrar.club/lourenco/squaresphere/internal/mailparse"
	"git.assilvestrar.club/lourenco/squaresphere/internal/web"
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
// fake message source. opts are applied after both, so a test can supply the
// optional seams (the snippet write-back, the render store).
func messageViewServer(t *testing.T, store MessageStore, src MessageSource, opts ...Option) *Server {
	t.Helper()
	ren, err := web.New(squaresphere.Templates())
	if err != nil {
		t.Fatalf("web.New: %v", err)
	}
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	options := append([]Option{WithMessages(store), WithMessageSource(src)}, opts...)
	return New(logger, ren, nil, options...)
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
		"Mar 4, 2026, 05:06",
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

// metaRowContaining returns the .message-meta-row block around marker, so a test
// can assert two values share one visual row without parsing HTML.
func metaRowContaining(t *testing.T, body, marker string) string {
	t.Helper()
	i := strings.Index(body, marker)
	if i < 0 {
		t.Fatalf("message view has no %q:\n%s", marker, body)
	}
	start := strings.LastIndex(body[:i], `<div class="message-meta-row`)
	if start < 0 {
		t.Fatalf("%q is in no message-meta-row:\n%s", marker, body)
	}
	end := strings.Index(body[i:], "</div>")
	if end < 0 {
		t.Fatalf("the row around %q is unterminated:\n%s", marker, body)
	}
	return body[start : i+end]
}

// quietHeaderSource is a one-message source whose header carries the given
// addresses, for the header-shape tests.
func quietHeaderSource(header mailparse.Header) *fakeMessageSource {
	header.Subject = "Quarterly report"
	return &fakeMessageSource{opened: &OpenedMessage{UID: 2, Message: &mailparse.Message{
		Header: header,
		Plain:  "body",
	}}}
}

// TestMessageViewHeadersRenderOnOneLine pins the compact header: From and the
// date share one visual row, and To/Cc collapse into a native disclosure whose
// summary carries the addresses.
func TestMessageViewHeadersRenderOnOneLine(t *testing.T) {
	src := quietHeaderSource(mailparse.Header{
		From: []mailparse.Address{{Name: "Alice", Mailbox: "alice", Host: "example.test"}},
		To:   []mailparse.Address{{Mailbox: "bob", Host: "example.test"}},
		Cc:   []mailparse.Address{{Name: "Carol", Mailbox: "carol", Host: "example.test"}},
		Date: time.Date(2026, 3, 4, 5, 6, 0, 0, time.UTC),
	})
	s := messageViewServer(t, &fakeMessageStore{}, src)

	body := renderMessageView(t, s, "/mail/message?folder=INBOX&uid=2")

	row := metaRowContaining(t, body, "message-from")
	for _, want := range []string{
		"Alice &lt;alice@example.test&gt;",
		"Mar 4, 2026, 05:06",
	} {
		if !strings.Contains(row, want) {
			t.Errorf("from row is missing %q, so From and the date no longer share a row:\n%s", want, row)
		}
	}
	if strings.LastIndex(row, "message-meta-date") < strings.LastIndex(row, "message-from") {
		t.Errorf("the date comes before the From value in the row:\n%s", row)
	}

	for _, want := range []string{
		`<details class="message-recipients">`,
		`<summary class="message-recipients-summary">To bob@example.test &middot; Cc Carol &lt;carol@example.test&gt;</summary>`,
	} {
		if !strings.Contains(body, want) {
			t.Errorf("message view missing %q:\n%s", want, body)
		}
	}
	if strings.Contains(body, `<dt class="message-meta-label">To</dt>`) {
		t.Errorf("To is still a label row in the stack:\n%s", body)
	}
}

// TestMessageViewActionGlyphsAreDecorative pins the reader's action row (v1.9
// ticket 04): Reply, Reply all and Forward each carry a leading glyph from
// static/icons — same mask technique, same stroke family as the list's state
// glyphs — and the glyph is aria-hidden, so every accessible name is still the
// label text it always was.
func TestMessageViewActionGlyphsAreDecorative(t *testing.T) {
	src := quietHeaderSource(mailparse.Header{
		From: []mailparse.Address{{Name: "Alice", Mailbox: "alice", Host: "example.test"}},
		Date: time.Date(2026, 3, 4, 5, 6, 0, 0, time.UTC),
	})
	s := messageViewServer(t, &fakeMessageStore{}, src)

	body := renderMessageView(t, s, "/mail/message?folder=INBOX&uid=2")

	for _, action := range []struct{ glyph, label string }{
		{"reply", "Reply"},
		{"reply-all", "Reply all"},
		{"forward", "Forward"},
	} {
		want := `<span class="message-action-glyph message-action-glyph-` + action.glyph + `" aria-hidden="true"></span>` + action.label
		if !strings.Contains(body, want) {
			t.Errorf("the %s action is not glyph %q + its unchanged label:\n%s", action.label, want, body)
		}
	}
	// The glyphs are the only markup the labels gained: no label text was
	// replaced by an icon, so no action lost its accessible name.
	for _, want := range []string{"</span>Reply</a>", "</span>Reply all</a>", "</span>Forward</a>"} {
		if !strings.Contains(body, want) {
			t.Errorf("an action's label text is missing (%q):\n%s", want, body)
		}
	}
}

// TestMessageViewMetaLineJoinsWithInterpuncts pins the reader's meta line (v1.9
// ticket 04): From and the date are one line joined by an interpunct rather than
// two bracket-labelled cells, and the separator is decorative — it is hidden
// from assistive tech, which still hears a Date label for the value.
func TestMessageViewMetaLineJoinsWithInterpuncts(t *testing.T) {
	src := quietHeaderSource(mailparse.Header{
		From: []mailparse.Address{{Name: "Alice", Mailbox: "alice", Host: "example.test"}},
		Date: time.Date(2026, 3, 4, 5, 6, 0, 0, time.UTC),
	})
	s := messageViewServer(t, &fakeMessageStore{}, src)

	body := renderMessageView(t, s, "/mail/message?folder=INBOX&uid=2")

	row := metaRowContaining(t, body, "message-from")
	want := `Alice &lt;alice@example.test&gt;<span class="message-meta-sep" aria-hidden="true"> &middot; </span>` +
		`<span class="message-meta-date"><span class="visually-hidden">Date </span>Mar 4, 2026, 05:06</span>`
	if !strings.Contains(row, want) {
		t.Errorf("the meta line is not From %q, joined by an interpunct:\n%s", want, row)
	}
	// The date no longer carries a label cell of its own; its label travels
	// with the value, hidden, so the interpunct is the only separator.
	if strings.Contains(body, `<dt class="visually-hidden">Date</dt>`) {
		t.Errorf("the date still has its own stacked label cell:\n%s", body)
	}
}

// TestMessageViewRecipientsDisclosureWithoutCc: a message with no Cc collapses
// to the To recipients alone, with no empty Cc row left behind.
func TestMessageViewRecipientsDisclosureWithoutCc(t *testing.T) {
	src := quietHeaderSource(mailparse.Header{
		To: []mailparse.Address{{Mailbox: "bob", Host: "example.test"}},
	})
	s := messageViewServer(t, &fakeMessageStore{}, src)

	body := renderMessageView(t, s, "/mail/message?folder=INBOX&uid=2")

	want := `<summary class="message-recipients-summary">To bob@example.test</summary>`
	if !strings.Contains(body, want) {
		t.Errorf("message view missing %q:\n%s", want, body)
	}
	if strings.Contains(body, "message-cc") {
		t.Errorf("a message without Cc rendered a Cc row:\n%s", body)
	}
}

// TestMessageViewRecipientsDisclosureWithoutRecipients: a message carrying
// neither To nor Cc has nothing honest to disclose, so it drops the recipients
// row instead of rendering a bare "To " summary over an empty list.
func TestMessageViewRecipientsDisclosureWithoutRecipients(t *testing.T) {
	src := quietHeaderSource(mailparse.Header{
		From: []mailparse.Address{{Name: "Alice", Mailbox: "alice", Host: "example.test"}},
	})
	s := messageViewServer(t, &fakeMessageStore{}, src)

	body := renderMessageView(t, s, "/mail/message?folder=INBOX&uid=2")

	if !strings.Contains(body, "Alice &lt;alice@example.test&gt;") {
		t.Errorf("message view lost the From value:\n%s", body)
	}
	for _, unwanted := range []string{
		`class="message-recipients"`,
		`class="message-recipients-summary"`,
		`class="message-to"`,
	} {
		if strings.Contains(body, unwanted) {
			t.Errorf("a message without To/Cc rendered %q, leaving an empty disclosure:\n%s", unwanted, body)
		}
	}
}

// TestMessageViewActionsRowPrecedesBody pins the action row directly under the
// headers: Reply/Forward/Delete used to sit after the body, so on a long
// message they were below the fold.
func TestMessageViewActionsRowPrecedesBody(t *testing.T) {
	src := &fakeMessageSource{opened: &OpenedMessage{UID: 2, Message: &mailparse.Message{
		Header: mailparse.Header{Subject: "Long message"},
		Plain:  strings.Repeat("a long plain-text line\n", 200),
	}}}
	s := messageViewServer(t, &fakeMessageStore{}, src)

	body := renderMessageView(t, s, "/mail/message?folder=INBOX&uid=2")

	headers := strings.Index(body, "</header>")
	actions := strings.Index(body, `class="message-actions"`)
	messageBody := strings.Index(body, `class="message-body"`)
	if headers < 0 || actions < 0 || messageBody < 0 {
		t.Fatalf("message view is missing its headers, actions or body:\n%s", body)
	}
	if actions < headers {
		t.Errorf("action row at %d renders inside or above the headers (header ends at %d)", actions, headers)
	}
	if actions > messageBody {
		t.Errorf("action row at %d renders after the body at %d, so it is below the fold", actions, messageBody)
	}
}

// TestMessageViewActionEmphasis pins one primary action: Reply fills with the
// accent, Delete is the danger variant, and Forward/Reply all stay secondary
// links.
func TestMessageViewActionEmphasis(t *testing.T) {
	src := &fakeMessageSource{opened: &OpenedMessage{UID: 5, Message: &mailparse.Message{
		Header: mailparse.Header{Subject: "Actions"},
	}}}
	s := actionTestServer(t, &fakeMessageStore{rows: []MailMessage{{UID: 5}}}, src, &fakeMessageActions{})

	body := renderMessageView(t, s, "/mail/message?folder=INBOX&page=1&uid=5")

	for _, want := range []string{
		`<a class="message-reply btn-primary"`,
		`<a class="message-reply-all"`,
		`<a class="message-forward"`,
		`<a class="message-delete btn-danger"`,
		`data-shortcut-action="reply"`,
		`data-shortcut-action="forward"`,
		`data-shortcut-action="delete"`,
		`aria-label="Message actions"`,
	} {
		if !strings.Contains(body, want) {
			t.Errorf("message view missing %q:\n%s", want, body)
		}
	}
	// The message surface is measured on its own: a whole-page render also
	// carries the mailbox shell, whose Compose button is the page's other
	// primary control (v1.7.1 ticket 02 composes the shell around the message).
	view := messageViewMarkup(t, body)
	if got := strings.Count(view, "btn-primary"); got != 1 {
		t.Errorf("message view primary controls = %d, want exactly the Reply link:\n%s", got, view)
	}
	if got := strings.Count(view, "btn-danger"); got != 1 {
		t.Errorf("message view danger controls = %d, want exactly the Delete link:\n%s", got, view)
	}
}

// messageViewMarkup returns the <article class="message-view"> subtree of a
// rendered page, so a check about the message surface is not affected by the
// shell that hosts it.
func messageViewMarkup(t *testing.T, body string) string {
	t.Helper()
	start := strings.Index(body, `<article class="message-view"`)
	if start < 0 {
		t.Fatalf("rendered page carries no message view:\n%s", body)
	}
	return body[start:]
}

// TestMessageViewGroupsLowerFrequencyActionsInADisclosure pins the tiered
// action row (design triage 2026-12-02, Message view): Reply, Reply all and
// Forward are painted at rest with their glyphs, Flag, Reply Later, Set Aside and
// the dark-mail toggle fold into a native details/summary that works without JS,
// and Delete stays outside the disclosure.
func TestMessageViewGroupsLowerFrequencyActionsInADisclosure(t *testing.T) {
	src := &fakeMessageSource{opened: &OpenedMessage{UID: 5, Message: &mailparse.Message{
		Header: mailparse.Header{Subject: "Actions"},
	}}}
	s := actionTestServer(t, &fakeMessageStore{rows: []MailMessage{{UID: 5}}}, src, &fakeMessageActions{})

	body := renderMessageView(t, s, "/mail/message?folder=INBOX&page=1&uid=5")

	navStart := strings.Index(body, `<nav class="message-actions"`)
	if navStart < 0 {
		t.Fatalf("message actions nav missing:\n%s", body)
	}
	navEndRel := strings.Index(body[navStart:], "</nav>")
	if navEndRel < 0 {
		t.Fatalf("message actions nav is not closed:\n%s", body)
	}
	nav := body[navStart : navStart+navEndRel+len("</nav>")]

	open := strings.Index(nav, `<details class="message-actions-more">`)
	close := strings.Index(nav, "</details>")
	if open < 0 || close < open {
		t.Fatalf("disclosure is not a details element:\n%s", nav)
	}
	primary, _, secondary := strings.Cut(nav, `<details class="message-actions-more">`)
	inside := nav[open : close+len("</details>")]
	after := nav[close+len("</details>"):]

	// The three reply actions lead the row, outside the disclosure, each with the
	// glyph that makes the row read as buttons of one kind.
	for _, want := range []string{
		`class="message-reply btn-primary"`,
		`class="message-action-glyph message-action-glyph-reply"`,
		`class="message-reply-all"`,
		`class="message-action-glyph message-action-glyph-reply-all"`,
		`class="message-forward"`,
		`class="message-action-glyph message-action-glyph-forward"`,
		`data-shortcut-action="reply"`,
		`data-shortcut-action="forward"`,
	} {
		if !strings.Contains(primary, want) {
			t.Errorf("the three reply actions missing %q outside the disclosure:\n%s", want, primary)
		}
	}

	// The summary names itself and the four lower-frequency actions sit in its body.
	if !strings.Contains(inside, `<summary>More</summary>`) {
		t.Errorf("disclosure missing its More summary:\n%s", inside)
	}
	// Flag is the one folded action this fixture renders: Reply Later and Set
	// Aside need the server to advertise MOVE, and the dark-mail toggle needs a
	// frame body. The batch browser check opens a message that has both, so the
	// full four-item body is asserted there rather than here.
	for _, want := range []string{
		`class="message-flag"`,
		`data-shortcut-action="flag"`,
	} {
		if !strings.Contains(inside, want) {
			t.Errorf("disclosure missing %q:\n%s", want, inside)
		}
	}
	if strings.Contains(inside, `class="message-reply-all"`) || strings.Contains(inside, `class="message-forward"`) {
		t.Errorf("a reply action is still folded into the disclosure:\n%s", inside)
	}

	// Delete is outside, after the disclosure, and still opens the confirmation.
	for _, want := range []string{
		`class="message-delete btn-danger"`,
		`data-shortcut-action="delete"`,
		`hx-select="#mail-pane"`,
	} {
		if !strings.Contains(after, want) {
			t.Errorf("Delete outside the disclosure missing %q:\n%s", want, after)
		}
	}
	_ = secondary
}

// renderedPlainText returns the text inside the rendered
// <pre class="message-body"> element, so a test asserts on the plain body alone
// rather than on the app chrome around it.
func renderedPlainText(t *testing.T, out string) string {
	t.Helper()
	const open = `<pre class="message-body">`
	i := strings.Index(out, open)
	if i < 0 {
		t.Fatalf("no plain message body in the render:\n%s", out)
	}
	rest := out[i+len(open):]
	j := strings.Index(rest, "</pre>")
	if j < 0 {
		t.Fatalf("plain message body is not closed:\n%s", out)
	}
	return rest[:j]
}

// TestMessageViewHTMLOnlyPlainPreferenceShowsText covers ticket 19: with the
// plain preference and no plain part to show, the view renders the text of the
// HTML part into the <pre> body instead of the sandboxed frame. No tag of the
// markup survives, and the head, the stylesheet and the scripts are markup
// rather than text, so none of their content is shown either.
func TestMessageViewHTMLOnlyPlainPreferenceShowsText(t *testing.T) {
	src := &fakeMessageSource{opened: &OpenedMessage{UID: 1, Message: &mailparse.Message{
		Header: mailparse.Header{Subject: "HTML only"},
		HTML: `<html><head><title>page title</title><style>.hed { color: red }</style></head>` +
			`<body><p>Hello <b>bold</b> world</p><script>alert(1)</script></body></html>`,
	}}}
	s := messageViewServer(t, &fakeMessageStore{}, src)

	body := renderMessageView(t, s, "/mail/message?folder=INBOX&uid=1")

	if strings.Contains(body, frameOpenTag) {
		t.Fatalf("plain preference rendered the HTML frame:\n%s", body)
	}
	frag := renderedPlainText(t, body)
	// One space between the words: the extraction collapses every whitespace
	// run the way the snippet path does.
	if !strings.Contains(frag, "Hello bold world") {
		t.Errorf("plain body lost the message text:\n%s", frag)
	}
	// No tag of the body markup survives, and the head, the stylesheet and the
	// script text are not text.
	if strings.Contains(frag, "<") {
		t.Errorf("plain body carries markup:\n%s", frag)
	}
	for _, leaked := range []string{"style=", "alert(1)", "color: red", "page title"} {
		if strings.Contains(frag, leaked) {
			t.Errorf("plain body leaked %q:\n%s", leaked, frag)
		}
	}
}

// TestMessageViewBothPartsPlainPreferenceKeepsPlainPart pins the other half of
// ADR-0008: when a real plain part exists the plain preference renders it as it
// arrived — escaped by the template, never re-extracted from the HTML part.
func TestMessageViewBothPartsPlainPreferenceKeepsPlainPart(t *testing.T) {
	src := &fakeMessageSource{opened: &OpenedMessage{UID: 1, Message: &mailparse.Message{
		Header: mailparse.Header{Subject: "Both parts"},
		Plain:  "plain first line\n<b>not markup</b>",
		HTML:   `<p>the html part</p>`,
	}}}
	s := messageViewServer(t, &fakeMessageStore{}, src)

	body := renderMessageView(t, s, "/mail/message?folder=INBOX&uid=1")

	frag := renderedPlainText(t, body)
	if !strings.Contains(frag, "plain first line") {
		t.Errorf("plain part missing:\n%s", frag)
	}
	if !strings.Contains(frag, "&lt;b&gt;not markup&lt;/b&gt;") {
		t.Errorf("plain part was not rendered verbatim:\n%s", frag)
	}
	if strings.Contains(frag, "the html part") {
		t.Errorf("HTML part rendered even though plain was present:\n%s", frag)
	}
}

// TestMessageViewHTMLOnlyHTMLPreferenceShowsFrame keeps the frame for the
// reader who asked for HTML: the text fallback only serves the plain
// preference, and the rendered body is still a single frame.
func TestMessageViewHTMLOnlyHTMLPreferenceShowsFrame(t *testing.T) {
	src := htmlOnlySource(`<p>Hello <b>bold</b> world</p>`)
	s := messageViewServer(t, &fakeMessageStore{}, src)

	body := renderMessage(t, s, "/mail/message?folder=INBOX&uid=1", htmlReader())

	if got := strings.Count(body, `class="message-body`); got != 1 {
		t.Errorf("message body rendered %d times, want 1:\n%s", got, body)
	}
	if !strings.Contains(body, frameOpenTag) {
		t.Fatalf("HTML preference lost the frame:\n%s", body)
	}
	if strings.Contains(body, `<pre class="message-body">`) {
		t.Errorf("HTML preference rendered the plain body too:\n%s", body)
	}
	if frame := frameDoc(body); !strings.Contains(frame, "<b>bold</b>") {
		t.Errorf("HTML body was not rendered as HTML:\n%s", frame)
	}
}

// TestMessageViewHTMLOnlyWithNoTextKeepsFrame covers what the fallback must not
// hide: a body with no text at all — an image-only newsletter — extracts to
// nothing, so the plain preference keeps the sanitized frame rather than
// rendering an empty <pre> and dropping the message's only content.
func TestMessageViewHTMLOnlyWithNoTextKeepsFrame(t *testing.T) {
	src := htmlOnlySource(`<p><img src="http://images.example.test/a.png" alt="pic"></p>`)
	s := messageViewServer(t, &fakeMessageStore{}, src)

	body := renderMessageView(t, s, "/mail/message?folder=INBOX&uid=1")

	if !strings.Contains(body, frameOpenTag) {
		t.Fatalf("text-free HTML body lost the frame:\n%s", body)
	}
	if strings.Contains(body, `<pre class="message-body">`) {
		t.Errorf("text-free HTML body rendered an empty plain body:\n%s", body)
	}
}

// TestMessageViewHTMLFallbackSanitized covers the HTML path: a message that
// carries only HTML renders it sanitized inside the frame for the reader who
// asked for HTML, rather than as extracted text. Remote content is rewritten by
// policy; this input carries none.
func TestMessageViewHTMLFallbackSanitized(t *testing.T) {
	src := &fakeMessageSource{opened: &OpenedMessage{UID: 1, Message: &mailparse.Message{
		Header: mailparse.Header{Subject: "HTML only"},
		HTML:   `<p>Hello <b>HTML</b> world</p><br>second line<script>alert(1)</script>`,
	}}}
	s := messageViewServer(t, &fakeMessageStore{}, src)

	body := renderMessage(t, s, "/mail/message?folder=INBOX&uid=1", htmlReader())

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

// TestMessageViewMalformedHTMLStaysClean re-scopes review-19's FIX 1. The
// original html2text error fallback is gone (ticket 25 replaced it with
// sanitize.RenderBody), and ticket 19 made the plain preference extract the
// text of an HTML-only part, so on that path this asserts the extraction: a
// malformed document must still yield the readable text with no raw or unsafe
// tag surviving — a clean fragment, not escaped markup.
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
		// The view declares its neighbours for the mode bar (and keyboard.js's
		// sync), so the bar's j/k hints show only where the key has a control to
		// click. The declaration mirrors the links exactly.
		wantNav := ""
		switch {
		case tc.hasPrev && tc.hasNext:
			wantNav = `data-message-nav="prev next"`
		case tc.hasPrev:
			wantNav = `data-message-nav="prev"`
		case tc.hasNext:
			wantNav = `data-message-nav="next"`
		}
		if wantNav == "" {
			if strings.Contains(body, "data-message-nav") {
				t.Errorf("uid %d renders data-message-nav with no neighbour links:\n%s", tc.uid, body)
			}
		} else if !strings.Contains(body, wantNav) {
			t.Errorf("uid %d view missing %q:\n%s", tc.uid, wantNav, body)
		}
	}
}

// TestMessageViewOpensWithoutListingFolders proves the open reads the cached
// page's rows for its prev/next links and nothing else from the list: the
// fragment it swaps into #mail-pane carries no destination select, so the folder
// listing that builds that select must not happen inside an open. The MOVE
// capability still gates the attention actions, because it is what they need.
func TestMessageViewOpensWithoutListingFolders(t *testing.T) {
	folders := &fakeFolderSource{folders: []*FolderNode{{Name: "INBOX"}, {Name: "Archive"}}}
	probe := &fakeMoveProbe{available: true}
	store := &fakeMessageStore{rows: []MailMessage{{UID: 3}, {UID: 2}, {UID: 1}}}
	src := &fakeMessageSource{opened: &OpenedMessage{UID: 2, Message: &mailparse.Message{Plain: "body"}}}
	s := messageViewServer(t, store, src, WithFolders(folders), WithMoveProbe(probe))

	// The row's hx-get carries HX-Request, so the open is answered with the
	// fragment alone — the swap shape the browser sees.
	req := viewRequest(t, "/mail/message?folder=INBOX&page=1&uid=2")
	req.Header.Set("HX-Request", "true")
	rec := httptest.NewRecorder()
	s.handleMailMessage(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("handleMailMessage status = %d, want 200", rec.Code)
	}
	body := rec.Body.String()

	if folders.calls != 0 {
		t.Errorf("opening a message listed the folders %d time(s), want 0", folders.calls)
	}
	if !strings.Contains(body, `class="message-prev"`) || !strings.Contains(body, `class="message-next"`) {
		t.Errorf("opened message lost its neighbour links:\n%s", body)
	}
	if probe.calls != 1 {
		t.Errorf("MOVE probed %d time(s) in one open, want 1", probe.calls)
	}
	if !strings.Contains(body, `action="/mail/attention?`) {
		t.Errorf("a MOVE-capable server did not offer the attention actions:\n%s", body)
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

	if !strings.Contains(body, `class="message-error status status-error" role="alert"`) {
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
	if !strings.Contains(body, `class="message-error status status-error"`) {
		t.Errorf("missing-uid notice missing:\n%s", body)
	}
}

// TestMessageViewNoSourceConfigured reports an unavailable opener rather than
// panicking.
func TestMessageViewNoSourceConfigured(t *testing.T) {
	s := messageViewServer(t, &fakeMessageStore{}, nil)

	body := renderMessageView(t, s, "/mail/message?folder=INBOX&uid=1")

	if !strings.Contains(body, `class="message-error status status-error"`) {
		t.Errorf("unconfigured-source notice missing:\n%s", body)
	}
}

// TestMessageListRowsLinkToMessageView proves a list row links to its message,
// carrying the folder and page so prev/next stay on the same page.
func TestMessageListRowsLinkToMessageView(t *testing.T) {
	store := &fakeMessageStore{rows: []MailMessage{{UID: 42, Subject: "Hello there"}}}
	s := messageViewServer(t, store, &fakeMessageSource{})

	body := renderMessages(t, s, "/mail/messages?folder=INBOX&page=1")

	want := `href="/mail/message?back=%2Fmail%3Ffolder%3DINBOX%26page%3D1&amp;folder=INBOX&amp;page=1&amp;uid=42"`
	if !strings.Contains(body, want) {
		t.Errorf("list row is missing its message link %q:\n%s", want, body)
	}
	if !strings.Contains(body, `hx-target="#mail-pane"`) {
		t.Errorf("list row link does not target the mail pane:\n%s", body)
	}
}

// TestMessageViewFocusesItsHeading proves the message view takes focus when it
// replaces the list: the article is marked and its subject h2 is the target, so
// opening a message never leaves focus on <body>.
func TestMessageViewFocusesItsHeading(t *testing.T) {
	src := &fakeMessageSource{opened: &OpenedMessage{UID: 2, Message: &mailparse.Message{
		Header: mailparse.Header{Subject: "Quarterly report"},
		Plain:  "body",
	}}}
	s := messageViewServer(t, &fakeMessageStore{}, src)

	body := renderMessageView(t, s, "/mail/message?folder=INBOX&page=1&uid=2")

	for _, want := range []string{
		`class="message-view" id="message-view" aria-labelledby="message-subject" data-focus-after-swap`,
		`<h2 class="message-subject" id="message-subject">Quarterly report</h2>`,
	} {
		if !strings.Contains(body, want) {
			t.Errorf("message view missing %q:\n%s", want, body)
		}
	}
}

// TestMessageViewBackReturnsToTheOriginatingList proves a message opened from
// the list renders Back to list, with the full mail page as its href and the
// list fragment as its htmx request, and asks the list to take focus because the
// Back link itself is replaced.
func TestMessageViewBackReturnsToTheOriginatingList(t *testing.T) {
	src := &fakeMessageSource{opened: &OpenedMessage{UID: 2, Message: &mailparse.Message{Plain: "body"}}}
	s := messageViewServer(t, &fakeMessageStore{}, src)

	body := renderMessageView(t, s, "/mail/message?folder=INBOX&page=2&uid=2")

	for _, want := range []string{
		`href="/mail?folder=INBOX&amp;page=2"`,
		`hx-get="/mail/messages?folder=INBOX&amp;page=2&amp;focus=list"`,
		`hx-push-url="/mail?folder=INBOX&amp;page=2"`,
		`>Back to list</a>`,
	} {
		if !strings.Contains(body, want) {
			t.Errorf("message view missing %q:\n%s", want, body)
		}
	}
}

// TestMessageViewLeadsWithTheSameBackLink proves the view opens with a second
// copy of its return link (aerion ticket 12): below 48rem the closing one is a
// page-length scroll away. The leading link states exactly what the closing one
// states — the same href, the same htmx request, the same pushed entry and the
// same label — so it adds no URL, no handler and no field to the view, and it
// sits before the headers, which is the first thing the reader sees. Both links
// are in the DOM at every width; above 48rem the stylesheet paints only the
// foot one, and below it both the leading and the foot link are exposed, by
// design.
func TestMessageViewLeadsWithTheSameBackLink(t *testing.T) {
	src := &fakeMessageSource{opened: &OpenedMessage{UID: 2, Message: &mailparse.Message{Plain: "body"}}}
	s := messageViewServer(t, &fakeMessageStore{}, src)

	body := renderMessageView(t, s, "/mail/message?folder=INBOX&page=2&uid=2")

	for _, attr := range []string{"href", "hx-get", "hx-select", "hx-target", "hx-swap", "hx-push-url"} {
		leading := anchorAttr(t, body, `class="message-back-top"`, attr)
		closing := anchorAttr(t, body, `class="message-back"`, attr)
		if leading != closing {
			t.Errorf("the leading Back link's %s = %q, but the closing one states %q", attr, leading, closing)
		}
	}

	if got := strings.Count(body, ">Back to list</a>"); got != 2 {
		t.Errorf("message view return links = %d, want the leading and the closing one:\n%s", got, body)
	}

	leading := strings.Index(body, `class="message-back-top"`)
	headers := strings.Index(body, `<header class="message-headers">`)
	if leading < 0 {
		t.Fatalf("message view has no leading Back link:\n%s", body)
	}
	if headers < 0 {
		t.Fatalf("message view has no headers:\n%s", body)
	}
	if leading > headers {
		t.Errorf("the leading Back link sits after the headers:\n%s", body)
	}
}

// TestMessageViewFromSearchOffersBackToResults proves a search-opened message
// returns to the search page with every criterion and the scope intact, not to
// the folder list.
func TestMessageViewFromSearchOffersBackToResults(t *testing.T) {
	src := &fakeMessageSource{opened: &OpenedMessage{UID: 2, Message: &mailparse.Message{Plain: "body"}}}
	s := messageViewServer(t, &fakeMessageStore{}, src)

	back := "/mail/search?folder=INBOX&page=2&scope=folder&subject=report&from=ada%40example.test"
	target := "/mail/message?back=" + url.QueryEscape(back) + "&folder=INBOX&page=2&uid=2"
	body := renderMessageView(t, s, target)

	href := html.EscapeString(back)
	for _, want := range []string{
		`href="` + href + `"`,
		`hx-get="` + href + `"`,
		`hx-push-url="` + href + `"`,
		`>Back to results</a>`,
	} {
		if !strings.Contains(body, want) {
			t.Errorf("search-origin message missing %q:\n%s", want, body)
		}
	}
	if strings.Contains(body, ">Back to list</a>") {
		t.Errorf("search-opened message offered the folder list instead of its results:\n%s", body)
	}
}

// TestMessageViewBackRoundTripsAQuickFilteredList proves a message opened from a
// filtered list returns to exactly that list. The list hands out the bare
// "/mail?..." origin, so that path must be accepted, every quick-filter
// criterion must survive into the Back href, and the htmx request must differ
// from it only by the focus=list marker the re-rendered list needs.
func TestMessageViewBackRoundTripsAQuickFilteredList(t *testing.T) {
	store := &fakeMessageStore{rows: []MailMessage{{UID: 7, Subject: "invoice"}}}
	src := &fakeMessageSource{opened: &OpenedMessage{UID: 7, Message: &mailparse.Message{Plain: "body"}}}
	s := messageViewServer(t, store, src)

	wantQuery := url.Values{
		"attachments": {"1"},
		"flagged":     {"1"},
		"folder":      {"INBOX"},
		"page":        {"1"},
		"q":           {"invoice"},
		"unread":      {"1"},
	}

	listBody := renderMessages(t, s, "/mail/messages?folder=INBOX&q=invoice&unread=1&flagged=1&attachments=1")
	link := anchorAttr(t, listBody, `class="message-link"`, "href")
	linkURL, err := url.Parse(link)
	if err != nil {
		t.Fatalf("parse list message link %q: %v", link, err)
	}
	if got, want := linkURL.Query().Get("back"), "/mail?"+wantQuery.Encode(); got != want {
		t.Fatalf("list message link back = %q, want %q", got, want)
	}

	body := renderMessageView(t, s, link)

	href := anchorAttr(t, body, `class="message-back"`, "href")
	hrefURL, err := url.Parse(href)
	if err != nil {
		t.Fatalf("parse Back href %q: %v", href, err)
	}
	if hrefURL.Path != "/mail" {
		t.Errorf("Back href path = %q, want /mail", hrefURL.Path)
	}
	if got := hrefURL.Query().Encode(); got != wantQuery.Encode() {
		t.Errorf("Back href query = %q, want %q", got, wantQuery.Encode())
	}
	if hrefURL.Query().Has("focus") {
		t.Errorf("Back href carries focus=%q; only the htmx request should", hrefURL.Query().Get("focus"))
	}

	get := anchorAttr(t, body, `class="message-back"`, "hx-get")
	getURL, err := url.Parse(get)
	if err != nil {
		t.Fatalf("parse Back hx-get %q: %v", get, err)
	}
	if getURL.Path != "/mail/messages" {
		t.Errorf("Back hx-get path = %q, want /mail/messages", getURL.Path)
	}
	wantGet := maps.Clone(wantQuery)
	wantGet.Set("focus", "list")
	if got := getURL.Query().Encode(); got != wantGet.Encode() {
		t.Errorf("Back hx-get query = %q, want %q", got, wantGet.Encode())
	}

	if push := anchorAttr(t, body, `class="message-back"`, "hx-push-url"); push != href {
		t.Errorf("Back hx-push-url = %q, want the href %q", push, href)
	}
	if !strings.Contains(body, ">Back to list</a>") {
		t.Errorf("filtered-list message did not offer Back to list:\n%s", body)
	}
}

// anchorAttr returns one attribute of the first element carrying marker, with
// HTML entities decoded, so a test can read a rendered URL without assuming the
// other attributes or their order.
func anchorAttr(t *testing.T, body, marker, attr string) string {
	t.Helper()
	start := strings.Index(body, marker)
	if start < 0 {
		t.Fatalf("no element carrying %s in body:\n%s", marker, body)
	}
	end := strings.IndexByte(body[start:], '>')
	if end < 0 {
		t.Fatalf("unterminated tag after %s in body:\n%s", marker, body)
	}
	tag := body[start : start+end]
	key := " " + attr + `="`
	i := strings.Index(tag, key)
	if i < 0 {
		t.Fatalf("element carrying %s has no %s attribute: %s", marker, attr, tag)
	}
	rest := tag[i+len(key):]
	j := strings.IndexByte(rest, '"')
	if j < 0 {
		t.Fatalf("unterminated %s attribute on element carrying %s: %s", attr, marker, tag)
	}
	return html.UnescapeString(rest[:j])
}

// TestMessageViewRejectsAForeignBackURL proves the back parameter can only name
// a same-origin /mail/ page: the value is rendered as a link, so an absolute or
// scheme-bearing URL must not be able to send the reader off-site.
func TestMessageViewRejectsAForeignBackURL(t *testing.T) {
	for _, back := range []string{"https://evil.test/mail", "javascript:alert(1)", "//evil.test/mail"} {
		src := &fakeMessageSource{opened: &OpenedMessage{UID: 2, Message: &mailparse.Message{Plain: "body"}}}
		s := messageViewServer(t, &fakeMessageStore{}, src)

		body := renderMessageView(t, s, "/mail/message?back="+url.QueryEscape(back)+"&folder=INBOX&page=1&uid=2")

		if strings.Contains(body, "evil.test") || strings.Contains(body, "javascript:") {
			t.Errorf("back=%q leaked into the view:\n%s", back, body)
		}
		if !strings.Contains(body, `>Back to list</a>`) {
			t.Errorf("back=%q did not fall back to the list:\n%s", back, body)
		}
	}
}
