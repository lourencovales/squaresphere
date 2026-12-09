// This file implements streaming download of one MIME part (an attachment or an
// inline image). The part is fetched with a partial BODY.PEEK[section] request
// and copied out of the literal as it arrives, so only the capped prefix is
// buffered and a part larger than the cap is truncated instead of exhausting
// memory. The bytes are then transfer-decoded, matching the rendered bodies.
package imap

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"slices"
	"strconv"
	"strings"

	goimap "github.com/emersion/go-imap/v2"
	"github.com/emersion/go-imap/v2/imapclient"

	"git.assilvestrar.club/lourenco/squaresphere/internal/mailparse"
)

// DefaultPartBytes is the per-file cap a part download applies when the caller
// does not choose one. It matches the blueprint's default attachment cap.
const DefaultPartBytes int64 = 50 << 20

// PartOptions tune a part download.
type PartOptions struct {
	// BodyStructure is the message's body structure, used to read the part's
	// metadata and size. When nil, DownloadPart first issues a
	// BODYSTRUCTURE-only FETCH, so a caller that already has the structure pays
	// one command and a caller that does not pays two.
	BodyStructure goimap.BodyStructure
	// MaxBytes caps the bytes fetched for this one part. Zero selects
	// DefaultPartBytes.
	MaxBytes int64
	// MaxTotalBytes caps the bytes fetched for the whole download; when it is
	// lower than MaxBytes it wins, so a caller can bound a request below the
	// per-file ceiling. Zero means no separate total cap.
	MaxTotalBytes int64
}

// effectiveLimit is the byte budget actually applied to the fetch.
func (o PartOptions) effectiveLimit() int64 {
	limit := o.MaxBytes
	if limit <= 0 {
		limit = DefaultPartBytes
	}
	if o.MaxTotalBytes > 0 && o.MaxTotalBytes < limit {
		limit = o.MaxTotalBytes
	}
	return limit
}

// DownloadedPart is one fetched, transfer-decoded MIME part.
type DownloadedPart struct {
	// Section is the IMAP part path the part lives at, e.g. [2] or [1, 3].
	Section []int
	// Filename is the decoded display filename (RFC 2231/2047/legacy name=).
	Filename string
	// ContentType is the part's media type from BODYSTRUCTURE.
	ContentType string
	// Disposition is the raw Content-Disposition value, empty when absent.
	Disposition string
	// Inline reports an inline disposition or a part referenced by Content-ID.
	Inline bool
	// Size is the part's stored size when BODYSTRUCTURE reported it, else 0.
	Size int64
	// Bytes is the decoded part content.
	Bytes []byte
	// Truncated reports that the stored part exceeded the byte cap, so Bytes
	// holds only the cap.
	Truncated bool
	// DecodeError reports a problem undoing the part's transfer encoding (for
	// example malformed base64). The decoded bytes are still returned because
	// the decoder is lenient, so a caller can surface this as a per-part warning
	// instead of presenting partial content as complete. Nil when the part
	// decoded cleanly.
	DecodeError error
}

// DownloadPart fetches and transfer-decodes one message part. It issues at most
// two commands: a BODYSTRUCTURE-only fetch when the caller supplied no
// structure, then a partial BODY.PEEK[section] fetch whose literal is streamed
// into memory under the configured cap. A part that exceeds the cap is returned
// truncated rather than failing.
func (c *Conn) DownloadPart(ctx context.Context, uid goimap.UID, section string, opts PartOptions) (*DownloadedPart, error) {
	path, err := parsePartSection(section)
	if err != nil {
		return nil, err
	}

	bs := opts.BodyStructure
	if bs == nil {
		bs, err = c.fetchBodyStructure(ctx, uid)
		if err != nil {
			return nil, err
		}
	}
	if bs == nil {
		return nil, fmt.Errorf("imap: download uid %d part %s: server returned no body structure", uid, section)
	}
	info, ok := partInfoAt(bs, path)
	if !ok {
		return nil, fmt.Errorf("imap: download uid %d: no part %s in body structure", uid, section)
	}

	limit := opts.effectiveLimit()
	raw, truncated, err := c.fetchPartStream(ctx, uid, path, limit)
	if err != nil {
		return nil, err
	}
	decoded, decodeErr := mailparse.DecodeContent(info.encoding, raw)

	return &DownloadedPart{
		Section:     path,
		Filename:    info.filename,
		ContentType: info.contentType,
		Disposition: info.disposition,
		Inline:      info.inline,
		Size:        info.size,
		Bytes:       decoded,
		Truncated:   truncated,
		DecodeError: decodeErr,
	}, nil
}

// partInfo is the BODYSTRUCTURE-derived metadata for one part.
type partInfo struct {
	filename    string
	contentType string
	disposition string
	inline      bool
	size        int64
	encoding    string
}

