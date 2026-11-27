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
const frameOpenTag = `<iframe class="message-body message-html" title="Message body" sandbox="allow-popups allow-popups-to-escape-sandbox" srcdoc="`

// frameSandbox is the frame's whole sandbox token list (ticket 23). A message
// link could not open at all under sandbox="", so the frame gains exactly the
// two popup tokens and nothing else: allow-popups lets the rewritten
// same-origin /leave link open a page, and allow-popups-to-escape-sandbox keeps
// that page a normal document of this app instead of an opaque-origin one. A
// script-capable, origin-bearing, form-capable or self-navigating token would
// each hand the message itself a capability it must never have.
const frameSandbox = "allow-popups allow-popups-to-escape-sandbox"

// TestMessageViewRendersSandboxedFrame proves the HTML body renders inside the
// sandboxed iframe and nowhere else: exactly the popup allowance, no
// script-capable or origin- or form-enabling token, and a srcdoc that carries
// the strict message-scope CSP rather than the app policy.
func TestMessageViewRendersSandboxedFrame(t *testing.T) {
	src := htmlOnlySource(`<p>Hello</p><script>alert(1)</script>`)
	s := remoteServer(t, src, nil)

	body := renderMessage(t, s, "/mail/message?folder=INBOX&uid=1", remoteUser(""))

	if !strings.Contains(body, frameOpenTag) {
		t.Fatalf("message frame opening tag changed or is missing:\n%s", body)
	}
	if !strings.Contains(body, `<iframe class="message-body message-html" title="Message body" sandbox="`+frameSandbox+`"`) {
		t.Errorf("message iframe sandbox is not exactly %q:\n%s", frameSandbox, body)
	}
	for _, forbidden := range []string{"allow-scripts", "allow-same-origin", "allow-forms", "allow-top-navigation", "allow-modals"} {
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
	wantCSP := `content="default-src 'none'; img-src http://example.com; style-src 'unsafe-inline'"`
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

// TestMessageFrameRewritesExternalLinks proves an external http(s) link arrives
// in the frame pointing at the app's own leave warning — the only way out of the
// sandbox — carrying the destination as a query value and the message view as
// the way back, while mailto is left alone.
func TestMessageFrameRewritesExternalLinks(t *testing.T) {
	src := htmlOnlySource(`<p><a href="https://external.example/page">go</a>` +
		`<a href="mailto:help@example.test">mail</a></p>`)
	s := remoteServer(t, src, nil)

	body := renderMessage(t, s, "/mail/message?folder=INBOX&uid=1", remoteUser(""))
	frame := frameDoc(body)

	if strings.Contains(frame, `href="https://external.example/page"`) {
		t.Errorf("frame carries a bare external href, so the click skips the warning:\n%s", frame)
	}
	if want := "url=https%3A%2F%2Fexternal.example%2Fpage"; !strings.Contains(frame, want) {
		t.Errorf("external link is not rewritten to the leave warning carrying %q:\n%s", want, frame)
	}
	if !strings.Contains(frame, "back=") {
		t.Errorf("leave link carries no back parameter for the message view:\n%s", frame)
	}
	if !strings.Contains(frame, `target="_blank"`) {
		t.Errorf("rewritten link lost target=\"_blank\":\n%s", frame)
	}
	if rel := relOfFirstLeaveLink(frame); !strings.Contains(rel, "noopener") || !strings.Contains(rel, "noreferrer") {
		t.Errorf("rewritten link rel = %q, want noopener and noreferrer:\n%s", rel, frame)
	}
	if got := strings.Count(frame, `href="/leave?`); got != 1 {
		t.Errorf("leave link count = %d, want 1 (mailto must not be rewritten):\n%s", got, frame)
	}
	if !strings.Contains(frame, `href="mailto:help@example.test"`) {
		t.Errorf("mailto href dropped:\n%s", frame)
	}
	if strings.Contains(frame, "data-external") {
		t.Errorf("the retired data-external marker is still emitted:\n%s", frame)
	}
}

// relOfFirstLeaveLink returns the rel attribute of the first redirector anchor in
// the frame source, or "" when there is none.
func relOfFirstLeaveLink(frame string) string {
	at := strings.Index(frame, `href="/leave?`)
	if at < 0 {
		return ""
	}
	end := strings.Index(frame[at:], ">")
	if end < 0 {
		return ""
	}
	anchor := frame[at : at+end]
	relAt := strings.Index(anchor, `rel="`)
	if relAt < 0 {
		return ""
	}
	anchor = anchor[relAt+len(`rel="`):]
	if quote := strings.IndexByte(anchor, '"'); quote >= 0 {
		return anchor[:quote]
	}
	return ""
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
	if strings.Contains(frame, `href="/leave?`) {
		t.Errorf("javascript: link was rewritten to the leave warning:\n%s", frame)
	}
	if strings.Contains(body, "javascript:") {
		t.Errorf("javascript: appears anywhere in the rendered message:\n%s", body)
	}
}
