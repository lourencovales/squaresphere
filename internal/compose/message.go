// Package compose builds outgoing MIME messages from application data. It sits
// on the go-message mail writer and guarantees two things the rest of the app
// relies on:
//
//   - A plain and an HTML body are assembled into a well-formed
//     multipart/alternative body (plain first, per RFC 2046 ordering), with or
//     without attachments; attachments produce a multipart/mixed container.
//   - Every header value the caller supplies — subject, address display names,
//     attachment filenames — is stripped of CR and LF before it reaches the
//     writer, so a crafted value cannot terminate its header field and inject
//     additional headers (the CVE-2024-6923 class of mail header injection).
package compose

import (
	"fmt"
	"io"
	"mime"
	"net/mail"
	"path/filepath"
	"strings"
	"time"

	gomail "github.com/emersion/go-message/mail"
)

// Message is the content needed to construct an outgoing MIME message.
type Message struct {
	From        []*mail.Address
	To          []*mail.Address
	Cc          []*mail.Address
	Bcc         []*mail.Address
	ReplyTo     []*mail.Address
	Subject     string
	Date        time.Time
	Text        string
	HTML        string
	Attachments []Attachment
	// Headers are additional top-level fields written verbatim, e.g. the
	// marker the draft store searches for. Keys and values are sanitized the
	// same way as the standard fields.
	Headers []HeaderField
}

// HeaderField is one additional top-level header field, written after the
// standard headers and sanitized the same way.
type HeaderField struct {
	Key   string
	Value string
}

// Attachment is a file attached to a message.
type Attachment struct {
	// Filename is the name shown to the recipient. CR and LF are stripped.
	Filename string
	// ContentType is the MIME type of the attachment. When empty it is
	// inferred from Filename's extension, falling back to
	// application/octet-stream.
	ContentType string
	// Data is the raw attachment content; the writer base64-encodes it.
	Data []byte
}

// Write renders msg as an RFC 5322 / MIME message to w. A message with both a
// Text and an HTML body carries a multipart/alternative body; one with
// attachments wraps the body in multipart/mixed.
func Write(w io.Writer, msg *Message) error {
	h := header(msg)

	if len(msg.Attachments) == 0 {
		if msg.Text != "" && msg.HTML != "" {
			iw, err := gomail.CreateInlineWriter(w, h)
			if err != nil {
				return fmt.Errorf("create multipart/alternative writer: %w", err)
			}
			if err := writeAlternative(iw, msg); err != nil {
				return err
			}
			if err := iw.Close(); err != nil {
				return fmt.Errorf("close multipart/alternative writer: %w", err)
			}
			return nil
		}

		h.SetContentType(singleContentType(msg), map[string]string{"charset": "utf-8"})
		wc, err := gomail.CreateSingleInlineWriter(w, h)
		if err != nil {
			return fmt.Errorf("create body writer: %w", err)
		}
		return writeBody(wc, msg)
	}

	mw, err := gomail.CreateWriter(w, h)
	if err != nil {
		return fmt.Errorf("create multipart/mixed writer: %w", err)
	}

	if msg.Text != "" && msg.HTML != "" {
		iw, err := mw.CreateInline()
		if err != nil {
			return fmt.Errorf("create alternative body: %w", err)
		}
		if err := writeAlternative(iw, msg); err != nil {
			return err
		}
		if err := iw.Close(); err != nil {
			return fmt.Errorf("close alternative body: %w", err)
		}
	} else if msg.Text != "" || msg.HTML != "" {
		wc, err := mw.CreateSingleInline(inlineHeader(singleContentType(msg)))
		if err != nil {
			return fmt.Errorf("create body part: %w", err)
		}
		if err := writeBody(wc, msg); err != nil {
			return err
		}
	}
	// With no text and no HTML there is no body part: an attachment-only
	// message must not carry an empty text/plain part.

	for _, att := range msg.Attachments {
		if err := writeAttachment(mw, att); err != nil {
			return err
		}
	}
	if err := mw.Close(); err != nil {
		return fmt.Errorf("close multipart/mixed writer: %w", err)
	}
	return nil
}

// header builds the top-level message header. Address lists and the subject are
// sanitized here; Content-Type is left to the writer that assembles the body.
func header(msg *Message) gomail.Header {
	var h gomail.Header
	h.SetAddressList("From", sanitizeAddresses(msg.From))
	h.SetAddressList("To", sanitizeAddresses(msg.To))
	h.SetAddressList("Cc", sanitizeAddresses(msg.Cc))
	h.SetAddressList("Bcc", sanitizeAddresses(msg.Bcc))
	h.SetAddressList("Reply-To", sanitizeAddresses(msg.ReplyTo))
	h.SetSubject(sanitizeHeaderValue(msg.Subject))
	if msg.Date.IsZero() {
		h.SetDate(time.Now())
	} else {
		h.SetDate(msg.Date)
	}
	for _, f := range msg.Headers {
		key := sanitizeHeaderValue(f.Key)
		if key == "" {
			continue
		}
		h.Set(key, sanitizeHeaderValue(f.Value))
	}
	return h
}

