package server

import (
	"bytes"
	"context"
	"errors"
	"io"
	"log/slog"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

	"git.assilvestrar.club/lourenco/webmail"
	"git.assilvestrar.club/lourenco/webmail/internal/web"
	"github.com/emersion/go-message"
)

// fakeDraftSaver is the DraftStore seam stand-in: it records the account it was
// asked for, the raw message, and every load and discard it served.
type fakeDraftSaver struct {
	calls int
	user  string
	pass  string
	raw   []byte
	err   error

	// saved is what LoadDraft returns: the draft a save left behind.
	saved []byte
	// loadErr and discardErr fail the resume and discard paths independently
	// of a save failure.
	loadErr    error
	discardErr error

	loads    int
	discards int
}

func (f *fakeDraftSaver) SaveDraft(_ context.Context, username, password string, raw []byte) error {
	f.calls++
	f.user, f.pass = username, password
	f.raw = append([]byte(nil), raw...)
	if f.err == nil {
		f.saved = f.raw
	}
	return f.err
}

func (f *fakeDraftSaver) LoadDraft(_ context.Context, username, password string) ([]byte, error) {
	f.loads++
	f.user, f.pass = username, password
	return f.saved, f.loadErr
}

func (f *fakeDraftSaver) DiscardDraft(_ context.Context, username, password string) error {
	f.discards++
	f.user, f.pass = username, password
	if f.discardErr == nil {
		f.saved = nil
	}
	return f.discardErr
}

// composeTestServer builds the real templates over the draft seam with a small
// message cap so the oversize tests stay cheap.
func composeTestServer(t *testing.T, saver DraftStore) *Server {
	t.Helper()
	return composeTestServerLimits(t, saver, 1<<20, 2)
}

// composeTestServerLimits is composeTestServer with explicit compose caps, so a
// near-cap test can exercise a transport budget whose base64 expansion exceeds
// the old message-size-plus-overhead ceiling.
func composeTestServerLimits(t *testing.T, saver DraftStore, maxMessageSize int64, maxAttachments int) *Server {
	t.Helper()
	ren, err := web.New(webmail.Templates())
	if err != nil {
		t.Fatalf("web.New: %v", err)
	}
	return New(slog.New(slog.NewTextHandler(io.Discard, nil)), ren, nil,
		WithDraftStore(saver), WithComposeLimits(maxMessageSize, maxAttachments))
}

// composeRequest builds an authenticated request, as requireAuth leaves it.
func composeRequest(method, target string, body io.Reader) *http.Request {
	req := httptest.NewRequest(method, target, body)
	ctx := context.WithValue(req.Context(), authUserKey{}, &AuthUser{
		ID:        4,
		Username:  "alice@example.org",
		Password:  "s3cret",
		CSRFToken: "csrf-1",
	})
	return req.WithContext(ctx)
}

// composeMultipart encodes the form fields and optional attachments.
func composeMultipart(t *testing.T, fields map[string]string, files map[string][]byte) (*bytes.Buffer, string) {
	t.Helper()
	var buf bytes.Buffer
	mw := multipart.NewWriter(&buf)
	for name, value := range fields {
		if err := mw.WriteField(name, value); err != nil {
			t.Fatalf("write field %s: %v", name, err)
		}
	}
	for name, data := range files {
		part, err := mw.CreateFormFile("attachments", name)
		if err != nil {
			t.Fatalf("create file part %s: %v", name, err)
		}
		if _, err := part.Write(data); err != nil {
			t.Fatalf("write file %s: %v", name, err)
		}
	}
	if err := mw.Close(); err != nil {
		t.Fatalf("close multipart writer: %v", err)
	}
	return &buf, mw.FormDataContentType()
}

