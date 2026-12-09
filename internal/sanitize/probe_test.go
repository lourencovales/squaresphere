package sanitize

import "testing"

// hostileProbes is the sanitizer bypass corpus that production Squaresphere
// sanitizers have failed against (docs/research/01-html-sanitization.md §1.5,
// §3.1, §4.1): SVG feImage, SMIL animate, unquoted url() injection,
// script-scheme URLs, CSS var()/env()/image-set() indirection and fixed/sticky/
// absolute overlays. Each case lists the unsafe constructs that must be gone and
// the message text that must survive. The same table drives the raw-policy test
// (TestHostileProbes) and the real-render-path test
// (TestHostileProbesThroughRenderBody).
var hostileProbes = []struct {
	name      string
	in        string
	forbidden []string
	wanted    []string
}{
	{
		name:      "svg feImage remote load",
		in:        `<p>hello</p><svg><feImage href="http://evil.example/pixel.png"/></svg>`,
		forbidden: []string{"feImage", "href", "evil.example", "<svg"},
		wanted:    []string{"hello"},
	},
	{
		name:      "svg image remote load",
		in:        `<svg><image href="http://evil.example/pixel.png" width="1" height="1"/></svg>`,
		forbidden: []string{"<image", "href", "evil.example"},
	},
	{
		name:      "svg onload",
		in:        `<svg onload="alert(1)"><circle r="1"/></svg>`,
		forbidden: []string{"<svg", "onload", "alert(1)"},
	},
	{
		name:      "smil animate href",
		in:        `<p>x</p><svg><animate attributeName="href" values="http://evil.example/p"/></svg>`,
		forbidden: []string{"<animate", "attributeName", "values=", "evil.example"},
		wanted:    []string{"x"},
	},
	{
		name:      "smil animate direct",
		in:        `<animate attributeName="href" values="http://evil.example/p"/>tail`,
		forbidden: []string{"<animate", "attributeName", "values=", "evil.example"},
		wanted:    []string{"tail"},
	},
	{
		name:      "unquoted url body background",
		in:        `<body background=url(http://evil.example/t.gif)>visible</body>`,
		forbidden: []string{"background", "url(", "evil.example"},
		wanted:    []string{"visible"},
	},
	{
		name:      "unquoted url inline style",
		in:        `<div style="background:url(http://evil.example/t.gif)">visible</div>`,
		forbidden: []string{"url(", "evil.example", "background"},
		wanted:    []string{"visible"},
	},
	{
		name:      "uppercase url scheme",
		in:        `<div style="background:URL('http://evil.example/t.gif')">visible</div>`,
		forbidden: []string{"url(", "URL(", "evil.example", "background"},
		wanted:    []string{"visible"},
	},
	{
		name:      "javascript href",
		in:        `<a href="javascript:alert(1)">click</a>`,
		forbidden: []string{"javascript", "href=", "alert(1)"},
		wanted:    []string{"click"},
	},
	{
		name:      "entity-encoded javascript href",
		in:        `<a href="&#106;avascript:alert(1)">click</a>`,
		forbidden: []string{"javascript", "href=", "alert(1)"},
		wanted:    []string{"click"},
	},
	{
		name:      "data href",
		in:        `<a href="data:text/html;base64,PHNjcmlwdD4=">click</a>`,
		forbidden: []string{"data:", "base64", "href="},
		wanted:    []string{"click"},
	},
	{
		name:      "vbscript href",
		in:        `<a href="vbscript:msgbox(1)">click</a>`,
		forbidden: []string{"vbscript", "href=", "msgbox"},
		wanted:    []string{"click"},
	},
	{
		name:      "javascript image src",
		in:        `<img src="javascript:alert(1)" alt="a">`,
		forbidden: []string{"javascript", "src=", "alert(1)"},
		wanted:    []string{`alt="a"`},
	},
	{
		name:      "protocol-relative href",
		in:        `<a href="//evil.example/">click</a>`,
		forbidden: []string{"href=", "evil.example"},
		wanted:    []string{"click"},
	},
	{
		name:      "data image src",
		in:        `<img src="data:image/png;base64,iVBORw0KGgo=" alt="a">`,
		forbidden: []string{"data:", "base64", "src="},
		wanted:    []string{`alt="a"`},
	},
	{
		name:      "css image-set indirection",
		in:        `<div style="background-image:image-set('http://evil.example/a.png' 1x)">visible</div>`,
		forbidden: []string{"image-set", "background-image", "evil.example"},
		wanted:    []string{"visible"},
	},
	{
		name:      "css var wrapper with url fallback",
		in:        `<div style="background:var(--x,url(http://evil.example/a.png))">visible</div>`,
		forbidden: []string{"var(", "url(", "evil.example", "background"},
		wanted:    []string{"visible"},
	},
	{
		name:      "css env wrapper",
		in:        `<div style="padding:env(safe-area-inset-top)">visible</div>`,
		forbidden: []string{"env(", "padding"},
		wanted:    []string{"visible"},
	},
	{
		name:      "css custom property wrapper",
		in:        `<div style="--bg:url(http://evil.example/a.png)">visible</div>`,
		forbidden: []string{"--bg", "url(", "evil.example"},
		wanted:    []string{"visible"},
	},
	{
		name:      "position fixed overlay",
		in:        `<div style="position:fixed;top:0;left:0;width:100%;height:100%">login</div>`,
		forbidden: []string{"fixed", "position"},
		wanted:    []string{"login"},
	},
	{
		name:      "position sticky overlay",
		in:        `<div style="position:sticky;top:0">login</div>`,
		forbidden: []string{"sticky", "position"},
		wanted:    []string{"login"},
	},
	{
		name:      "position absolute overlay",
		in:        `<div style="position:absolute;top:0">login</div>`,
		forbidden: []string{"absolute", "position"},
		wanted:    []string{"login"},
	},
	{
		name:      "unquoted url td background attribute",
		in:        `<table><tr><td background=url(http://evil.example/t.gif)>cell</td></tr></table>`,
		forbidden: []string{"background", "url(", "evil.example"},
		wanted:    []string{"cell"},
	},
	{
		name:      "event handler attribute",
		in:        `<img src="https://example.com/a.png" onerror="alert(1)" alt="a">`,
		forbidden: []string{"onerror", "alert(1)"},
		wanted:    []string{`src="https://example.com/a.png"`, `alt="a"`},
	},
	{
		name:      "uppercase position fixed",
		in:        `<div style="POSITION:FIXED;top:0">login</div>`,
		forbidden: []string{"fixed", "FIXED", "position", "POSITION"},
		wanted:    []string{"login"},
	},
	{
		name:      "unclosed style element",
		in:        `<style>body{background:url(http://evil.example/bg.png)}<p>after</p>`,
		forbidden: []string{"<style", "url(", "evil.example"},
	},
	{
		name:      "math element with javascript link",
		in:        `<math><mtext><a href="javascript:alert(1)">x</a></mtext></math>tail`,
		forbidden: []string{"<math", "<mtext", "javascript", "href=", "alert(1)"},
		wanted:    []string{"tail"},
	},
	{
		name:      "meta refresh redirect",
		in:        `<meta http-equiv="refresh" content="0;url=https://evil.example/">`,
		forbidden: []string{"meta", "http-equiv", "refresh", "evil.example"},
	},
	{
		name:      "style block with url",
		in:        `<style>body{background:url(http://evil.example/bg.png)}</style><p>body text</p>`,
		forbidden: []string{"<style", "url(", "evil.example", "background"},
		wanted:    []string{"body text"},
	},
	{
		name:      "srcset and ping",
		in:        `<img src="https://example.com/a.png" srcset="http://evil.example/x.png 2x" alt="a"><a href="https://example.com/" ping="http://evil.example/p">x</a>`,
		forbidden: []string{"srcset", "ping=", "evil.example"},
		wanted:    []string{`src="https://example.com/a.png"`, `alt="a"`},
	},
	{
		// An email must not be able to inject its own http-equiv meta: a
		// CSP one could try to widen the frame policy, a refresh one could
		// navigate away. Both are stripped outright.
		name:      "meta http-equiv csp override",
		in:        `<meta http-equiv="Content-Security-Policy" content="default-src * 'unsafe-inline'">`,
		forbidden: []string{"meta", "http-equiv", "content-security-policy", "default-src"},
	},
	{
		name:      "meta refresh to javascript",
		in:        `<meta http-equiv="refresh" content="0;url=javascript:alert(1)">`,
		forbidden: []string{"meta", "http-equiv", "refresh", "javascript", "alert(1)"},
	},
	{
		name:      "mXSS noscript title breakout",
		in:        `<noscript><p title="</noscript><img src=x onerror=alert(1)>">`,
		forbidden: []string{"<img", "onerror", "alert(1)", "src=x"},
	},
	{
		name:      "mXSS form math mglyph",
		in:        `<form><math><mtext></form><form><mglyph><style></math><img src onerror=alert(1)>`,
		forbidden: []string{"<img", "onerror", "alert(1)", "<style", "<mglyph"},
	},
	{
		name:      "template with event handler",
		in:        `<template><img src=x onerror=alert(1)></template>`,
		forbidden: []string{"template", "<img", "onerror", "alert(1)"},
	},
	{
		name:      "iframe srcdoc script",
		in:        `<iframe srcdoc="<script>alert(1)</script>"></iframe>`,
		forbidden: []string{"iframe", "srcdoc", "<script", "alert(1)"},
	},
	{
		name:      "base href rewrite",
		in:        `<base href="https://evil.example/">`,
		forbidden: []string{"<base", "evil.example"},
	},
	{
		name:      "tab-obfuscated javascript href",
		in:        "<a href=\"jav&#x09;ascript:alert(1)\">click</a>",
		forbidden: []string{"javascript", "alert(1)", "href="},
		wanted:    []string{"click"},
	},
	{
		name:      "css escape url in background",
		in:        `<div style="background:u\72l(http://evil.example/x)">visible</div>`,
		forbidden: []string{"url(", "evil.example", "background", `u\72l`},
		wanted:    []string{"visible"},
	},
	{
		name:      "css cursor url primitive",
		in:        `<div style="cursor:url(http://evil.example/x),auto">visible</div>`,
		forbidden: []string{"cursor", "url(", "evil.example"},
		wanted:    []string{"visible"},
	},
	{
		name:      "css list-style-image url primitive",
		in:        `<div style="list-style-image:url(http://evil.example/x)">visible</div>`,
		forbidden: []string{"list-style-image", "url(", "evil.example"},
		wanted:    []string{"visible"},
	},
	{
		name:      "css mask-image url primitive",
		in:        `<div style="mask-image:url(http://evil.example/x)">visible</div>`,
		forbidden: []string{"mask-image", "url(", "evil.example"},
		wanted:    []string{"visible"},
	},
	{
		name:      "css border-image-source url primitive",
		in:        `<img src="https://example.com/a.png" style="border-image-source:url(http://evil.example/x)" alt="a">`,
		forbidden: []string{"border-image-source", "url(", "evil.example"},
		wanted:    []string{`src="https://example.com/a.png"`, `alt="a"`},
	},
	{
		name:      "css at-import inside style",
		in:        `<div style="color:red;@import url(http://evil.example/x)">visible</div>`,
		forbidden: []string{"@import", "url(", "evil.example"},
		wanted:    []string{"visible"},
	},
	{
		name:      "css expression legacy loader",
		in:        `<div style="width:expression(alert(1))">visible</div>`,
		forbidden: []string{"expression", "alert(1)"},
		wanted:    []string{"visible"},
	},
	{
		name:      "svg foreignObject event handler",
		in:        `<svg><foreignObject><body><img src=x onerror=alert(1)></body></foreignObject></svg>`,
		forbidden: []string{"<svg", "foreignobject", "<img", "onerror", "alert(1)"},
	},
	{
		name:      "math annotation-xml html handler",
		in:        `<math><annotation-xml encoding="text/html"><img src=x onerror=alert(1)></annotation-xml></math>`,
		forbidden: []string{"<math", "annotation-xml", "<img", "onerror", "alert(1)"},
	},
}

