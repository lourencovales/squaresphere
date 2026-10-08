// Remote content handling for rendered email HTML. RenderBody is the single
// entry point the message view calls: it sanitizes the raw HTML with the email
// policy (plus the cid: scheme, so inline references survive) and then rewrites
// images so no remote http(s) load can happen unless the policy allows it, while
// cid: references become same-origin part URLs served by this app.
package sanitize

import (
	"strings"

	"golang.org/x/net/html"
	"golang.org/x/net/html/atom"
)

// RemotePolicy decides how a message's remote (http/https) images are treated:
// ask blocks and offers click-to-load, allow loads them, never blocks for good.
type RemotePolicy string

const (
	// RemoteAsk blocks remote images and offers a per-message click-to-load.
	RemoteAsk RemotePolicy = "ask"
	// RemoteAllow loads remote images immediately.
	RemoteAllow RemotePolicy = "allow"
	// RemoteNever blocks remote images with no click-to-load offered.
	RemoteNever RemotePolicy = "never"
)

// BlockedPlaceholder is the same-origin image a blocked remote image is
// rewritten to. It is served from our own static assets, so a blocked message
// never contacts the remote host.
const BlockedPlaceholder = "/static/blocked.svg"

// ParseRemotePolicy maps a stored preference string to a RemotePolicy. Any
// unrecognized value, including the empty string, selects RemoteAsk: the safe
// default is to block until the user chooses.
func ParseRemotePolicy(s string) RemotePolicy {
	switch RemotePolicy(strings.ToLower(strings.TrimSpace(s))) {
	case RemoteAllow:
		return RemoteAllow
	case RemoteNever:
		return RemoteNever
	default:
		return RemoteAsk
	}
}

// RenderBody sanitizes doc with the email policy and rewrites its images:
//
//   - a cid: reference is resolved through inlineCID (bare Content-ID to IMAP
//     section label) and part (section label to a same-origin URL); the result
//     is always kept, so inline images render without any network access;
//   - an http/https image is kept, with loading="lazy", only under RemoteAllow;
//     under RemoteAsk and RemoteNever it is replaced by BlockedPlaceholder and
//     its original URL is preserved in the data-blocked-src attribute;
//   - srcset is always dropped, so an allowed src cannot smuggle a second load.
//
// part may be nil. A section with no mapping, or a part URL that is not a
// root-relative same-origin path, is treated as a blocked image rather than a
// network load. The returned bool reports whether any remote image was blocked,
// so the caller can render the click-to-load banner.
func RenderBody(doc string, inlineCID map[string]string, policy RemotePolicy, part func(section string) string) (string, bool) {
	sanitized := cidPolicy.Sanitize(doc)
	return resolveRemote(sanitized, inlineCID, policy, part)
}

// resolveRemote walks sanitized HTML and rewrites its <img> elements. It parses
// and re-renders the already-sanitized document, so the output stays within the
// policy; every value it writes is either a constant or a same-origin path it
// validated itself.
func resolveRemote(doc string, inlineCID map[string]string, policy RemotePolicy, part func(section string) string) (string, bool) {
	root, err := html.Parse(strings.NewReader(doc))
	if err != nil {
		// html.Parse only fails on a nil reader; treat any failure as a
		// rendering failure and hand back the sanitized document unchanged.
		return doc, false
	}
	blocked := false
	walk(root, func(n *html.Node) {
		if n.Type != html.ElementNode {
			return
		}
		if n.DataAtom == atom.Img {
			if rewriteImg(n, inlineCID, policy, part) {
				blocked = true
			}
			return
		}
		// cid: is allowed at the URL-scheme layer (see cidPolicy), which applies
		// to every URL attribute rather than per element, so a cid reference on
		// any other element must be stripped here.
		stripCIDReference(n)
	})
	out, err := render(root)
	if err != nil {
		return doc, false
	}
	return out, blocked
}

