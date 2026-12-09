package server

import (
	"context"
	"errors"
	"html"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"git.assilvestrar.club/lourenco/squaresphere/internal/mailparse"
	"git.assilvestrar.club/lourenco/squaresphere/internal/sanitize"
)

// fakePartSource is the PartSource seam stand-in: it records the query the
// handler opened through and returns canned bytes or an error.
type fakePartSource struct {
	data  *PartData
	err   error
	calls int
	last  PartQuery
}

func (f *fakePartSource) OpenPart(_ context.Context, q PartQuery) (*PartData, error) {
	f.calls++
	f.last = q
	return f.data, f.err
}

// remoteServer builds the real templates over a fake message store and source,
// wiring a part source and remote policy.
func remoteServer(t *testing.T, src MessageSource, parts PartSource, opts ...Option) *Server {
	t.Helper()
	s := messageViewServer(t, &fakeMessageStore{}, src)
	s.parts = parts
	for _, opt := range opts {
		opt(s)
	}
	return s
}

// authedRequest builds a request carrying the authenticated user, as requireAuth
// leaves it. A non-empty body is form-encoded.
func authedRequest(t *testing.T, method, target, body string, user *AuthUser) *http.Request {
	t.Helper()
	ctx := context.WithValue(t.Context(), authUserKey{}, user)
	var r *http.Request
	if body == "" {
		r = httptest.NewRequest(method, target, nil)
	} else {
		r = httptest.NewRequest(method, target, strings.NewReader(body))
		r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	}
	return r.WithContext(ctx)
}

// remoteUser is an authenticated user with the given remote-image preference
// who reads HTML: the frame and the remote-content rules are HTML-path
// behaviour, so these tests ask for HTML rather than inheriting the default
// plain preference (ticket 19 made plain the text-extracting path).
func remoteUser(policy sanitize.RemotePolicy) *AuthUser {
	return &AuthUser{
		ID:             7,
		Username:       "test1@example.test",
		Password:       "s3cret",
		CSRFToken:      "csrf-token",
		RemotePolicy:   policy,
		BodyPreference: bodyHTML,
	}
}

// htmlReader is the same account reading HTML: no remote-content preference, the
// body preference at "html". Tests that render the sandboxed frame or exercise a
// message.render hook use it, because those are HTML-path behaviour.
func htmlReader() *AuthUser {
	return &AuthUser{ID: 7, Username: "test1@example.test", Password: "s3cret", BodyPreference: bodyHTML}
}

// htmlOnlySource is a message carrying only an HTML body, so the view renders
// it per the reader's body preference: the sanitized frame for HTML, the
// extracted text for plain (ADR-0008, ticket 19).
func htmlOnlySource(body string) *fakeMessageSource {
	return &fakeMessageSource{opened: &OpenedMessage{UID: 1, Message: &mailparse.Message{HTML: body}}}
}

// renderMessage drives handleMailMessage with the given user and returns the
// fragment body.
func renderMessage(t *testing.T, s *Server, target string, user *AuthUser) string {
	t.Helper()
	rec := httptest.NewRecorder()
	s.handleMailMessage(rec, authedRequest(t, http.MethodGet, target, "", user))
	if rec.Code != http.StatusOK {
		t.Fatalf("handleMailMessage(%s) status = %d, want 200", target, rec.Code)
	}
	return rec.Body.String()
}

// frameDoc returns the unescaped srcdoc document of the message iframe — the
// sandboxed frame where the sanitized body lives — or "" when the fragment has
// no message iframe. The outer template escapes the srcdoc attribute value, so
// one unescape recovers the document the browser renders.
func frameDoc(out string) string {
	const marker = `srcdoc="`
	i := strings.Index(out, marker)
	if i < 0 {
		return ""
	}
	rest := out[i+len(marker):]
	j := strings.IndexByte(rest, '"')
	if j < 0 {
		return ""
	}
	return html.UnescapeString(rest[:j])
}

