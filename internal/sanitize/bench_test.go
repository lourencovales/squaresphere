// Sanitize-throughput benchmarks for the message render path. They measure the
// two costs blueprint 5.5 names: sanitizing a message that is not cached, and
// serving one that is. See docs/benchmarks.md for the recorded numbers and the
// tuning knobs these exercise.
package sanitize

import "testing"

// marketingEmail is a representative marketing message body: a table layout,
// inline styles, a remote hero image and tracking pixel, a cid: inline image,
// headings, links and a paragraph of text. It is deliberately larger than a
// plain personal message so the benchmark reflects the heaviest realistic
// sanitize job rather than a best case.
const marketingEmail = `<!doctype html>
<html><head><title>Spring sale</title></head>
<body style="margin:0;padding:0;background:#f4f4f4">
<table width="600" cellpadding="0" cellspacing="0" style="width:600px;margin:0 auto;background:#ffffff">
<tr><td><img src="https://cdn.example.com/hero.png" width="600" height="240" alt="Spring sale"></td></tr>
<tr><td style="padding:24px;font-family:Helvetica,Arial,sans-serif;color:#222222">
<h1 style="font-size:28px;margin:0 0 16px 0">Everything must go</h1>
<p style="font-size:16px;line-height:1.5;margin:0 0 16px 0">
Our annual clearance is here. Save up to 50% across the whole store, on
brands you already love and a few you are about to. Offer ends Sunday.</p>
<p style="font-size:16px;line-height:1.5;margin:0 0 16px 0">
<a href="https://shop.example.com/sale" style="color:#0b5fff">Shop the sale</a> and use
code <strong>SPRING50</strong> at checkout.</p>
<table width="100%" cellpadding="0" cellspacing="0"><tr>
<td width="50%" style="padding:8px"><img src="cid:product-a@example.com" width="260" alt="Product A"></td>
<td width="50%" style="padding:8px"><img src="cid:product-b@example.com" width="260" alt="Product B"></td>
</tr></table>
<p style="font-size:13px;color:#888888">
You are receiving this because you signed up. <a href="https://shop.example.com/unsubscribe">Unsubscribe</a>.</p>
</td></tr>
</table>
<img src="https://track.example.com/open.gif" width="1" height="1" alt="">
</body></html>`

// benchmarkInlineCID maps the benchmark's cid references to IMAP section labels
// so the inline-image rewrite path is exercised, not skipped.
var benchmarkInlineCID = map[string]string{
	"product-a@example.com": "2.1",
	"product-b@example.com": "2.2",
}

// benchmarkPart resolves an IMAP section label to a same-origin part URL, as the
// server's render path does.
func benchmarkPart(section string) string {
	return "/mail/message/part?folder=INBOX&uid=1&section=" + section
}

// BenchmarkRenderBody measures the uncached sanitize cost: policy sanitize plus
// the remote/inline image rewrite, with no cache in front. This is the "typical
// marketing email" throughput blueprint 5.5 caps at 10ms.
func BenchmarkRenderBody(b *testing.B) {
	for b.Loop() {
		RenderBody(marketingEmail, benchmarkInlineCID, RemoteAsk, benchmarkPart)
	}
}

// BenchmarkRenderCacheHit measures the served-from-cache cost: a render already
// present under the key, so RenderBody is not run. The gap against
// BenchmarkRenderBody is the cache's payoff.
func BenchmarkRenderCacheHit(b *testing.B) {
	c := NewRenderCache(0, 0)
	// Warm the entry outside the loop so the measured path is the hit only.
	c.Render("bench", marketingEmail, benchmarkInlineCID, RemoteAsk, benchmarkPart)
	for b.Loop() {
		c.Render("bench", marketingEmail, benchmarkInlineCID, RemoteAsk, benchmarkPart)
	}
}
