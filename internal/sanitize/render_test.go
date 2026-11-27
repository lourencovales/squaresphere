package sanitize

import (
	"net/url"
	"slices"
	"strings"
	"testing"

	xhtml "golang.org/x/net/html"
	"golang.org/x/net/html/atom"
)

// TestMessageScopeCSPNamesRequestOrigin pins the opaque-origin refinement: the
// message frame CSP must name the request's own scheme+host, not the 'self'
// token (which an opaque origin never matches). It also pins that the policy
// names no source the sanitizer never emits: the CSP is never looser than the
// policy, so a later policy loosening cannot be pre-approved by the header.
func TestMessageScopeCSPNamesRequestOrigin(t *testing.T) {
	got := MessageScopeCSP("https://mail.example.test", false)
	want := "default-src 'none'; img-src https://mail.example.test; style-src 'unsafe-inline'"
	if got != want {
		t.Errorf("MessageScopeCSP = %q, want %q", got, want)
	}
	if strings.Contains(got, "data:") {
		t.Errorf("CSP names data:, which the sanitizer policy never emits: %q", got)
	}
}

// TestMessageScopeCSPWidensOnlyWhenRemoteIsAllowed pins the click-to-load fix.
// The body keeps a remote src when the user allows remote content, so a policy
// that never widens makes that feature a no-op; and it must widen only then, not
// to a wildcard, and never to file:/blob:.
func TestMessageScopeCSPWidensOnlyWhenRemoteIsAllowed(t *testing.T) {
	allowed := MessageScopeCSP("https://mail.example.test", true)
	want := "default-src 'none'; img-src https://mail.example.test http: https:; style-src 'unsafe-inline'"
	if allowed != want {
		t.Errorf("allowRemote CSP = %q, want %q", allowed, want)
	}
	for _, forbidden := range []string{"*", "file:", "blob:", "data:", "'self'"} {
		if strings.Contains(allowed, forbidden) {
			t.Errorf("allowRemote CSP contains %q: %q", forbidden, allowed)
		}
	}
	// And the blocked case must stay blocked, or every message would fetch remote
	// content regardless of the user's choice.
	if blocked := MessageScopeCSP("https://mail.example.test", false); strings.Contains(blocked, "http:") {
		t.Errorf("the default CSP allows remote images: %q", blocked)
	}
}

// TestMessageScopeCSPEmptyFailsClosed pins the fallback: with no usable origin
// the source list is the single token 'none' — a valid, empty source list —
// rather than an empty img-src or a data: allowance the policy never emits.
func TestMessageScopeCSPEmptyFailsClosed(t *testing.T) {
	got := MessageScopeCSP("", false)
	want := "default-src 'none'; img-src 'none'; style-src 'unsafe-inline'"
	if got != want {
		t.Errorf("MessageScopeCSP(\"\") = %q, want %q", got, want)
	}
	for _, forbidden := range []string{"https:", "http:", "*", "data:", "'self'"} {
		if strings.Contains(got, forbidden) {
			t.Errorf("empty-origin CSP widens to %q: %q", forbidden, got)
		}
	}
}

// metaContent returns the content of the first meta[http-equiv] element with the
// given http-equiv, or "".
func metaContent(doc, httpEquiv string) string {
	root, err := xhtml.Parse(strings.NewReader(doc))
	if err != nil {
		return ""
	}
	var out string
	walk(root, func(n *xhtml.Node) {
		if out != "" || n.Type != xhtml.ElementNode || n.DataAtom != atom.Meta {
			return
		}
		eq, _ := attr(n, "http-equiv")
		if eq != httpEquiv {
			return
		}
		out, _ = attr(n, "content")
	})
	return out
}

