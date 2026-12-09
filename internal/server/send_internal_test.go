package server

import (
	"bytes"
	"context"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/mail"
	"slices"
	"strings"
	"sync/atomic"
	"testing"

	"git.assilvestrar.club/lourenco/squaresphere"
	"git.assilvestrar.club/lourenco/squaresphere/internal/compose"
	"git.assilvestrar.club/lourenco/squaresphere/internal/smtp"
	"git.assilvestrar.club/lourenco/squaresphere/internal/web"
	"github.com/emersion/go-message"
)

// fakeSender is the Sender seam stand-in: it records the account and the
// transaction the handler built.
type fakeSender struct {
	calls int
	user  string
	pass  string
	msg   *smtp.Message
	err   error
}

func (f *fakeSender) Send(_ context.Context, username, password string, msg *smtp.Message) error {
	f.calls++
	f.user, f.pass = username, password
	f.msg = msg
	return f.err
}

// sendTestServer builds the real templates over the send seam. Extra options
// (e.g. WithSentFiler) are applied last so a test can substitute the sent-copy
// filer.
func sendTestServer(t *testing.T, sender Sender, opts ...Option) *Server {
	t.Helper()
	ren, err := web.New(squaresphere.Templates())
	if err != nil {
		t.Fatalf("web.New: %v", err)
	}
	base := []Option{WithDraftStore(&fakeDraftSaver{}), WithComposeLimits(1<<20, 2)}
	if sender != nil {
		base = append(base, WithSender(sender))
	}
	base = append(base, opts...)
	return New(slog.New(slog.NewTextHandler(io.Discard, nil)), ren, nil, base...)
}

// fakeSentFiler is the SentFiler seam stand-in: it records the account and the
// raw message the handler filed.
type fakeSentFiler struct {
	calls int
	user  string
	pass  string
	raw   []byte
	err   error
}

func (f *fakeSentFiler) FileSent(_ context.Context, _ int64, username, password string, raw []byte) error {
	f.calls++
	f.user, f.pass = username, password
	f.raw = raw
	return f.err
}

// sendRequest encodes the compose form and builds a POST to /compose/send.
func sendRequest(t *testing.T, fields map[string]string, htmx bool) *http.Request {
	t.Helper()
	body, contentType := composeMultipart(t, fields, nil)
	req := composeRequest(http.MethodPost, "/compose/send", body)
	req.Header.Set("Content-Type", contentType)
	if htmx {
		req.Header.Set("HX-Request", "true")
	}
	return req
}

// postSend encodes the compose form and posts it to /compose/send.
func postSend(t *testing.T, s *Server, fields map[string]string, htmx bool) *httptest.ResponseRecorder {
	t.Helper()
	rec := httptest.NewRecorder()
	s.handleComposeSend(rec, sendRequest(t, fields, htmx))
	return rec
}

