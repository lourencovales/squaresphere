package mailparse

import (
	"net/mail"
	"net/textproto"
	"strings"
	"time"
)

// sanitizeHeaderValue removes CR and LF from a decoded header value. It is the
// last gate before a value is stored in the model, so a crafted encoded-word
// (or a folded field that survived unfolding) can never carry a line break into
// a stored or rendered value — the header-injection class behind CVE-2024-6923.
// A run of CR/LF collapses to a single space so neighbouring words stay apart.
func sanitizeHeaderValue(s string) string {
	if !strings.ContainsAny(s, "\r\n") {
		return s
	}
	var b strings.Builder
	b.Grow(len(s))
	pendingSpace := false
	for _, r := range s {
		if r == '\r' || r == '\n' {
			pendingSpace = true
			continue
		}
		if pendingSpace {
			b.WriteByte(' ')
			pendingSpace = false
		}
		b.WriteRune(r)
	}
	return b.String()
}

// headerFromMailHeader decodes the header fields every message renders. Folded
// fields are already unfolded by net/mail; duplicate fields are normalized per
// field: the first value wins for the singletons (Subject, Date, Message-ID,
// From), while the address lists (To, Cc) join every value so a sender that
// split them across headers is not truncated.
func headerFromMailHeader(h mail.Header) Header {
	return Header{
		Subject:    decodeWords(firstHeader(h, "Subject")),
		From:       parseAddresses(firstHeader(h, "From")),
		To:         parseAddresses(joinHeader(h, "To")),
		Cc:         parseAddresses(joinHeader(h, "Cc")),
		Date:       parseDate(firstHeader(h, "Date")),
		MessageID:  firstMessageID(firstHeader(h, "Message-ID")),
		ReplyTo:    parseAddresses(joinHeader(h, "Reply-To")),
		References: messageIDs(firstHeader(h, "References")),
	}
}

// firstHeader returns the first value of a header field, unfolded by net/mail.
func firstHeader(h mail.Header, key string) string {
	return h.Get(key)
}

// joinHeader returns every value of a header field joined by ", ".
func joinHeader(h mail.Header, key string) string {
	return strings.Join(textproto.MIMEHeader(h).Values(key), ", ")
}

// decodeWords decodes RFC 2047 encoded words through the charset fallback
// chain, keeping a structurally malformed word verbatim rather than dropping
// the header. The decoded value is repaired to UTF-8 and CR/LF-sanitized, so a
// word that decodes to a newline cannot inject a field.
func decodeWords(s string) string {
	if s == "" {
		return ""
	}
	decoded, err := wordDecoder.DecodeHeader(s)
	if err != nil {
		decoded = s
	}
	return sanitizeHeaderValue(repairUTF8(decoded))
}

// parseAddresses parses and decodes one address header, returning nil when the
// header is absent or unparseable. Display names and the addr-spec are both
// CR/LF-sanitized.
func parseAddresses(raw string) []Address {
	if raw == "" {
		return nil
	}
	parser := &mail.AddressParser{WordDecoder: wordDecoder}
	addrs, err := parser.ParseList(raw)
	if err != nil {
		return nil
	}
	out := make([]Address, 0, len(addrs))
	for _, a := range addrs {
		mailbox, host, _ := strings.Cut(a.Address, "@")
		out = append(out, Address{
			Name:    sanitizeHeaderValue(repairUTF8(a.Name)),
			Mailbox: sanitizeHeaderValue(mailbox),
			Host:    sanitizeHeaderValue(host),
		})
	}
	return out
}

// parseDate parses a Date header, returning the zero time when it is absent or
// malformed.
func parseDate(s string) time.Time {
	s = sanitizeHeaderValue(s)
	if s == "" {
		return time.Time{}
	}
	t, err := mail.ParseDate(s)
	if err != nil {
		return time.Time{}
	}
	return t
}

// firstMessageID returns the first Message-ID with the angle brackets stripped.
func firstMessageID(s string) string {
	s = sanitizeHeaderValue(strings.TrimSpace(s))
	if start := strings.IndexByte(s, '<'); start >= 0 {
		if end := strings.IndexByte(s[start:], '>'); end > 0 {
			return s[start+1 : start+end]
		}
	}
	return s
}

// messageIDs splits a References or Message-ID value into bare message
// identifiers, matching the envelope cache's threading vocabulary. The value is
// CR/LF-sanitized first so a crafted header cannot carry a newline through.
func messageIDs(s string) []string {
	s = sanitizeHeaderValue(strings.TrimSpace(s))
	if s == "" {
		return nil
	}
	var ids []string
	for id := range strings.FieldsSeq(s) {
		ids = append(ids, firstMessageID(id))
	}
	return ids
}

// cleanContentID strips the angle brackets RFC 2392 requires around a
// Content-ID and CR/LF-sanitizes the remainder.
func cleanContentID(id string) string {
	return sanitizeHeaderValue(strings.Trim(id, "<>"))
}