// remoteSrcAttr reports whether the message frame carries a remote img src load
// path, not merely the value inside the inert data-blocked-src attribute.
func remoteSrcAttr(out, url string) bool {
	return strings.Contains(frameDoc(out), ` src="`+url+`"`)
}

// TestMessageViewServesSecondRenderFromCache proves applyBody routes through the
// render cache: a pre-seeded entry keyed to the message, remote-image policy and
// frame origin is served instead of the message's real body, while a different
// policy or origin misses and re-renders.
func TestMessageViewServesSecondRenderFromCache(t *testing.T) {
	const real = `<p>the real body</p>`
	const sentinel = `<p>cached sentinel</p>`
	const folder = "INBOX"
	const uid = uint32(1)
	const origin = "http://example.com"

	user := remoteUser("")
	cache := sanitize.NewRenderCache(4, 0)
	// Seed the entry a first render of this message would have stored.
	cache.Put(renderCacheKey(user.ID, folder, uid, 0, sanitize.RemoteAsk, origin), sanitize.RenderEntry{Body: sentinel})

	s := remoteServer(t, htmlOnlySource(real), nil, WithRenderCache(cache))

	// Same identity, policy and origin: the cached body is served verbatim.
	hit := s.messageViewPolicy(t.Context(), user, folder, 1, uid, "", darkMailDefault, sanitize.RemoteAsk, origin)
	if !strings.Contains(hit.SRCDoc, "cached sentinel") {
		t.Errorf("identical render did not come from the cache:\n%s", hit.SRCDoc)
	}
	if strings.Contains(hit.SRCDoc, "the real body") {
		t.Errorf("identical render re-sanitized instead of using the cache:\n%s", hit.SRCDoc)
	}

	// A different remote-image policy is a different key, so it re-renders.
	allow := s.messageViewPolicy(t.Context(), user, folder, 1, uid, "", darkMailDefault, sanitize.RemoteAllow, origin)
	if !strings.Contains(allow.SRCDoc, "the real body") {
		t.Errorf("different policy did not miss the cache:\n%s", allow.SRCDoc)
	}

	// A different frame origin is a different key too: the CSP is baked into
	// the rendered document, so it must not be shared across origins.
	other := s.messageViewPolicy(t.Context(), user, folder, 1, uid, "", darkMailDefault, sanitize.RemoteAsk, "https://other.test")
	if !strings.Contains(other.SRCDoc, "the real body") {
		t.Errorf("different origin did not miss the cache:\n%s", other.SRCDoc)
	}
}

// TestMessageViewUIDValidityChangeMissesCache proves UIDVALIDITY is part of the
// in-memory render key: a body cached under the folder's old UIDVALIDITY is not
// served after the folder is recreated with a new one, even for the same UID.
func TestMessageViewUIDValidityChangeMissesCache(t *testing.T) {
	const real = `<p>recreated folder body</p>`
	const sentinel = `<p>stale sentinel</p>`
	const folder = "INBOX"
	const uid = uint32(1)
	const origin = "http://example.com"

	user := remoteUser("")
	cache := sanitize.NewRenderCache(4, 0)
	// A render cached under the folder's old UIDVALIDITY.
	cache.Put(renderCacheKey(user.ID, folder, uid, 1000, sanitize.RemoteAsk, origin), sanitize.RenderEntry{Body: sentinel})

	src := htmlOnlySource(real)
	src.opened.UIDValidity = 2000 // the folder was recreated
	s := remoteServer(t, src, nil, WithRenderCache(cache))

	view := s.messageViewPolicy(t.Context(), user, folder, 1, uid, "", darkMailDefault, sanitize.RemoteAsk, origin)
	if strings.Contains(view.SRCDoc, "stale sentinel") {
		t.Errorf("a render from the old UIDVALIDITY was served for the new folder:\n%s", view.SRCDoc)
	}
	if !strings.Contains(view.SRCDoc, "recreated folder body") {
		t.Errorf("the new UIDVALIDITY did not re-render the body:\n%s", view.SRCDoc)
	}
}

