package sanitize

import (
	"regexp"
	"strings"
	"testing"
)

// partURL is a stand-in for the server's same-origin part URL builder.
func partURL(section string) string {
	return "/mail/message/part?folder=INBOX&uid=7&section=" + section
}

// TestRenderBodyBlocksRemoteImagesByDefault proves the core guarantee: under the
// default policy a remote http(s) image is rewritten to the placeholder and its
// original URL survives only as data, so no browser can fetch it as a load path.
func TestRenderBodyBlocksRemoteImagesByDefault(t *testing.T) {
	const in = `<p>hi</p><img src="https://tracker.example/p.gif" alt="pixel" width="1" height="1">`

	out, blocked := RenderBody(in, nil, RemoteAsk, partURL)

	if !blocked {
		t.Errorf("RenderBody reported no blocked remote image for %q", in)
	}
	if !strings.Contains(out, `src="`+BlockedPlaceholder+`"`) {
		t.Errorf("blocked image missing placeholder src:\n%s", out)
	}
	if !strings.Contains(out, `data-blocked-src="https://tracker.example/p.gif"`) {
		t.Errorf("blocked image did not remember its original URL:\n%s", out)
	}
	assertNoRemoteLoad(t, out)
}

// TestRenderBodyAllowKeepsRemoteImages pins RemoteAllow: the image loads, and it
// is marked loading=lazy so a long message defers it.
func TestRenderBodyAllowKeepsRemoteImages(t *testing.T) {
	const in = `<img src="https://cdn.example/logo.png" alt="logo">`

	out, blocked := RenderBody(in, nil, RemoteAllow, partURL)

	if blocked {
		t.Errorf("RemoteAllow reported a blocked image:\n%s", out)
	}
	if !strings.Contains(out, `src="https://cdn.example/logo.png"`) {
		t.Errorf("RemoteAllow dropped the remote image:\n%s", out)
	}
	if !strings.Contains(out, `loading="lazy"`) {
		t.Errorf("allowed image missing loading=lazy:\n%s", out)
	}
}

// TestRenderBodyNeverBlocksWithoutADataHint confirms RemoteNever blocks exactly
// like RemoteAsk (the caller decides not to offer the banner).
func TestRenderBodyNeverBlocksWithoutADataHint(t *testing.T) {
	const in = `<img src="http://remote.example/a.png">`

	out, blocked := RenderBody(in, nil, RemoteNever, partURL)

	if !blocked {
		t.Errorf("RemoteNever did not report a blocked image:\n%s", out)
	}
	assertNoRemoteLoad(t, out)
	if !strings.Contains(out, `data-blocked-src="http://remote.example/a.png"`) {
		t.Errorf("RemoteNever did not remember the original URL:\n%s", out)
	}
}

// TestRenderBodyResolvesCIDToInternalURL proves an inline cid image resolves to
// a same-origin part URL and never to a network location.
func TestRenderBodyResolvesCIDToInternalURL(t *testing.T) {
	const in = `<img src="cid:logo@example" alt="inline logo">`
	inline := map[string]string{"logo@example": "2"}

	out, blocked := RenderBody(in, inline, RemoteAsk, partURL)

	if blocked {
		t.Errorf("a resolved inline image was reported blocked:\n%s", out)
	}
	want := `src="/mail/message/part?folder=INBOX&amp;uid=7&amp;section=2"`
	if !strings.Contains(out, want) {
		t.Errorf("cid did not resolve to the internal part URL %q:\n%s", want, out)
	}
	assertNoRemoteLoad(t, out)
}

// TestRenderBodyStripsCIDFromNonImages proves the cid: scheme is confined to
// <img src>: a cid: anchor must not survive sanitization, while the image is
// still resolved.
func TestRenderBodyStripsCIDFromNonImages(t *testing.T) {
	const in = `<a href="cid:logo@example">click</a><img src="cid:logo@example" alt="inline">`
	inline := map[string]string{"logo@example": "2"}

	out, _ := RenderBody(in, inline, RemoteAsk, partURL)

	if strings.Contains(out, `href="cid:`) || strings.Contains(out, "cid:logo@example") {
		t.Errorf("a cid: reference survived on a non-image element:\n%s", out)
	}
	if !strings.Contains(out, `src="/mail/message/part?folder=INBOX&amp;uid=7&amp;section=2"`) {
		t.Errorf("the inline image did not resolve:\n%s", out)
	}
}

// TestRenderBodyUnknownCIDIsBlocked keeps a dangling cid from rendering a
// broken or, worse, a remote image.
func TestRenderBodyUnknownCIDIsBlocked(t *testing.T) {
	out, _ := RenderBody(`<img src="cid:missing@example">`, map[string]string{}, RemoteAsk, partURL)

	assertNoRemoteLoad(t, out)
	if !strings.Contains(out, `src="`+BlockedPlaceholder+`"`) {
		t.Errorf("unknown cid did not fall back to the placeholder:\n%s", out)
	}
}

// TestRenderBodyRefusesOffOriginPartURL defends the same-origin guarantee: a
// part URL builder that returns a network URL must not become a load path.
func TestRenderBodyRefusesOffOriginPartURL(t *testing.T) {
	inline := map[string]string{"logo@example": "2"}
	out, _ := RenderBody(`<img src="cid:logo@example">`, inline, RemoteAllow,
		func(string) string { return "https://evil.example/x.png" })

	assertNoRemoteLoad(t, out)
	if !strings.Contains(out, `src="`+BlockedPlaceholder+`"`) {
		t.Errorf("off-origin part URL was not blocked:\n%s", out)
	}
}

// TestRenderBodyStripsSrcset proves a remote srcset cannot smuggle a second
// load past an allowed src.
func TestRenderBodyStripsSrcset(t *testing.T) {
	const in = `<img src="https://cdn.example/a.png" srcset="https://cdn.example/a.png 2x" alt="a">`

	out, _ := RenderBody(in, nil, RemoteAllow, partURL)

	if strings.Contains(out, "srcset") {
		t.Errorf("srcset survived the rewrite:\n%s", out)
	}
}

// remoteLoadAttr matches an actual img src attribute pointing at http/https. It
// deliberately does not match data-blocked-src, whose value is inert data.
var remoteLoadAttr = regexp.MustCompile(`(?i)(?:^|[\s"'>])src\s*=\s*['"]?https?:`)

// assertNoRemoteLoad fails when out carries an http/https img src, which a
// browser would fetch.
func assertNoRemoteLoad(t *testing.T, out string) {
	t.Helper()
	if m := remoteLoadAttr.FindString(out); m != "" {
		t.Errorf("output still has a remote image load %q:\n%s", m, out)
	}
}