// TestComposeSendBuildsEnvelopeWithoutBcc drives the happy path: the handler
// builds the message from the form, the envelope carries To+Cc+Bcc, and the
// transmitted bytes carry no Bcc header (nor the draft marker).
func TestComposeSendBuildsEnvelopeWithoutBcc(t *testing.T) {
	sender := &fakeSender{}
	s := sendTestServer(t, sender)

	rec := postSend(t, s, map[string]string{
		"csrf_token":  "csrf-1",
		"to":          "Bob <bob@example.com>",
		"cc":          "Carol <carol@example.com>",
		"bcc":         "Dan <dan@example.com>",
		"subject":     "Hi",
		"body":        "Hello there",
		"body_format": "text",
	}, true)

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200 (body %q)", rec.Code, rec.Body.String())
	}
	if !strings.Contains(rec.Body.String(), "Message sent") {
		t.Errorf("status fragment does not confirm the send:\n%s", rec.Body.String())
	}
	if sender.calls != 1 {
		t.Fatalf("Send calls = %d, want 1", sender.calls)
	}
	if sender.user != "alice@example.org" || sender.pass != "s3cret" {
		t.Errorf("Send got (%q, %q), want the session identity", sender.user, sender.pass)
	}
	if sender.msg.From != "alice@example.org" {
		t.Errorf("envelope MAIL FROM = %q, want alice@example.org", sender.msg.From)
	}
	wantRcpt := []string{"bob@example.com", "carol@example.com", "dan@example.com"}
	if !slices.Equal(sender.msg.Recipients, wantRcpt) {
		t.Errorf("envelope RCPT TO = %v, want %v", sender.msg.Recipients, wantRcpt)
	}

	e := mustReadMessage(t, sender.msg.Data)
	if got := e.Header.Get("Bcc"); got != "" {
		t.Errorf("transmitted message carries a Bcc header %q, want none", got)
	}
	if got := e.Header.Get("X-Webmail-Draft"); got != "" {
		t.Errorf("transmitted message carries the draft marker %q, want none", got)
	}
	if got := e.Header.Get("Message-ID"); !strings.HasPrefix(got, "<") || !strings.HasSuffix(got, "@example.org>") {
		t.Errorf("Message-ID = %q, want <...@example.org>", got)
	}
	if got := e.Header.Get("Date"); got == "" {
		t.Error("transmitted message has no Date header")
	}
	if got, _ := e.Header.Text("Subject"); got != "Hi" {
		t.Errorf("Subject = %q, want Hi", got)
	}
	for _, want := range []string{"bob@example.com", "carol@example.com"} {
		if !headerContains(e.Header.Get("To")+" "+e.Header.Get("Cc"), want) {
			t.Errorf("visible recipients do not include %s", want)
		}
	}
	if strings.Contains(e.Header.Get("To")+e.Header.Get("Cc"), "dan@example.com") {
		t.Errorf("Bcc recipient leaked into the visible headers: To=%q Cc=%q", e.Header.Get("To"), e.Header.Get("Cc"))
	}
	if !bytes.Contains(sender.msg.Data, []byte("Hello there")) {
		t.Error("transmitted message does not contain the body")
	}
}

// TestComposeSendKeepsThreadingHeaders proves the reply's hidden threading
// fields survive into the sent message.
func TestComposeSendKeepsThreadingHeaders(t *testing.T) {
	sender := &fakeSender{}
	s := sendTestServer(t, sender)

	postSend(t, s, map[string]string{
		"csrf_token":  "csrf-1",
		"to":          "bob@example.com",
		"subject":     "Re: Hi",
		"body":        "reply",
		"body_format": "text",
		"in_reply_to": "<orig@example.com>",
		"references":  "<root@example.com> <orig@example.com>",
	}, true)

	e := mustReadMessage(t, sender.msg.Data)
	if got := e.Header.Get("In-Reply-To"); got != "<orig@example.com>" {
		t.Errorf("In-Reply-To = %q, want <orig@example.com>", got)
	}
	if got := e.Header.Get("References"); got != "<root@example.com> <orig@example.com>" {
		t.Errorf("References = %q, want the original chain", got)
	}
}

// TestComposeSendHeaderInjectionNeutralized proves a CR/LF payload in a header
// value cannot introduce a new field in the transmitted message.
func TestComposeSendHeaderInjectionNeutralized(t *testing.T) {
	sender := &fakeSender{}
	s := sendTestServer(t, sender)

	postSend(t, s, map[string]string{
		"csrf_token":  "csrf-1",
		"to":          "bob@example.com",
		"subject":     "hi\r\nX-Injected: yes",
		"body":        "text",
		"body_format": "text",
	}, true)

	if bytes.Contains(sender.msg.Data, []byte("\r\nX-Injected:")) {
		t.Fatalf("header injection escaped into the message:\n%s", sender.msg.Data)
	}
	if bytes.Contains(sender.msg.Data, []byte("Bcc:")) {
		t.Fatalf("message carries a Bcc header:\n%s", sender.msg.Data)
	}
}