// TestMessageDocumentCarriesMessageCSP proves the wrapper document is a single
// well-formed document whose head carries the message-scope CSP, without a
// nested second <html>.
func TestMessageDocumentCarriesMessageCSP(t *testing.T) {
	body := `<html><head></head><body><p>hello</p></body></html>`
	csp := MessageScopeCSP("https://mail.example.test", false)

	doc := MessageDocument(body, csp, FrameOptions{})

	if !strings.HasPrefix(doc, "<!doctype html><html>") {
		t.Errorf("document is not a single html document:\n%s", doc)
	}
	if got := strings.Count(doc, "<html>"); got != 1 {
		t.Errorf("nested <html> count = %d, want 1:\n%s", got, doc)
	}
	if got := metaContent(doc, "Content-Security-Policy"); got != csp {
		t.Errorf("meta CSP = %q, want %q", got, csp)
	}
	if !strings.Contains(doc, "<p>hello</p>") {
		t.Errorf("document dropped the body:\n%s", doc)
	}
}

// anchors returns the <a> nodes of doc in document order, each with its anchor
// text, so a test can assert on the attributes the browser will actually see
// without re-parsing escaped markup by hand.
func anchors(t *testing.T, doc string) []*xhtml.Node {
	t.Helper()
	root, err := xhtml.Parse(strings.NewReader(doc))
	if err != nil {
		t.Fatalf("parse rendered document: %v\n%s", err, doc)
	}
	var out []*xhtml.Node
	walk(root, func(n *xhtml.Node) {
		if n.Type == xhtml.ElementNode && n.DataAtom == atom.A {
			out = append(out, n)
		}
	})
	return out
}

// leaveTargetOf returns the destination a rewritten anchor sends the reader to,
// and reports whether the anchor is a redirector link at all.
func leaveTargetOf(t *testing.T, a *xhtml.Node) (target, back string, ok bool) {
	t.Helper()
	href, has := attr(a, "href")
	if !has {
		return "", "", false
	}
	u, err := url.Parse(href)
	if err != nil {
		t.Fatalf("rewritten href %q does not parse: %v", href, err)
	}
	if u.Path != LeavePath {
		return "", "", false
	}
	q := u.Query()
	return q.Get("url"), q.Get("back"), true
}

// TestMessageDocumentRewritesRemoteLinksToTheLeaveWarning pins the redirector
// seam (ticket 23). Every sanitized http(s) anchor points at the app's own
// /leave route carrying the destination and the message view as escaped query
// values, keeps the policy's target="_blank" and its noopener/noreferrer rel,
// and leaves no bare external href for the frame to navigate to. mailto: and
// relative links are not rewritten: mailto: opens a mail client rather than a
// page, and the policy already strips a relative href.
func TestMessageDocumentRewritesRemoteLinksToTheLeaveWarning(t *testing.T) {
	// The input goes through the real policy first: target="_blank" and the
	// noopener/noreferrer rel are bluemonday's, and the rewrite must keep them.
	body := sanitize(t, `<a href="https://evil.example/x?y=1&amp;z=2">go</a>`+
		`<a href="http://tracker.example/y">t</a>`+
		`<a href="mailto:a@example.test">mail</a>`)
	const back = "/mail/message?folder=INBOX&uid=7"

	doc := MessageDocument(body, MessageScopeCSP("", false), FrameOptions{Back: back})

	found := anchors(t, doc)
	if len(found) != 3 {
		t.Fatalf("rendered document has %d anchors, want 3:\n%s", len(found), doc)
	}

	wantTargets := []string{"https://evil.example/x?y=1&z=2", "http://tracker.example/y"}
	for i, want := range wantTargets {
		target, gotBack, ok := leaveTargetOf(t, found[i])
		if !ok {
			t.Errorf("anchor %d (%q) is not rewritten to the leave redirector:\n%s", i, want, doc)
			continue
		}
		if target != want {
			t.Errorf("anchor %d redirects to %q, want %q", i, target, want)
		}
		if gotBack != back {
			t.Errorf("anchor %d carries back = %q, want %q", i, gotBack, back)
		}
		if got, _ := attr(found[i], "target"); got != "_blank" {
			t.Errorf("rewritten anchor %d lost target=\"_blank\": %q", i, got)
		}
		rel, _ := attr(found[i], "rel")
		for _, want := range []string{"noopener", "noreferrer"} {
			if !slices.Contains(strings.Fields(rel), want) {
				t.Errorf("rewritten anchor %d rel = %q, want it to carry %q", i, rel, want)
			}
		}
	}

	// mailto: keeps its own href and is not a redirector link.
	if href, _ := attr(found[2], "href"); href != "mailto:a@example.test" {
		t.Errorf("mailto href = %q, want it untouched", href)
	}
	if _, _, ok := leaveTargetOf(t, found[2]); ok {
		t.Errorf("mailto anchor was rewritten to the leave redirector:\n%s", doc)
	}
	// A relative href never reaches the rewrite: the policy refuses relative
	// URLs outright, so the sanitized body carries no relative anchor at all and
	// the frame cannot reach a same-origin path of its own either.
	if rel := MessageDocument(sanitize(t, `<a href="/relative">rel</a>`), MessageScopeCSP("", false), FrameOptions{}); strings.Contains(rel, `href="/relative"`) || strings.Contains(rel, LeavePath) {
		t.Errorf("a relative href survived the sanitizer or was given a redirector link:\n%s", rel)
	}

	// No bare external href survives anywhere in the frame document.
	for _, bare := range []string{`href="https://evil.example`, `href="http://tracker.example`} {
		if strings.Contains(doc, bare) {
			t.Errorf("frame document still carries a bare external href %q:\n%s", bare, doc)
		}
	}
	if strings.Contains(doc, "data-external") {
		t.Errorf("the retired data-external marker is still emitted:\n%s", doc)
	}
}

