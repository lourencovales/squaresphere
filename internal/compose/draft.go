package compose

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"net/mail"
	"strings"
	"time"

	"github.com/emersion/go-message"
	gomail "github.com/emersion/go-message/mail"
)

// Draft is the content a saved compose draft carries, recovered so the compose
// form can be filled from it again. It is deliberately the form's vocabulary,
// not the message model: recipients, subject, body, body format, send identity
// and threading headers survive a save and a resume.
type Draft struct {
	// From is the draft's bare From address, which selects the identity the
	// resumed form is sent as.
	From        string
	To          []*mail.Address
	Cc          []*mail.Address
	Bcc         []*mail.Address
	Subject     string
	Date        time.Time
	Text        string
	HTML        string
	InReplyTo   string
	References  string
	Attachments []Attachment
}

// ParseDraft reads a saved draft back into the content the compose form edits.
// ParseDraft recognizes exactly what Write produces — a single body part or a
// multipart/alternative body, wrapped in multipart/mixed when the message
// carries attachments — because the draft is this package's own output.
func ParseDraft(raw []byte) (*Draft, error) {
	r, err := gomail.CreateReader(bytes.NewReader(raw))
	if err != nil {
		return nil, fmt.Errorf("compose: read draft: %w", err)
	}
	defer func() { _ = r.Close() }()

	d := &Draft{}
	h := &r.Header
	if d.From, err = draftFrom(h); err != nil {
		return nil, err
	}
	for _, f := range []struct {
		key  string
		into *[]*mail.Address
	}{
		{"To", &d.To}, {"Cc", &d.Cc}, {"Bcc", &d.Bcc},
	} {
		if *f.into, err = h.AddressList(f.key); err != nil {
			return nil, fmt.Errorf("compose: read draft %s: %w", f.key, err)
		}
	}
	if d.Subject, err = h.Subject(); err != nil {
		return nil, fmt.Errorf("compose: read draft subject: %w", err)
	}
	d.Date, _ = h.Date()
	d.InReplyTo = strings.Join(h.Values("In-Reply-To"), " ")
	d.References = strings.Join(h.Values("References"), " ")

	if err := readDraftParts(r, d); err != nil {
		return nil, err
	}
	return d, nil
}

// draftFrom returns the draft's bare From address, empty when the draft
// carries none.
func draftFrom(h *gomail.Header) (string, error) {
	from, err := h.AddressList("From")
	if err != nil {
		return "", fmt.Errorf("compose: read draft From: %w", err)
	}
	if len(from) == 0 || from[0] == nil {
		return "", nil
	}
	return from[0].Address, nil
}

// readDraftParts takes the first plain and the first HTML body part and every
// attachment, with its bytes, off the draft's MIME body.
func readDraftParts(r *gomail.Reader, d *Draft) error {
	for {
		p, err := r.NextPart()
		if errors.Is(err, io.EOF) {
			return nil
		}
		if err != nil && !message.IsUnknownCharset(err) {
			return fmt.Errorf("compose: read draft part: %w", err)
		}
		if p == nil {
			continue
		}
		if err := readDraftPart(p, d); err != nil {
			return err
		}
	}
}

// readDraftPart adds one MIME part to the draft: body text by media type,
// attachment bytes by part header.
func readDraftPart(p *gomail.Part, d *Draft) error {
	switch h := p.Header.(type) {
	case *gomail.AttachmentHeader:
		filename, _ := h.Filename()
		mediaType, _, _ := h.ContentType()
		data, err := io.ReadAll(p.Body)
		if err != nil {
			return fmt.Errorf("compose: read draft attachment %q: %w", filename, err)
		}
		d.Attachments = append(d.Attachments, Attachment{
			Filename:    filename,
			ContentType: mediaType,
			Data:        data,
		})
	case *gomail.InlineHeader:
		mediaType, _, _ := h.ContentType()
		switch strings.ToLower(mediaType) {
		case "text/plain":
			if d.Text != "" {
				return nil
			}
			d.Text, _ = readDraftText(p.Body)
		case "text/html":
			if d.HTML != "" {
				return nil
			}
			d.HTML, _ = readDraftText(p.Body)
		}
	}
	return nil
}

// readDraftText reads one body part whole; the draft itself is already bounded
// by the fetch that read it back.
func readDraftText(body io.Reader) (string, error) {
	data, err := io.ReadAll(body)
	if err != nil {
		return "", err
	}
	return string(data), nil
}