// rewriteImg applies the policy to one <img>. It reports whether a remote image
// was blocked.
func rewriteImg(n *html.Node, inlineCID map[string]string, policy RemotePolicy, part func(section string) string) (blocked bool) {
	removeAttr(n, "srcset")
	src, ok := attr(n, "src")
	if !ok || src == "" {
		return false
	}

	switch {
	case hasScheme(src, "cid"):
		// CIDs are case-sensitive; preserve the reference exactly. Percent
		// decoding is deliberately not done: the inline map holds the raw
		// Content-ID, and a mismatch just blocks the image rather than loading
		// anything.
		ref := src[len("cid:"):]
		section, found := inlineCID[ref]
		if url := resolvePart(part, section, found); url != "" {
			setAttr(n, "src", url)
			setAttr(n, "loading", "lazy")
			return false
		}
		// An unresolvable cid cannot load either way; block it so the reader
		// sees a placeholder instead of a broken image.
		blockImg(n, src)
		return false

	case isRemote(src):
		if policy == RemoteAllow {
			setAttr(n, "loading", "lazy")
			return false
		}
		blockImg(n, src)
		return true
	}
	return false
}

// stripCIDReference removes every cid: URL from a non-image element's
// attributes. An inline cid reference is only meaningful on an <img src>, which
// rewriteImg owns, so this keeps a cid: anchor (or any other cid: URL) from
// surviving sanitization.
func stripCIDReference(n *html.Node) {
	kept := n.Attr[:0]
	for _, a := range n.Attr {
		if hasScheme(a.Val, "cid") {
			continue
		}
		kept = append(kept, a)
	}
	n.Attr = kept
}

// blockImg replaces an image's src with the placeholder and records the
// original in data-blocked-src. The original is not a load path: no browser
// fetches a data-* attribute.
func blockImg(n *html.Node, original string) {
	setAttr(n, "src", BlockedPlaceholder)
	setAttr(n, "data-blocked-src", original)
	appendClass(n, "remote-blocked")
}

// resolvePart maps an inline section to a same-origin part URL. It refuses
// anything that is not a root-relative path, so a bad mapping can never turn an
// inline image into a remote load.
func resolvePart(part func(section string) string, section string, found bool) string {
	if !found || part == nil || section == "" {
		return ""
	}
	u := part(section)
	if !strings.HasPrefix(u, "/") || strings.HasPrefix(u, "//") {
		return ""
	}
	return u
}

// isRemote reports whether src is an absolute http or https URL.
func isRemote(src string) bool {
	return hasScheme(src, "http") || hasScheme(src, "https")
}

// hasScheme reports whether src names scheme. It is case-insensitive, as URL
// schemes are.
func hasScheme(src, scheme string) bool {
	prefix := scheme + ":"
	return len(src) >= len(prefix) && strings.EqualFold(src[:len(prefix)], prefix)
}

// walk visits n and every descendant in document order.
func walk(n *html.Node, visit func(*html.Node)) {
	visit(n)
	for c := n.FirstChild; c != nil; c = c.NextSibling {
		walk(c, visit)
	}
}

// attr returns the value of n's attribute key, if present.
func attr(n *html.Node, key string) (string, bool) {
	for _, a := range n.Attr {
		if a.Key == key {
			return a.Val, true
		}
	}
	return "", false
}

// setAttr sets n's attribute key to value, replacing any existing one.
func setAttr(n *html.Node, key, value string) {
	for i := range n.Attr {
		if n.Attr[i].Key == key {
			n.Attr[i].Val = value
			return
		}
	}
	n.Attr = append(n.Attr, html.Attribute{Key: key, Val: value})
}

// removeAttr drops n's attribute key when present.
func removeAttr(n *html.Node, key string) {
	for i := range n.Attr {
		if n.Attr[i].Key == key {
			n.Attr = append(n.Attr[:i], n.Attr[i+1:]...)
			return
		}
	}
}

// appendClass adds class to n's class attribute if it is not already present.
func appendClass(n *html.Node, class string) {
	cur, ok := attr(n, "class")
	if !ok || cur == "" {
		setAttr(n, "class", class)
		return
	}
	for _, c := range strings.Fields(cur) {
		if c == class {
			return
		}
	}
	setAttr(n, "class", cur+" "+class)
}

// render serializes a parsed document back to HTML. It only fails on a writer
// error, which cannot happen with a strings.Builder.
func render(n *html.Node) (string, error) {
	var b strings.Builder
	if err := html.Render(&b, n); err != nil {
		return "", err
	}
	return b.String(), nil
}