// TestComposeSendAuthFailureKeepsContent proves a rejected password yields an
// actionable status and the user's typed content survives a non-htmx round trip.
func TestComposeSendAuthFailureKeepsContent(t *testing.T) {
	sender := &fakeSender{err: smtp.ErrAuth}
	s := sendTestServer(t, sender)

	rec := postSend(t, s, map[string]string{
		"csrf_token":  "csrf-1",
		"to":          "bob@example.com",
		"subject":     "Kept subject",
		"body":        "Kept body",
		"body_format": "text",
	}, false)

	got := rec.Body.String()
	if !strings.Contains(got, "Sign out and sign in again") {
		t.Errorf("failure does not explain the auth failure:\n%s", got)
	}
	if !strings.Contains(got, "Kept subject") || !strings.Contains(got, "Kept body") {
		t.Errorf("failure lost the compose content:\n%s", got)
	}
	if strings.Contains(got, "s3cret") {
		t.Errorf("failure response leaked the password:\n%s", got)
	}
}

// TestComposeSendFailureRendersTheStatusRegion proves an htmx failure is answered
// with the compose page whose status region carries the error: the Send button
// names that region in hx-select, so the form and its chosen attachments stay on
// the page (v2.0 ticket 07).
func TestComposeSendFailureRendersTheStatusRegion(t *testing.T) {
	sender := &fakeSender{err: errors.New("network unreachable")}
	s := sendTestServer(t, sender)

	rec := postSend(t, s, map[string]string{
		"csrf_token":  "csrf-1",
		"to":          "bob@example.com",
		"subject":     "Hi",
		"body":        "text",
		"body_format": "text",
	}, true)

	got := rec.Body.String()
	if !strings.Contains(got, "Sending failed. Your message was kept") {
		t.Errorf("failure response missing the retry guidance:\n%s", got)
	}
	if !strings.Contains(got, `id="compose-status"`) {
		t.Errorf("failure response carries no #compose-status region:\n%s", got)
	}
	if !strings.Contains(got, `id="mail-pane"`) || !strings.Contains(got, `<form`) {
		t.Errorf("failure response is not the compose page with the form in its pane:\n%s", got)
	}
}

// TestComposeSendRecipientRejectionNamesRecipient proves a relay-denied
// recipient is reported by address with the server's reason.
func TestComposeSendRecipientRejectionNamesRecipient(t *testing.T) {
	sender := &fakeSender{err: &smtp.RecipientError{
		Recipient: "carol@example.com",
		Code:      550,
		Message:   "Relay access denied",
	}}
	s := sendTestServer(t, sender)

	rec := postSend(t, s, map[string]string{
		"csrf_token":  "csrf-1",
		"to":          "bob@example.com",
		"cc":          "carol@example.com",
		"subject":     "Hi",
		"body":        "text",
		"body_format": "text",
	}, true)

	got := rec.Body.String()
	if !strings.Contains(got, "carol@example.com") || !strings.Contains(got, "Relay access denied") {
		t.Errorf("recipient rejection is not actionable:\n%s", got)
	}
}

// TestComposeSendLimitErrors proves the size and recipient caps map to
// user-facing sentences.
func TestComposeSendLimitErrors(t *testing.T) {
	tests := []struct {
		name string
		err  error
		want string
	}{
		{"too large", smtp.ErrTooLarge, "too large"},
		{"too many recipients", smtp.ErrTooManyRecipients, "Too many recipients"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			s := sendTestServer(t, &fakeSender{err: tt.err})
			rec := postSend(t, s, map[string]string{
				"csrf_token":  "csrf-1",
				"to":          "bob@example.com",
				"subject":     "Hi",
				"body":        "text",
				"body_format": "text",
			}, true)
			if !strings.Contains(rec.Body.String(), tt.want) {
				t.Errorf("body missing %q:\n%s", tt.want, rec.Body.String())
			}
		})
	}
}

