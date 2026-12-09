// Package sanitize reduces untrusted email HTML to a markup subset Squaresphere
// can render safely.
//
// The policy follows the HTML sanitization research brief
// (docs/research/01-html-sanitization.md): a bluemonday custom EMAIL policy
// that starts from UGCPolicy and adds the document and table structure email
// actually uses, an http/https/mailto URL scheme allowlist that requires
// parseable URLs, no <style> element and no AllowUnsafe, plus an inline style
// property allowlist (see css.go) that keeps the CSS trust-transition
// primitives — url(), image-set(), var(), env() and friends — out.
//
// The sanitizer is one layer only. ADR-0005 still requires the sandboxed
// message iframe and its stricter CSP as the authoritative boundary.
package sanitize

import (
	"regexp"

	"github.com/microcosm-cc/bluemonday"
)

// emailPolicy is built once. A built bluemonday policy is safe for concurrent
// Sanitize calls, so every render path can share this value.
var emailPolicy = buildEmailPolicy()

// cidPolicy is the email policy plus the cid: URL scheme. Inline image
// references must survive sanitization so RenderBody can resolve them to
// internal part URLs; the public Policy() deliberately still strips cid:,
// matching the ticket-24 scheme allowlist. bluemonday applies a URL scheme to
// every URL attribute, not per element, so RenderBody strips cid: from every
// element except <img src> after sanitizing (see stripCIDReference).
var cidPolicy = buildEmailPolicy("cid")

// Policy returns the built email sanitization policy. Callers must treat it as
// read-only; a caller that needs different rules must build its own policy.
func Policy() *bluemonday.Policy { return emailPolicy }

// Legacy presentational values email templates still carry.
var (
	fontSize       = regexp.MustCompile(`^[1-7]$`)
	fontFace       = regexp.MustCompile(`^[\p{L}\p{N} ,"'-]+$`)
	presentColor   = regexp.MustCompile(`(?i)^#[0-9a-f]{3,8}$|^[a-z]+$|^rgba?\([0-9,.% ]+\)$|^hsla?\([0-9,.% ]+\)$`)
	linkTarget     = regexp.MustCompile(`(?i)^_(blank|self|top|parent)$`)
	tableCellAlign = regexp.MustCompile(`(?i)^(left|center|right)$`)
)

// buildEmailPolicy builds the custom email policy from a UGC base. extraSchemes
// adds URL schemes beyond the http/https/mailto allowlist (the cid: scheme, for
// the inline-image render path).
func buildEmailPolicy(extraSchemes ...string) *bluemonday.Policy {
	p := bluemonday.UGCPolicy()

	// Email arrives as a standalone document, so allow the document structure
	// UGC omits. <style> is deliberately absent: bluemonday drops style/script
	// tokens outright while AllowUnsafe is false, and this policy never sets it.
	p.AllowElements("html", "head", "body", "title", "center")

	// Legacy presentational attributes still emitted by email templates.
	p.AllowAttrs("size").Matching(fontSize).OnElements("font")
	p.AllowAttrs("color").Matching(presentColor).OnElements("font")
	p.AllowAttrs("face").Matching(fontFace).OnElements("font")
	p.AllowAttrs("bgcolor").Matching(presentColor).OnElements("table", "tr", "td", "body")

	// Table structure common in marketing mail. UGCPolicy already allows the
	// cells themselves; these add the layout attributes it leaves out.
	p.AllowAttrs("border", "cellpadding", "cellspacing").Matching(bluemonday.Integer).OnElements("table")
	p.AllowAttrs("align").Matching(tableCellAlign).OnElements("table")

	// Images: no srcset, ping or poster (non-<img src> load paths), and no
	// presentational URL-bearing attributes.
	p.AllowAttrs("border").Matching(bluemonday.Integer).OnElements("img")
	p.AllowAttrs("hspace", "vspace").Matching(bluemonday.Integer).OnElements("img")

	// Links: the rel/target attributes are rewritten by bluemonday below, so
	// user-supplied ones are not allowed through directly.
	p.AllowAttrs("name").Matching(bluemonday.SpaceSeparatedTokens).OnElements("a")

	// URL policy: parseable absolute URLs only, schemes limited to the ones an
	// email may legitimately carry. Relative URLs resolve against Squaresphere
	// origin and are a CSRF/tracking vector, so they are disabled.
	p.RequireParseableURLs(true)
	p.AllowRelativeURLs(false)
	p.AllowURLSchemes("http", "https", "mailto")
	for _, scheme := range extraSchemes {
		p.AllowURLSchemes(scheme)
	}
	p.RequireNoFollowOnLinks(true)
	p.RequireNoReferrerOnLinks(true)
	p.AddTargetBlankToFullyQualifiedLinks(true)

	allowEmailInlineStyles(p)

	return p
}
