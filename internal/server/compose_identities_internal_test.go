package server

import (
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"git.assilvestrar.club/lourenco/squaresphere"
	"git.assilvestrar.club/lourenco/squaresphere/internal/mailparse"
	"git.assilvestrar.club/lourenco/squaresphere/internal/store"
	"git.assilvestrar.club/lourenco/squaresphere/internal/web"
)

// aliasIdentityStore is a fake identity store with one alias for the account
// alice@example.org, the account every compose test runs as.
func aliasIdentityStore() *fakeIdentityStore {
	return &fakeIdentityStore{nextID: 1, rows: []store.Identity{{
		ID:          1,
		UserID:      4,
		DisplayName: "Alice Alias",
		Address:     "alias@example.org",
		ReplyTo:     "replies@example.org",
	}}}
}

// identityComposeServer builds the real templates over the draft and identity
// seams, with an optional message source for prefill.
func identityComposeServer(t *testing.T, ids IdentityStore, src MessageSource) (*Server, *fakeDraftSaver) {
	t.Helper()
	saver := &fakeDraftSaver{}
	ren, err := web.New(squaresphere.Templates())
	if err != nil {
		t.Fatalf("web.New: %v", err)
	}
	opts := []Option{WithDraftStore(saver), WithComposeLimits(1<<20, 2), WithIdentities(ids)}
	if src != nil {
		opts = append(opts, WithMessageSource(src))
	}
	return New(slog.New(slog.NewTextHandler(io.Discard, nil)), ren, nil, opts...), saver
}

// TestComposeGetRendersFromPicker proves an account with aliases gets a From
// select: the account address first and selected, the alias as an option.
func TestComposeGetRendersFromPicker(t *testing.T) {
	s, _ := identityComposeServer(t, aliasIdentityStore(), nil)

	rec := httptest.NewRecorder()
	s.handleCompose(rec, composeRequest(http.MethodGet, "/compose", nil))

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", rec.Code)
	}
	body := rec.Body.String()
	for _, want := range []string{
		`id="compose-from"`,
		`<option value="alice@example.org" selected>`,
		`<option value="alias@example.org">Alice Alias &lt;alias@example.org&gt;</option>`,
	} {
		if !strings.Contains(body, want) {
			t.Errorf("compose form missing %q:\n%s", want, body)
		}
	}
}

// TestComposeGetOmitsPickerWithoutAliases proves a user with no stored
// identities gets no From select, so a plain account sees the form as before.
func TestComposeGetOmitsPickerWithoutAliases(t *testing.T) {
	s, _ := identityComposeServer(t, &fakeIdentityStore{}, nil)

	rec := httptest.NewRecorder()
	s.handleCompose(rec, composeRequest(http.MethodGet, "/compose", nil))

	if body := rec.Body.String(); strings.Contains(body, `id="compose-from"`) {
		t.Errorf("From picker rendered without aliases:\n%s", body)
	}
}

// TestComposeDraftUsesChosenIdentity proves the chosen alias drives the draft's
// From (with its display name) and Reply-To.
func TestComposeDraftUsesChosenIdentity(t *testing.T) {
	s, saver := identityComposeServer(t, aliasIdentityStore(), nil)

	body, contentType := composeMultipart(t, map[string]string{
		"csrf_token":  "csrf-1",
		"from":        "alias@example.org",
		"to":          "bob@example.com",
		"subject":     "Hi",
		"body":        "text",
		"body_format": "text",
	}, nil)
	req := composeRequest(http.MethodPost, "/compose/draft", body)
	req.Header.Set("Content-Type", contentType)
	req.Header.Set("HX-Request", "true")

	rec := httptest.NewRecorder()
	s.handleComposeDraft(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200 (body %q)", rec.Code, rec.Body.String())
	}
	if saver.calls != 1 {
		t.Fatalf("SaveDraft calls = %d, want 1", saver.calls)
	}
	e := mustReadMessage(t, saver.raw)
	if got := e.Header.Get("From"); !strings.Contains(got, "alias@example.org") || !strings.Contains(got, "Alice Alias") {
		t.Errorf("draft From = %q, want the alias and its display name", got)
	}
	if got := e.Header.Get("Reply-To"); !strings.Contains(got, "replies@example.org") {
		t.Errorf("draft Reply-To = %q, want replies@example.org", got)
	}
	// The draft marker stays the account, so the draft is still findable and
	// replaceable regardless of the identity it is sent as.
	if got := e.Header.Get("X-Webmail-Draft"); got != "alice@example.org" {
		t.Errorf("draft marker = %q, want the account", got)
	}
}

// TestComposeDraftUnknownFromFallsBackToAccount proves a submission that names
// no known identity is sent as the account, not as an arbitrary address.
func TestComposeDraftUnknownFromFallsBackToAccount(t *testing.T) {
	s, saver := identityComposeServer(t, aliasIdentityStore(), nil)

	body, contentType := composeMultipart(t, map[string]string{
		"csrf_token":  "csrf-1",
		"from":        "attacker@example.net",
		"to":          "bob@example.com",
		"subject":     "Hi",
		"body":        "text",
		"body_format": "text",
	}, nil)
	req := composeRequest(http.MethodPost, "/compose/draft", body)
	req.Header.Set("Content-Type", contentType)
	req.Header.Set("HX-Request", "true")

	rec := httptest.NewRecorder()
	s.handleComposeDraft(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", rec.Code)
	}
	e := mustReadMessage(t, saver.raw)
	if got := e.Header.Get("From"); !strings.Contains(got, "alice@example.org") {
		t.Errorf("draft From = %q, want the account fallback", got)
	}
	if got := e.Header.Get("From"); strings.Contains(got, "attacker") {
		t.Errorf("draft From honored an unknown identity: %q", got)
	}
}

