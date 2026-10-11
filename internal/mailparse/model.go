// Package mailparse turns a fetched message into the model the reader renders:
// decoded headers, the plain and raw-HTML bodies, attachment metadata and the
// inline cid map. It never holds more of a message than the configured part
// limit, and it collects MIME failures per part instead of failing the whole
// message.
package mailparse

import "time"

// DefaultMaxPartBytes caps how many bytes of any one body the parser keeps in
// memory. It matches the open fetch's per-part section cap, so the cap is
// enforced on both sides of the wire.
const DefaultMaxPartBytes int64 = 1 << 20

// Message is the parsed model for one opened message. It is deliberately free
// of rendering policy: it carries the raw material (bodies, attachment
// metadata, cid references) and the caller decides how to present it.
type Message struct {
	Header Header

	// Plain is the decoded text/plain body, empty when the message has none.
	Plain string
	// HTML is the decoded but unsanitized text/html body. Sanitization happens
	// in the render layer, not here.
	HTML string

	// Attachments lists every part that is not an inline body text: explicit
	// attachments and inline non-text parts (for example inline images).
	Attachments []Attachment
	// Calendars lists the message's inline text/calendar iMIP parts: those
	// carrying a method parameter, decoded like any text part. A text/calendar
	// part without a method parameter is not iMIP and stays an attachment
	// (RFC 6047 §2.4).
	Calendars []CalendarPart
	// InlineCID maps a bare Content-ID to the IMAP section label ("2", "1.3")
	// that carries the referenced part.
	InlineCID map[string]string

	// Truncated reports that at least one fetched body hit the size cap.
	Truncated bool
	// PlainTruncated and HTMLTruncated report the cap per fetched body.
	PlainTruncated bool
	HTMLTruncated  bool

	// Errors collects the non-fatal MIME failures encountered while decoding
	// parts. A message is still returned when Errors is non-empty.
	Errors []PartError
}

// Header is the decoded message header. Address values are RFC 2047 decoded and
// split; the subject is charset decoded.
type Header struct {
	Subject   string
	From      []Address
	To        []Address
	Cc        []Address
	Date      time.Time
	MessageID string
	// ReplyTo is the decoded Reply-To address list, when the message carries
	// one. It is nil otherwise.
	ReplyTo []Address
	// References lists the bare message identifiers of the References header,
	// oldest first, matching the envelope cache's threading vocabulary. It is
	// nil when the header is absent.
	References []string
}

// Address is one decoded message address.
type Address struct {
	Name    string
	Mailbox string
	Host    string
}

// Attachment is one non-body part's metadata. No attachment bytes are carried:
// the download path streams them separately.
type Attachment struct {
	// Section is the IMAP part path the attachment lives at, e.g. [2] or [1, 3].
	Section     []int
	Filename    string
	ContentType string
	Size        int64
	Disposition string
	Inline      bool
	ContentID   string
}

// CalendarPart is one decoded inline text/calendar part surfaced for the
// reader. Method and Component are the part's Content-Type parameters; Data is
// the transfer-decoded, charset-resolved VCALENDAR body. Only parts carrying a
// method parameter are iMIP, so only those are surfaced here.
type CalendarPart struct {
	Method    string
	Component string
	Data      []byte
}

// PartError records a decode failure for one part. Section is nil when the
// failure is not tied to a numbered part (for example a corrupt stream).
type PartError struct {
	Section []int
	Err     error
}

// Error renders the part error, including the section when known.
func (e PartError) Error() string {
	if len(e.Section) > 0 {
		return "part " + sectionLabel(e.Section) + ": " + e.Err.Error()
	}
	return e.Err.Error()
}

// Unwrap exposes the underlying error for errors.Is/As.
func (e PartError) Unwrap() error { return e.Err }

// Options tune a parse.
type Options struct {
	// MaxPartBytes caps each body read. Zero selects DefaultMaxPartBytes.
	MaxPartBytes int64
}

// Input is the raw material of an IMAP open fetch: the message header, the
// fetched inline text parts, and the attachment metadata and cid map derived
// from BODYSTRUCTURE. It exists so the IMAP layer can drive the parser without
// the parser depending on go-imap.
type Input struct {
	// Header is the raw BODY.PEEK[HEADER] bytes.
	Header []byte
	// Parts are the fetched inline text parts, in fetch order.
	Parts []TextPart
	// Attachments and InlineCID are derived from BODYSTRUCTURE by the caller.
	// Their string fields may carry raw header bytes, so Open CR/LF-sanitizes a
	// copy of each before storing it in the model; the caller need not sanitize.
	Attachments []Attachment
	InlineCID   map[string]string
	// MaxPartBytes caps each body read. Zero selects DefaultMaxPartBytes.
	MaxPartBytes int64
}

// TextPart is one fetched inline text part: its MIME metadata from
// BODYSTRUCTURE plus the raw (still transfer-encoded) bytes.
type TextPart struct {
	Section   []int
	MediaType string
	Charset   string
	Encoding  string
	Bytes     []byte
	// Method and Component are the text/calendar Content-Type parameters for an
	// iMIP part; they are empty for every other media type.
	Method    string
	Component string
	// Truncated reports that the fetch itself capped this part.
	Truncated bool
}
