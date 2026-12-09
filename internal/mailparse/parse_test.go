package mailparse_test

import (
	"strings"
	"testing"

	"git.assilvestrar.club/lourenco/squaresphere/internal/mailparse"
)

// The corpus shapes below mirror scripts/import-corpus.sh byte for byte in
// structure (the same MIME cases ticket 04 guarantees), so a regression in the
// parser against the seeded corpus shows up here without a server.

// message assembles a raw RFC 822 message from header lines and a body.
func message(headers []string, body string) string {
	return strings.Join(headers, "\r\n") + "\r\n\r\n" + body
}

// TestParseMultipartAlternative proves both bodies are captured, plain and raw
// HTML, regardless of part order (ADR-0008 decides what the reader shows).
func TestParseMultipartAlternative(t *testing.T) {
	boundary := "alt-boundary"
	raw := message([]string{
		"From: Dev Fixture <fixture@webmail.test>",
		"To: Fixture Inbox <inbox@webmail.test>",
		"Subject: Fixture message 000 (multipart-alternative)",
		"Date: Tue, 06 Oct 2026 12:00:00 +0000",
		"Message-ID: <fixture-000@webmail.test>",
		"MIME-Version: 1.0",
		"Content-Type: multipart/alternative; boundary=\"" + boundary + "\"",
	}, "--"+boundary+"\r\n"+
		"Content-Type: text/plain; charset=utf-8\r\n"+
		"Content-Transfer-Encoding: 7bit\r\n\r\n"+
		"Plain alternative for the fixture.\r\n"+
		"--"+boundary+"\r\n"+
		"Content-Type: text/html; charset=utf-8\r\n"+
		"Content-Transfer-Encoding: 7bit\r\n\r\n"+
		"<p>HTML alternative <b>fixture</b></p>\r\n"+
		"--"+boundary+"--\r\n")

	m, err := mailparse.Parse(strings.NewReader(raw), mailparse.Options{})
	if err != nil {
		t.Fatalf("Parse: %v", err)
	}
	if !strings.Contains(m.Plain, "Plain alternative for the fixture.") {
		t.Errorf("Plain = %q, want the text/plain alternative", m.Plain)
	}
	if !strings.Contains(m.HTML, "<b>fixture</b>") {
		t.Errorf("HTML = %q, want the text/html alternative", m.HTML)
	}
	if m.Truncated {
		t.Error("Truncated = true for a small multipart/alternative")
	}
}

// TestParseRFC2047Subject proves an ISO-8859-1 encoded word decodes, not just
// passes through.
func TestParseRFC2047Subject(t *testing.T) {
	raw := message([]string{
		"From: Dev Fixture <fixture@webmail.test>",
		"Subject: =?ISO-8859-1?Q?Fixtures=5B000=5D_Caf=E9?=",
		"Content-Type: text/plain; charset=utf-8",
	}, "Body with an RFC 2047 subject.\r\n")

	m, err := mailparse.Parse(strings.NewReader(raw), mailparse.Options{})
	if err != nil {
		t.Fatalf("Parse: %v", err)
	}
	if want := "Fixtures[000] Café"; m.Header.Subject != want {
		t.Errorf("Subject = %q, want %q", m.Header.Subject, want)
	}
}

// TestParseHTMLOnly proves an html-only message fills HTML and leaves Plain
// empty rather than inventing a body.
func TestParseHTMLOnly(t *testing.T) {
	raw := message([]string{
		"Subject: html only",
		"Content-Type: text/html; charset=utf-8",
		"Content-Transfer-Encoding: 8bit",
	}, `<html><body><p>HTML only.</p></body></html>`+"\r\n")

	m, err := mailparse.Parse(strings.NewReader(raw), mailparse.Options{})
	if err != nil {
		t.Fatalf("Parse: %v", err)
	}
	if !strings.Contains(m.HTML, "<p>HTML only.</p>") {
		t.Errorf("HTML = %q, want the html body", m.HTML)
	}
	if m.Plain != "" {
		t.Errorf("Plain = %q, want empty for an html-only message", m.Plain)
	}
}

// TestParseEmptyBody proves a message with no body parses without error.
func TestParseEmptyBody(t *testing.T) {
	raw := message([]string{
		"Subject: empty",
		"Content-Type: text/plain; charset=utf-8",
	}, "")

	m, err := mailparse.Parse(strings.NewReader(raw), mailparse.Options{})
	if err != nil {
		t.Fatalf("Parse: %v", err)
	}
	if m.Plain != "" {
		t.Errorf("Plain = %q, want empty", m.Plain)
	}
}