func TestComposeFormRendersFields(t *testing.T) {
	s := composeTestServer(t, &fakeDraftSaver{})

	rec := httptest.NewRecorder()
	s.handleCompose(rec, composeRequest(http.MethodGet, "/compose", nil))

	if rec.Code != http.StatusOK {
		t.Fatalf("handleCompose status = %d, want 200", rec.Code)
	}
	body := rec.Body.String()
	for _, want := range []string{
		`id="compose"`,
		`name="to"`, `name="cc"`, `name="bcc"`, `name="subject"`,
		`name="body"`, `name="body_format"`, `name="attachments"`,
		`enctype="multipart/form-data"`,
		`hx-indicator:inherited="#compose-uploading"`,
		`class="compose-uploading htmx-indicator"`,
		`hx-disable="find button"`,
		`name="csrf_token" value="csrf-1"`,
	} {
		if !strings.Contains(body, want) {
			t.Errorf("compose form missing %q:\n%s", want, body)
		}
	}
	// The granular upload bar is gone: htmx 4's fetch port has no upload
	// progress event, so the form shows an indeterminate indicator instead.
	if strings.Contains(body, "<progress") {
		t.Errorf("compose form still renders a progress bar:\n%s", body)
	}
	// The Send button owns its own htmx request, so it needs its own in-flight
	// disable rather than the form's find-button rule.
	if !strings.Contains(body, `hx-disable="this"`) {
		t.Errorf("Send button has no in-flight disable:\n%s", body)
	}
}

// TestComposeFormAutosaveTrigger pins the debounced autosave trigger. htmx 4's
// `changed` modifier compares the listening element's own value, which is
// undefined on the form, so the trigger must not use it.
func TestComposeFormAutosaveTrigger(t *testing.T) {
	s := composeTestServer(t, &fakeDraftSaver{})

	rec := httptest.NewRecorder()
	s.handleCompose(rec, composeRequest(http.MethodGet, "/compose", nil))

	if rec.Code != http.StatusOK {
		t.Fatalf("handleCompose status = %d, want 200", rec.Code)
	}
	body := rec.Body.String()
	const trigger = `hx-trigger="submit, input delay:3s"`
	if !strings.Contains(body, trigger) {
		t.Errorf("compose form missing %q:\n%s", trigger, body)
	}
	if strings.Contains(body, `hx-trigger="submit, input changed delay:3s"`) {
		t.Errorf("compose form still uses the htmx 4-dead `changed` trigger:\n%s", body)
	}
}

// composeFragment renders the compose form as htmx receives it, so the render
// assertions below can name the fragment's own elements.
func composeFragment(t *testing.T) string {
	t.Helper()
	s := composeTestServer(t, &fakeDraftSaver{})

	rec := httptest.NewRecorder()
	req := composeRequest(http.MethodGet, "/compose", nil)
	req.Header.Set("HX-Request", "true")
	s.handleCompose(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("handleCompose status = %d, want 200", rec.Code)
	}
	return rec.Body.String()
}

// composeOpeningTag returns the opening tag of the first element carrying
// marker, so an assertion can name that element's own attributes.
func composeOpeningTag(t *testing.T, body, marker string) string {
	t.Helper()
	at := strings.Index(body, marker)
	if at < 0 {
		t.Fatalf("compose form has no element carrying %q:\n%s", marker, body)
	}
	start := strings.LastIndex(body[:at], "<")
	end := at + strings.Index(body[at:], ">") + 1
	if start < 0 || end <= at {
		t.Fatalf("no complete opening tag around %q:\n%s", marker, body)
	}
	return body[start:end]
}

