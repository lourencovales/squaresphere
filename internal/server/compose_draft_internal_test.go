package server

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"net/mail"
	"net/url"
	"strings"
	"testing"

	"git.assilvestrar.club/lourenco/squaresphere/internal/compose"
)

// storedDraft builds the raw message a save would have left in \Drafts, so a
// resume test starts from the representation the send path produced.
func storedDraft(t *testing.T, msg *compose.Message) []byte {
	t.Helper()
	if len(msg.Headers) == 0 {
		msg.Headers = []compose.HeaderField{{Key: "X-Webmail-Draft", Value: "alice@example.org"}}
	}
	var buf bytes.Buffer
	if err := compose.Write(&buf, msg); err != nil {
		t.Fatalf("compose.Write: %v", err)
	}
	return buf.Bytes()
}

// resumeDraft is the draft a recovery test resumes: recipients, an HTML body, a
// chosen identity, threading headers, and an attachment.
func resumeDraft(t *testing.T) []byte {
	t.Helper()
	return storedDraft(t, &compose.Message{
		From:    mustAddresses(t, "Alice <alice@example.org>"),
		To:      mustAddresses(t, "Bob <bob@example.com>"),
		Cc:      mustAddresses(t, "Carol <carol@example.com>"),
		Bcc:     mustAddresses(t, "dan@example.com"),
		Subject: "Draft subject",
		HTML:    "<p>Draft body</p>",
		Headers: []compose.HeaderField{
			{Key: "In-Reply-To", Value: "<orig@example.com>"},
			{Key: "References", Value: "<orig@example.com>"},
		},
		Attachments: []compose.Attachment{{
			Filename:    "notes.txt",
			ContentType: "text/plain",
			Data:        []byte("draft attachment"),
		}},
	})
}

// discardRequest builds the confirm form's urlencoded POST, the shape the
// no-file discard form submits.
func discardRequest(t *testing.T, csrf string) *http.Request {
	t.Helper()
	form := url.Values{"csrf_token": {csrf}}.Encode()
	req := composeRequest(http.MethodPost, "/compose/draft/discard", strings.NewReader(form))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("HX-Request", "true")
	return req
}

// mustAddresses parses one address list for a draft fixture.
func mustAddresses(t *testing.T, list string) []*mail.Address {
	t.Helper()
	addrs, err := mail.ParseAddressList(list)
	if err != nil {
		t.Fatalf("ParseAddressList(%q): %v", list, err)
	}
	return addrs
}

// TestComposeOffersSavedDraft proves a saved draft is discoverable on the
// compose page: the notice names it and offers both the resume and the
// discard-confirmation actions.
func TestComposeOffersSavedDraft(t *testing.T) {
	store := &fakeDraftSaver{saved: resumeDraft(t)}
	s := composeTestServer(t, store)

	rec := httptest.NewRecorder()
	s.handleCompose(rec, composeRequest(http.MethodGet, "/compose", nil))

	body := rec.Body.String()
	for _, want := range []string{
		`id="compose-draft"`,
		"You have a saved draft",
		"Draft subject",
		`href="/compose/draft/resume"`,
		`href="/compose/draft/discard/confirm"`,
	} {
		if !strings.Contains(body, want) {
			t.Errorf("compose page missing %q:\n%s", want, body)
		}
	}
	if store.loads == 0 {
		t.Error("compose page did not check for a saved draft")
	}
}

// TestComposeWithoutDraftIsUnchanged pins the no-draft case: a fresh compose
// offers no recovery notice at all.
func TestComposeWithoutDraftIsUnchanged(t *testing.T) {
	s := composeTestServer(t, &fakeDraftSaver{})

	rec := httptest.NewRecorder()
	s.handleCompose(rec, composeRequest(http.MethodGet, "/compose", nil))

	body := rec.Body.String()
	if strings.Contains(body, "You have a saved draft") || strings.Contains(body, "Resume draft") {
		t.Errorf("empty compose offers a draft that does not exist:\n%s", body)
	}
	if !strings.Contains(body, `id="compose"`) || !strings.Contains(body, `name="to"`) {
		t.Errorf("compose form missing:\n%s", body)
	}
}