// TestParseMissingCharset proves a part with no charset still yields its bytes
// (the charset fallback chain is ticket 20's; here the bytes must survive).
func TestParseMissingCharset(t *testing.T) {
	raw := message([]string{
		"Subject: missing charset",
		"Content-Type: text/plain",
		"Content-Transfer-Encoding: 8bit",
	}, "Missing charset: caf\xe9 r\xe9sum\xe9.\r\n")

	m, err := mailparse.Parse(strings.NewReader(raw), mailparse.Options{})
	if err != nil {
		t.Fatalf("Parse: %v", err)
	}
	if !strings.Contains(m.Plain, "caf") {
		t.Errorf("Plain = %q, want the raw body bytes preserved", m.Plain)
	}
}

// TestParseMalformedBase64 proves corrupt base64 is not fatal: the decodable
// prefix survives and the failure, if any, is collected per part.
func TestParseMalformedBase64(t *testing.T) {
	raw := message([]string{
		"Subject: malformed base64",
		"Content-Type: text/plain; charset=utf-8",
		"Content-Transfer-Encoding: base64",
	}, "QmFzZTY0Qm9keUZvckZpeHR1cmU=\r\n@@not-base64**&&\r\n")

	m, err := mailparse.Parse(strings.NewReader(raw), mailparse.Options{})
	if err != nil {
		t.Fatalf("Parse returned a fatal error: %v", err)
	}
	if !strings.HasPrefix(m.Plain, "Base64BodyForFixture") {
		t.Errorf("Plain = %q, want the decodable prefix preserved", m.Plain)
	}
}

// TestParseRFC822Attachment proves an embedded message is listed as an
// attachment with its media type, and its bytes are not read into a body.
func TestParseRFC822Attachment(t *testing.T) {
	boundary := "mix-boundary"
	raw := message([]string{
		"Subject: with attachment",
		"Content-Type: multipart/mixed; boundary=\"" + boundary + "\"",
	}, "--"+boundary+"\r\n"+
		"Content-Type: text/plain; charset=utf-8\r\n"+
		"Content-Transfer-Encoding: 7bit\r\n\r\n"+
		"See the attached message.\r\n"+
		"--"+boundary+"\r\n"+
		"Content-Type: message/rfc822\r\n"+
		"Content-Transfer-Encoding: 7bit\r\n\r\n"+
		"From: Inner Sender <inner@webmail.test>\r\n"+
		"Subject: Attached message\r\n\r\n"+
		"Body of the attached message.\r\n"+
		"--"+boundary+"--\r\n")

	m, err := mailparse.Parse(strings.NewReader(raw), mailparse.Options{})
	if err != nil {
		t.Fatalf("Parse: %v", err)
	}
	if len(m.Attachments) != 1 {
		t.Fatalf("Attachments = %d, want 1 (the embedded message)", len(m.Attachments))
	}
	if got := m.Attachments[0].ContentType; got != "message/rfc822" {
		t.Errorf("attachment ContentType = %q, want message/rfc822", got)
	}
	if !strings.Contains(m.Plain, "See the attached message.") {
		t.Errorf("Plain = %q, want the inline text part", m.Plain)
	}
}

// TestParseTruncatesLargeBody proves the parser caps a body read and reports the
// truncation instead of buffering the whole part.
func TestParseTruncatesLargeBody(t *testing.T) {
	body := strings.Repeat("x", 100)
	raw := message([]string{
		"Subject: large",
		"Content-Type: text/plain; charset=utf-8",
	}, body)

	m, err := mailparse.Parse(strings.NewReader(raw), mailparse.Options{MaxPartBytes: 16})
	if err != nil {
		t.Fatalf("Parse: %v", err)
	}
	if !m.Truncated || !m.PlainTruncated {
		t.Errorf("Truncated = %v / PlainTruncated = %v, want both true", m.Truncated, m.PlainTruncated)
	}
	if len(m.Plain) != 16 {
		t.Errorf("len(Plain) = %d, want the 16-byte cap", len(m.Plain))
	}
}

// TestOpenBuildsModelFromFetchedParts proves the open path decodes the header
// and the fetched text part without a full message stream.
func TestOpenBuildsModelFromFetchedParts(t *testing.T) {
	in := mailparse.Input{
		Header: []byte("From: Dev Fixture <fixture@webmail.test>\r\nSubject: Opened\r\n\r\n"),
		Parts: []mailparse.TextPart{{
			Section:   []int{1},
			MediaType: "text/plain",
			Charset:   "utf-8",
			Encoding:  "7bit",
			Bytes:     []byte("opened body"),
		}},
	}

	m, err := mailparse.Open(in)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	if m.Header.Subject != "Opened" {
		t.Errorf("Subject = %q, want Opened", m.Header.Subject)
	}
	if m.Plain != "opened body" {
		t.Errorf("Plain = %q, want the fetched body", m.Plain)
	}
	if len(m.Header.From) != 1 || m.Header.From[0].Mailbox != "fixture" {
		t.Errorf("From = %+v, want the decoded fixture address", m.Header.From)
	}
}