// TestComposeSendRecipientLimitNamesTheCap proves the user-facing message names
// the configured recipient cap when the transport reports it.
func TestComposeSendRecipientLimitNamesTheCap(t *testing.T) {
	s := sendTestServer(t, &fakeSender{err: &smtp.TooManyRecipientsError{Count: 3, Limit: 2}})

	rec := postSend(t, s, map[string]string{
		"csrf_token":  "csrf-1",
		"to":          "bob@example.com",
		"subject":     "Hi",
		"body":        "text",
		"body_format": "text",
	}, true)

	got := rec.Body.String()
	if !strings.Contains(got, "Too many recipients (limit 2)") {
		t.Errorf("recipient cap message does not name the limit:\n%s", got)
	}
}

// TestComposeSendFilesSentCopy proves that after a 250 the handler hands the
// transmitted bytes to the sent-copy filer, so the message is APPENDed to the
// account's \Sent folder (and the draft cleared) on the success path only.
func TestComposeSendFilesSentCopy(t *testing.T) {
	sender := &fakeSender{}
	sent := &fakeSentFiler{}
	s := sendTestServer(t, sender, WithSentFiler(sent))

	rec := postSend(t, s, map[string]string{
		"csrf_token":  "csrf-1",
		"to":          "Bob <bob@example.com>",
		"bcc":         "Dan <dan@example.com>",
		"subject":     "Sent copy",
		"body":        "Filed body",
		"body_format": "text",
	}, true)

	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "Message sent") {
		t.Fatalf("status = %d body %q, want a sent confirmation", rec.Code, rec.Body.String())
	}
	if sent.calls != 1 {
		t.Fatalf("FileSent calls = %d, want 1", sent.calls)
	}
	if sent.user != "alice@example.org" || sent.pass != "s3cret" {
		t.Errorf("FileSent got (%q, %q), want the session identity", sent.user, sent.pass)
	}
	if !bytes.Equal(sent.raw, sender.msg.Data) {
		t.Errorf("FileSent raw differs from the transmitted message")
	}
	e := mustReadMessage(t, sent.raw)
	if got := e.Header.Get("Bcc"); got != "" {
		t.Errorf("filed copy carries a Bcc header %q, want none", got)
	}
	if !bytes.Contains(sent.raw, []byte("Filed body")) {
		t.Error("filed copy does not contain the body")
	}
}

// TestComposeSendFailureKeepsDraft proves a failed SMTP transaction never
// reaches the sent-copy filer: nothing is filed and the saved draft survives
// for a retry, with the typed content still rendered.
func TestComposeSendFailureKeepsDraft(t *testing.T) {
	sender := &fakeSender{err: errors.New("network unreachable")}
	sent := &fakeSentFiler{}
	s := sendTestServer(t, sender, WithSentFiler(sent))

	rec := postSend(t, s, map[string]string{
		"csrf_token":  "csrf-1",
		"to":          "bob@example.com",
		"subject":     "Kept subject",
		"body":        "Kept body",
		"body_format": "text",
	}, false)

	if sent.calls != 0 {
		t.Errorf("FileSent called %d times after a failed send, want 0 (draft kept)", sent.calls)
	}
	got := rec.Body.String()
	if !strings.Contains(got, "Sending failed. Your message was kept") {
		t.Errorf("failure does not explain the retry path:\n%s", got)
	}
	if !strings.Contains(got, "Kept subject") || !strings.Contains(got, "Kept body") {
		t.Errorf("failure lost the compose content:\n%s", got)
	}
}

