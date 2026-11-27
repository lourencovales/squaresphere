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

// SalvageHeader parses a raw header block into a header without failing on the
// two shapes net/mail rejects: a line that is not a field, and a block whose
// first line is a continuation. The offending lines are dropped and the rest of
// the block is parsed, so one malformed line costs that line rather than the
// message's whole list metadata. The second result describes what was dropped
// and is empty when the block parsed as it stood; when even the salvaged block
// will not parse, the header is empty and the result is the parse error. It sits
// here beside ensureHeaderTerminated so the app keeps one header parser, not
// two.
func SalvageHeader(raw []byte) (mail.Header, string) {
	if len(bytes.TrimSpace(raw)) == 0 {
		return mail.Header{}, ""
	}
	msg, err := mail.ReadMessage(bytes.NewReader(ensureHeaderTerminated(raw)))
	if err == nil {
		return msg.Header, ""
	}
	block, dropped := dropMalformedHeaderLines(raw)
	msg, serr := mail.ReadMessage(bytes.NewReader(ensureHeaderTerminated(block)))
	if serr != nil {
		return mail.Header{}, strings.TrimSpace(dropped + "; " + serr.Error())
	}
	return msg.Header, dropped
}

// dropMalformedHeaderLines returns raw with every line net/mail cannot accept
// removed, and a description of the first line dropped. A continuation line is
// kept only after a field line, since a block that starts with one has nothing
// to continue; anything else that is not a field line is dropped too.
func dropMalformedHeaderLines(raw []byte) ([]byte, string) {
	var (
		out       []byte
		dropped   string
		haveField bool
		lineNo    int
	)
	for line := range strings.SplitSeq(string(raw), "\n") {
		lineNo++
		line = strings.TrimSuffix(line, "\r")
		if line == "" {
			// A blank line ends the header block; anything after it is body.
			break
		}
		if line[0] == ' ' || line[0] == '\t' {
			if !haveField {
				if dropped == "" {
					dropped = fmt.Sprintf("line %d is a continuation with no field before it", lineNo)
				}
				continue
			}
		} else {
			if !isFieldLine(line) {
				if dropped == "" {
					dropped = fmt.Sprintf("line %d is not a header field", lineNo)
				}
				continue
			}
			haveField = true
		}
		out = append(out, line...)
		out = append(out, '\r', '\n')
	}
	return out, dropped
}

// isFieldLine reports whether line can start a header field: a field name of
// printable US-ASCII other than colon and space, then a colon. It applies the
// same rule net/mail does, so what it keeps parses.
func isFieldLine(line string) bool {
	name, _, ok := strings.Cut(line, ":")
	if !ok || name == "" {
		return false
	}
	for i := range len(name) {
		if c := name[i]; c <= ' ' || c >= 0x7f {
			return false
		}
	}
	return true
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
