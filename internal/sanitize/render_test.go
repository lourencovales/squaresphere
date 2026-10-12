package sanitize

import (
	"strings"
	"testing"

	xhtml "golang.org/x/net/html"
	"golang.org/x/net/html/atom"
)

// TestMessageScopeCSPNamesRequestOrigin pins the opaque-origin refinement: the
// message frame CSP must name the request's own scheme+host, not the 'self'
// token (which an opaque origin never matches).
func TestMessageScopeCSPNamesRequestOrigin(t *testing.T) {
	got := MessageScopeCSP("https://mail.example.test", false)
	want := "default-src 'none'; img-src https://mail.example.test data:; style-src 'unsafe-inline'"
	if got != want {
		t.Errorf("MessageScopeCSP = %q, want %q", got, want)
	}
}

// TestMessageScopeCSPWidensOnlyWhenRemoteIsAllowed pins the click-to-load fix.
// The body keeps a remote src when the user allows remote content, so a policy
// that never widens makes that feature a no-op; and it must widen only then, not
// to a wildcard, and never to file:/blob:.
func TestMessageScopeCSPWidensOnlyWhenRemoteIsAllowed(t *testing.T) {
	allowed := MessageScopeCSP("https://mail.example.test", true)
	want := "default-src 'none'; img-src https://mail.example.test data: http: https:; style-src 'unsafe-inline'"
	if allowed != want {
		t.Errorf("allowRemote CSP = %q, want %q", allowed, want)
	}
	for _, forbidden := range []string{"*", "file:", "blob:", "'self'"} {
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

// TestMessageScopeCSPEmptyIsDataOnly pins the fallback: with no usable origin
// the policy narrows to data: images and never widens to https: or a wildcard.
func TestMessageScopeCSPEmptyIsDataOnly(t *testing.T) {
	got := MessageScopeCSP("", false)
	want := "default-src 'none'; img-src data:; style-src 'unsafe-inline'"
	if got != want {
		t.Errorf("MessageScopeCSP(\"\") = %q, want %q", got, want)
	}
	for _, forbidden := range []string{"https:", "http:", "*", "'self'"} {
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

	doc := MessageDocument(body, csp)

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

// TestMessageDocumentMarksOnlyRemote anchors the marker: http(s) links get
// data-external, while mailto and relative hrefs do not.
func TestMessageDocumentMarksOnlyRemote(t *testing.T) {
	body := `<html><head></head><body>` +
		`<a href="https://evil.example/x">go</a>` +
		`<a href="http://tracker.example/y">t</a>` +
		`<a href="mailto:a@example.test">mail</a>` +
		`<a href="/relative">rel</a>` +
		`</body></html>`

	doc := MessageDocument(body, MessageScopeCSP("", false))

	if got := strings.Count(doc, `data-external="true"`); got != 2 {
		t.Errorf("data-external marker count = %d, want 2:\n%s", got, doc)
	}
	for _, notMarked := range []string{"mailto:a@example.test", "/relative"} {
		i := strings.Index(doc, notMarked)
		if i < 0 {
			t.Errorf("MessageDocument dropped %q:\n%s", notMarked, doc)
			continue
		}
		start := strings.LastIndex(doc[:i], "<a ")
		end := strings.Index(doc[i:], "</a>")
		if start >= 0 && end >= 0 {
			anchor := doc[start : i+end]
			if strings.Contains(anchor, "data-external") {
				t.Errorf("MessageDocument marked non-remote anchor %q:\n%s", anchor, doc)
			}
		}
	}
}
