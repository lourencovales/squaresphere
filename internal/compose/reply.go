package compose

import (
	"html"
	"net/mail"
	"strings"
	"time"

	"github.com/jaytaylor/html2text"

	"git.assilvestrar.club/lourenco/squaresphere/internal/sanitize"
)

// ReplyTarget is the original-message material a reply or forward is built
// from. It mirrors the fields internal/mailparse exposes. Reply-To and
// References are carried so the builder honours them the moment the open seam
// supplies them; until mailparse.Header carries Reply-To and the full
// References chain, the server passes no Reply-To and References is the
// original Message-ID alone.
type ReplyTarget struct {
	From       []*mail.Address
	ReplyTo    []*mail.Address
	To         []*mail.Address
	Cc         []*mail.Address
	Subject    string
	Date       time.Time
	MessageID  string
	References []string
	// Text and HTML are the original bodies, decoded and free of transport
	// encoding: the plain part and the raw HTML part.
	Text string
	HTML string
}

// Reply builds a reply Message: To is the original Reply-To or From, Cc is
// empty unless all is set (reply-all, which copies original To and Cc minus
// self), the subject is prefixed "Re: " once, the body quotes the original, and
// In-Reply-To and References thread it to the original. self is the account's
// own address, excluded from a reply-all's Cc.
func Reply(self string, orig ReplyTarget, all bool) *Message {
	to := replyRecipients(orig)
	msg := &Message{
		To:      to,
		Subject: ReplySubject(orig.Subject),
		Headers: threadingHeaders(orig.MessageID, orig.References),
	}
	if all {
		msg.Cc = replyAllCc(self, orig, to)
	}
	msg.Text, msg.HTML = quotedBody(replyAttribution(orig), orig)
	return msg
}

// Forward builds a forward Message: no recipients are prefilled, the subject is
// prefixed "Fwd: " once, and the body carries the original header block and
// quoted body. A forward starts a new thread, so it sets no threading headers.
func Forward(orig ReplyTarget) *Message {
	msg := &Message{Subject: ForwardSubject(orig.Subject)}
	msg.Text, msg.HTML = quotedBody(forwardAttribution(orig), orig)
	return msg
}

// ReplySubject returns subject prefixed "Re: " without double-prefixing: any
// existing Re:/Fwd:/Fw: prefixes are stripped first.
func ReplySubject(subject string) string { return normalizeSubject(subject, "Re:") }

// ForwardSubject returns subject prefixed "Fwd: " without double-prefixing.
func ForwardSubject(subject string) string { return normalizeSubject(subject, "Fwd:") }

// subjectPrefixes are the case-insensitive prefixes stripped before a reply or
// forward prefix is added, so a message is never prefixed twice.
var subjectPrefixes = []string{"re:", "fwd:", "fw:"}

// normalizeSubject strips every leading Re:/Fwd:/Fw: prefix and prepends prefix.
// An empty subject yields just the prefix.
func normalizeSubject(subject, prefix string) string {
	base := stripSubjectPrefixes(strings.TrimSpace(subject))
	if base == "" {
		return prefix
	}
	return prefix + " " + base
}

// stripSubjectPrefixes removes leading subject prefixes until none remains.
func stripSubjectPrefixes(subject string) string {
	for {
		rest, ok := cutSubjectPrefix(subject)
		if !ok {
			return subject
		}
		subject = strings.TrimSpace(rest)
	}
}

// cutSubjectPrefix removes one leading subject prefix, reporting whether one was
// present. Matching is case-insensitive on the ASCII prefixes.
func cutSubjectPrefix(subject string) (string, bool) {
	lower := strings.ToLower(subject)
	for _, p := range subjectPrefixes {
		if strings.HasPrefix(lower, p) {
			return subject[len(p):], true
		}
	}
	return "", false
}

// replyRecipients picks the reply To: the original Reply-To when present, else
// its From.
func replyRecipients(orig ReplyTarget) []*mail.Address {
	if len(orig.ReplyTo) > 0 {
		return orig.ReplyTo
	}
	return orig.From
}

// replyAllCc collects a reply-all's Cc: the original To and Cc, minus self and
// minus anyone already on To, deduplicated by bare address.
func replyAllCc(self string, orig ReplyTarget, to []*mail.Address) []*mail.Address {
	seen := map[string]bool{strings.ToLower(strings.TrimSpace(self)): true}
	for _, a := range to {
		if a != nil {
			seen[strings.ToLower(strings.TrimSpace(a.Address))] = true
		}
	}
	var cc []*mail.Address
	for _, group := range [][]*mail.Address{orig.To, orig.Cc} {
		for _, a := range group {
			if a == nil {
				continue
			}
			key := strings.ToLower(strings.TrimSpace(a.Address))
			if key == "" || seen[key] {
				continue
			}
			seen[key] = true
			cc = append(cc, a)
		}
	}
	return cc
}

