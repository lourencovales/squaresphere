package mailparse

import (
	"bufio"
	"bytes"
	"errors"
	"fmt"
	"io"
	"net/mail"
	"strconv"
	"strings"
)

// Parse reads a complete RFC 822 message from r with a streaming walk and
// returns its model. Nested multiparts are walked depth-first in document
// order: within a multipart/alternative the first text/plain wins (ADR-0008),
// falling back to the last renderable part only when no plain sibling exists;
// multipart/related and arbitrary nesting are handled the same way. Any one
// part's decode failure is collected in Message.Errors rather than aborting.
func Parse(r io.Reader, opts Options) (*Message, error) {
	msg, err := mail.ReadMessage(bufio.NewReader(r))
	if err != nil {
		return nil, fmt.Errorf("mailparse: read message: %w", err)
	}

	m := &Message{Header: headerFromMailHeader(msg.Header), InlineCID: map[string]string{}}
	res := (&walker{limit: maxPartBytes(opts.MaxPartBytes)}).walk(msg.Header, msg.Body, nil, 0)
	res.apply(m)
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
	m := &Message{Header: hdr, Attachments: sanitizeAttachments(in.Attachments), InlineCID: sanitizeInlineCID(in.InlineCID)}
	if m.InlineCID == nil {
		m.InlineCID = map[string]string{}
	}

	var plainSet, htmlSet, calendarTrunc bool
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
		case "text/calendar":
			if p.Method != "" {
				m.Calendars = append(m.Calendars, CalendarPart{
					Method:    p.Method,
					Component: p.Component,
					Data:      []byte(text),
				})
				calendarTrunc = calendarTrunc || truncated
			}
		}
		if perr != nil {
			m.Errors = append(m.Errors, PartError{Section: append([]int(nil), p.Section...), Err: perr})
		}
	}
	m.Truncated = m.PlainTruncated || m.HTMLTruncated || calendarTrunc
	return m, nil
}

// sanitizeAttachments returns a copy of the caller-supplied attachment metadata
// with every string field CR/LF-sanitized. The metadata is derived from
// BODYSTRUCTURE by the caller, so it has not passed the header decoder; this is
// the last gate before it reaches the model.
func sanitizeAttachments(in []Attachment) []Attachment {
	if len(in) == 0 {
		return nil
	}
	out := make([]Attachment, len(in))
	for i, a := range in {
		out[i] = a
		out[i].Filename = sanitizeHeaderValue(a.Filename)
		out[i].ContentType = sanitizeHeaderValue(a.ContentType)
		out[i].Disposition = sanitizeHeaderValue(a.Disposition)
		out[i].ContentID = sanitizeHeaderValue(a.ContentID)
	}
	return out
}

// sanitizeInlineCID returns a copy of the caller-supplied cid map with every
// Content-ID and section label CR/LF-sanitized, for the same reason as
// sanitizeAttachments.
func sanitizeInlineCID(in map[string]string) map[string]string {
	if len(in) == 0 {
		return in
	}
	out := make(map[string]string, len(in))
	for id, section := range in {
		out[sanitizeHeaderValue(id)] = sanitizeHeaderValue(section)
	}
	return out
}

// decodeTextPart decodes one fetched text part. The part's transfer encoding is
// undone leniently and its declared charset resolved through the fallback
// chain, matching the full-message path so both agree on the same bytes.
func decodeTextPart(p TextPart, limit int64) (string, bool, error) {
	raw, truncated, rerr := readBytesBounded(bytes.NewReader(p.Bytes), limit)
	decoded, derr := decodeTransfer(p.Encoding, raw)
	return decodeCharset(decoded, p.Charset), truncated, errors.Join(rerr, derr)
}

// readBytesBounded reads at most limit bytes from r, reporting whether more
// remained.
func readBytesBounded(r io.Reader, limit int64) ([]byte, bool, error) {
	data, err := io.ReadAll(io.LimitReader(r, limit+1))
	truncated := int64(len(data)) > limit
	if truncated {
		data = data[:limit]
	}
	return data, truncated, err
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
	return headerFromMailHeader(msg.Header), nil
}

// ensureHeaderTerminated appends the blank line net/mail requires when the raw
// header block does not already end at one.
func ensureHeaderTerminated(raw []byte) []byte {
	trimmed := bytes.TrimRight(raw, "\r\n")
	out := make([]byte, 0, len(trimmed)+4)
	out = append(out, trimmed...)
	return append(out, '\r', '\n', '\r', '\n')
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
