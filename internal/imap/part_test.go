package imap_test

import (
	"encoding/base64"
	"strings"
	"testing"

	goimap "github.com/emersion/go-imap/v2"

	"git.assilvestrar.club/lourenco/webmail/internal/imap"
)

// attachmentPart builds a non-text BODYSTRUCTURE leaf with the given encoding
// and stored size.
func attachmentPart(mediaType, subtype, filename, encoding string, size uint32) *goimap.BodyStructureSinglePart {
	return &goimap.BodyStructureSinglePart{
		Type: mediaType, Subtype: subtype,
		Params:   map[string]string{"name": filename},
		Encoding: encoding, Size: size,
		Extended: &goimap.BodyStructureSinglePartExt{
			Disposition: &goimap.BodyStructureDisposition{Value: "attachment", Params: map[string]string{"filename": filename}},
		},
	}
}

// TestDownloadPartStreamsAndDecodes proves a part fetch uses a partial section
// request and returns the transfer-decoded bytes with their metadata.
func TestDownloadPartStreamsAndDecodes(t *testing.T) {
	srv := newFakeOpenServer(t)
	encoded := base64.StdEncoding.EncodeToString([]byte("hello attachment"))
	srv.sections["2"] = []byte(encoded)
	c := openTestConn(t, srv)

	bs := &goimap.BodyStructureMultiPart{Subtype: "mixed", Children: []goimap.BodyStructure{
		plainPart(1),
		attachmentPart("application", "pdf", "report.pdf", "base64", uint32(len(encoded))),
	}}
	part, err := c.DownloadPart(t.Context(), 7, "2", imap.PartOptions{BodyStructure: bs})
	if err != nil {
		t.Fatalf("DownloadPart: %v", err)
	}

	if got := string(part.Bytes); got != "hello attachment" {
		t.Errorf("Bytes = %q, want the decoded attachment", got)
	}
	if part.Filename != "report.pdf" || part.ContentType != "application/pdf" {
		t.Errorf("metadata = %q/%q, want report.pdf/application/pdf", part.Filename, part.ContentType)
	}
	if part.Truncated {
		t.Error("Truncated = true for a small part")
	}
	if len(part.Section) != 1 || part.Section[0] != 2 {
		t.Errorf("Section = %v, want [2]", part.Section)
	}
	fetches := srv.recordedFetches()
	if len(fetches) != 1 {
		t.Fatalf("UID FETCH commands = %d (%v), want 1 with a supplied structure", len(fetches), fetches)
	}
	if !strings.Contains(fetches[0], "BODY.PEEK[2]<0.") {
		t.Errorf("fetch command %q, want a partial BODY.PEEK[2]", fetches[0])
	}
}

// TestDownloadPartTruncatesAtPerFileCap proves a part larger than the per-file
// cap is fetched capped and reported truncated, with the encoded size from
// BODYSTRUCTURE authoritative.
func TestDownloadPartTruncatesAtPerFileCap(t *testing.T) {
	srv := newFakeOpenServer(t)
	srv.sections["2"] = []byte("ABCDEFGHI")
	c := openTestConn(t, srv)

	bs := &goimap.BodyStructureMultiPart{Subtype: "mixed", Children: []goimap.BodyStructure{
		plainPart(1),
		attachmentPart("application", "octet-stream", "big.bin", "7bit", 5000),
	}}
	part, err := c.DownloadPart(t.Context(), 7, "2", imap.PartOptions{BodyStructure: bs, MaxBytes: 8})
	if err != nil {
		t.Fatalf("DownloadPart: %v", err)
	}

	if !part.Truncated {
		t.Error("Truncated = false, want true for a part over the cap")
	}
	if got := string(part.Bytes); got != "ABCDEFGH" {
		t.Errorf("Bytes = %q, want the 8-byte cap", got)
	}
	if fetch := srv.recordedFetches()[0]; !strings.Contains(fetch, "BODY.PEEK[2]<0.9>") {
		t.Errorf("fetch command %q, want the cap+1 partial (0.9)", fetch)
	}
}