// singleContentType returns the media type of a single-part body: HTML when
// there is no plain alternative.
func singleContentType(msg *Message) string {
	if msg.Text == "" && msg.HTML != "" {
		return "text/html"
	}
	return "text/plain"
}

// inlineHeader returns a part header for one text body part.
func inlineHeader(contentType string) gomail.InlineHeader {
	var h gomail.InlineHeader
	h.SetContentType(contentType, map[string]string{"charset": "utf-8"})
	return h
}

// writeAlternative writes the plain part first and the HTML part second.
func writeAlternative(iw *gomail.InlineWriter, msg *Message) error {
	plain, err := iw.CreatePart(inlineHeader("text/plain"))
	if err != nil {
		return fmt.Errorf("create text/plain part: %w", err)
	}
	if _, err := io.WriteString(plain, msg.Text); err != nil {
		return fmt.Errorf("write text/plain body: %w", err)
	}
	if err := plain.Close(); err != nil {
		return fmt.Errorf("close text/plain part: %w", err)
	}

	htmlPart, err := iw.CreatePart(inlineHeader("text/html"))
	if err != nil {
		return fmt.Errorf("create text/html part: %w", err)
	}
	if _, err := io.WriteString(htmlPart, msg.HTML); err != nil {
		return fmt.Errorf("write text/html body: %w", err)
	}
	if err := htmlPart.Close(); err != nil {
		return fmt.Errorf("close text/html part: %w", err)
	}
	return nil
}

// writeBody writes the single body part, preferring the plain text body.
func writeBody(wc io.WriteCloser, msg *Message) error {
	body := msg.Text
	if body == "" {
		body = msg.HTML
	}
	if _, err := io.WriteString(wc, body); err != nil {
		return fmt.Errorf("write body: %w", err)
	}
	if err := wc.Close(); err != nil {
		return fmt.Errorf("close body part: %w", err)
	}
	return nil
}

// writeAttachment writes one base64 attachment part.
func writeAttachment(mw *gomail.Writer, att Attachment) error {
	wc, err := mw.CreateAttachment(attachmentHeader(att))
	if err != nil {
		return fmt.Errorf("create attachment part %q: %w", att.Filename, err)
	}
	if _, err := wc.Write(att.Data); err != nil {
		return fmt.Errorf("write attachment %q: %w", att.Filename, err)
	}
	if err := wc.Close(); err != nil {
		return fmt.Errorf("close attachment %q: %w", att.Filename, err)
	}
	return nil
}

// attachmentHeader builds an attachment's part header, inferring the media type
// from the filename when none is given and stripping CR/LF from the filename.
func attachmentHeader(att Attachment) gomail.AttachmentHeader {
	var h gomail.AttachmentHeader

	name := sanitizeHeaderValue(att.Filename)

	// The content type is caller-supplied, so it carries the same header
	// injection risk as the filename: mime.ParseMediaType accepts CR/LF
	// inside quoted parameter values and SetContentType re-emits them.
	// Strip CR/LF/NUL from the raw value before parsing and from every parsed
	// parameter value before it reaches the writer.
	contentType := sanitizeHeaderValue(att.ContentType)
	if contentType == "" {
		contentType = mime.TypeByExtension(filepath.Ext(name))
	}
	mediaType, params, err := mime.ParseMediaType(contentType)
	if err != nil || mediaType == "" {
		mediaType, params = "application/octet-stream", nil
	} else {
		mediaType = sanitizeHeaderValue(mediaType)
		for k, v := range params {
			params[k] = sanitizeHeaderValue(v)
		}
	}
	h.SetContentType(mediaType, params)

	if name != "" {
		h.SetFilename(name)
	}
	return h
}

// sanitizeAddresses copies addrs, stripping CR/LF from every display name and
// address so a crafted address cannot inject a header field.
func sanitizeAddresses(addrs []*mail.Address) []*mail.Address {
	out := make([]*mail.Address, 0, len(addrs))
	for _, a := range addrs {
		if a == nil {
			continue
		}
		out = append(out, &mail.Address{
			Name:    sanitizeHeaderValue(a.Name),
			Address: sanitizeHeaderValue(a.Address),
		})
	}
	return out
}

// sanitizeHeaderValue removes the bytes that would let a header value terminate
// its own field and start a new one. CR and LF are the injection vector; NUL is
// stripped too so the value stays a valid RFC 5322 field body.
func sanitizeHeaderValue(v string) string {
	if !strings.ContainsAny(v, "\r\n\x00") {
		return v
	}
	return strings.Map(func(r rune) rune {
		switch r {
		case '\r', '\n', 0:
			return -1
		}
		return r
	}, v)
}
