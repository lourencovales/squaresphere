// Message-document rendering for the sandboxed message iframe: the wrapper
// document that carries the message-scope CSP, and the rewrite that turns an
// external message link into the app's own leave warning.
package sanitize

import (
	_ "embed"
	"net/url"
	"strconv"
	"strings"

	xhtml "golang.org/x/net/html"
	"golang.org/x/net/html/atom"
)

// messageFrameCSS is the message frame's own stylesheet — the quote-depth ramp
// of ADR-0018. The frame document is an opaque-origin srcdoc with a CSP of
// style-src 'unsafe-inline' only, so the app stylesheet can never be linked
// into it (ADR-0005/0009); this file is injected as one inline <style> element
// instead (see insertFrameStyles).
//
//go:embed message.css
var messageFrameCSS string

// MessageScopeCSP builds the Content-Security-Policy for the sandboxed message
// iframe's srcdoc document. ADR-0005 names this scope as
// "default-src 'none'; img-src 'self'; style-src 'unsafe-inline'", but a frame
// with sandbox="" (no allow-same-origin) has an opaque origin, and the 'self'
// token never matches an opaque origin — it would block this app's own
// same-origin /mail/message/part inline-image URLs. We therefore name the
// request's own origin explicitly instead of the token (ADR-0009).
//
// The policy names only sources the sanitizer policy can actually emit: the same
// origin for cid: part URLs, and http:/https: under allowRemote. It is never
// looser than the sanitizer, so a future policy loosening cannot be pre-approved
// by the header — it would have to widen this CSP deliberately too.
//
// origin is "scheme://host". When it is empty no same-origin source is named and
// the source list falls back to the single token 'none' — an empty list is
// invalid CSP and would be read as no restriction. Under allowRemote the policy
// still widens to http: and https:, exactly as it does for a non-empty origin.
//
// allowRemote widens img-src for a message whose remote content the user has
// explicitly allowed (RemoteAllow). Without it the policy and the body disagree
// and the feature is dead — the body keeps the remote src while the policy
// forbids fetching it, so click-to-load does nothing. http: and https: are named
// rather than a wildcard, so the frame still cannot reach file: or blob:.
func MessageScopeCSP(origin string, allowRemote bool) string {
	sources := make([]string, 0, 3)
	if origin != "" {
		sources = append(sources, origin)
	}
	if allowRemote {
		sources = append(sources, "http:", "https:")
	}
	if len(sources) == 0 {
		sources = append(sources, "'none'")
	}
	return "default-src 'none'; img-src " + strings.Join(sources, " ") + "; style-src 'unsafe-inline'"
}

// LeavePath is the app route a message's external links point at: a same-origin
// page that names the destination and lets the reader go on or go back. The
// message frame's sandbox has no scripts and no top-level navigation, so this
// route is the only way out of a message body — and because every rewritten
// href is confined to it, an escaping popup can only ever open it (or the host
// it validated). The handler is internal/server's handleLeave.
const LeavePath = "/leave"

// FrameOptions carries the reader-side choices that shape one frame document.
// They are decided by the server (internal/server's messageView) rather than
// re-derived here, so the frame and the toggle control cannot disagree about
// what this view is showing.
type FrameOptions struct {
	// Back is the message view the leave warning returns to; it travels in the
	// redirector URL so the warning page needs no state of its own. It is escaped
	// with the destination, never concatenated into the href.
	Back string

	// DarkFilter asks for the dark transform: the document's root is marked with
	// data-dark-mail, which is the only condition message.css's filter adds to
	// its prefers-color-scheme query. It is false for a message that ships its own
	// dark styling, for a reader who turned the setting off, and for a per-message
	// override to light — so the dark document simply carries no marker and the
	// sheet needs no negated selector to opt out.
	DarkFilter bool
}

// darkMailAttr marks a frame document for the dark transform (ticket 18).
// message.css selects on the attribute's presence, so "on" is documentation for
// a reader of the markup rather than a value the sheet reads.
const darkMailAttr = "data-dark-mail"

