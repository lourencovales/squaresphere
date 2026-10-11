// This file implements opening one message: a single UID FETCH that pulls the
// message header, the inline text part(s) named by BODYSTRUCTURE and the flags,
// with a per-part byte cap so a huge body cannot be buffered whole. Attachment
// bytes are deliberately never fetched here; only their BODYSTRUCTURE metadata
// is recorded, and the download path streams them separately.
package imap

import (
	"context"
	"fmt"
	"slices"
	"strconv"
	"strings"

	goimap "github.com/emersion/go-imap/v2"
	"github.com/emersion/go-imap/v2/imapclient"

	"git.assilvestrar.club/lourenco/webmail/internal/mailparse"
)

// DefaultOpenPartBytes is the per-part cap the open fetch applies when the
// caller does not choose one: large enough for a normal message body, small
// enough that a pathological part cannot exhaust memory.
const DefaultOpenPartBytes int64 = 1 << 20

// OpenOptions tune OpenMessage.
type OpenOptions struct {
	// BodyStructure is the message's body structure, used to name the text
	// part(s) to fetch. When nil, OpenMessage first issues a BODYSTRUCTURE-only
	// FETCH, so a caller that already has the structure pays one command and a
	// caller that does not pays two. The envelope cache does not persist
	// BODYSTRUCTURE today; caching it there is the obvious future optimisation.
	BodyStructure goimap.BodyStructure
	// MaxPartBytes caps the bytes fetched for each text part. Zero selects
	// DefaultOpenPartBytes.
	MaxPartBytes int64
}

// OpenedMessage is the result of opening one message: the parsed model plus the
// UID and flags the fetch reported.
type OpenedMessage struct {
	UID     goimap.UID
	Flags   int32
	Message *mailparse.Message
}

// OpenMessage fetches and parses one message. It issues at most two FETCH
// commands: a BODYSTRUCTURE-only fetch when the caller supplied no structure
// (so the text part can be named), then the data fetch itself — BODY.PEEK[HEADER],
// BODY.PEEK[<text part>]<0.cap> for each rendered text part, and FLAGS. Pass
// OpenOptions.BodyStructure to skip the first command.
func (c *Conn) OpenMessage(ctx context.Context, uid goimap.UID, opts OpenOptions) (*OpenedMessage, error) {
	limit := opts.MaxPartBytes
	if limit <= 0 {
		limit = DefaultOpenPartBytes
	}

	bs := opts.BodyStructure
	if bs == nil {
		fetched, err := c.fetchBodyStructure(ctx, uid)
		if err != nil {
			return nil, err
		}
		bs = fetched
	}
	if bs == nil {
		return nil, fmt.Errorf("imap: open uid %d: server returned no body structure", uid)
	}

	parts := selectTextParts(bs)
	if len(parts) == 0 {
		return nil, fmt.Errorf("imap: open uid %d: no inline text part in body structure", uid)
	}

	buf, err := c.fetchOpenSections(ctx, uid, parts, limit)
	if err != nil {
		return nil, err
	}

	in := mailparse.Input{Header: headerSection(buf), MaxPartBytes: limit}
	in.Attachments, in.InlineCID = attachmentMetadata(bs)
	for _, p := range parts {
		raw := partSection(buf, p.path)
		in.Parts = append(in.Parts, mailparse.TextPart{
			Section:   p.path,
			MediaType: p.mediaType,
			Charset:   p.charset,
			Encoding:  p.encoding,
			Method:    p.method,
			Component: p.component,
			Bytes:     raw,
			Truncated: truncatedPart(p.size, int64(len(raw)), limit),
		})
	}

	msg, err := mailparse.Open(in)
	if err != nil {
		return nil, fmt.Errorf("imap: open uid %d: parse: %w", uid, err)
	}
	return &OpenedMessage{UID: uid, Flags: flagsBitmask(buf.Flags), Message: msg}, nil
}

// fetchBodyStructure issues the BODYSTRUCTURE-only FETCH used when the caller
// has no body structure to name the text part with.
func (c *Conn) fetchBodyStructure(ctx context.Context, uid goimap.UID) (goimap.BodyStructure, error) {
	var bufs []*imapclient.FetchMessageBuffer
	err := boundedWait(ctx, c.pool.commandTimeout, c.client, func() error {
		var serr error
		bufs, serr = c.client.c.Fetch(goimap.UIDSetNum(uid), &goimap.FetchOptions{
			UID:           true,
			BodyStructure: &goimap.FetchItemBodyStructure{Extended: true},
		}).Collect()
		return serr
	})
	if err != nil {
		return nil, fmt.Errorf("imap: open uid %d: fetch body structure: %w", uid, err)
	}
	if len(bufs) == 0 {
		return nil, fmt.Errorf("imap: open uid %d: message not found", uid)
	}
	return bufs[0].BodyStructure, nil
}

// fetchOpenSections issues the single data FETCH: the message header, each
// named text part under a byte cap, and the flags.
func (c *Conn) fetchOpenSections(ctx context.Context, uid goimap.UID, parts []textPart, limit int64) (*imapclient.FetchMessageBuffer, error) {
	sections := []*goimap.FetchItemBodySection{{Specifier: goimap.PartSpecifierHeader, Peek: true}}
	for _, p := range parts {
		sections = append(sections, &goimap.FetchItemBodySection{
			Part:    p.path,
			Partial: &goimap.SectionPartial{Offset: 0, Size: limit},
			Peek:    true,
		})
	}

	var bufs []*imapclient.FetchMessageBuffer
	err := boundedWait(ctx, c.pool.commandTimeout, c.client, func() error {
		var serr error
		bufs, serr = c.client.c.Fetch(goimap.UIDSetNum(uid), &goimap.FetchOptions{
			UID:         true,
			Flags:       true,
			BodySection: sections,
		}).Collect()
		return serr
	})
	if err != nil {
		return nil, fmt.Errorf("imap: open uid %d: fetch message: %w", uid, err)
	}
	if len(bufs) == 0 {
		return nil, fmt.Errorf("imap: open uid %d: message not found", uid)
	}
	return bufs[0], nil
}