// TestComposeDraftNoticeNoJS proves the standalone notice route (the discard
// confirmation's cancel target) renders the whole compose page for a no-JS
// request, not the fragment alone.
func TestComposeDraftNoticeNoJS(t *testing.T) {
	store := &fakeDraftSaver{saved: resumeDraft(t)}
	s := composeTestServer(t, store)

	rec := httptest.NewRecorder()
	s.handleComposeDraftNotice(rec, composeRequest(http.MethodGet, "/compose/draft", nil))

	body := rec.Body.String()
	if !strings.Contains(body, `id="compose"`) || !strings.Contains(body, `name="to"`) {
		t.Errorf("no-JS draft notice did not render the whole compose page:\n%s", body)
	}
	if !strings.Contains(body, "You have a saved draft") {
		t.Errorf("no-JS draft notice missing the notice:\n%s", body)
	}
}

// TestComposeResumeRestoresDraft proves a saved draft comes back into the form
// with its recipients, subject, body and format, identity, threading headers and
// attachments.
func TestComposeResumeRestoresDraft(t *testing.T) {
	store := &fakeDraftSaver{saved: resumeDraft(t)}
	s := composeTestServer(t, store)

	rec := httptest.NewRecorder()
	s.handleComposeDraftResume(rec, composeRequest(http.MethodGet, "/compose/draft/resume", nil))

	body := rec.Body.String()
	for _, want := range []string{
		"Restored your saved draft",
		"bob@example.com",
		"carol@example.com",
		"dan@example.com",
		"Draft subject",
		"&lt;p&gt;Draft body&lt;/p&gt;",
		`name="body_format" value="html" checked`,
		`name="in_reply_to" value="&lt;orig@example.com&gt;"`,
		`name="references" value="&lt;orig@example.com&gt;"`,
		`name="kept_attachment"`,
		"notes.txt",
	} {
		if !strings.Contains(body, want) {
			t.Errorf("resumed compose missing %q:\n%s", want, body)
		}
	}
}

// TestComposeResumeFailureKeepsDraft proves a resume that cannot read the draft
// reports it and leaves the form usable, with the draft still saved.
func TestComposeResumeFailureKeepsDraft(t *testing.T) {
	store := &fakeDraftSaver{loadErr: errors.New("imap: server unavailable")}
	s := composeTestServer(t, store)

	rec := httptest.NewRecorder()
	s.handleComposeDraftResume(rec, composeRequest(http.MethodGet, "/compose/draft/resume", nil))

	body := rec.Body.String()
	if !strings.Contains(body, "Could not restore your saved draft") {
		t.Errorf("resume failure is not reported:\n%s", body)
	}
	if !strings.Contains(body, `id="compose"`) || !strings.Contains(body, `name="to"`) {
		t.Errorf("resume failure left no usable form:\n%s", body)
	}
	if store.discards != 0 {
		t.Errorf("resume failure discarded the draft (%d discards)", store.discards)
	}
}

// TestComposeResumeWithoutDraft proves a resume with nothing saved says so
// instead of rendering an error page.
func TestComposeResumeWithoutDraft(t *testing.T) {
	s := composeTestServer(t, &fakeDraftSaver{})

	rec := httptest.NewRecorder()
	s.handleComposeDraftResume(rec, composeRequest(http.MethodGet, "/compose/draft/resume", nil))

	if !strings.Contains(rec.Body.String(), "There is no saved draft to restore") {
		t.Errorf("empty resume does not explain itself:\n%s", rec.Body.String())
	}
}

// TestComposeResumeFailureKeepsTheForm proves a failed htmx resume retargets and
// reselects the draft region instead of the pane the resume link asked for, so
// the form the user is typing in survives: the response is the compose page, but
// only its #compose-draft is inserted, never #mail-pane.
func TestComposeResumeFailureKeepsTheForm(t *testing.T) {
	store := &fakeDraftSaver{loadErr: errors.New("imap: server unavailable")}
	s := composeTestServer(t, store)

	req := composeRequest(http.MethodGet, "/compose/draft/resume", nil)
	req.Header.Set("HX-Request", "true")
	rec := httptest.NewRecorder()
	s.handleComposeDraftResume(rec, req)

	if got := rec.Header().Get("HX-Retarget"); got != "#compose-draft" {
		t.Errorf("HX-Retarget = %q, want #compose-draft", got)
	}
	for header, want := range map[string]string{"HX-Reswap": "outerHTML", "HX-Reselect": "#compose-draft"} {
		if got := rec.Header().Get(header); got != want {
			t.Errorf("%s = %q, want %q", header, got, want)
		}
	}
	body := rec.Body.String()
	if !strings.Contains(body, "Could not restore your saved draft") {
		t.Errorf("resume failure is not reported:\n%s", body)
	}
	// The document is the one compose page, and the region the client inserts is
	// the draft region inside it.
	if !strings.Contains(body, `id="compose-draft"`) || !strings.Contains(body, `id="mail-pane"`) {
		t.Errorf("resume failure did not render the compose page's draft region:\n%s", body)
	}
	if store.discards != 0 {
		t.Errorf("resume failure discarded the draft (%d discards)", store.discards)
	}
}