// TestComposeFormActionsAreOrderedAndClassed pins the v1.3 action hierarchy:
// Save draft comes first in document order — HTML implicit submission (Enter in
// To or Subject) activates the first submit button, so a stray Enter must save a
// draft, never send the message — and Send comes second as the only primary
// action. The stylesheet lays the row out in that same order; compose_css_test.go
// pins that half.
func TestComposeFormActionsAreOrderedAndClassed(t *testing.T) {
	body := composeFragment(t)

	send := composeOpeningTag(t, body, "formaction=\"/compose/send\"")
	if !strings.Contains(send, `class="btn-primary"`) {
		t.Errorf("Send button is not the primary action: %s", send)
	}
	if !strings.Contains(send, `hx-disable="this"`) {
		t.Errorf("Send button lost its in-flight disable: %s", send)
	}

	save := composeOpeningTag(t, body, ">Save draft</button>")
	if !strings.Contains(save, `class="btn-secondary"`) {
		t.Errorf("Save draft is not a secondary action: %s", save)
	}
	if strings.Contains(save, "formaction") {
		t.Errorf("Save draft posts somewhere other than the form action: %s", save)
	}

	if strings.Index(body, save) > strings.Index(body, send) {
		t.Errorf("Send renders before Save draft, so implicit submission would send the message:\n%s", body)
	}

	actions := composeActionsRow(t, body)
	if got := strings.Count(actions, `type="submit"`); got != 2 {
		t.Errorf("actions row has %d submit buttons, want Save draft and Send:\n%s", got, actions)
	}
	if got := strings.Count(actions, `class="btn-primary"`); got != 1 {
		t.Errorf("actions row has %d primary buttons, want only Send:\n%s", got, actions)
	}
}

// composeActionsRow returns the markup of the .compose-actions wrapper and its
// buttons, so an assertion can count what the row holds.
func composeActionsRow(t *testing.T, body string) string {
	t.Helper()
	start := strings.Index(body, `<div class="compose-actions">`)
	if start < 0 {
		t.Fatalf("compose form has no .compose-actions row:\n%s", body)
	}
	row := body[start:]
	if end := strings.Index(row, "</div>"); end >= 0 {
		row = row[:end]
	}
	return row
}

// TestComposeFormAttachmentHooks pins the attachment controls: the native file
// input still works without the script, and the empty list beside it is what
// static/compose.js fills with the chosen file names.
func TestComposeFormAttachmentHooks(t *testing.T) {
	body := composeFragment(t)

	input := composeOpeningTag(t, body, `id="compose-attachments"`)
	for _, want := range []string{`type="file"`, "multiple", `name="attachments"`, "data-compose-files"} {
		if !strings.Contains(input, want) {
			t.Errorf("attachment input missing %q: %s", want, input)
		}
	}

	list := composeOpeningTag(t, body, "data-compose-file-list")
	if !strings.HasPrefix(list, "<ul") {
		t.Errorf("file list is not a <ul>: %s", list)
	}
	if !strings.Contains(list, "compose-file-list") {
		t.Errorf("file list carries no compose-file-list class: %s", list)
	}
	if strings.Index(body, list) < strings.Index(body, input) {
		t.Error("the file list renders before the file input it describes")
	}
	after := body[strings.Index(body, list)+len(list):]
	end := strings.Index(after, "</ul>")
	if end < 0 {
		t.Fatalf("file list is not closed with </ul>:\n%s", after)
	}
	if inner := strings.TrimSpace(after[:end]); inner != "" {
		t.Errorf("file list starts with %q, want empty until a file is chosen", inner)
	}

	if !strings.Contains(body, `class="compose-hint"`) {
		t.Error("attachment size hint lost its compose-hint class")
	}
	// The layout loads /static/compose.js on every page; an inline block here
	// would be a second, independent copy of the behaviour. The page the route
	// renders carries the layout's own <script src=…> tags, so the assertion is
	// about a block with no source (v2.0 ticket 07).
	if strings.Contains(body, "<script>") {
		t.Errorf("compose page inlines a script:\n%s", body)
	}
}