// TestMessageViewBlocksRemoteImagesUnderAsk proves the default policy rewrites a
// remote image to the placeholder, remembers the original URL, and offers the
// click-to-load banner.
func TestMessageViewBlocksRemoteImagesUnderAsk(t *testing.T) {
	src := htmlOnlySource(`<p>hi</p><img src="https://tracker.example/p.gif" alt="pixel">`)
	s := remoteServer(t, src, nil)

	body := renderMessage(t, s, "/mail/message?folder=INBOX&page=1&uid=1", remoteUser(""))

	if remoteSrcAttr(body, "https://tracker.example/p.gif") {
		t.Errorf("remote image kept its load path:\n%s", body)
	}
	frame := frameDoc(body)
	for _, want := range []string{
		`src="/static/blocked.svg"`,
		`data-blocked-src="https://tracker.example/p.gif"`,
	} {
		if !strings.Contains(frame, want) {
			t.Errorf("blocked frame missing %q:\n%s", want, body)
		}
	}
	for _, want := range []string{
		`class="message-notice remote-content"`,
		`hx-post="/mail/message/images?back=%2Fmail%3Ffolder%3DINBOX%26page%3D1&amp;folder=INBOX&amp;page=1&amp;uid=1"`,
		`name="csrf_token" value="csrf-token"`,
		"Load images",
	} {
		if !strings.Contains(body, want) {
			t.Errorf("blocked view missing %q:\n%s", want, body)
		}
	}
}

// TestMessageViewAllowsRemoteImagesUnderAllow pins the allow policy: the image
// loads and no banner is shown.
func TestMessageViewAllowsRemoteImagesUnderAllow(t *testing.T) {
	src := htmlOnlySource(`<img src="https://cdn.example/logo.png" alt="logo">`)
	s := remoteServer(t, src, nil, WithRemotePolicy(sanitize.RemoteAllow))

	body := renderMessage(t, s, "/mail/message?folder=INBOX&uid=1", remoteUser(""))

	if !remoteSrcAttr(body, "https://cdn.example/logo.png") {
		t.Errorf("allow policy dropped the remote image:\n%s", body)
	}
	if strings.Contains(body, "remote-content") {
		t.Errorf("allow policy offered the blocked-image banner:\n%s", body)
	}
}

// TestMessageViewNeverPolicyBlocksWithoutButton pins the never policy: images
// are blocked and no click-to-load is offered.
func TestMessageViewNeverPolicyBlocksWithoutButton(t *testing.T) {
	src := htmlOnlySource(`<img src="https://tracker.example/p.gif">`)
	s := remoteServer(t, src, nil, WithRemotePolicy(sanitize.RemoteNever))

	body := renderMessage(t, s, "/mail/message?folder=INBOX&uid=1", remoteUser(""))

	if remoteSrcAttr(body, "https://tracker.example/p.gif") {
		t.Errorf("never policy kept the remote load path:\n%s", body)
	}
	if !strings.Contains(body, `class="message-notice remote-content-never"`) {
		t.Errorf("never policy did not explain the block:\n%s", body)
	}
	if strings.Contains(body, "Load images") {
		t.Errorf("never policy offered a click-to-load button:\n%s", body)
	}
}

// TestMessageViewPerUserPolicyOverridesServerDefault proves the per-user
// preference wins over the server default.
func TestMessageViewPerUserPolicyOverridesServerDefault(t *testing.T) {
	src := htmlOnlySource(`<img src="https://cdn.example/logo.png">`)
	s := remoteServer(t, src, nil, WithRemotePolicy(sanitize.RemoteAsk))

	body := renderMessage(t, s, "/mail/message?folder=INBOX&uid=1", remoteUser(sanitize.RemoteAllow))

	if !remoteSrcAttr(body, "https://cdn.example/logo.png") {
		t.Errorf("per-user allow did not override the server default:\n%s", body)
	}
}