// TestComposeResumeWithoutDraftKeepsTheForm proves the same pane preservation
// for an htmx resume with nothing saved.
func TestComposeResumeWithoutDraftKeepsTheForm(t *testing.T) {
	s := composeTestServer(t, &fakeDraftSaver{})

	req := composeRequest(http.MethodGet, "/compose/draft/resume", nil)
	req.Header.Set("HX-Request", "true")
	rec := httptest.NewRecorder()
	s.handleComposeDraftResume(rec, req)

	if got := rec.Header().Get("HX-Retarget"); got != "#compose-draft" {
		t.Errorf("HX-Retarget = %q, want #compose-draft", got)
	}
	if got := rec.Header().Get("HX-Reselect"); got != "#compose-draft" {
		t.Errorf("HX-Reselect = %q, want #compose-draft", got)
	}
	body := rec.Body.String()
	if !strings.Contains(body, "There is no saved draft to restore") {
		t.Errorf("empty resume does not explain itself:\n%s", body)
	}
}

// TestComposeDraftDiscardIsConfirmed proves discarding asks first: the
// confirmation names the draft, carries the CSRF token, and deletes nothing.
func TestComposeDraftDiscardIsConfirmed(t *testing.T) {
	store := &fakeDraftSaver{saved: resumeDraft(t)}
	s := composeTestServer(t, store)

	rec := httptest.NewRecorder()
	s.handleComposeDraftDiscardConfirm(rec, composeRequest(http.MethodGet, "/compose/draft/discard/confirm", nil))

	body := rec.Body.String()
	lower := strings.ToLower(body)
	for _, want := range []string{
		"discard the saved draft",
		"draft subject",
		`method="post" action="/compose/draft/discard"`,
		`name="csrf_token" value="csrf-1"`,
		"cannot be recovered",
		"cancel",
	} {
		if !strings.Contains(lower, want) {
			t.Errorf("discard confirmation missing %q:\n%s", want, body)
		}
	}
	if store.discards != 0 {
		t.Errorf("rendering the confirmation discarded the draft (%d discards)", store.discards)
	}
}

// TestComposeDraftDiscardDeletes proves the confirmed discard deletes the saved
// draft and reports it in the draft region.
func TestComposeDraftDiscardDeletes(t *testing.T) {
	store := &fakeDraftSaver{saved: resumeDraft(t)}
	s := composeTestServer(t, store)

	rec := httptest.NewRecorder()
	s.handleComposeDraftDiscard(rec, discardRequest(t, "csrf-1"))

	if store.discards != 1 {
		t.Fatalf("DiscardDraft calls = %d, want 1", store.discards)
	}
	if store.user != "alice@example.org" || store.pass != "s3cret" {
		t.Errorf("DiscardDraft got (%q, %q), want the session identity", store.user, store.pass)
	}
	got := rec.Body.String()
	if !strings.Contains(got, "Draft discarded.") {
		t.Errorf("discard does not confirm:\n%s", got)
	}
	if strings.Contains(got, `href="/compose/draft/resume"`) {
		t.Errorf("discard left the draft offered for resume:\n%s", got)
	}
}

// TestComposeDraftDiscardDeletesNoJS proves a no-JS discard POST renders the
// whole compose page — the discard result is not a fragment a browser could not
// use on its own.
func TestComposeDraftDiscardDeletesNoJS(t *testing.T) {
	store := &fakeDraftSaver{saved: resumeDraft(t)}
	s := composeTestServer(t, store)

	form := url.Values{"csrf_token": {"csrf-1"}}.Encode()
	req := composeRequest(http.MethodPost, "/compose/draft/discard", strings.NewReader(form))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")

	rec := httptest.NewRecorder()
	s.handleComposeDraftDiscard(rec, req)

	if store.discards != 1 {
		t.Fatalf("DiscardDraft calls = %d, want 1", store.discards)
	}
	got := rec.Body.String()
	if !strings.Contains(got, "Draft discarded.") {
		t.Errorf("discard does not confirm:\n%s", got)
	}
	if !strings.Contains(got, `id="compose"`) || !strings.Contains(got, `name="to"`) {
		t.Errorf("no-JS discard did not render the whole compose page:\n%s", got)
	}
}