// TestComposeFormGridHooks pins the markup the compose grid styles: the shared
// .field rows, the full-width variant on the subject and message rows, and the
// rows=12 fallback that keeps the message box usable with CSS off.
func TestComposeFormGridHooks(t *testing.T) {
	body := composeFragment(t)

	if !strings.Contains(body, `class="compose-grid"`) {
		t.Error("compose form has no compose-grid wrapper")
	}
	// The From row renders only when the account has aliases; it carries the same
	// .field row in templates/partials/compose.html.
	for _, field := range []string{`id="compose-to"`, `id="compose-cc"`, `id="compose-bcc"`} {
		row := fieldRowTag(t, body, field)
		if !slices.Contains(classTokens(row), "field") {
			t.Errorf("%s is not in a .field row: %s", field, row)
		}
		if slices.Contains(classTokens(row), "field--wide") {
			t.Errorf("%s takes the full width; it is a plain .field row: %s", field, row)
		}
	}
	for _, wide := range []string{`id="compose-subject"`, `id="compose-body"`} {
		row := fieldRowTag(t, body, wide)
		if !slices.Contains(classTokens(row), "field--wide") {
			t.Errorf("%s is not in a .field--wide row: %s", wide, row)
		}
	}
	if !strings.Contains(body, `rows="12"`) {
		t.Error("message textarea lost its rows=12 no-CSS fallback")
	}
	if !strings.Contains(body, `class="compose-format"`) || !strings.Contains(body, "<legend>Body format</legend>") {
		t.Error("body-format fieldset/legend is gone")
	}
}

// TestComposeCarriesTheSharedBackLink proves compose offers the one exit every
// other surface outside the mailbox already has: the shared .section-back link
// (section_back_nav_internal_test.go pins its exact shape), rendered once, above
// the surface's own heading, so it is the first stop in the tab order. Both
// entry points — the whole-page /compose and the reply that opens it in
// #mail-pane — render this one define, so pinning the fragment covers both.
func TestComposeCarriesTheSharedBackLink(t *testing.T) {
	body := composeFragment(t)

	if got := strings.Count(body, sectionBackLink); got != 1 {
		t.Fatalf("compose renders %d back links, want the one shared link:\n%s", got, body)
	}
	back := strings.Index(body, sectionBackLink)
	heading := strings.Index(body, `<h2 id="compose-title"`)
	if heading < 0 {
		t.Fatalf("compose does not render its heading:\n%s", body)
	}
	if back > heading {
		t.Errorf("compose places the back link after its heading, so the heading is the first tab stop")
	}
}

func TestComposeRequiresAuth(t *testing.T) {
	s := composeTestServer(t, &fakeDraftSaver{})

	rec := httptest.NewRecorder()
	s.handleCompose(rec, httptest.NewRequest(http.MethodGet, "/compose", nil))

	if rec.Code != http.StatusSeeOther {
		t.Fatalf("unauthenticated handleCompose status = %d, want 303", rec.Code)
	}
	if loc := rec.Header().Get("Location"); loc != "/login" {
		t.Errorf("Location = %q, want /login", loc)
	}
}

