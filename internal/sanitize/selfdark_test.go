package sanitize

import "testing"

// TestSelfDarkStylingDetectsAMessagesOwnDarkStyling pins the guard the frame's
// dark transform is skipped by (ticket 18). A message that ships its own dark
// palette — a color-scheme meta tag or a prefers-color-scheme media query — is
// already handling the colour scheme itself, so inverting it would turn its dark
// document light. The detection reads the *source* HTML, because that is the last
// point the signals exist: the policy drops <style> and <meta> outright, so a
// look at the sanitized markup would find nothing.
func TestSelfDarkStylingDetectsAMessagesOwnDarkStyling(t *testing.T) {
	for _, tc := range []struct {
		name string
		doc  string
		want bool
	}{
		{
			name: "color-scheme meta naming dark",
			doc:  `<html><head><meta name="color-scheme" content="dark"></head><body>x</body></html>`,
			want: true,
		},
		{
			name: "color-scheme meta naming light and dark",
			doc:  `<html><head><meta name="color-scheme" content="light dark"></head></html>`,
			want: true,
		},
		{
			name: "color-scheme meta lowercased and single-quoted",
			doc:  `<HTML><HEAD><META NAME='color-scheme' CONTENT='Dark'></HEAD></HTML>`,
			want: true,
		},
		{
			name: "dark media query in a style block",
			doc:  `<style>@media (prefers-color-scheme: dark) { body { background: #111 } }</style>`,
			want: true,
		},
		{
			name: "dark media query with no spaces",
			doc:  `@media (prefers-color-scheme:dark){body{color:#eee}}`,
			want: true,
		},
		{
			name: "dark media query on a link element",
			doc:  `<link rel="stylesheet" media="(prefers-color-scheme: dark)" href="https://example.test/dark.css">`,
			want: true,
		},
		{
			name: "color-scheme declaration in an inline style",
			doc:  `<body style="color-scheme: dark; background: #101010">x</body>`,
			want: true,
		},
		{
			name: "color-scheme meta naming light alone",
			doc:  `<html><head><meta name="color-scheme" content="light"></head></html>`,
			want: false,
		},
		{
			name: "light-only media query",
			doc:  `<style>@media (prefers-color-scheme: light) { body { background: #fff } }</style>`,
			want: false,
		},
		{
			name: "a plain white marketing email",
			doc:  `<html><body bgcolor="#ffffff"><table bgcolor="#fff"><tr><td style="color:#000">Sale</td></tr></table></body></html>`,
			want: false,
		},
		{name: "an empty document", doc: "", want: false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := SelfDarkStyling(tc.doc); got != tc.want {
				t.Errorf("SelfDarkStyling(%q) = %t, want %t", tc.doc, got, tc.want)
			}
		})
	}
}