// TestComposeSendUsesChosenIdentity proves the sent message's envelope and From
// header use the chosen alias while SMTP still authenticates as the session
// account, and the Sent copy is the same bytes.
func TestComposeSendUsesChosenIdentity(t *testing.T) {
	sender := &fakeSender{}
	filer := &fakeSentFiler{}
	s := sendTestServer(t, sender, WithIdentities(aliasIdentityStore()), WithSentFiler(filer))

	rec := postSend(t, s, map[string]string{
		"csrf_token":  "csrf-1",
		"from":        "alias@example.org",
		"to":          "bob@example.com",
		"subject":     "Hi",
		"body":        "text",
		"body_format": "text",
	}, true)

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200 (body %q)", rec.Code, rec.Body.String())
	}
	if !strings.Contains(rec.Body.String(), "Message sent") {
		t.Errorf("status fragment does not confirm the send:\n%s", rec.Body.String())
	}
	if sender.msg.From != "alias@example.org" {
		t.Errorf("envelope MAIL FROM = %q, want the alias", sender.msg.From)
	}
	if sender.user != "alice@example.org" || sender.pass != "s3cret" {
		t.Errorf("SMTP auth = (%q, %q), want the session account", sender.user, sender.pass)
	}
	e := mustReadMessage(t, sender.msg.Data)
	if got := e.Header.Get("From"); !strings.Contains(got, "alias@example.org") {
		t.Errorf("sent From = %q, want the alias", got)
	}
	if got := e.Header.Get("Reply-To"); !strings.Contains(got, "replies@example.org") {
		t.Errorf("sent Reply-To = %q, want replies@example.org", got)
	}
	if !strings.Contains(string(sender.msg.Data), "alias@example.org") {
		t.Error("Sent copy is not the message that was sent")
	}
	if filer.calls != 1 || filer.user != "alice@example.org" {
		t.Errorf("FileSent = (%d, %q), want one call as the session account", filer.calls, filer.user)
	}
}

// TestComposeReplySelectsIdentityOnReceivedAddress proves a reply received on an
// alias is prefilled as that alias: the From picker marks it and the saved draft
// carries its From.
func TestComposeReplySelectsIdentityOnReceivedAddress(t *testing.T) {
	orig := replyOriginal()
	orig.Message.Header.To = []mailparse.Address{{Mailbox: "alias", Host: "example.org"}}
	s, saver := identityComposeServer(t, aliasIdentityStore(), &fakeMessageSource{opened: orig})

	rec := httptest.NewRecorder()
	s.handleComposeReply(rec, composeRequest(http.MethodGet, "/compose/reply?folder=INBOX&uid=42", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("handleComposeReply status = %d, want 200", rec.Code)
	}
	if body := rec.Body.String(); !strings.Contains(body, `value="alias@example.org" selected`) {
		t.Errorf("reply prefill did not select the received alias:\n%s", body)
	}

	body, contentType := composeMultipart(t, map[string]string{
		"csrf_token":  "csrf-1",
		"from":        "alias@example.org",
		"to":          `"Bob" <bob@example.test>`,
		"subject":     "Re: Original subject",
		"body":        "> line one",
		"body_format": "text",
		"in_reply_to": "<orig-1@example.test>",
		"references":  "<orig-1@example.test>",
	}, nil)
	req := composeRequest(http.MethodPost, "/compose/draft", body)
	req.Header.Set("Content-Type", contentType)
	req.Header.Set("HX-Request", "true")

	rec = httptest.NewRecorder()
	s.handleComposeDraft(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("handleComposeDraft status = %d, want 200 (body %q)", rec.Code, rec.Body.String())
	}
	if saver.calls != 1 {
		t.Fatalf("SaveDraft calls = %d, want 1", saver.calls)
	}
	if got := mustReadMessage(t, saver.raw).Header.Get("From"); !strings.Contains(got, "alias@example.org") {
		t.Errorf("reply draft From = %q, want the received alias", got)
	}
}

// TestComposeReplyWithoutAliasUsesAccount proves a reply received on the account
// itself still sends as the account.
func TestComposeReplyWithoutAliasUsesAccount(t *testing.T) {
	s, _ := identityComposeServer(t, aliasIdentityStore(), &fakeMessageSource{opened: replyOriginal()})

	rec := httptest.NewRecorder()
	s.handleComposeReply(rec, composeRequest(http.MethodGet, "/compose/reply?folder=INBOX&uid=42", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("handleComposeReply status = %d, want 200", rec.Code)
	}
	if body := rec.Body.String(); !strings.Contains(body, `value="alice@example.org" selected`) {
		t.Errorf("reply prefill did not select the account:\n%s", body)
	}
}
