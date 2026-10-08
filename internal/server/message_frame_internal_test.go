package server

import (
	"html"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// frameOpenTag is the exact opening tag the message-body template must emit.
// Pinning it makes a silent change to the sandbox or the srcdoc source fail
// here rather than only in a browser.
const frameOpenTag = `<iframe class="message-body message-html" title="Message body" sandbox="" srcdoc="`

// TestMessageViewRendersSandboxedFrame proves the HTML body renders inside the
// sandboxed iframe and nowhere else: exactly sandbox="", no script-capable or
// origin- or form-enabling token, and a srcdoc that carries the strict
// message-scope CSP rather than the app policy.
func TestMessageViewRendersSandboxedFrame(t *testing.T) {
	src := htmlOnlySource(`<p>Hello</p><script>alert(1)</script>`)
	s := remoteServer(t, src, nil)

	body := renderMessage(t, s, "/mail/message?folder=INBOX&uid=1", remoteUser(""))

	if !strings.Contains(body, frameOpenTag) {
		t.Fatalf("message frame opening tag changed or is missing:\n%s", body)
	}
	for _, forbidden := range []string{"allow-scripts", "allow-same-origin", "allow-forms"} {
		if strings.Contains(body, forbidden) {
			t.Errorf("message iframe carries %q:\n%s", forbidden, body)
		}
	}

	frame := frameDoc(body)
	if !strings.Contains(frame, "<!doctype html>") {
		t.Errorf("srcdoc is not a document:\n%s", frame)
	}
	// frameDoc returns the srcdoc source; one more unescape yields the attribute
	// values the browser decodes (the CSP quotes are entity-escaped on the way in).
	frameDecoded := html.UnescapeString(frame)
	wantCSP := `content="default-src 'none'; img-src http://example.com data:; style-src 'unsafe-inline'"`
	if !strings.Contains(frameDecoded, wantCSP) {
		t.Errorf("message frame missing strict CSP %q:\n%s", wantCSP, frame)
	}
	if strings.Contains(frameDecoded, "default-src 'self'") {
		t.Errorf("message frame carries the app-scope default-src 'self':\n%s", frame)
	}
	if strings.Contains(frame, "script") || strings.Contains(frame, "alert(1)") {
		t.Errorf("message frame leaked script content:\n%s", frame)
	}
	if strings.Contains(body, `<div class="message-body message-html">`) {
		t.Errorf("HTML body rendered outside the sandboxed iframe:\n%s", body)
	}
}

// TestMessageFrameCSPDistinctFromAppCSP pins the two scopes: the message frame
// is default-src 'none', the app response header stays default-src 'self', and
// they are not the same string (ADR-0005).
func TestMessageFrameCSPDistinctFromAppCSP(t *testing.T) {
	src := htmlOnlySource(`<p>hi</p>`)
	s := remoteServer(t, src, nil)
	body := renderMessage(t, s, "/mail/message?folder=INBOX&uid=1", remoteUser(""))

	frame := html.UnescapeString(frameDoc(body))
	if !strings.Contains(frame, "default-src 'none'") {
		t.Fatalf("message frame is not under default-src 'none':\n%s", frame)
	}

	rec := httptest.NewRecorder()
	SecurityHeaders(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {})).ServeHTTP(
		rec, httptest.NewRequest(http.MethodGet, "/", nil))
	appCSP := rec.Header().Get("Content-Security-Policy")
	if !strings.HasPrefix(appCSP, "default-src 'self'") {
		t.Fatalf("app CSP changed: %q", appCSP)
	}
	if strings.Contains(frame, appCSP) {
		t.Errorf("message frame carries the app CSP %q; scopes are not distinct", appCSP)
	}
}

// TestMessageFrameMarksExternalLinks proves an external http(s) link gets the
// data-external marker the parent confirms on, while mailto/internal links do
// not.
func TestMessageFrameMarksExternalLinks(t *testing.T) {
	src := htmlOnlySource(`<p><a href="https://external.example/page">go</a>` +
		`<a href="mailto:help@example.test">mail</a></p>`)
	s := remoteServer(t, src, nil)

	body := renderMessage(t, s, "/mail/message?folder=INBOX&uid=1", remoteUser(""))
	frame := frameDoc(body)

	if !strings.Contains(frame, `href="https://external.example/page"`) {
		t.Errorf("external link href dropped:\n%s", frame)
	}
	if !strings.Contains(frame, `data-external="true"`) {
		t.Errorf("external link has no data-external marker:\n%s", frame)
	}
	if got := strings.Count(frame, `data-external="true"`); got != 1 {
		t.Errorf("data-external marker count = %d, want 1 (mailto must not be marked):\n%s", got, frame)
	}
}

// TestMessageFrameRemovesJavascriptLinks proves a javascript: link never
// survives into the frame; the sanitizer strips it before it is wrapped.
func TestMessageFrameRemovesJavascriptLinks(t *testing.T) {
	src := htmlOnlySource(`<p><a href="javascript:alert(1)">x</a></p>`)
	s := remoteServer(t, src, nil)

	body := renderMessage(t, s, "/mail/message?folder=INBOX&uid=1", remoteUser(""))
	frame := frameDoc(body)

	if strings.Contains(frame, "javascript:") {
		t.Errorf("javascript: link survived sanitization:\n%s", frame)
	}
	if strings.Contains(frame, "data-external") {
		t.Errorf("javascript: link was marked external:\n%s", frame)
	}
	if strings.Contains(body, "javascript:") {
		t.Errorf("javascript: appears anywhere in the rendered message:\n%s", body)
	}
}
