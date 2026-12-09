// This file decodes the list metadata a message list renders. It is
// deliberately body-free: sync fetches BODY.PEEK[HEADER.FIELDS (...)] plus the
// body structure and turns them into the JSONB document stored in
// envelope_cache.envelope.
package imap

import (
	"bytes"
	"encoding/json"
	"net/mail"
	"strings"
	"time"

	goimap "github.com/emersion/go-imap/v2"

	"git.assilvestrar.club/lourenco/squaresphere/internal/mailparse"
)

// Flag bit positions in envelope_cache.flags. A message's flags are stored as a
// bitmask so a flag change is a single UPDATE.
const (
	FlagSeen     int32 = 1 << 0
	FlagDeleted  int32 = 1 << 1
	FlagAnswered int32 = 1 << 2
	FlagFlagged  int32 = 1 << 3
	FlagDraft    int32 = 1 << 4
)

// listHeaderFields are the headers fetched for a message list. Fetching only
// these keeps a list page from downloading message bodies.
var listHeaderFields = []string{
	"From", "To", "Cc", "Subject", "Date", "Message-ID", "In-Reply-To", "References",
}

// Address is one message address in the cached envelope JSON: the decoded
// display name split from the mailbox and host.
type Address struct {
	Name    string `json:"name,omitempty"`
	Mailbox string `json:"mailbox,omitempty"`
	Host    string `json:"host,omitempty"`
}

// Envelope is the decoded list metadata for one message, serialized to the
// envelope_cache.envelope JSONB column. It holds only what a message list
// renders and never body content.
type Envelope struct {
	Subject    string    `json:"subject,omitempty"`
	From       []Address `json:"from,omitzero"`
	To         []Address `json:"to,omitzero"`
	Cc         []Address `json:"cc,omitzero"`
	Date       time.Time `json:"date,omitzero"`
	MessageID  string    `json:"message_id,omitempty"`
	InReplyTo  []string  `json:"in_reply_to,omitzero"`
	References []string  `json:"references,omitzero"`
	// HasAttachment is the BODYSTRUCTURE attachment verdict. It is the only
	// store the app keeps for the paperclip and for the quick filter's
	// Attachments chip, which reads it back as envelope->>'has_attachment'.
	HasAttachment bool `json:"has_attachment,omitempty"`
}

// flagsBitmask folds the IMAP flags into the envelope_cache bitmask. Unknown
// keywords are dropped: the cache stores only the flags the app renders.
func flagsBitmask(flags []goimap.Flag) int32 {
	var mask int32
	for _, f := range flags {
		switch f {
		case goimap.FlagSeen:
			mask |= FlagSeen
		case goimap.FlagDeleted:
			mask |= FlagDeleted
		case goimap.FlagAnswered:
			mask |= FlagAnswered
		case goimap.FlagFlagged:
			mask |= FlagFlagged
		case goimap.FlagDraft:
			mask |= FlagDraft
		}
	}
	return mask
}

// decodeEnvelope turns the raw HEADER.FIELDS bytes and the body-structure
// attachment verdict into the JSONB document stored in the envelope cache. RFC
// 2047 encoded words are decoded through the connection's WordDecoder so legacy
// charsets survive. A message with no matching headers yields an empty envelope
// rather than an error, and one whose header block will not parse yields the
// document its salvageable lines give: decodeErr then describes what was
// dropped, and is empty for a block that parsed as it stood. Decoding is
// therefore total, so one unreadable message can never abort the page it arrived
// in; decodeErr is a fact sync logs about the message, not a Go error.
func decodeEnvelope(raw []byte, hasAttachment bool) (doc []byte, decodeErr string) {
	env := Envelope{HasAttachment: hasAttachment}
	if len(bytes.TrimSpace(raw)) > 0 {
		var h mail.Header
		h, decodeErr = mailparse.SalvageHeader(raw)
		env.Subject = decodeHeader(h.Get("Subject"))
		env.From = decodeAddressList(h, "From")
		env.To = decodeAddressList(h, "To")
		env.Cc = decodeAddressList(h, "Cc")
		env.MessageID = firstMessageID(h.Get("Message-ID"))
		env.InReplyTo = messageIDs(h.Get("In-Reply-To"))
		env.References = messageIDs(h.Get("References"))
		if date, err := h.Date(); err == nil {
			env.Date = date
		}
	}
	// Encoding cannot fail for this type — every field is a string, a slice of
	// strings or a time.Time — so the message always has a document to write.
	doc, _ = json.Marshal(env)
	return doc, decodeErr
}

// decodeHeader decodes RFC 2047 encoded words, falling back to the raw value
// when the encoding is malformed rather than dropping the header.
func decodeHeader(s string) string {
	if s == "" {
		return ""
	}
	decoded, err := WordDecoder().DecodeHeader(s)
	if err != nil {
		return s
	}
	return decoded
}

// decodeAddressList parses and decodes one address header, returning nil when
// the header is absent or unparseable.
func decodeAddressList(h mail.Header, key string) []Address {
	raw := h.Get(key)
	if raw == "" {
		return nil
	}
	addrs, err := (&mail.AddressParser{WordDecoder: WordDecoder()}).ParseList(raw)
	if err != nil {
		return nil
	}
	out := make([]Address, 0, len(addrs))
	for _, a := range addrs {
		mailbox, host, _ := strings.Cut(a.Address, "@")
		out = append(out, Address{Name: a.Name, Mailbox: mailbox, Host: host})
	}
	return out
}

// firstMessageID returns s with the angle brackets stripped, matching how a
// message identifier threads across the app.
func firstMessageID(s string) string {
	s = strings.TrimSpace(s)
	if start := strings.IndexByte(s, '<'); start >= 0 {
		if end := strings.IndexByte(s[start:], '>'); end > 0 {
			return s[start+1 : start+end]
		}
	}
	return s
}

// messageIDs splits a Message-ID or References header into bare message
// identifiers.
func messageIDs(s string) []string {
	if strings.TrimSpace(s) == "" {
		return nil
	}
	var ids []string
	for id := range strings.FieldsSeq(s) {
		ids = append(ids, firstMessageID(id))
	}
	return ids
}

// hasAttachment reports whether a message's BODYSTRUCTURE has an attachment
// anywhere in its tree, which is the paperclip a message list shows. It answers
// from the same attachment list the reader renders (attachmentMetadata), so the
// two cannot disagree about a message: both defer to mailparse.Classify, and
// neither keeps a media-type rule of its own. They did disagree while the list
// decided for itself — a message whose only attachment is a named text/plain
// part was listed by the reader and showed no paperclip. No part bytes are read
// here: every input Classify reads (media type, disposition, name, Content-ID)
// is in the BODYSTRUCTURE the list already fetched. The verdict is written to
// the envelope document and not to a flags bit: it is derived here, not an IMAP
// flag the server reports, and the quick filter reads it as
// envelope->>'has_attachment'.
func hasAttachment(bs goimap.BodyStructure) bool {
	if bs == nil {
		return false
	}
	attachments, _ := attachmentMetadata(bs)
	return len(attachments) > 0
}