// TestMessageViewResolvesCIDToInternalPartURL proves an inline cid image
// resolves to the same-origin part handler and is never reported blocked.
func TestMessageViewResolvesCIDToInternalPartURL(t *testing.T) {
	src := htmlOnlySource(`<img src="cid:logo@example" alt="inline">`)
	src.opened.Message.InlineCID = map[string]string{"logo@example": "2"}
	s := remoteServer(t, src, nil)

	body := renderMessage(t, s, "/mail/message?folder=INBOX&uid=1", remoteUser(""))

	want := `src="/mail/message/part?folder=INBOX&amp;section=2&amp;uid=1"`
	if !strings.Contains(frameDoc(body), want) {
		t.Errorf("cid did not resolve to the internal part URL %q:\n%s", want, body)
	}
	if strings.Contains(body, "Load images") {
		t.Errorf("an inline-only message offered the remote banner:\n%s", body)
	}
}

// TestMessageLoadImagesRerendersAllowed proves the click-to-load POST re-renders
// the message with images allowed.
func TestMessageLoadImagesRerendersAllowed(t *testing.T) {
	src := htmlOnlySource(`<img src="https://cdn.example/logo.png" alt="logo">`)
	s := remoteServer(t, src, nil)

	rec := httptest.NewRecorder()
	s.handleMailLoadImages(rec, authedRequest(t, http.MethodPost,
		"/mail/message/images?folder=INBOX&page=1&uid=1", "csrf_token=csrf-token", remoteUser("")))

	if rec.Code != http.StatusOK {
		t.Fatalf("handleMailLoadImages status = %d, want 200", rec.Code)
	}
	body := rec.Body.String()
	if !remoteSrcAttr(body, "https://cdn.example/logo.png") {
		t.Errorf("click-to-load did not allow remote images:\n%s", body)
	}
	if strings.Contains(body, "Load images") {
		t.Errorf("click-to-load left the banner in place:\n%s", body)
	}
}

// TestMessageLoadImagesRejectsBadCSRF proves the click-to-load POST is guarded.
func TestMessageLoadImagesRejectsBadCSRF(t *testing.T) {
	s := remoteServer(t, htmlOnlySource(`<img src="https://cdn.example/logo.png">`), nil)

	rec := httptest.NewRecorder()
	s.handleMailLoadImages(rec, authedRequest(t, http.MethodPost,
		"/mail/message/images?folder=INBOX&uid=1", "csrf_token=wrong", remoteUser("")))

	if rec.Code != http.StatusForbidden {
		t.Fatalf("bad CSRF status = %d, want 403", rec.Code)
	}
}

// TestMessageLoadImagesRefusedUnderNever proves a hand-crafted POST cannot
// override a never policy.
func TestMessageLoadImagesRefusedUnderNever(t *testing.T) {
	s := remoteServer(t, htmlOnlySource(`<img src="https://cdn.example/logo.png">`), nil,
		WithRemotePolicy(sanitize.RemoteNever))

	rec := httptest.NewRecorder()
	s.handleMailLoadImages(rec, authedRequest(t, http.MethodPost,
		"/mail/message/images?folder=INBOX&uid=1", "csrf_token=csrf-token", remoteUser("")))

	if rec.Code != http.StatusForbidden {
		t.Fatalf("never-policy load-images status = %d, want 403", rec.Code)
	}
}

// TestPartHandlerServesInlineBytes proves the part handler streams the part the
// fake source returns, carrying its content type.
func TestPartHandlerServesInlineBytes(t *testing.T) {
	parts := &fakePartSource{data: &PartData{ContentType: "image/png", Bytes: []byte("PNGDATA")}}
	s := remoteServer(t, &fakeMessageSource{}, parts)

	rec := httptest.NewRecorder()
	s.handleMailPart(rec, authedRequest(t, http.MethodGet,
		"/mail/message/part?folder=INBOX&uid=7&section=2", "", remoteUser("")))

	if rec.Code != http.StatusOK {
		t.Fatalf("handleMailPart status = %d, want 200", rec.Code)
	}
	if got := rec.Body.String(); got != "PNGDATA" {
		t.Errorf("part body = %q, want PNGDATA", got)
	}
	if got := rec.Header().Get("Content-Type"); got != "image/png" {
		t.Errorf("part Content-Type = %q, want image/png", got)
	}
	if parts.last.Mailbox != "INBOX" || parts.last.UID != 7 || parts.last.Section != "2" {
		t.Errorf("part query = %+v, want INBOX/7/2", parts.last)
	}
}