// TestComposeSendSentCopyFailureIsRecoverable proves a failed \Sent filing is
// reported beside the sent confirmation, without resending: the message is gone
// from the form but its summary and the next actions stay.
func TestComposeSendSentCopyFailureIsRecoverable(t *testing.T) {
	sender := &fakeSender{}
	sent := &fakeSentFiler{err: errors.New("no \\Sent folder discovered")}
	s := sendTestServer(t, sender, WithSentFiler(sent))

	rec := postSend(t, s, map[string]string{
		"csrf_token":  "csrf-1",
		"to":          "bob@example.com",
		"subject":     "Kept subject",
		"body":        "Kept body",
		"body_format": "text",
	}, false)

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200 (body %q)", rec.Code, rec.Body.String())
	}
	if sender.calls != 1 {
		t.Errorf("Send calls = %d, want 1 (a filing failure must not resend)", sender.calls)
	}
	got := rec.Body.String()
	if !strings.Contains(got, "could not be filed in Sent") {
		t.Errorf("filing failure is not reported:\n%s", got)
	}
	if !strings.Contains(got, "Message sent") || !strings.Contains(got, "Kept subject") {
		t.Errorf("filing failure lost the sent confirmation or its summary:\n%s", got)
	}
}

// TestComposeSendLeavesNoEditableForm proves a successful send replaces the form
// with the completion view, so the Send button that would transmit the message
// again is gone, and offers the next actions.
func TestComposeSendLeavesNoEditableForm(t *testing.T) {
	for _, htmx := range []bool{true, false} {
		s := sendTestServer(t, &fakeSender{})
		rec := postSend(t, s, map[string]string{
			"csrf_token":  "csrf-1",
			"to":          "bob@example.com",
			"subject":     "Sent subject",
			"body":        "Sent body",
			"body_format": "text",
		}, htmx)

		got := rec.Body.String()
		if rec.Code != http.StatusOK {
			t.Fatalf("htmx=%v status = %d, want 200", htmx, rec.Code)
		}
		if !strings.Contains(got, "Message sent") || !strings.Contains(got, "Sent subject") {
			t.Errorf("htmx=%v completion view missing:\n%s", htmx, got)
		}
		for _, gone := range []string{`action="/compose/send"`, `formaction="/compose/send"`, `name="body"`} {
			if strings.Contains(got, gone) {
				t.Errorf("htmx=%v completion still offers %q, so the message can be resent:\n%s", htmx, gone, got)
			}
		}
		for _, want := range []string{`href="/compose"`, `href="/mail"`} {
			if !strings.Contains(got, want) {
				t.Errorf("htmx=%v completion offers no next action %q:\n%s", htmx, want, got)
			}
		}
		// "Compose another message" fetches the compose route's document and
		// swaps the pane it shares with every compose route (v2.0 ticket 07), so
		// the page's one pane is replaced and no second pane is nested.
		if !strings.Contains(got, `hx-select="#mail-pane" hx-target="#mail-pane" hx-swap="outerHTML"`) {
			t.Errorf("htmx=%v completion's compose action does not swap the mail pane:\n%s", htmx, got)
		}
	}
}

// TestComposeSendReplacesThePane proves an htmx send swaps the completion view
// over the compose page's pane, not just the status region inside it: a status
// swap would leave the editable form — and its Send button — on the page. The
// request asked for the status region, so the response retargets and reselects
// the pane, the one region every compose route shares (v2.0 ticket 07).
func TestComposeSendReplacesThePane(t *testing.T) {
	s := sendTestServer(t, &fakeSender{})
	rec := postSend(t, s, map[string]string{
		"csrf_token":  "csrf-1",
		"to":          "bob@example.com",
		"body":        "body",
		"body_format": "text",
	}, true)

	for header, want := range map[string]string{"HX-Retarget": "#mail-pane", "HX-Reswap": "outerHTML", "HX-Reselect": "#mail-pane"} {
		if got := rec.Header().Get(header); got != want {
			t.Errorf("%s = %q, want %q", header, got, want)
		}
	}

	// The retarget only works if the page really renders that region, and the
	// reselect only if the completion is inside it.
	page := httptest.NewRecorder()
	s.renderCompose(page, composeRequest(http.MethodGet, "/compose", nil), http.StatusOK, composePage{})
	if !strings.Contains(page.Body.String(), `id="mail-pane"`) {
		t.Errorf("the compose page carries no #mail-pane for the retarget:\n%s", page.Body.String())
	}
	if !strings.Contains(rec.Body.String(), `id="compose-sent"`) || !strings.Contains(rec.Body.String(), `id="mail-pane"`) {
		t.Errorf("the completion is not the compose page's pane:\n%s", rec.Body.String())
	}
}