// TestOpenSanitizesCallerMetadata proves Open CR/LF-sanitizes the
// BODYSTRUCTURE-derived attachment metadata and cid map it is handed, so a raw
// header byte cannot reach the model.
func TestOpenSanitizesCallerMetadata(t *testing.T) {
	in := mailparse.Input{
		Header: []byte("Subject: x\r\n\r\n"),
		Attachments: []mailparse.Attachment{{
			Section:     []int{2},
			Filename:    "bad\rname.txt",
			ContentType: "application/octet-stream\rX-Injected: 1",
			Disposition: "attachment\rX-Injected: 2",
			ContentID:   "cid\rX",
		}},
		InlineCID: map[string]string{"cid\rX": "2\rX"},
	}

	m, err := mailparse.Open(in)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	if len(m.Attachments) != 1 {
		t.Fatalf("Attachments = %d, want 1", len(m.Attachments))
	}
	a := m.Attachments[0]
	for name, got := range map[string]string{
		"Filename":    a.Filename,
		"ContentType": a.ContentType,
		"Disposition": a.Disposition,
		"ContentID":   a.ContentID,
	} {
		if strings.ContainsAny(got, "\r\n") {
			t.Errorf("%s = %q, still carries a newline", name, got)
		}
	}
	for id, section := range m.InlineCID {
		if strings.ContainsAny(id+section, "\r\n") {
			t.Errorf("InlineCID entry %q -> %q still carries a newline", id, section)
		}
	}
}

// TestOpenDecodesBase64AndFlagsTruncation proves a fetched part is transfer
// decoded and that a part capped on the wire is reported truncated.
func TestOpenDecodesBase64AndFlagsTruncation(t *testing.T) {
	in := mailparse.Input{
		Header: []byte("Subject: encoded\r\n\r\n"),
		Parts: []mailparse.TextPart{{
			Section:   []int{1},
			MediaType: "text/plain",
			Charset:   "utf-8",
			Encoding:  "base64",
			Bytes:     []byte("aGVsbG8="),
			Truncated: true,
		}},
	}

	m, err := mailparse.Open(in)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	if m.Plain != "hello" {
		t.Errorf("Plain = %q, want the base64-decoded body", m.Plain)
	}
	if !m.Truncated || !m.PlainTruncated {
		t.Errorf("Truncated = %v / PlainTruncated = %v, want both true", m.Truncated, m.PlainTruncated)
	}
}

// TestSalvageHeaderDropsUnparseableLines proves the salvage step keeps a header
// block usable when one of its lines is not a field: net/mail rejects the whole
// block, so the malformed line is dropped, the rest is parsed, and the second
// result names what was lost.
func TestSalvageHeaderDropsUnparseableLines(t *testing.T) {
	raw := []byte("From: ana@example.test\r\n" +
		"this line has no colon\r\n" +
		"Subject: still here\r\n")

	got, dropped := mailparse.SalvageHeader(raw)
	if dropped == "" {
		t.Fatal("no salvage report for a block net/mail rejects")
	}
	if want := "still here"; got.Get("Subject") != want {
		t.Errorf("Subject = %q, want %q", got.Get("Subject"), want)
	}
	if want := "ana@example.test"; got.Get("From") != want {
		t.Errorf("From = %q, want %q", got.Get("From"), want)
	}
}

// TestSalvageHeaderDropsLeadingContinuation proves a block whose first line is
// a continuation — the other shape net/mail rejects — is salvaged the same way:
// the orphan line goes and the fields after it survive.
func TestSalvageHeaderDropsLeadingContinuation(t *testing.T) {
	raw := []byte(" continued from nowhere\r\nSubject: after the orphan\r\n")

	got, dropped := mailparse.SalvageHeader(raw)
	if dropped == "" {
		t.Fatal("no salvage report for a block starting with a continuation")
	}
	if want := "after the orphan"; got.Get("Subject") != want {
		t.Errorf("Subject = %q, want %q", got.Get("Subject"), want)
	}
}

// TestSalvageHeaderKeepsACleanBlock proves a well-formed block reports nothing
// dropped, so a decode that needs no salvage is not recorded as degraded.
func TestSalvageHeaderKeepsACleanBlock(t *testing.T) {
	raw := []byte("Subject: folded\r\n over two lines\r\nFrom: ana@example.test\r\n")

	got, dropped := mailparse.SalvageHeader(raw)
	if dropped != "" {
		t.Errorf("a clean block reported %q dropped", dropped)
	}
	if want := "folded over two lines"; got.Get("Subject") != want {
		t.Errorf("Subject = %q, want %q", got.Get("Subject"), want)
	}
}

// TestSalvageHeaderEmptyBlock proves a message with no header section yields an
// empty header and nothing to report, rather than an error.
func TestSalvageHeaderEmptyBlock(t *testing.T) {
	got, dropped := mailparse.SalvageHeader(nil)
	if dropped != "" {
		t.Errorf("empty block reported %q dropped", dropped)
	}
	if len(got) != 0 {
		t.Errorf("empty block yielded %d fields, want none", len(got))
	}
}
