package imap_test

import (
	"encoding/base64"
	"fmt"
	"slices"
	"strings"
	"testing"

	goimap "github.com/emersion/go-imap/v2"

	"git.assilvestrar.club/lourenco/squaresphere/internal/imap"
	"git.assilvestrar.club/lourenco/squaresphere/internal/mailparse"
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

// rawMessage builds an RFC 822 message from its header lines and body.
func rawMessage(headers []string, body string) string {
	return strings.Join(headers, "\r\n") + "\r\n\r\n" + body
}

// mimePart builds one MIME part from its header lines and body.
func mimePart(headers []string, body string) string {
	return strings.Join(headers, "\r\n") + "\r\n\r\n" + body
}

// mixedMessage builds a multipart/mixed message from its parts, in document
// order.
func mixedMessage(parts ...string) string {
	const boundary = "mix-boundary"
	body := ""
	for _, p := range parts {
		body += "--" + boundary + "\r\n" + p
	}
	body += "--" + boundary + "--\r\n"
	return rawMessage([]string{
		"From: Dev Fixture <fixture@webmail.test>",
		"Subject: mixed",
		"MIME-Version: 1.0",
		"Content-Type: multipart/mixed; boundary=\"" + boundary + "\"",
	}, body)
}

// alternativeMessage builds a multipart/alternative message from its parts, in
// document order.
func alternativeMessage(parts ...string) string {
	const boundary = "alt-boundary"
	body := ""
	for _, p := range parts {
		body += "--" + boundary + "\r\n" + p
	}
	body += "--" + boundary + "--\r\n"
	return rawMessage([]string{
		"From: Dev Fixture <fixture@webmail.test>",
		"Subject: alternative",
		"MIME-Version: 1.0",
		"Content-Type: multipart/alternative; boundary=\"" + boundary + "\"",
	}, body)
}

// textLeaf is a text BODYSTRUCTURE leaf of the given subtype.
func textLeaf(subtype string, size uint32, params map[string]string) *goimap.BodyStructureSinglePart {
	return &goimap.BodyStructureSinglePart{
		Type: "text", Subtype: subtype,
		Params: params, Encoding: "7bit", Size: size,
	}
}

// attachmentLeaf is a non-text BODYSTRUCTURE leaf with a Content-ID and, when
// the disposition is not empty, a disposition value.
func attachmentLeaf(typ, subtype, contentID, disposition string) *goimap.BodyStructureSinglePart {
	leaf := &goimap.BodyStructureSinglePart{
		Type: typ, Subtype: subtype,
		Params: map[string]string{"name": "pixel.png"},
		ID:     contentID, Encoding: "base64", Size: 8,
	}
	if disposition != "" {
		leaf.Extended = &goimap.BodyStructureSinglePartExt{
			Disposition: &goimap.BodyStructureDisposition{
				Value: disposition, Params: map[string]string{"filename": "pixel.png"},
			},
		}
	}
	return leaf
}

// bodyAgreementRow is one MIME shape driven through both open paths: message is
// what mailparse.Parse reads, bs and sections are what the IMAP server reports
// for the same shape.
type bodyAgreementRow struct {
	name     string
	message  string
	bs       goimap.BodyStructure
	sections map[string][]byte
	// wantAttachments is the attachment set both paths must report, rendered by
	// describeAttachments. A named text part is on it as well as in the body
	// (ticket 01: a text part carrying a filename is both).
	wantAttachments []string
}

// bodyAgreementRows is the one table both open paths are driven from. Every row
// is either a message with a single body or a multipart/mixed carrying an
// unnamed plain body at section 1 plus the part under test, so the body and the
// part's classification are compared on the same shape.
func bodyAgreementRows() []bodyAgreementRow {
	plainBody := mimePart([]string{"Content-Type: text/plain; charset=utf-8"}, "PLAIN BODY\r\n")
	namedPlain := func(disposition string) string {
		headers := []string{`Content-Type: text/plain; name="log.txt"`}
		if disposition != "" {
			headers = append(headers, `Content-Disposition: `+disposition+`; filename="log.txt"`)
		}
		return mimePart(headers, "LOG TEXT\r\n")
	}
	calendarPart := mimePart([]string{"Content-Type: text/calendar; method=REQUEST; component=VEVENT"}, "BEGIN:VCALENDAR\r\n")

	return []bodyAgreementRow{
		{
			name:     "unnamed plain body",
			message:  plainBody,
			bs:       textLeaf("plain", 11, map[string]string{"charset": "utf-8"}),
			sections: map[string][]byte{"1": []byte("PLAIN BODY\r\n")},
		},
		{
			name:     "unnamed html body",
			message:  mimePart([]string{"Content-Type: text/html; charset=utf-8"}, "<p>HTML BODY</p>\r\n"),
			bs:       textLeaf("html", 18, map[string]string{"charset": "utf-8"}),
			sections: map[string][]byte{"1": []byte("<p>HTML BODY</p>\r\n")},
		},
		{
			name:    "named plain with no disposition",
			message: mixedMessage(plainBody, namedPlain("")),
			bs: &goimap.BodyStructureMultiPart{Subtype: "mixed", Children: []goimap.BodyStructure{
				textLeaf("plain", 11, map[string]string{"charset": "utf-8"}),
				textLeaf("plain", 9, map[string]string{"name": "log.txt"}),
			}},
			sections:        map[string][]byte{"1": []byte("PLAIN BODY"), "2": []byte("LOG TEXT")},
			wantAttachments: []string{"log.txt|text/plain||inline=false"},
		},
		{
			name:    "named plain with an inline disposition",
			message: mixedMessage(plainBody, namedPlain("inline")),
			bs: &goimap.BodyStructureMultiPart{Subtype: "mixed", Children: []goimap.BodyStructure{
				textLeaf("plain", 11, map[string]string{"charset": "utf-8"}),
				&goimap.BodyStructureSinglePart{
					Type: "text", Subtype: "plain",
					Params: map[string]string{"name": "log.txt"}, Encoding: "7bit", Size: 9,
					Extended: &goimap.BodyStructureSinglePartExt{
						Disposition: &goimap.BodyStructureDisposition{Value: "inline", Params: map[string]string{"filename": "log.txt"}},
					},
				},
			}},
			sections:        map[string][]byte{"1": []byte("PLAIN BODY"), "2": []byte("LOG TEXT")},
			wantAttachments: []string{"log.txt|text/plain|inline|inline=true"},
		},
		{
			name: "text attachment with a filename",
			message: mixedMessage(plainBody, mimePart([]string{
				`Content-Type: text/plain; name="report.txt"`,
				`Content-Disposition: attachment; filename="report.txt"`,
			}, "REPORT\r\n")),
			bs: &goimap.BodyStructureMultiPart{Subtype: "mixed", Children: []goimap.BodyStructure{
				textLeaf("plain", 11, map[string]string{"charset": "utf-8"}),
				attachmentPart("text", "plain", "report.txt", "7bit", 8),
			}},
			sections:        map[string][]byte{"1": []byte("PLAIN BODY")},
			wantAttachments: []string{"report.txt|text/plain|attachment|inline=false"},
		},
		{
			name: "image referenced by Content-ID with no disposition",
			message: mixedMessage(plainBody, mimePart([]string{
				"Content-Type: image/png; name=\"pixel.png\"",
				"Content-Transfer-Encoding: base64",
				"Content-ID: <pixel-1>",
			}, "iVBORw0K\r\n")),
			bs: &goimap.BodyStructureMultiPart{Subtype: "mixed", Children: []goimap.BodyStructure{
				textLeaf("plain", 11, map[string]string{"charset": "utf-8"}),
				attachmentLeaf("image", "png", "<pixel-1>", ""),
			}},
			sections:        map[string][]byte{"1": []byte("PLAIN BODY")},
			wantAttachments: []string{"pixel.png|image/png||inline=true"},
		},
		{
			name:    "iMIP calendar part",
			message: mixedMessage(plainBody, calendarPart),
			bs: &goimap.BodyStructureMultiPart{Subtype: "mixed", Children: []goimap.BodyStructure{
				textLeaf("plain", 11, map[string]string{"charset": "utf-8"}),
				textLeaf("calendar", 27, map[string]string{"method": "REQUEST", "component": "VEVENT"}),
			}},
			sections: map[string][]byte{"1": []byte("PLAIN BODY"), "2": []byte("BEGIN:VCALENDAR")},
		},
		{
			name: "alternative with two html siblings",
			message: alternativeMessage(
				mimePart([]string{"Content-Type: text/html; charset=utf-8"}, "<p>FIRST</p>\r\n"),
				mimePart([]string{"Content-Type: text/html; charset=utf-8"}, "<p>SECOND</p>\r\n"),
			),
			bs: &goimap.BodyStructureMultiPart{Subtype: "alternative", Children: []goimap.BodyStructure{
				textLeaf("html", 15, map[string]string{"charset": "utf-8"}),
				textLeaf("html", 16, map[string]string{"charset": "utf-8"}),
			}},
			sections: map[string][]byte{"1": []byte("<p>FIRST</p>"), "2": []byte("<p>SECOND</p>")},
		},
	}
}

// TestClassifyAgreesAcrossBothOpenPaths drives one table through the full
// message walk (mailparse.Parse) and through the production open path
// (imap.OpenMessage) and requires both to agree on the body parts and the
// attachment set. The two paths classified parts on their own until ticket 13,
// and the alternative-HTML winner and the Content-ID inline flag already
// disagreed.
func TestClassifyAgreesAcrossBothOpenPaths(t *testing.T) {
	for _, row := range bodyAgreementRows() {
		t.Run(row.name, func(t *testing.T) {
			parsed, err := mailparse.Parse(strings.NewReader(row.message), mailparse.Options{})
			if err != nil {
				t.Fatalf("Parse: %v", err)
			}

			srv := newFakeOpenServer(t)
			srv.header = []byte("Subject: agreement\r\n\r\n")
			for label, data := range row.sections {
				srv.sections[label] = data
			}
			c := openTestConn(t, srv)
			opened, err := c.OpenMessage(t.Context(), 7, imap.OpenOptions{BodyStructure: row.bs})
			if err != nil {
				t.Fatalf("OpenMessage: %v", err)
			}

			if got, want := opened.Message.Plain, parsed.Plain; got != want {
				t.Errorf("Plain = %q on the IMAP path, %q on the parse path, want one answer", got, want)
			}
			if got, want := opened.Message.HTML, parsed.HTML; got != want {
				t.Errorf("HTML = %q on the IMAP path, %q on the parse path, want one answer", got, want)
			}
			imapAtts := describeAttachments(opened.Message.Attachments)
			parseAtts := describeAttachments(parsed.Attachments)
			if !slices.Equal(imapAtts, parseAtts) {
				t.Errorf("Attachments = %v on the IMAP path, %v on the parse path, want one set", imapAtts, parseAtts)
			}
			if !slices.Equal(imapAtts, row.wantAttachments) {
				t.Errorf("Attachments = %v, want %v", imapAtts, row.wantAttachments)
			}
			if got, want := len(opened.Message.Calendars), len(parsed.Calendars); got != want {
				t.Errorf("Calendars = %d on the IMAP path, %d on the parse path, want one count", got, want)
			}
		})
	}
}

// describeAttachments renders an attachment list as the tuples both paths must
// agree on.
func describeAttachments(atts []mailparse.Attachment) []string {
	out := make([]string, len(atts))
	for i, a := range atts {
		out[i] = fmt.Sprintf("%s|%s|%s|inline=%t", a.Filename, a.ContentType, a.Disposition, a.Inline)
	}
	return out
}
