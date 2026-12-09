// Quoted reply and forward bodies. A reply re-emits the original message's HTML
// inside a <blockquote> under the user's own identity, so the quote is a second
// email-sanitization surface: whatever survives it is sent to third parties,
// beyond the reach of the reader's own RemoteAsk handling.

package sanitize

import (
	"strings"

	"golang.org/x/net/html"
)

// quotePolicy is the email policy quoted bodies are reduced with. It is built
// once, like emailPolicy and cidPolicy, and shared read-only.
var quotePolicy = buildEmailPolicy()

// QuoteBody sanitizes an original message's HTML for quoting in a reply or
// forward, returning the fragment to wrap in a <blockquote>.
//
// The markup goes through the shared email policy — so script, event handlers,
// javascript: URLs, <style> and the CSS url() primitives are gone — and every
// <img> is then removed. A quote can carry no working image: a cid: reference
// points at a part the reply does not attach, and a remote src is a tracking
// pixel or a phishing asset loaded by every recipient of the reply, the
// laundering vector Squaresphere's own reader deliberately blocks. Removing
// images is right for a quote, and it is also the one thing the policy alone
// cannot express.
//
// The image pass is a post-pass over the sanitized fragment rather than a policy
// setting because bluemonday v1.0.27 exposes no element-removal API: there is no
// DisallowElements, and SkipElementsContent cannot drop an element the UGC base
// already allows. Do not "simplify" it back into a policy call.
func QuoteBody(doc string) string {
	return stripImgElements(quotePolicy.Sanitize(doc))
}

// stripImgElements copies doc without its <img> tags. It tokenizes rather than
// re-parses, so the rest of the already-sanitized fragment is reproduced
// byte-for-byte. Tokenizing sanitized HTML cannot fail: an unterminated document
// simply ends the stream, and the tokens seen so far are copied.
func stripImgElements(doc string) string {
	var b strings.Builder
	b.Grow(len(doc))
	tok := html.NewTokenizer(strings.NewReader(doc))
	for {
		switch tok.Next() {
		case html.ErrorToken:
			return b.String()
		case html.StartTagToken, html.SelfClosingTagToken, html.EndTagToken:
			if name, _ := tok.TagName(); string(name) == "img" {
				continue
			}
		}
		b.Write(tok.Raw())
	}
}
