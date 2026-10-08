package sanitize

import (
	"strings"
	"testing"
)

// sanitize runs the built email policy over in and returns the result.
func sanitize(t *testing.T, in string) string {
	t.Helper()
	return Policy().Sanitize(in)
}

// assertNotContains fails when any forbidden substring survives in out,
// case-insensitively.
func assertNotContains(t *testing.T, out string, forbidden ...string) {
	t.Helper()
	lower := strings.ToLower(out)
	for _, f := range forbidden {
		if strings.Contains(lower, strings.ToLower(f)) {
			t.Errorf("output still contains %q\n got: %s", f, out)
		}
	}
}

// assertContains fails when a required substring is missing from out.
func assertContains(t *testing.T, out string, wanted ...string) {
	t.Helper()
	for _, w := range wanted {
		if !strings.Contains(out, w) {
			t.Errorf("output is missing %q\n got: %s", w, out)
		}
	}
}

func TestBenignEmailSurvives(t *testing.T) {
	const in = `<html><head><title>Hello</title></head><body>
<table width="600" cellpadding="0" cellspacing="0" border="0">
<tr><td style="color:#c00;font-weight:bold;padding:4px">Hello, world</td></tr>
</table>
<p>Visit <a href="https://example.com/">example.com</a>.</p>
<p><a href="mailto:hi@example.com">Mail us</a></p>
<img src="https://example.com/logo.png" alt="Logo" width="100" height="20">
<center><font size="2" color="#333333" face="Arial">Footer</font></center>
</body></html>`

	out := sanitize(t, in)

	assertContains(t, out,
		"Hello, world",
		`href="https://example.com/"`,
		`href="mailto:hi@example.com"`,
		`src="https://example.com/logo.png"`,
		`alt="Logo"`,
		"color: #c00",
		"font-weight: bold",
		"padding: 4px",
		"Footer",
	)
}

func TestLinkRewriting(t *testing.T) {
	out := sanitize(t, `<a href="https://example.com/page">go</a>`)

	assertContains(t, out, `href="https://example.com/page"`, `rel="`, "nofollow", "noreferrer", "noopener", `target="_blank"`)
}

func TestStyleElementStripped(t *testing.T) {
	out := sanitize(t, `<style>body{background:url(http://evil.example/bg.png)}</style><p>body text</p>`)

	assertNotContains(t, out, "<style", "url(", "evil.example", "background")
	assertContains(t, out, "body text")
}

func TestActiveElementsStripped(t *testing.T) {
	const in = `<script>alert(1)</script>
<iframe src="http://evil.example/f"></iframe>
<object data="http://evil.example/o"></object>
<embed src="http://evil.example/e">
<form action="http://evil.example/post"><input name="x"></form>
<base href="http://evil.example/">
<svg><circle r="1"/></svg>`

	out := sanitize(t, in)

	assertNotContains(t, out, "<script", "<iframe", "<object", "<embed", "<form", "<input", "<base", "<svg", "alert(1)")
}

func TestURLSchemeAllowlist(t *testing.T) {
	tests := []struct {
		name    string
		in      string
		wantSub string
	}{
		{"http link", `<a href="http://example.com/">x</a>`, `href="http://example.com/"`},
		{"https link", `<a href="https://example.com/">x</a>`, `href="https://example.com/"`},
		{"mailto link", `<a href="mailto:a@example.com">x</a>`, `href="mailto:a@example.com"`},
		{"relative link", `<a href="/logout">x</a>`, ""},
		{"fragment link", `<a href="#top">x</a>`, ""},
		{"protocol relative", `<a href="//evil.example/">x</a>`, ""},
		{"javascript scheme", `<a href="javascript:alert(1)">x</a>`, ""},
		{"vbscript scheme", `<a href="vbscript:msgbox(1)">x</a>`, ""},
		{"data scheme", `<a href="data:text/html,<b>x</b>">x</a>`, ""},
		{"https image", `<img src="https://example.com/a.png" alt="a">`, `src="https://example.com/a.png"`},
		{"data image", `<img src="data:image/png;base64,iVBORw0KGgo=" alt="a">`, ""},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			out := sanitize(t, tt.in)
			if tt.wantSub != "" {
				assertContains(t, out, tt.wantSub)
				return
			}
			assertNotContains(t, out, "href=", "src=")
		})
	}
}

func TestNoSrcsetOrPing(t *testing.T) {
	out := sanitize(t, `<img src="https://example.com/a.png" srcset="http://evil.example/x.png 2x" alt="a"><a href="https://example.com/" ping="http://evil.example/p">x</a>`)

	assertNotContains(t, out, "srcset", "ping=", "evil.example")
	assertContains(t, out, `src="https://example.com/a.png"`, `href="https://example.com/"`)
}
