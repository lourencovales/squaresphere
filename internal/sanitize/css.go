package sanitize

import (
	"slices"
	"strings"

	"github.com/microcosm-cc/bluemonday"
)

// forbiddenStyleTokens are substrings that must never survive in an inline
// style declaration value. They are the CSS trust-transition primitives that
// wrap or smuggle resource loads (docs/research/01-html-sanitization.md §4):
// url()/image-set() load remote resources, var()/env() dereference wrappers
// that can hide one, attr() reads document data, expression()/progid:/
// behavior: are legacy loaders, and a backslash or a control byte can smuggle
// any of the above past a plain substring check.
//
// bluemonday passes the validator an already lowercased, unicode-escape-decoded
// value, so a token list is a reliable second gate behind the property
// allowlist.
var forbiddenStyleTokens = []string{
	"url(",
	"image-set(",
	// image() is the older CSS Image Values function. It loads a resource with
	// the same shape as url(), but a scheme-less argument (image(//host/a.png))
	// carries no http:/https: token for the scheme check to catch, so the token
	// itself has to be refused. No current browser implements it; that is not a
	// reason to allow it.
	"image(",
	"var(",
	"env(",
	"attr(",
	"expression(",
	"progid:",
	"behavior:",
	"@import",
	"javascript:",
	"vbscript:",
	"data:",
	"http:",
	"https:",
	`\`,
}

// emailStyleProperties maps every CSS property allowed in an inline style
// attribute to its value validator. Anything not in the map (background-image,
// cursor, list-style-image, mask-image, -moz-binding, custom properties, ...)
// is dropped outright.
var emailStyleProperties = map[string]func(string) bool{
	// Color and background.
	"color":               safeStyleValue,
	"background":          safeStyleValue,
	"background-color":    safeStyleValue,
	"background-position": safeStyleValue,
	"background-repeat":   safeStyleValue,
	"background-size":     safeStyleValue,

	// Borders.
	"border":                     safeStyleValue,
	"border-top":                 safeStyleValue,
	"border-right":               safeStyleValue,
	"border-bottom":              safeStyleValue,
	"border-left":                safeStyleValue,
	"border-color":               safeStyleValue,
	"border-width":               safeStyleValue,
	"border-style":               safeStyleValue,
	"border-collapse":            safeStyleValue,
	"border-spacing":             safeStyleValue,
	"border-radius":              safeStyleValue,
	"border-top-left-radius":     safeStyleValue,
	"border-top-right-radius":    safeStyleValue,
	"border-bottom-left-radius":  safeStyleValue,
	"border-bottom-right-radius": safeStyleValue,

	// Text and typography. Note list-style-image is absent; it loads a URL.
	"font":                safeStyleValue,
	"font-family":         safeStyleValue,
	"font-size":           safeStyleValue,
	"font-weight":         safeStyleValue,
	"font-style":          safeStyleValue,
	"font-variant":        safeStyleValue,
	"line-height":         safeStyleValue,
	"letter-spacing":      safeStyleValue,
	"word-spacing":        safeStyleValue,
	"text-align":          safeStyleValue,
	"text-decoration":     safeStyleValue,
	"text-transform":      safeStyleValue,
	"text-indent":         safeStyleValue,
	"text-overflow":       safeStyleValue,
	"white-space":         safeStyleValue,
	"word-break":          safeStyleValue,
	"word-wrap":           safeStyleValue,
	"overflow-wrap":       safeStyleValue,
	"direction":           safeStyleValue,
	"list-style":          safeStyleValue,
	"list-style-type":     safeStyleValue,
	"list-style-position": safeStyleValue,

	// Box model.
	"margin":         safeStyleValue,
	"margin-top":     safeStyleValue,
	"margin-right":   safeStyleValue,
	"margin-bottom":  safeStyleValue,
	"margin-left":    safeStyleValue,
	"padding":        safeStyleValue,
	"padding-top":    safeStyleValue,
	"padding-right":  safeStyleValue,
	"padding-bottom": safeStyleValue,
	"padding-left":   safeStyleValue,
	"width":          safeStyleValue,
	"height":         safeStyleValue,
	"min-width":      safeStyleValue,
	"max-width":      safeStyleValue,
	"min-height":     safeStyleValue,
	"max-height":     safeStyleValue,
	"box-sizing":     safeStyleValue,

	// Layout and presentation. `position` is validated separately so the
	// overlay phishing primitives fixed/sticky/absolute never survive.
	"display":        safeStyleValue,
	"float":          safeStyleValue,
	"clear":          safeStyleValue,
	"overflow":       safeStyleValue,
	"overflow-x":     safeStyleValue,
	"overflow-y":     safeStyleValue,
	"visibility":     safeStyleValue,
	"vertical-align": safeStyleValue,
	"opacity":        safeStyleValue,
	"table-layout":   safeStyleValue,
	"z-index":        safeStyleValue,
	"position":       safePositionValue,
	"top":            safeStyleValue,
	"right":          safeStyleValue,
	"bottom":         safeStyleValue,
	"left":           safeStyleValue,
}

// allowEmailInlineStyles binds emailStyleProperties to the policy as global
// inline style rules. bluemonday accepts a style attribute on any allowed
// element when a global style policy exists, so no per-element style
// registration is needed.
func allowEmailInlineStyles(p *bluemonday.Policy) {
	for property, valid := range emailStyleProperties {
		p.AllowStyles(property).MatchingHandler(valid).Globally()
	}
}

// safeStyleValue accepts a declaration value that carries no resource load and
// no wrapper that could hide one.
func safeStyleValue(value string) bool {
	if value == "" {
		return false
	}
	if strings.ContainsFunc(value, isControlOrDel) {
		return false
	}
	// Collapse ASCII whitespace before the token check so `url (` and
	// `java\tscript:` cannot slip past a plain substring match. The original
	// value is what gets emitted.
	scrubbed := strings.Map(dropASCIISpace, value)
	return !slices.ContainsFunc(forbiddenStyleTokens, func(tok string) bool {
		return strings.Contains(scrubbed, tok)
	})
}

// safePositionValue allows only the positioning modes that cannot lift a
// message element over the Squaresphere chrome. fixed, sticky and absolute are the
// phishing-overlay primitives from the research brief and are dropped.
func safePositionValue(value string) bool {
	return slices.Contains([]string{"static", "relative"}, strings.TrimSpace(value))
}

func isControlOrDel(r rune) bool {
	return r < 0x20 || r == 0x7f
}

func dropASCIISpace(r rune) rune {
	switch r {
	case ' ', '\t', '\n', '\r', '\f', '\v':
		return -1
	}
	return r
}