// TestDownloadPartTotalCapWins proves a total cap below the per-file cap bounds
// the fetch.
func TestDownloadPartTotalCapWins(t *testing.T) {
	srv := newFakeOpenServer(t)
	srv.sections["2"] = []byte("ABCDEFGH")
	c := openTestConn(t, srv)

	bs := &goimap.BodyStructureMultiPart{Subtype: "mixed", Children: []goimap.BodyStructure{
		plainPart(1),
		attachmentPart("application", "octet-stream", "big.bin", "7bit", 8),
	}}
	part, err := c.DownloadPart(t.Context(), 7, "2", imap.PartOptions{
		BodyStructure: bs,
		MaxBytes:      100,
		MaxTotalBytes: 4,
	})
	if err != nil {
		t.Fatalf("DownloadPart: %v", err)
	}

	if !part.Truncated {
		t.Error("Truncated = false, want true when the total cap is exceeded")
	}
	if got := string(part.Bytes); got != "ABCD" {
		t.Errorf("Bytes = %q, want the 4-byte total cap", got)
	}
	if fetch := srv.recordedFetches()[0]; !strings.Contains(fetch, "BODY.PEEK[2]<0.5>") {
		t.Errorf("fetch command %q, want the total-cap+1 partial (0.5)", fetch)
	}
}

// TestDownloadPartDecodesBodystructureFilename proves the RFC 2231 continuation
// in a BODYSTRUCTURE parameter map is assembled and the inline flag is set for
// a Content-ID part.
func TestDownloadPartDecodesBodystructureFilename(t *testing.T) {
	srv := newFakeOpenServer(t)
	srv.sections["2"] = []byte("PNGDATA")
	c := openTestConn(t, srv)

	image := &goimap.BodyStructureSinglePart{
		Type: "image", Subtype: "png",
		Params:   map[string]string{"name": "pixel.png"},
		ID:       "<pixel-1>",
		Encoding: "7bit", Size: 7,
		Extended: &goimap.BodyStructureSinglePartExt{
			Disposition: &goimap.BodyStructureDisposition{
				Value:  "inline",
				Params: map[string]string{"filename*0*": "utf-8''pix", "filename*1*": "%C3%A9l.png"},
			},
		},
	}
	bs := &goimap.BodyStructureMultiPart{Subtype: "related", Children: []goimap.BodyStructure{
		plainPart(1),
		image,
	}}
	part, err := c.DownloadPart(t.Context(), 7, "2", imap.PartOptions{BodyStructure: bs})
	if err != nil {
		t.Fatalf("DownloadPart: %v", err)
	}

	if got := part.Filename; got != "pixél.png" {
		t.Errorf("Filename = %q, want the assembled RFC 2231 value", got)
	}
	if !part.Inline {
		t.Error("Inline = false, want true for an inline part")
	}
}

// TestDownloadPartRejectsBadSection proves a malformed section label never
// reaches a fetch.
func TestDownloadPartRejectsBadSection(t *testing.T) {
	srv := newFakeOpenServer(t)
	c := openTestConn(t, srv)

	if _, err := c.DownloadPart(t.Context(), 7, "../etc/passwd", imap.PartOptions{}); err == nil {
		t.Fatal("DownloadPart with a hostile section returned no error")
	}
	if fetches := srv.recordedFetches(); len(fetches) != 0 {
		t.Errorf("a hostile section issued %d fetches, want 0", len(fetches))
	}
}

// TestDownloadPartSurfacesDecodeError proves a corrupt transfer encoding is
// reported on the returned part (review-23) instead of being swallowed: the
// lenient decoder still yields whatever bytes it can, but the error is surfaced
// so a caller can flag the part as damaged.
func TestDownloadPartSurfacesDecodeError(t *testing.T) {
	srv := newFakeOpenServer(t)
	corrupt := []byte("@@@not-base64@@@")
	srv.sections["2"] = corrupt
	c := openTestConn(t, srv)

	bs := &goimap.BodyStructureMultiPart{Subtype: "mixed", Children: []goimap.BodyStructure{
		plainPart(1),
		attachmentPart("application", "pdf", "report.pdf", "base64", uint32(len(corrupt))),
	}}
	part, err := c.DownloadPart(t.Context(), 7, "2", imap.PartOptions{BodyStructure: bs})
	if err != nil {
		t.Fatalf("DownloadPart: %v", err)
	}
	if part.DecodeError == nil {
		t.Fatal("DecodeError = nil, want the malformed-base64 error surfaced")
	}
}

// TestDownloadPartMissingPart proves a section with no matching body-structure
// part is an error, not an empty download.
func TestDownloadPartMissingPart(t *testing.T) {
	srv := newFakeOpenServer(t)
	c := openTestConn(t, srv)

	bs := &goimap.BodyStructureMultiPart{Subtype: "mixed", Children: []goimap.BodyStructure{
		plainPart(1),
		attachmentPart("application", "pdf", "report.pdf", "base64", 10),
	}}
	if _, err := c.DownloadPart(t.Context(), 7, "9", imap.PartOptions{BodyStructure: bs}); err == nil {
		t.Fatal("DownloadPart for a missing part returned no error")
	}
}
