package mailparse

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"net/mail"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/emersion/go-message"
	gomail "github.com/emersion/go-message/mail"
)

// Parse reads a complete RFC 822 message from r with a streaming walk and
// returns its model. Parts are visited in document order; the body of the first
// text/plain and first text/html part are captured, matching ADR-0008's plain
// preference without assuming part order. Any one part's decode failure is
// collected in Message.Errors rather than aborting the parse.
func Parse(r io.Reader, opts Options) (*Message, error) {
	limit := maxPartBytes(opts.MaxPartBytes)

	mr, err := gomail.CreateReader(r)
	if mr == nil {
		return nil, fmt.Errorf("mailparse: read message: %w", err)
	}
	defer mr.Close()

	m := &Message{Header: headerFromGetter(mr.Header.Get), InlineCID: map[string]string{}}
	if err != nil && !message.IsUnknownCharset(err) && !message.IsUnknownEncoding(err) {
		m.Errors = append(m.Errors, PartError{Err: err})
	}

	var plainSet, htmlSet bool
	section := 0
	for {
		part, perr := mr.NextPart()
		if perr != nil && !message.IsUnknownCharset(perr) && !message.IsUnknownEncoding(perr) {
			if errors.Is(perr, io.EOF) {
				break
			}
			m.Errors = append(m.Errors, PartError{Err: perr})
			break
		}
		if part == nil {
			break
		}
		section++

		mediaType, _ := contentType(part.Header)
		contentID := cleanContentID(part.Header.Get("Content-ID"))
		_, inline := part.Header.(*gomail.InlineHeader)

		switch {
		case inline && strings.EqualFold(mediaType, "text/plain"):
			text, truncated, rerr := readBounded(part.Body, limit)
			text = repairUTF8(text)
			if !plainSet {
				m.Plain, plainSet = text, true
			}
			m.PlainTruncated = m.PlainTruncated || truncated
			if rerr != nil {
				m.Errors = append(m.Errors, PartError{Section: []int{section}, Err: rerr})
			}
		case inline && strings.EqualFold(mediaType, "text/html"):
			text, truncated, rerr := readBounded(part.Body, limit)
			text = repairUTF8(text)
			if !htmlSet {
				m.HTML, htmlSet = text, true
			}
			m.HTMLTruncated = m.HTMLTruncated || truncated
			if rerr != nil {
				m.Errors = append(m.Errors, PartError{Section: []int{section}, Err: rerr})
			}
		default:
			m.Attachments = append(m.Attachments, Attachment{
				Section:     []int{section},
				Filename:    filename(part.Header),
				ContentType: mediaType,
				Disposition: disposition(part.Header),
				Inline:      inline,
				ContentID:   contentID,
			})
			if contentID != "" {
				m.InlineCID[contentID] = strconv.Itoa(section)
			}
			// Drain the attachment so the walk can reach the next part without
			// buffering it: the bytes are discarded, not held.
			if _, err := io.Copy(io.Discard, part.Body); err != nil {
				m.Errors = append(m.Errors, PartError{Section: []int{section}, Err: err})
			}
		}
	}
	m.Truncated = m.PlainTruncated || m.HTMLTruncated
	return m, nil
}

// Open builds a model from the pieces an IMAP open fetch returns: the raw
// header block, the fetched inline text parts and the BODYSTRUCTURE-derived
// attachment metadata. Each text part is decoded as it is read, so the whole
// message is never buffered.
func Open(in Input) (*Message, error) {
	limit := maxPartBytes(in.MaxPartBytes)

	hdr, err := headerFromRaw(in.Header)
	if err != nil {
		return nil, err
	}
	m := &Message{Header: hdr, Attachments: in.Attachments, InlineCID: in.InlineCID}
	if m.InlineCID == nil {
		m.InlineCID = map[string]string{}
	}

	var plainSet, htmlSet bool
	for _, p := range in.Parts {
		text, decodedTrunc, perr := decodeTextPart(p, limit)
		truncated := p.Truncated || decodedTrunc
		// RFC 5322 defaults a part with no Content-Type to text/plain.
		mediaType := strings.ToLower(p.MediaType)
		if mediaType == "" {
			mediaType = "text/plain"
		}
		switch mediaType {
		case "text/plain":
			if !plainSet {
				m.Plain, plainSet = text, true
			}
			m.PlainTruncated = m.PlainTruncated || truncated
		case "text/html":
			if !htmlSet {
				m.HTML, htmlSet = text, true
			}
			m.HTMLTruncated = m.HTMLTruncated || truncated
		}
		if perr != nil {
			m.Errors = append(m.Errors, PartError{Section: slices.Clone(p.Section), Err: perr})
		}
	}
	m.Truncated = m.PlainTruncated || m.HTMLTruncated
	return m, nil
}

// decodeTextPart decodes one fetched text part. The part's MIME metadata from
// BODYSTRUCTURE is reattached so go-message's reader can undo the transfer
// encoding and charset, exactly as it would for a part read from a full
// message.
func decodeTextPart(p TextPart, limit int64) (string, bool, error) {
	var hdr strings.Builder
	hdr.WriteString("Content-Type: ")
	hdr.WriteString(contentTypeValue(p.MediaType, p.Charset))
	hdr.WriteString("\r\n")
	if p.Encoding != "" {
		hdr.WriteString("Content-Transfer-Encoding: ")
		hdr.WriteString(p.Encoding)
		hdr.WriteString("\r\n")
	}
	hdr.WriteString("\r\n")

	mr, err := gomail.CreateReader(io.MultiReader(strings.NewReader(hdr.String()), bytes.NewReader(p.Bytes)))
	if mr == nil {
		return "", false, err
	}
	defer mr.Close()

	part, perr := mr.NextPart()
	if part == nil {
		if perr == nil || errors.Is(perr, io.EOF) {
			return "", false, err
		}
		return "", false, perr
	}
	text, truncated, rerr := readBounded(part.Body, limit)
	if rerr == nil {
		rerr = perr
	}
	if rerr == nil {
		rerr = err
	}
	return repairUTF8(text), truncated, rerr
}