// TestComposeSendFailureKeepsTheForm proves the retarget is success-only: a
// failed send still swaps the status region, so the typed content and the chosen
// attachments stay in the form.
func TestComposeSendFailureKeepsTheForm(t *testing.T) {
	s := sendTestServer(t, &fakeSender{err: errors.New("network unreachable")})
	rec := postSend(t, s, map[string]string{
		"csrf_token":  "csrf-1",
		"to":          "bob@example.com",
		"body":        "body",
		"body_format": "text",
	}, true)

	if got := rec.Header().Get("HX-Retarget"); got != "" {
		t.Errorf("failed send retargeted to %q, want the status region kept", got)
	}
}

// TestComposeSendResumedAttachmentNearCapFitsTransport proves a resumed draft's
// kept attachments are base64 in the form, so a draft whose raw attachments sit
// at the message cap still reaches validation and sends: the transport budget
// covers the expansion without raising the raw limit.
func TestComposeSendResumedAttachmentNearCapFitsTransport(t *testing.T) {
	const limit = 4 << 20 // 4 MiB: base64 expansion exceeds the old +1 MiB ceiling.
	sender := &fakeSender{}
	s := sendTestServer(t, sender, WithComposeLimits(limit, 2))

	kept := keptJSON(t, keptAttachment{
		Filename:    "large.bin",
		ContentType: "application/octet-stream",
		Data:        bytes.Repeat([]byte{'x'}, limit),
	})
	rec := postSend(t, s, map[string]string{
		"csrf_token":      "csrf-1",
		"to":              "bob@example.com",
		"subject":         "near cap",
		"body":            "resumed",
		"body_format":     "text",
		"kept_attachment": kept,
	}, true)

	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "Message sent") {
		t.Fatalf("resumed near-cap draft rejected: %d %q", rec.Code, rec.Body.String())
	}
	if sender.calls != 1 {
		t.Fatalf("Send calls = %d, want 1", sender.calls)
	}
	sent, err := compose.ParseDraft(sender.msg.Data)
	if err != nil {
		t.Fatalf("compose.ParseDraft: %v", err)
	}
	if len(sent.Attachments) != 1 || len(sent.Attachments[0].Data) != limit {
		t.Fatalf("sent attachment = %d bytes, want %d at the raw cap", len(sent.Attachments[0].Data), limit)
	}
}

// TestComposeSendUnavailable proves a server without the transport explains
// itself rather than panicking.
func TestComposeSendUnavailable(t *testing.T) {
	s := sendTestServer(t, nil)

	rec := postSend(t, s, map[string]string{
		"csrf_token":  "csrf-1",
		"to":          "bob@example.com",
		"subject":     "Hi",
		"body":        "text",
		"body_format": "text",
	}, true)

	if !strings.Contains(rec.Body.String(), "Sending is unavailable") {
		t.Errorf("body does not explain the missing transport:\n%s", rec.Body.String())
	}
}

// TestComposeSendValidatesBeforeSending proves invalid input never reaches the
// transport.
func TestComposeSendValidatesBeforeSending(t *testing.T) {
	sender := &fakeSender{}
	s := sendTestServer(t, sender)

	rec := postSend(t, s, map[string]string{
		"csrf_token":  "csrf-1",
		"body":        "text",
		"body_format": "text",
	}, true)

	if !strings.Contains(rec.Body.String(), "at least one recipient") {
		t.Errorf("body missing the validation error:\n%s", rec.Body.String())
	}
	if sender.calls != 0 {
		t.Errorf("Send called %d times on invalid input, want 0", sender.calls)
	}
}