// TestPartHandlerRefusesActiveContent proves the inline/cid endpoint only
// renders image/* inline: a part declaring text/html or application/javascript
// is demoted to an octet-stream attachment instead of executing on our origin.
func TestPartHandlerRefusesActiveContent(t *testing.T) {
	tests := []struct {
		name        string
		contentType string
	}{
		{name: "html", contentType: "text/html"},
		{name: "javascript", contentType: "application/javascript"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			parts := &fakePartSource{data: &PartData{ContentType: tt.contentType, Bytes: []byte("<b>active</b>")}}
			s := remoteServer(t, &fakeMessageSource{}, parts)

			rec := httptest.NewRecorder()
			s.handleMailPart(rec, authedRequest(t, http.MethodGet,
				"/mail/message/part?folder=INBOX&uid=7&section=2", "", remoteUser("")))

			if rec.Code != http.StatusOK {
				t.Fatalf("handleMailPart status = %d, want 200", rec.Code)
			}
			if got := rec.Header().Get("Content-Type"); got != "application/octet-stream" {
				t.Errorf("Content-Type = %q, want application/octet-stream", got)
			}
			if got := rec.Header().Get("Content-Disposition"); !strings.HasPrefix(got, "attachment;") {
				t.Errorf("Content-Disposition = %q, want an attachment", got)
			}
		})
	}
}

// TestPartHandlerUnwiredFailsClosed proves the handler returns 501 — never a
// panic — when no PartSource is wired (ticket 23 provides the adapter).
func TestPartHandlerUnwiredFailsClosed(t *testing.T) {
	s := remoteServer(t, &fakeMessageSource{}, nil)

	rec := httptest.NewRecorder()
	s.handleMailPart(rec, authedRequest(t, http.MethodGet,
		"/mail/message/part?folder=INBOX&uid=7&section=2", "", remoteUser("")))

	if rec.Code != http.StatusNotImplemented {
		t.Fatalf("unwired part status = %d, want 501", rec.Code)
	}
}

// TestPartHandlerRejectsBadSection proves a non-part section is rejected before
// it reaches the fetch seam.
func TestPartHandlerRejectsBadSection(t *testing.T) {
	parts := &fakePartSource{data: &PartData{Bytes: []byte("x")}}
	s := remoteServer(t, &fakeMessageSource{}, parts)

	rec := httptest.NewRecorder()
	s.handleMailPart(rec, authedRequest(t, http.MethodGet,
		"/mail/message/part?folder=INBOX&uid=7&section=../../../etc/passwd", "", remoteUser("")))

	if rec.Code != http.StatusBadRequest {
		t.Fatalf("bad section status = %d, want 400", rec.Code)
	}
	if parts.calls != 0 {
		t.Errorf("bad section reached the source %d times, want 0", parts.calls)
	}
}

// TestPartHandlerMissingPartReturns404 proves a fetch failure is a 404, not a
// 500 or a panic.
func TestPartHandlerMissingPartReturns404(t *testing.T) {
	parts := &fakePartSource{err: errors.New("imap: no such part")}
	s := remoteServer(t, &fakeMessageSource{}, parts)

	rec := httptest.NewRecorder()
	s.handleMailPart(rec, authedRequest(t, http.MethodGet,
		"/mail/message/part?folder=INBOX&uid=7&section=2", "", remoteUser("")))

	if rec.Code != http.StatusNotFound {
		t.Fatalf("missing part status = %d, want 404", rec.Code)
	}
}