// TestComposeDraftSavesMarkedMessage drives the happy path: the handler writes
// the submitted message with the MIME writer, stamps the draft marker, and
// hands the raw bytes to the seam with the session credentials.
func TestComposeDraftSavesMarkedMessage(t *testing.T) {
	saver := &fakeDraftSaver{}
	s := composeTestServer(t, saver)

	body, contentType := composeMultipart(t, map[string]string{
		"csrf_token":  "csrf-1",
		"to":          "Bob <bob@example.com>",
		"cc":          "Carol <carol@example.com>",
		"bcc":         "Dan <dan@example.com>",
		"subject":     "Hi",
		"body":        "<p>Hello</p>",
		"body_format": "html",
	}, nil)
	req := composeRequest(http.MethodPost, "/compose/draft", body)
	req.Header.Set("Content-Type", contentType)
	req.Header.Set("HX-Request", "true")

	rec := httptest.NewRecorder()
	s.handleComposeDraft(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("handleComposeDraft status = %d, want 200 (body %q)", rec.Code, rec.Body.String())
	}
	if saver.calls != 1 {
		t.Fatalf("SaveDraft calls = %d, want 1", saver.calls)
	}
	if saver.user != "alice@example.org" || saver.pass != "s3cret" {
		t.Errorf("SaveDraft got (%q, %q), want the session identity", saver.user, saver.pass)
	}
	if !strings.Contains(rec.Body.String(), "Draft saved") {
		t.Errorf("status fragment does not confirm the save:\n%s", rec.Body.String())
	}

	e, err := message.Read(bytes.NewReader(saver.raw))
	if err != nil {
		t.Fatalf("message.Read saved draft: %v", err)
	}
	if mt, _, err := e.Header.ContentType(); err != nil || mt != "text/html" {
		t.Errorf("saved draft content type = %q (err %v), want text/html", mt, err)
	}
	if got, _ := e.Header.Text("Subject"); got != "Hi" {
		t.Errorf("saved subject = %q, want Hi", got)
	}
	if got := e.Header.Get("X-Webmail-Draft"); got != "alice@example.org" {
		t.Errorf("draft marker = %q, want alice@example.org", got)
	}
	for _, want := range []string{"bob@example.com", "carol@example.com", "dan@example.com"} {
		if !headerContains(e.Header.Get("To")+" "+e.Header.Get("Cc")+" "+e.Header.Get("Bcc"), want) {
			t.Errorf("saved recipients do not include %s", want)
		}
	}
}

// TestComposeDraftNonHTMXReturnsForm pins the no-JS fallback: a non-htmx submit
// gets the full form back (with the status), not the bare status fragment.
func TestComposeDraftNonHTMXReturnsForm(t *testing.T) {
	s := composeTestServer(t, &fakeDraftSaver{})

	body, contentType := composeMultipart(t, map[string]string{
		"csrf_token": "csrf-1",
		"to":         "bob@example.com",
		"subject":    "Hi",
		"body":       "text",
	}, nil)
	req := composeRequest(http.MethodPost, "/compose/draft", body)
	req.Header.Set("Content-Type", contentType)

	rec := httptest.NewRecorder()
	s.handleComposeDraft(rec, req)

	got := rec.Body.String()
	if !strings.Contains(got, "Draft saved") || !strings.Contains(got, "<form") {
		t.Errorf("non-htmx submit did not return the form with a status:\n%s", got)
	}
}

// TestComposeDraftFailureRendersTheStatusRegion proves a failed save is answered
// with the compose page, whose status region carries the error: the swap site
// names that region in hx-select, so the form around it — and what the user typed
// — is never replaced (v2.0 ticket 07).
func TestComposeDraftFailureRendersTheStatusRegion(t *testing.T) {
	saver := &fakeDraftSaver{err: errors.New("imap: server unavailable")}
	s := composeTestServer(t, saver)

	body, contentType := composeMultipart(t, map[string]string{
		"csrf_token": "csrf-1",
		"to":         "bob@example.com",
		"subject":    "Hi",
		"body":       "text",
	}, nil)
	req := composeRequest(http.MethodPost, "/compose/draft", body)
	req.Header.Set("Content-Type", contentType)
	req.Header.Set("HX-Request", "true")

	rec := httptest.NewRecorder()
	s.handleComposeDraft(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", rec.Code)
	}
	got := rec.Body.String()
	if !strings.Contains(got, "Could not save the draft") {
		t.Errorf("failure response missing the error:\n%s", got)
	}
	// The region the failure is reported in is on the page, and it is a region of
	// the form rather than the form: htmx-select names it and nothing else.
	if !strings.Contains(got, `id="compose-status"`) {
		t.Errorf("failure response carries no #compose-status region:\n%s", got)
	}
	if !strings.Contains(got, `id="mail-pane"`) || !strings.Contains(got, `<form`) {
		t.Errorf("failure response is not the compose page with the form in its pane:\n%s", got)
	}
}