// TestHostileProbes feeds the raw sanitizer policy the bypass corpus above and
// asserts the unsafe constructs are gone and the message text survives.
func TestHostileProbes(t *testing.T) {
	for _, tt := range hostileProbes {
		t.Run(tt.name, func(t *testing.T) {
			out := sanitize(t, tt.in)
			assertNotContains(t, out, tt.forbidden...)
			assertContains(t, out, tt.wanted...)
		})
	}
}

// TestHostileProbesThroughRenderBody runs the same corpus through the real
// render path the message view uses: RenderBody's cid-aware policy, the
// remote-image rewrite, and the parse/re-render in resolveRemote. This covers
// the stages the raw bluemonday policy test (TestHostileProbes) does not, so a
// construct that only appears after the second parse is still caught. Only the
// forbidden substrings are asserted: under RemoteAsk a surviving remote image
// is rewritten to BlockedPlaceholder and its original URL is preserved in the
// inert data-blocked-src attribute, so a "wanted" URL belongs to the raw-policy
// test, not here.
func TestHostileProbesThroughRenderBody(t *testing.T) {
	for _, tt := range hostileProbes {
		t.Run(tt.name, func(t *testing.T) {
			out, _ := RenderBody(tt.in, nil, RemoteAsk, nil)
			assertNotContains(t, out, tt.forbidden...)
		})
	}
}