// TestComposeDraftDiscardFailureKeepsDraft proves a failed discard reports an
// actionable error and leaves the draft resumable.
func TestComposeDraftDiscardFailureKeepsDraft(t *testing.T) {
	store := &fakeDraftSaver{saved: resumeDraft(t), discardErr: errors.New("imap: server unavailable")}
	s := composeTestServer(t, store)

	rec := httptest.NewRecorder()
	s.handleComposeDraftDiscard(rec, discardRequest(t, "csrf-1"))

	got := rec.Body.String()
	if !strings.Contains(got, "Could not discard the draft. Please try again.") {
		t.Errorf("discard failure is not reported:\n%s", got)
	}
	if !strings.Contains(got, `href="/compose/draft/resume"`) {
		t.Errorf("failed discard dropped the draft's resume action:\n%s", got)
	}
}

// TestComposeDraftDiscardRejectsBadCSRF proves the discard needs the session's
// CSRF token and deletes nothing without it.
func TestComposeDraftDiscardRejectsBadCSRF(t *testing.T) {
	store := &fakeDraftSaver{saved: resumeDraft(t)}
	s := composeTestServer(t, store)

	rec := httptest.NewRecorder()
	s.handleComposeDraftDiscard(rec, discardRequest(t, "wrong"))

	if store.discards != 0 {
		t.Errorf("DiscardDraft called %d times without a valid CSRF token, want 0", store.discards)
	}
	if !strings.Contains(rec.Body.String(), sessionExpiredError) {
		t.Errorf("bad CSRF is not reported:\n%s", rec.Body.String())
	}
}

// TestComposeDraftRoundTripCarriesAttachments proves the whole lifecycle: a
// saved draft with an attachment resumes, and a save of the resumed form writes
// the attachment back into the draft.
func TestComposeDraftRoundTripCarriesAttachments(t *testing.T) {
	store := &fakeDraftSaver{saved: resumeDraft(t)}
	s := composeTestServer(t, store)

	resumeRec := httptest.NewRecorder()
	s.handleComposeDraftResume(resumeRec, composeRequest(http.MethodGet, "/compose/draft/resume", nil))
	kept := keptFieldValue(t, resumeRec.Body.String())
	if kept == "" {
		t.Fatalf("resumed form carries no kept attachment:\n%s", resumeRec.Body.String())
	}

	body, contentType := composeMultipart(t, map[string]string{
		"csrf_token":      "csrf-1",
		"to":              "bob@example.com",
		"subject":         "Draft subject",
		"body":            "<p>Draft body</p>",
		"body_format":     "html",
		"kept_attachment": kept,
	}, nil)
	req := composeRequest(http.MethodPost, "/compose/draft", body)
	req.Header.Set("Content-Type", contentType)
	req.Header.Set("HX-Request", "true")

	saveRec := httptest.NewRecorder()
	s.handleComposeDraft(saveRec, req)
	if saveRec.Code != http.StatusOK || !strings.Contains(saveRec.Body.String(), "Draft saved") {
		t.Fatalf("re-save failed: %d %q", saveRec.Code, saveRec.Body.String())
	}

	resaved, err := compose.ParseDraft(store.raw)
	if err != nil {
		t.Fatalf("compose.ParseDraft: %v", err)
	}
	if len(resaved.Attachments) != 1 || resaved.Attachments[0].Filename != "notes.txt" {
		t.Fatalf("re-saved draft attachments = %+v, want notes.txt", resaved.Attachments)
	}
	if got := string(resaved.Attachments[0].Data); got != "draft attachment" {
		t.Errorf("re-saved attachment data = %q, want the resumed bytes", got)
	}
}

