// Self-dark detection for the message frame's dark transform (ticket 18): an
// email that ships its own dark styling is left alone rather than inverted.
package sanitize

import (
	"regexp"
	"strings"
)

// The three signals an email uses to opt into its own dark styling. They are
// matched against the raw part, before sanitization, because the policy drops
// <style> and <meta> outright (see policy.go): the sanitized body carries
// neither, so the signals only exist here.
var (
	// darkMediaQuery matches a prefers-color-scheme media query that asks for
	// the dark branch, whether it is a CSS at-rule, a media attribute or the
	// content of a style element. An email that writes only the light branch
	// does not match: it has not said anything about dark, so it still needs
	// the transform.
	darkMediaQuery = regexp.MustCompile(`(?i)prefers-color-scheme\s*:\s*dark`)
	// darkColorScheme matches a color-scheme declaration, inline or in a style
	// block. It also matches inside a media query (the substring
	// "color-scheme: dark"), which is the same answer.
	darkColorScheme = regexp.MustCompile(`(?i)color-scheme\s*:\s*dark`)
	// colorSchemeMeta matches a color-scheme meta tag, whose value is a
	// content attribute rather than a declaration.
	colorSchemeMeta = regexp.MustCompile(`(?i)<meta\b[^>]*\bname\s*=\s*["']?color-scheme\b[^>]*>`)
)

// SelfDarkStyling reports whether doc carries a signal that it styles itself
// for the dark colour scheme: a color-scheme meta tag naming dark, a
// prefers-color-scheme: dark media query, or a color-scheme: dark declaration.
//
// It is deliberately a signal detector, not a colour analysis: an email can be
// dark without saying so (a hard-coded #111 background), and it can say so
// without the stylesheet surviving (the policy drops <style>), so the answer is
// a hint the reader can override per message, never a promise. The per-message
// toggle in the message view exists for exactly that gap.
func SelfDarkStyling(doc string) bool {
	if doc == "" {
		return false
	}
	if darkMediaQuery.MatchString(doc) || darkColorScheme.MatchString(doc) {
		return true
	}
	for _, tag := range colorSchemeMeta.FindAllString(doc, -1) {
		if strings.Contains(strings.ToLower(tag), "dark") {
			return true
		}
	}
	return false
}