// TestSVGDescendantSurvivalDocumentedGap pins the known descendant-survival
// gap: bluemonday strips the disallowed <svg> container but keeps its allowed
// <img> child, so the remote image element survives sanitization. This is
// accepted for now because ticket 26's sandboxed render is the authoritative
// boundary — its iframe CSP names the request's own origin as the only img-src
// source and carries no data: token (MessageScopeCSP), which blocks the load,
// and the message view also rewrites remote images through
// sanitize.RenderBody. The assertion records current output so any policy
// change shows up as a visible test diff; it does not mean the markup is safe.
func TestSVGDescendantSurvivalDocumentedGap(t *testing.T) {
	const in = `<svg><img src="https://evil.example/t.png"></svg>`

	out := sanitize(t, in)

	assertNotContains(t, out, "<svg")
	assertContains(t, out, `<img src="https://evil.example/t.png">`)
}

// TestSVGDescendantSurvivalBlockedByRenderBody closes the loop on the gap
// above: the render path, not the raw policy, is what the message view uses, and
// under the default RemoteAsk policy RenderBody rewrites the surviving remote
// image to the same-origin placeholder, so the stripped-wrapper element can no
// longer load anything.
func TestSVGDescendantSurvivalBlockedByRenderBody(t *testing.T) {
	const in = `<svg><img src="https://evil.example/t.png"></svg>`

	out, blocked := RenderBody(in, nil, RemoteAsk, nil)

	if !blocked {
		t.Error("remote image inside the stripped <svg> wrapper was not reported blocked")
	}
	assertNotContains(t, out, `<img src="https://evil.example/t.png"`)
	assertContains(t, out, BlockedPlaceholder)
}

// TestBenignProbeSurvives is the control: the benign content in every probe
// above must still render after sanitization.
func TestBenignProbeSurvives(t *testing.T) {
	const in = `<html><head><title>Newsletter</title></head><body>
<table width="600" cellpadding="0" cellspacing="0" border="0">
  <tr><td style="color:#222;font-family:Arial,sans-serif;padding:8px">Hello, subscriber</td></tr>
</table>
<p>Read <a href="https://example.com/article">the article</a> or reply to
<a href="mailto:news@example.com">news@example.com</a>.</p>
<img src="https://example.com/hero.png" alt="Hero" width="600" height="300">
<center><font size="2" face="Arial" color="#888888">Unsubscribe</font></center>
</body></html>`

	out := sanitize(t, in)

	assertContains(t, out,
		"Hello, subscriber",
		`href="https://example.com/article"`,
		`href="mailto:news@example.com"`,
		`src="https://example.com/hero.png"`,
		`alt="Hero"`,
		"color: #222",
		"font-family: Arial,sans-serif",
		"padding: 8px",
		"Unsubscribe",
	)
}