// TestComposeDraftResumedAttachmentNearCapFitsTransport proves a resumed
// draft's kept attachments travel base64-encoded, so a draft whose raw
// attachments sit at the message cap still fits the request body: the transport
// budget covers the expansion without raising the raw limit.
func TestComposeDraftResumedAttachmentNearCapFitsTransport(t *testing.T) {
	const limit = 4 << 20 // 4 MiB: base64 expansion exceeds the old +1 MiB ceiling.
	store := &fakeDraftSaver{}
	s := composeTestServerLimits(t, store, limit, 2)

	kept := keptJSON(t, keptAttachment{
		Filename:    "large.bin",
		ContentType: "application/octet-stream",
		Data:        bytes.Repeat([]byte{'x'}, limit),
	})
	body, contentType := composeMultipart(t, map[string]string{
		"csrf_token":      "csrf-1",
		"to":              "bob@example.com",
		"subject":         "near cap",
		"body":            "resumed",
		"body_format":     "text",
		"kept_attachment": kept,
	}, nil)
	req := composeRequest(http.MethodPost, "/compose/draft", body)
	req.Header.Set("Content-Type", contentType)
	req.Header.Set("HX-Request", "true")

	rec := httptest.NewRecorder()
	s.handleComposeDraft(rec, req)

	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "Draft saved") {
		t.Fatalf("resumed near-cap draft rejected: %d %q", rec.Code, rec.Body.String())
	}
	resaved, err := compose.ParseDraft(store.raw)
	if err != nil {
		t.Fatalf("compose.ParseDraft: %v", err)
	}
	if len(resaved.Attachments) != 1 || len(resaved.Attachments[0].Data) != limit {
		t.Fatalf("re-saved attachment = %d bytes, want %d at the raw cap", len(resaved.Attachments[0].Data), limit)
	}
}

// TestComposeDraftCarriedAttachmentCountsTowardCap proves a resumed draft's
// attachments are capped with newly uploaded ones, not on their own.
func TestComposeDraftCarriedAttachmentCountsTowardCap(t *testing.T) {
	store := &fakeDraftSaver{}
	s := composeTestServer(t, store)

	kept := keptJSON(t, keptAttachment{Filename: "one.txt", ContentType: "text/plain", Data: []byte("1")})
	body, contentType := composeMultipart(t,
		map[string]string{
			"csrf_token":      "csrf-1",
			"to":              "bob@example.com",
			"body":            "text",
			"body_format":     "text",
			"kept_attachment": kept,
		},
		map[string][]byte{"a.txt": []byte("a"), "b.txt": []byte("b")})
	req := composeRequest(http.MethodPost, "/compose/draft", body)
	req.Header.Set("Content-Type", contentType)
	req.Header.Set("HX-Request", "true")

	rec := httptest.NewRecorder()
	s.handleComposeDraft(rec, req)

	if store.calls != 0 {
		t.Errorf("SaveDraft called %d times for 3 attachments under a cap of 2, want 0", store.calls)
	}
	if !strings.Contains(rec.Body.String(), "Too many attachments (limit 2)") {
		t.Errorf("carried attachment count is not capped:\n%s", rec.Body.String())
	}
}

// keptFieldValue returns the JSON value of the first kept-attachment hidden
// field a resumed form renders.
func keptFieldValue(t *testing.T, body string) string {
	t.Helper()
	const marker = `name="kept_attachment" value="`
	start := strings.Index(body, marker)
	if start < 0 {
		return ""
	}
	rest := body[start+len(marker):]
	end := strings.Index(rest, `"`)
	if end < 0 {
		return ""
	}
	return strings.NewReplacer("&#34;", `"`, "&amp;", "&", "&lt;", "<", "&gt;", ">").Replace(rest[:end])
}

// TestComposeDraftSanitizesQuotedBody proves the draft path saves the same
// sanitized quote the prefill put in the form: a draft is a message in waiting,
// so it must not carry the original's laundering primitives either.
func TestComposeDraftSanitizesQuotedBody(t *testing.T) {
	var prefilled composePage
	applyComposePrefill(&prefilled, "alice@example.org", quotedPayloadOriginal().Message, composeReply)

	saver := &fakeDraftSaver{}
	s := composeTestServer(t, saver)

	body, contentType := composeMultipart(t, map[string]string{
		"csrf_token":  "csrf-1",
		"to":          "Bob <bob@example.test>",
		"subject":     "Re: Original subject",
		"body":        prefilled.Body,
		"body_format": "html",
		"in_reply_to": "<orig-1@example.test>",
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

	saved, err := io.ReadAll(mustReadMessage(t, saver.raw).Body)
	if err != nil {
		t.Fatalf("read saved draft body: %v", err)
	}
	assertNoQuotedPayload(t, string(saved))
	for _, want := range []string{"<blockquote>", "</blockquote>", "<p>Account notice</p>"} {
		if !strings.Contains(string(saved), want) {
			t.Errorf("saved quote lost %q:\n%s", want, saved)
		}
	}
}

// keptJSON renders a kept attachment as the hidden field's value.
func keptJSON(t *testing.T, att keptAttachment) string {
	t.Helper()
	data, err := json.Marshal(att)
	if err != nil {
		t.Fatalf("json.Marshal: %v", err)
	}
	return string(data)
}