// TestMessageDocumentLeaveLinkOmitsAnEmptyBack pins the direct-open case: with
// no message view to return to, the redirector link carries the destination
// alone rather than an empty back parameter the warning page would have to
// ignore.
func TestMessageDocumentLeaveLinkOmitsAnEmptyBack(t *testing.T) {
	doc := MessageDocument(sanitize(t, `<a href="https://evil.example/x">go</a>`),
		MessageScopeCSP("", false), FrameOptions{})

	found := anchors(t, doc)
	if len(found) != 1 {
		t.Fatalf("rendered document has %d anchors, want 1:\n%s", len(found), doc)
	}
	target, back, ok := leaveTargetOf(t, found[0])
	if !ok {
		t.Fatalf("external anchor was not rewritten:\n%s", doc)
	}
	if target != "https://evil.example/x" {
		t.Errorf("redirector target = %q, want the original href", target)
	}
	if back != "" {
		t.Errorf("redirector carries back = %q, want none", back)
	}
	if href, _ := attr(found[0], "href"); strings.Contains(href, "back=") {
		t.Errorf("redirector href %q carries an empty back parameter", href)
	}
}

// TestMessageDocumentMarksADarkFrame pins the frame half of the dark-mail
// transform (ticket 18): the dark marker goes on the document's root element
// only when the reader's decision asked for it, and a light-mode document is
// exactly what it was. The decision itself — setting, per-message override and a
// message that ships its own dark styling — is the server's, so this seam only
// proves the marker lands where the frame stylesheet looks for it.
func TestMessageDocumentMarksADarkFrame(t *testing.T) {
	body := sanitize(t, `<p>hello</p>`)

	light := MessageDocument(body, MessageScopeCSP("", false), FrameOptions{})
	if len(light) > len("<!doctype html><html") && strings.HasPrefix(light[len("<!doctype html>"):], "<html"+darkMailAttr) {
		t.Errorf("a light frame carries the dark marker:\n%.120s", light)
	}

	dark := MessageDocument(body, MessageScopeCSP("", false), FrameOptions{DarkFilter: true})
	if !strings.HasPrefix(dark[len("<!doctype html>"):], "<html "+darkMailAttr) {
		t.Errorf("the dark frame does not mark its root element:\n%.120s", dark)
	}
	// The marker is on <html>, not <body>: the filter has to reach the canvas the
	// message is painted on.
	if strings.Contains(dark, `<body `+darkMailAttr) {
		t.Errorf("the dark marker is on the body rather than the root element:\n%s", dark)
	}
	// The message itself is untouched.
	if !strings.Contains(dark, "<p>hello</p>") {
		t.Errorf("marking the frame rewrote the message:\n%s", dark)
	}
}