// partInfoAt finds the single part at path in bs and reads its metadata. It
// reports false when bs carries no part at that path (for example a multipart
// container, which is not downloadable).
func partInfoAt(bs goimap.BodyStructure, path []int) (partInfo, bool) {
	var info partInfo
	found := false
	bs.Walk(func(partPath []int, part goimap.BodyStructure) bool {
		if found || !slices.Equal(partPath, path) {
			return !found
		}
		p, ok := part.(*goimap.BodyStructureSinglePart)
		if !ok {
			return true
		}
		ext := p.Extended
		var dispParams map[string]string
		if ext != nil && ext.Disposition != nil {
			info.disposition = ext.Disposition.Value
			dispParams = ext.Disposition.Params
		}
		contentID := strings.Trim(p.ID, "<>")
		info.filename = mailparse.DecodeFilename(dispParams, p.Params)
		info.contentType = p.MediaType()
		info.inline = strings.EqualFold(info.disposition, "inline") ||
			(contentID != "" && !strings.EqualFold(info.disposition, "attachment"))
		info.size = int64(p.Size)
		info.encoding = p.Encoding
		found = true
		return false
	})
	return info, found
}

// fetchPartStream issues the partial BODY.PEEK[section] FETCH and copies the
// literal out as it arrives, keeping at most limit bytes and discarding the
// rest. The request asks for one byte beyond the cap so a part that fills the
// budget is reported truncated even when BODYSTRUCTURE carried no size.
func (c *Conn) fetchPartStream(ctx context.Context, uid goimap.UID, path []int, limit int64) ([]byte, bool, error) {
	sections := []*goimap.FetchItemBodySection{{
		Part:    slices.Clone(path),
		Partial: &goimap.SectionPartial{Offset: 0, Size: limit + 1},
		Peek:    true,
	}}

	// The buffer is built inside the closure and returned through boundedValue:
	// a captured bytes.Buffer written by the abandoned goroutine after a timeout
	// would race the caller reading it.
	type streamed struct {
		body      []byte
		truncated bool
	}
	out, err := boundedValue(ctx, c.pool.commandTimeout, c.client, func() (streamed, error) {
		var buf bytes.Buffer
		var read int64
		cmd := c.client.c.Fetch(goimap.UIDSetNum(uid), &goimap.FetchOptions{
			UID:         true,
			BodySection: sections,
		})
		for msg := cmd.Next(); msg != nil; msg = cmd.Next() {
			for item := msg.Next(); item != nil; item = msg.Next() {
				section, ok := item.(imapclient.FetchItemDataBodySection)
				if !ok || section.Literal == nil {
					continue
				}
				if _, err := io.Copy(newCappedWriter(&buf, limit, &read), section.Literal); err != nil {
					return streamed{}, err
				}
			}
		}
		if err := cmd.Close(); err != nil {
			return streamed{}, err
		}
		return streamed{body: buf.Bytes(), truncated: read > limit}, nil
	})
	if err != nil {
		if errors.Is(err, context.DeadlineExceeded) || errors.Is(err, context.Canceled) {
			return nil, false, fmt.Errorf("imap: download uid %d part %s: %w", uid, sectionLabel(path), err)
		}
		return nil, false, fmt.Errorf("imap: download uid %d part %s: fetch: %w", uid, sectionLabel(path), err)
	}
	return out.body, out.truncated, nil
}

// cappedWriter stores at most limit bytes in dst while counting every byte it
// is handed, so the caller can tell whether the source was larger than the cap.
// It always reports the full write as consumed so the literal is drained and
// the IMAP decoder can advance, but only the capped prefix reaches dst.
type cappedWriter struct {
	dst    *bytes.Buffer
	limit  int64
	stored int64
	read   *int64
}

// newCappedWriter returns a cappedWriter writing into dst and accumulating the
// total read count in read.
func newCappedWriter(dst *bytes.Buffer, limit int64, read *int64) *cappedWriter {
	return &cappedWriter{dst: dst, limit: limit, read: read}
}

// Write keeps the first limit bytes and discards the rest, always reporting the
// whole input as written.
func (w *cappedWriter) Write(p []byte) (int, error) {
	*w.read += int64(len(p))
	room := w.limit - w.stored
	if room <= 0 {
		return len(p), nil
	}
	take := p
	if int64(len(take)) > room {
		take = take[:room]
	}
	if _, err := w.dst.Write(take); err != nil {
		return 0, err
	}
	w.stored += int64(len(take))
	return len(p), nil
}

// parsePartSection parses a dotted IMAP part label ("2", "1.3") into its
// integer path. Every component must be a positive integer, so a hostile or
// malformed label is rejected before it reaches a fetch.
func parsePartSection(label string) ([]int, error) {
	components := strings.Split(label, ".")
	path := make([]int, 0, len(components))
	for _, component := range components {
		n, err := strconv.Atoi(component)
		if err != nil || n < 1 {
			return nil, fmt.Errorf("imap: invalid part section %q", label)
		}
		path = append(path, n)
	}
	return path, nil
}