func TestComposeDraftValidation(t *testing.T) {
	tests := []struct {
		name      string
		fields    map[string]string
		want      string
		wantField string
	}{
		{
			name:      "no recipient",
			fields:    map[string]string{"csrf_token": "csrf-1", "body": "text"},
			want:      "at least one recipient",
			wantField: "compose-to",
		},
		{
			name:      "invalid recipient",
			fields:    map[string]string{"csrf_token": "csrf-1", "to": "not-an-address", "body": "text"},
			want:      "not valid",
			wantField: "compose-to",
		},
		{
			name:      "invalid cc",
			fields:    map[string]string{"csrf_token": "csrf-1", "to": "bob@example.org", "cc": "nope", "body": "text"},
			want:      "not valid",
			wantField: "compose-cc",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			saver := &fakeDraftSaver{}
			s := composeTestServer(t, saver)
			body, contentType := composeMultipart(t, tt.fields, nil)
			req := composeRequest(http.MethodPost, "/compose/draft", body)
			req.Header.Set("Content-Type", contentType)
			req.Header.Set("HX-Request", "true")

			rec := httptest.NewRecorder()
			s.handleComposeDraft(rec, req)

			if rec.Code != http.StatusOK {
				t.Fatalf("status = %d, want 200", rec.Code)
			}
			bodyText := rec.Body.String()
			if !strings.Contains(bodyText, tt.want) {
				t.Errorf("body missing %q:\n%s", tt.want, bodyText)
			}
			// The status fragment cannot share the form, so the error names the
			// input static/ui.js must mark aria-invalid.
			if !strings.Contains(bodyText, `id="compose-error"`) {
				t.Errorf("error has no id for aria-describedby:\n%s", bodyText)
			}
			if !strings.Contains(bodyText, `data-error-for="`+tt.wantField+`"`) {
				t.Errorf("error does not name %q:\n%s", tt.wantField, bodyText)
			}
			if saver.calls != 0 {
				t.Errorf("SaveDraft called %d times on invalid input, want 0", saver.calls)
			}
		})
	}
}

func TestComposeDraftRejectsOversizedAttachment(t *testing.T) {
	saver := &fakeDraftSaver{}
	s := composeTestServer(t, saver)

	body, contentType := composeMultipart(t, map[string]string{
		"csrf_token": "csrf-1",
		"to":         "bob@example.com",
		"body":       "text",
	}, map[string][]byte{"big.bin": bytes.Repeat([]byte("x"), 3<<20)})
	req := composeRequest(http.MethodPost, "/compose/draft", body)
	req.Header.Set("Content-Type", contentType)
	req.Header.Set("HX-Request", "true")

	rec := httptest.NewRecorder()
	s.handleComposeDraft(rec, req)

	if !strings.Contains(rec.Body.String(), "too large") {
		t.Errorf("oversized upload missing the size error:\n%s", rec.Body.String())
	}
	if saver.calls != 0 {
		t.Errorf("SaveDraft called %d times for an oversized upload, want 0", saver.calls)
	}
}

func TestComposeDraftRejectsTooManyAttachments(t *testing.T) {
	saver := &fakeDraftSaver{}
	s := composeTestServer(t, saver)

	body, contentType := composeMultipart(t, map[string]string{
		"csrf_token": "csrf-1",
		"to":         "bob@example.com",
		"body":       "text",
	}, map[string][]byte{
		"a.txt": []byte("a"),
		"b.txt": []byte("b"),
		"c.txt": []byte("c"),
	})
	req := composeRequest(http.MethodPost, "/compose/draft", body)
	req.Header.Set("Content-Type", contentType)
	req.Header.Set("HX-Request", "true")

	rec := httptest.NewRecorder()
	s.handleComposeDraft(rec, req)

	if !strings.Contains(rec.Body.String(), "Too many attachments") {
		t.Errorf("over-count upload missing the count error:\n%s", rec.Body.String())
	}
	if saver.calls != 0 {
		t.Errorf("SaveDraft called %d times for too many attachments, want 0", saver.calls)
	}
}