// MessageDocument prepares an already-sanitized message body for the sandboxed
// srcdoc iframe. It rewrites every http(s) link to LeavePath and inserts csp as
// a meta http-equiv policy in the document head. RenderBody already returns a
// complete document, so this renders the same document with the meta added
// rather than nesting a second <html>/<head>/<body>.
//
// The body is trusted (it has passed through the sanitizer); the only scheme it
// could carry is an allowed one, so javascript: never reaches this far. On a
// parse failure the document is returned unchanged rather than dropped.
func MessageDocument(sanitizedBody, csp string, opts FrameOptions) string {
	root, err := xhtml.Parse(strings.NewReader(sanitizedBody))
	if err != nil {
		return sanitizedBody
	}
	walk(root, rewriteExternalLinks(opts.Back))
	if opts.DarkFilter {
		markDarkMail(root)
	}
	// The stylesheet goes in first so the policy meta ends up ahead of it: a meta
	// policy governs the document from the position it appears at.
	insertFrameStyles(root)
	insertCSPMeta(root, csp)
	out, err := render(root)
	if err != nil {
		return sanitizedBody
	}
	return "<!doctype html>" + out
}

// rewriteExternalLinks points one anchor node at the leave warning when its href
// is an absolute http or https URL, and returns the visitor unchanged otherwise.
//
// The destination is carried whole and query-escaped in the redirector URL: the
// frame cannot navigate anywhere the redirector did not validate, so a bare
// external href would be the one link that skips the warning. The policy's
// target="_blank" and noopener/noreferrer rel are set by bluemonday before this
// runs and are left exactly as it wrote them (render_test.go asserts them).
func rewriteExternalLinks(back string) func(*xhtml.Node) {
	return func(n *xhtml.Node) {
		if n.Type != xhtml.ElementNode || n.DataAtom != atom.A {
			return
		}
		href, ok := attr(n, "href")
		if !ok || !isRemote(href) {
			return
		}
		query := url.Values{"url": {href}}
		if back != "" {
			query.Set("back", back)
		}
		setAttr(n, "href", LeavePath+"?"+query.Encode())
	}
}

// frameHead returns the document's head element, or nil for a document the
// parser could not build one for.
func frameHead(root *xhtml.Node) *xhtml.Node {
	var head *xhtml.Node
	walk(root, func(n *xhtml.Node) {
		if head == nil && n.Type == xhtml.ElementNode && n.DataAtom == atom.Head {
			head = n
		}
	})
	return head
}

// markDarkMail sets the dark-transform marker on the document's root element.
// The attribute goes on <html> rather than <body> because the filter has to
// reach the canvas the body is painted on: an email that hard-codes a white
// body would otherwise leave a white band around the inverted content, and the
// frame's own white background is what the filter is there to turn dark.
func markDarkMail(root *xhtml.Node) {
	walk(root, func(n *xhtml.Node) {
		if n.Type == xhtml.ElementNode && n.DataAtom == atom.Html {
			setAttr(n, darkMailAttr, "on")
		}
	})
}

// insertFrameStyles prepends the frame's stylesheet to the document head. It is
// the only stylesheet the frame carries: app.css cannot reach an opaque-origin
// srcdoc document, and the message-scope CSP allows inline styles alone. The CSS
// is a constant of this package, so it is trusted content written into a
// document the sanitizer already produced — it cannot reintroduce anything the
// message carried.
func insertFrameStyles(root *xhtml.Node) {
	head := frameHead(root)
	if head == nil {
		return
	}
	head.InsertBefore(&xhtml.Node{
		Type:     xhtml.ElementNode,
		Data:     "style",
		DataAtom: atom.Style,
		FirstChild: &xhtml.Node{
			Type: xhtml.TextNode,
			Data: messageFrameCSS,
		},
	}, head.FirstChild)
}

// insertCSPMeta prepends the message-scope policy to the document head. The
// html parser always creates a head for a parsed document, so this is a no-op
// only for a document the parser could not build.
func insertCSPMeta(root *xhtml.Node, csp string) {
	head := frameHead(root)
	if head == nil {
		return
	}
	head.InsertBefore(&xhtml.Node{
		Type:     xhtml.ElementNode,
		Data:     "meta",
		DataAtom: atom.Meta,
		Attr: []xhtml.Attribute{
			{Key: "charset", Val: "utf-8"},
			{Key: "http-equiv", Val: "Content-Security-Policy"},
			{Key: "content", Val: csp},
		},
	}, head.FirstChild)
}

// FrameKey extends a body's render-cache key with the two per-message inputs the
// frame document adds on top of it: the dark decision, and the path the leave
// warning returns the reader to. The body key already carries the message
// identity, the remote-content policy and the origin, which together shape the
// CSP the frame writes, so a frame is only ever reused for a body, a policy, an
// origin, a dark answer and a return path it was built for (ticket 12).
func FrameKey(bodyKey string, darkFilter bool, back string) string {
	return bodyKey + "\x00frame\x00" + strconv.FormatBool(darkFilter) + "\x00" + back
}