// readBounded reads at most limit bytes from r, reporting whether more remained.
func readBounded(r io.Reader, limit int64) (string, bool, error) {
	data, err := io.ReadAll(io.LimitReader(r, limit+1))
	truncated := int64(len(data)) > limit
	if truncated {
		data = data[:limit]
	}
	return string(data), truncated, err
}

// maxPartBytes defaults a non-positive cap to DefaultMaxPartBytes.
func maxPartBytes(limit int64) int64 {
	if limit <= 0 {
		return DefaultMaxPartBytes
	}
	return limit
}

// headerFromRaw parses a raw header block into a decoded Header. A block
// already terminated by a blank line is accepted; otherwise one is appended so
// net/mail sees a complete header.
func headerFromRaw(raw []byte) (Header, error) {
	if len(bytes.TrimSpace(raw)) == 0 {
		return Header{}, nil
	}
	msg, err := mail.ReadMessage(bytes.NewReader(ensureHeaderTerminated(raw)))
	if err != nil {
		return Header{}, fmt.Errorf("mailparse: read header: %w", err)
	}
	return headerFromGetter(msg.Header.Get), nil
}

// ensureHeaderTerminated appends the blank line net/mail requires when the raw
// header block does not already end at one.
func ensureHeaderTerminated(raw []byte) []byte {
	trimmed := bytes.TrimRight(raw, "\r\n")
	return append(slices.Clone(trimmed), '\r', '\n', '\r', '\n')
}

// headerFromGetter decodes the header fields every message renders.
func headerFromGetter(get func(string) string) Header {
	return Header{
		Subject:   decodeWords(get("Subject")),
		From:      parseAddresses(get("From")),
		To:        parseAddresses(get("To")),
		Cc:        parseAddresses(get("Cc")),
		Date:      parseDate(get("Date")),
		MessageID: firstMessageID(get("Message-ID")),
	}
}

// decodeWords decodes RFC 2047 encoded words through the charset fallback
// chain, keeping a structurally malformed word verbatim rather than dropping
// the header. Non-encoded bytes are repaired to UTF-8, so a Latin-1 header with
// no encoded words still renders.
func decodeWords(s string) string {
	if s == "" {
		return ""
	}
	decoded, err := wordDecoder.DecodeHeader(s)
	if err != nil {
		decoded = s
	}
	return repairUTF8(decoded)
}

// parseAddresses parses and decodes one address header, returning nil when the
// header is absent or unparseable.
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
		out = append(out, Address{Name: repairUTF8(a.Name), Mailbox: mailbox, Host: host})
	}
	return out
}

// parseDate parses a Date header, returning the zero time when it is absent or
// malformed.
func parseDate(s string) time.Time {
	if s == "" {
		return time.Time{}
	}
	t, err := mail.ParseDate(s)
	if err != nil {
		return time.Time{}
	}
	return t
}

// firstMessageID returns s with the angle brackets stripped.
func firstMessageID(s string) string {
	s = strings.TrimSpace(s)
	if start := strings.IndexByte(s, '<'); start >= 0 {
		if end := strings.IndexByte(s[start:], '>'); end > 0 {
			return s[start+1 : start+end]
		}
	}
	return s
}

// contentIDer and contentDispositioner are the header methods shared by
// go-message's inline and attachment headers.
type contentTyper interface {
	ContentType() (string, map[string]string, error)
	ContentDisposition() (string, map[string]string, error)
}

// contentType returns the part's media type, defaulting to text/plain as
// go-message's Header.ContentType does.
func contentType(h interface{ Get(string) string }) (string, map[string]string) {
	ct, ok := h.(contentTyper)
	if !ok {
		return "", nil
	}
	mediaType, params, err := ct.ContentType()
	if err != nil || mediaType == "" {
		return "", params
	}
	return mediaType, params
}

// disposition returns the part's Content-Disposition value, or "".
func disposition(h interface{ Get(string) string }) string {
	ct, ok := h.(contentTyper)
	if !ok {
		return ""
	}
	disp, _, _ := ct.ContentDisposition()
	return disp
}

// filename returns the part's decoded filename from Content-Disposition, then
// Content-Type's name parameter.
func filename(h interface{ Get(string) string }) string {
	ct, ok := h.(contentTyper)
	if !ok {
		return ""
	}
	if _, params, err := ct.ContentDisposition(); err == nil {
		if name := params["filename"]; name != "" {
			return decodeWords(name)
		}
	}
	if _, params, _ := ct.ContentType(); params != nil {
		return decodeWords(params["name"])
	}
	return ""
}

// cleanContentID strips the angle brackets RFC 2392 requires around a
// Content-ID.
func cleanContentID(id string) string {
	return strings.Trim(id, "<>")
}

// contentTypeValue renders a synthetic Content-Type header value: the media
// type with its charset when known, defaulting to text/plain.
func contentTypeValue(mediaType, charsetName string) string {
	if mediaType == "" {
		mediaType = "text/plain"
	}
	if charsetName == "" {
		return mediaType
	}
	return mediaType + "; charset=" + charsetName
}

// sectionLabel renders an IMAP part path as the dotted section string, e.g.
// [1, 3] -> "1.3".
func sectionLabel(path []int) string {
	var b strings.Builder
	for i, n := range path {
		if i > 0 {
			b.WriteByte('.')
		}
		b.WriteString(strconv.Itoa(n))
	}
	return b.String()
}