func TestComposeDraftRejectsBadCSRF(t *testing.T) {
	saver := &fakeDraftSaver{}
	s := composeTestServer(t, saver)

	body, contentType := composeMultipart(t, map[string]string{
		"csrf_token": "wrong",
		"to":         "bob@example.com",
		"body":       "text",
	}, nil)
	req := composeRequest(http.MethodPost, "/compose/draft", body)
	req.Header.Set("Content-Type", contentType)

	rec := httptest.NewRecorder()
	s.handleComposeDraft(rec, req)

	if rec.Code != http.StatusForbidden {
		t.Fatalf("status = %d, want 403", rec.Code)
	}
	if saver.calls != 0 {
		t.Errorf("SaveDraft called %d times with a bad CSRF token, want 0", saver.calls)
	}
}

// TestComposeSendSanitizesQuotedBody proves the unchanged-then-sent path: the
// body a reply prefill puts in the form is what the user submits unchanged, and
// the message handed to the SMTP seam carries none of the original's laundering
// primitives (sanitization review P1-1).
func TestComposeSendSanitizesQuotedBody(t *testing.T) {
	var prefilled composePage
	applyComposePrefill(&prefilled, "alice@example.org", quotedPayloadOriginal().Message, composeReply)

	sender := &fakeSender{}
	s := sendTestServer(t, sender)
	rec := postSend(t, s, map[string]string{
		"csrf_token":  "csrf-1",
		"to":          "Bob <bob@example.test>",
		"subject":     "Re: Original subject",
		"body":        prefilled.Body,
		"body_format": "html",
		"in_reply_to": "<orig-1@example.test>",
	}, true)

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200 (body %q)", rec.Code, rec.Body.String())
	}
	if sender.calls != 1 {
		t.Fatalf("Send calls = %d, want 1", sender.calls)
	}

	sent, err := io.ReadAll(mustReadMessage(t, sender.msg.Data).Body)
	if err != nil {
		t.Fatalf("read sent body: %v", err)
	}
	assertNoQuotedPayload(t, string(sent))
	for _, want := range []string{"<blockquote>", "</blockquote>", "<p>Account notice</p>"} {
		if !strings.Contains(string(sent), want) {
			t.Errorf("sent quote lost %q:\n%s", want, sent)
		}
	}
}

// TestComposeSendLeavesPlainTextBodyVerbatim pins the other half of the seam: a
// plain-text compose is text, so it is transmitted exactly as the user wrote it
// and the quote sanitizer never touches it.
func TestComposeSendLeavesPlainTextBodyVerbatim(t *testing.T) {
	// One line, so the MIME writer's CRLF normalisation of the body's line breaks
	// cannot be mistaken for the sanitizer rewriting the text.
	const body = `> quoted <img src="https://evil.example/pixel.png"> even in text`
	sender := &fakeSender{}
	s := sendTestServer(t, sender)

	postSend(t, s, map[string]string{
		"csrf_token":  "csrf-1",
		"to":          "Bob <bob@example.test>",
		"subject":     "Re: Original subject",
		"body":        body,
		"body_format": "text",
	}, true)

	if sender.calls != 1 {
		t.Fatalf("Send calls = %d, want 1", sender.calls)
	}
	sent, err := io.ReadAll(mustReadMessage(t, sender.msg.Data).Body)
	if err != nil {
		t.Fatalf("read sent body: %v", err)
	}
	if string(sent) != body {
		t.Errorf("plain-text body = %q, want it sent verbatim (%q)", sent, body)
	}
}

// headerContains reports whether the joined header value contains want, keeping
// the multi-recipient assertion readable.
func headerContains(haystack, want string) bool {
	return strings.Contains(haystack, want)
}