// textPart is one inline text part named by BODYSTRUCTURE, ready to fetch.
type textPart struct {
	path      []int
	mediaType string
	charset   string
	encoding  string
	// method and component are the text/calendar Content-Type parameters of an
	// iMIP part; they are empty for every other media type.
	method    string
	component string
	size      int64
}

// selectTextParts names the inline body parts to fetch: the first text/plain,
// the first text/html leaf, and the first text/calendar iMIP part. All are
// returned when a message carries them, so the model holds the plain and raw
// HTML bodies plus any invitation (ADR-0008 decides which body the reader
// shows). A text/calendar part with no method parameter is not iMIP and is
// skipped, so it stays an ordinary attachment. Attachments and nested message
// parts are skipped.
func selectTextParts(bs goimap.BodyStructure) []textPart {
	var plain, html, calendar *textPart
	bs.Walk(func(path []int, part goimap.BodyStructure) bool {
		p, ok := part.(*goimap.BodyStructureSinglePart)
		if !ok {
			return true // multipart container: keep walking its children
		}
		mediaType := p.MediaType()
		if mediaType != "text/plain" && mediaType != "text/html" && mediaType != "text/calendar" {
			return true
		}
		method := paramValue(p.Params, "method")
		if mediaType == "text/calendar" && method == "" {
			return true // not an iMIP part
		}
		if d := p.Disposition(); d != nil && strings.EqualFold(d.Value, "attachment") && mediaType != "text/calendar" {
			return true
		}
		tp := textPart{
			path:      slices.Clone(path),
			mediaType: mediaType,
			charset:   p.Params["charset"],
			encoding:  p.Encoding,
			method:    method,
			component: paramValue(p.Params, "component"),
			size:      int64(p.Size),
		}
		switch mediaType {
		case "text/plain":
			if plain == nil {
				plain = &tp
			}
		case "text/html":
			if html == nil {
				html = &tp
			}
		case "text/calendar":
			if calendar == nil {
				calendar = &tp
			}
		}
		return true
	})

	parts := make([]textPart, 0, 3)
	if plain != nil {
		parts = append(parts, *plain)
	}
	if html != nil {
		parts = append(parts, *html)
	}
	if calendar != nil {
		parts = append(parts, *calendar)
	}
	return parts
}

// paramValue returns a BODYSTRUCTURE parameter by name, case-insensitively,
// so a server that sends METHOD rather than method still yields the value.
func paramValue(params map[string]string, name string) string {
	for key, value := range params {
		if strings.EqualFold(key, name) {
			return value
		}
	}
	return ""
}

// attachmentMetadata walks BODYSTRUCTURE without fetching any bytes: every leaf
// that is not an inline body text becomes an attachment, and a Content-ID is
// recorded in the cid map with its dotted section label.
func attachmentMetadata(bs goimap.BodyStructure) ([]mailparse.Attachment, map[string]string) {
	var attachments []mailparse.Attachment
	cid := map[string]string{}
	bs.Walk(func(path []int, part goimap.BodyStructure) bool {
		p, ok := part.(*goimap.BodyStructureSinglePart)
		if !ok {
			return true
		}
		mediaType := p.MediaType()
		disp := ""
		var dispParams map[string]string
		if d := p.Disposition(); d != nil {
			disp = d.Value
			dispParams = d.Params
		}
		if (mediaType == "text/plain" || mediaType == "text/html") && !strings.EqualFold(disp, "attachment") {
			return true // inline body text, not an attachment
		}
		if mediaType == "text/calendar" && paramValue(p.Params, "method") != "" {
			return true // an iMIP part, surfaced as a calendar part, not an attachment
		}
		contentID := strings.Trim(p.ID, "<>")
		section := slices.Clone(path)
		attachments = append(attachments, mailparse.Attachment{
			Section:     section,
			Filename:    mailparse.DecodeFilename(dispParams, p.Params),
			ContentType: mediaType,
			Size:        int64(p.Size),
			Disposition: disp,
			Inline:      strings.EqualFold(disp, "inline") || (contentID != "" && !strings.EqualFold(disp, "attachment")),
			ContentID:   contentID,
		})
		if contentID != "" {
			cid[contentID] = sectionLabel(section)
		}
		return true
	})
	return attachments, cid
}

// headerSection returns the fetched BODY[HEADER] bytes.
func headerSection(buf *imapclient.FetchMessageBuffer) []byte {
	for _, s := range buf.BodySection {
		if s.Section.Specifier == goimap.PartSpecifierHeader {
			return s.Bytes
		}
	}
	return nil
}

// partSection returns the fetched bytes for the part at path, or nil.
func partSection(buf *imapclient.FetchMessageBuffer, path []int) []byte {
	for _, s := range buf.BodySection {
		if s.Section.Specifier == goimap.PartSpecifierNone && slices.Equal(s.Section.Part, path) {
			return s.Bytes
		}
	}
	return nil
}

// truncatedPart reports whether a fetched part hit the byte cap. When
// BODYSTRUCTURE reported the part's size it is authoritative; otherwise a
// response that filled the cap is treated as truncated.
func truncatedPart(size, got, limit int64) bool {
	if size > 0 {
		return size > limit
	}
	return got >= limit
}

// sectionLabel renders an IMAP part path as the dotted section string the cid
// map is keyed by, e.g. [1, 3] -> "1.3".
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