// threadingHeaders returns the In-Reply-To and References fields that thread a
// reply to ident: In-Reply-To is ident, References is the original chain with
// ident appended per RFC 5322. An empty ident yields no fields.
func threadingHeaders(ident string, refs []string) []HeaderField {
	ident = strings.TrimSpace(ident)
	if ident == "" {
		return nil
	}
	tag := "<" + ident + ">"
	chain := make([]string, 0, len(refs)+1)
	for _, r := range refs {
		if r = strings.TrimSpace(r); r != "" {
			chain = append(chain, "<"+r+">")
		}
	}
	chain = append(chain, tag)
	return []HeaderField{
		{Key: "In-Reply-To", Value: tag},
		{Key: "References", Value: strings.Join(chain, " ")},
	}
}

// replyAttribution is the line above a quoted reply body, e.g.
// "On Mon, 02 Jan 2006 15:04:05 +0000, Name <addr> wrote:".
func replyAttribution(orig ReplyTarget) string {
	who := addressText(orig.From)
	if who == "" {
		who = "someone"
	}
	if orig.Date.IsZero() {
		return who + " wrote:"
	}
	return "On " + orig.Date.Format(time.RFC1123Z) + ", " + who + " wrote:"
}

// forwardAttribution is the header block a forward puts above the quoted body.
func forwardAttribution(orig ReplyTarget) string {
	var b strings.Builder
	b.WriteString("---------- Forwarded message ----------")
	for _, field := range []struct {
		label string
		value string
	}{
		{"From", addressText(orig.From)},
		{"To", addressText(orig.To)},
		{"Cc", addressText(orig.Cc)},
		{"Subject", orig.Subject},
	} {
		if field.value != "" {
			b.WriteString("\n" + field.label + ": " + field.value)
		}
	}
	if !orig.Date.IsZero() {
		b.WriteString("\nDate: " + orig.Date.Format(time.RFC1123Z))
	}
	return b.String()
}

// quotedBody returns the attribution plus the quoted original as a plain/HTML
// pair. A plain part is always produced from the original's plain body, or a
// text rendering when only HTML exists; an HTML part is produced only when the
// original carried HTML, per ADR-0008's preference for a plain alternative. The
// HTML quote is sanitized (sanitize.QuoteBody) before it is wrapped, so the
// original's markup cannot ride out to the reply's recipients under the user's
// identity; the plain rendering is text and needs no scrubbing.
func quotedBody(attribution string, orig ReplyTarget) (string, string) {
	plain := orig.Text
	if plain == "" && orig.HTML != "" {
		plain = htmlToText(orig.HTML)
	}

	var text strings.Builder
	text.WriteString(attribution)
	if plain != "" {
		text.WriteString("\n")
		text.WriteString(quoteText(plain))
	}

	var htmlBody string
	if orig.HTML != "" {
		htmlBody = "<p>" + lineBreaks(html.EscapeString(attribution)) + "</p>\n" +
			"<blockquote>\n" + sanitize.QuoteBody(orig.HTML) + "\n</blockquote>\n"
	}
	return text.String(), htmlBody
}

// quoteText prefixes each line with "> " so a plain reply is recognisable as a
// quote; an empty line becomes a bare ">".
func quoteText(s string) string {
	s = strings.TrimRight(s, "\r\n")
	if s == "" {
		return ">"
	}
	lines := strings.Split(s, "\n")
	var b strings.Builder
	for i, line := range lines {
		if i > 0 {
			b.WriteByte('\n')
		}
		line = strings.TrimSuffix(line, "\r")
		if line == "" {
			b.WriteByte('>')
			continue
		}
		b.WriteString("> ")
		b.WriteString(line)
	}
	return b.String()
}

// htmlToText renders an HTML body as plain text, returning an empty string when
// the document is malformed.
func htmlToText(body string) string {
	text, err := html2text.FromString(body)
	if err != nil {
		return ""
	}
	return text
}

// addressText renders an address list as "Name <addr>", joined by commas.
func addressText(addrs []*mail.Address) string {
	parts := make([]string, 0, len(addrs))
	for _, a := range addrs {
		if a != nil {
			parts = append(parts, a.String())
		}
	}
	return strings.Join(parts, ", ")
}

// lineBreaks turns newlines into <br> so an escaped, multi-line block keeps its
// line structure in HTML.
func lineBreaks(s string) string {
	return strings.ReplaceAll(s, "\n", "<br>\n")
}