// TestComposeSendRejectsBadCSRF proves the send route is CSRF-guarded.
func TestComposeSendRejectsBadCSRF(t *testing.T) {
	sender := &fakeSender{}
	s := sendTestServer(t, sender)

	rec := postSend(t, s, map[string]string{
		"csrf_token":  "wrong",
		"to":          "bob@example.com",
		"subject":     "Hi",
		"body":        "text",
		"body_format": "text",
	}, true)

	if rec.Code != http.StatusForbidden {
		t.Fatalf("status = %d, want 403", rec.Code)
	}
	if sender.calls != 0 {
		t.Errorf("Send called %d times with a bad CSRF token, want 0", sender.calls)
	}
}

// mustReadMessage parses raw or fails the test.
func mustReadMessage(t *testing.T, raw []byte) *message.Entity {
	t.Helper()
	e, err := message.Read(bytes.NewReader(raw))
	if err != nil {
		t.Fatalf("message.Read: %v", err)
	}
	return e
}

// blockingSender holds each Send call until released, so a test can keep one
// send in flight and check what a concurrent duplicate does.
type blockingSender struct {
	entered chan struct{}
	release chan struct{}
	calls   atomic.Int32
}

func (b *blockingSender) Send(_ context.Context, _, _ string, _ *smtp.Message) error {
	b.calls.Add(1)
	b.entered <- struct{}{}
	<-b.release
	return nil
}

// TestComposeSendSuppressesConcurrentDuplicate proves a second send that races
// the first for the same account is not transmitted: while the first holds the
// SMTP transaction the duplicate is rejected, and the slot is released once the
// first finishes so a later send still goes through.
func TestComposeSendSuppressesConcurrentDuplicate(t *testing.T) {
	sender := &blockingSender{entered: make(chan struct{}, 1), release: make(chan struct{})}
	s := sendTestServer(t, sender)
	fields := map[string]string{
		"csrf_token":  "csrf-1",
		"to":          "bob@example.com",
		"subject":     "Hi",
		"body":        "Hello there",
		"body_format": "text",
	}

	// Hold the first send inside Send. The request is built here (so test
	// failures stay on the test goroutine) and only served in the goroutine.
	firstReq := sendRequest(t, fields, true)
	first := make(chan *httptest.ResponseRecorder, 1)
	go func() {
		rec := httptest.NewRecorder()
		s.handleComposeSend(rec, firstReq)
		first <- rec
	}()
	<-sender.entered

	// A second concurrent send for the same account must not transmit.
	dup := postSend(t, s, fields, true)
	if got := dup.Body.String(); !strings.Contains(got, "already in progress") {
		t.Errorf("duplicate status = %q, want an in-progress notice", got)
	}
	if got := sender.calls.Load(); got != 1 {
		t.Fatalf("Send calls while first is in flight = %d, want 1", got)
	}

	// Release the first and let it finish; the slot must free up.
	close(sender.release)
	if rec := <-first; rec.Code != http.StatusOK {
		t.Fatalf("first send status = %d, want 200 (body %q)", rec.Code, rec.Body.String())
	}

	// A later send on the same server, now that the first has finished,
	// transmits normally — proving the gate released the slot.
	if rec := postSend(t, s, fields, true); rec.Code != http.StatusOK {
		t.Fatalf("sequential send status = %d, want 200", rec.Code)
	}
	if got := sender.calls.Load(); got != 2 {
		t.Errorf("Send calls after the first finished = %d, want 2", got)
	}
}

// TestEnvelopeRecipientsDeduplicatesAcrossEAIWireForms proves internationalized
// recipients dedupe across their U-label and A-label wire forms: one mailbox
// typed two ways is one RCPT TO, not two.
func TestEnvelopeRecipientsDeduplicatesAcrossEAIWireForms(t *testing.T) {
	groups := [][]*mail.Address{
		{&mail.Address{Address: "user@bücher.example"}},
		{&mail.Address{Address: "user@xn--bcher-kva.example"}},
	}
	got := envelopeRecipients(groups...)
	if len(got) != 1 {
		t.Errorf("envelopeRecipients = %v, want one recipient: the two wire forms are one mailbox", got)
	}
}
