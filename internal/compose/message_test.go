package compose_test

import (
	"bytes"
	"io"
	"mime"
	"net/mail"
	"strings"
	"testing"
	"time"

	"git.assilvestrar.club/lourenco/squaresphere/internal/compose"
	"github.com/emersion/go-message"
	gomail "github.com/emersion/go-message/mail"
)

// fixedDate is used in round-trip tests so the Date header is deterministic.
var fixedDate = time.Date(2026, time.March, 4, 10, 30, 0, 0, time.UTC)

func mustAddress(t *testing.T, s string) *mail.Address {
	t.Helper()
	a, err := mail.ParseAddress(s)
	if err != nil {
		t.Fatalf("ParseAddress(%q): %v", s, err)
	}
	return a
}

func build(t *testing.T, msg *compose.Message) *message.Entity {
	t.Helper()
	var buf bytes.Buffer
	if err := compose.Write(&buf, msg); err != nil {
		t.Fatalf("Write: %v", err)
	}
	raw := buf.Bytes()
	// A value that escaped its field would leave a CRLF-terminated line whose
	// field name is X-Injected. Substring occurrences inside a value (after the
	// CRLF has been stripped) are harmless and expected.
	if bytes.Contains(raw, []byte("\r\nX-Injected:")) || bytes.HasPrefix(raw, []byte("X-Injected:")) {
		t.Fatalf("raw message contains an injected header:\n%s", raw)
	}
	e, err := message.Read(bytes.NewReader(raw))
	if err != nil {
		t.Fatalf("message.Read: %v\nraw:\n%s", err, raw)
	}
	return e
}

func mediaType(t *testing.T, e *message.Entity) string {
	t.Helper()
	mt, _, err := e.Header.ContentType()
	if err != nil {
		t.Fatalf("ContentType: %v", err)
	}
	return mt
}

func readBody(t *testing.T, e *message.Entity) string {
	t.Helper()
	b, err := io.ReadAll(e.Body)
	if err != nil {
		t.Fatalf("read body: %v", err)
	}
	return string(b)
}

// nextPart returns the next part or fails.
func nextPart(t *testing.T, mr message.MultipartReader) *message.Entity {
	t.Helper()
	p, err := mr.NextPart()
	if err != nil {
		t.Fatalf("NextPart: %v", err)
	}
	return p
}

func TestWriteMultipartAlternativeRoundTrip(t *testing.T) {
	msg := &compose.Message{
		From:    []*mail.Address{mustAddress(t, "Alice <alice@example.com>")},
		To:      []*mail.Address{mustAddress(t, "Bob <bob@example.com>")},
		Cc:      []*mail.Address{mustAddress(t, "Carol <carol@example.com>")},
		ReplyTo: []*mail.Address{mustAddress(t, "support@example.com")},
		Subject: "Grüße aus dem Urlaub",
		Date:    fixedDate,
		Text:    "plain body",
		HTML:    "<p>html body</p>",
	}

	e := build(t, msg)

	if got := mediaType(t, e); got != "multipart/alternative" {
		t.Fatalf("media type = %q, want multipart/alternative", got)
	}
	if got, err := e.Header.Text("Subject"); err != nil || got != msg.Subject {
		t.Errorf("Subject = %q (err %v), want %q", got, err, msg.Subject)
	}
	if got := e.Header.Get("Date"); got != fixedDate.Format("Mon, 02 Jan 2006 15:04:05 -0700") {
		t.Errorf("Date = %q", got)
	}

	to, err := gomail.ParseAddressList(e.Header.Get("To"))
	if err != nil || len(to) != 1 || to[0].Address != "bob@example.com" {
		t.Errorf("To = %v (err %v), want bob@example.com", to, err)
	}
	cc, err := gomail.ParseAddressList(e.Header.Get("Cc"))
	if err != nil || len(cc) != 1 || cc[0].Address != "carol@example.com" {
		t.Errorf("Cc = %v (err %v), want carol@example.com", cc, err)
	}

	mr := e.MultipartReader()
	if mr == nil {
		t.Fatal("no multipart reader")
	}
	plain := nextPart(t, mr)
	if got := mediaType(t, plain); got != "text/plain" {
		t.Errorf("first part type = %q, want text/plain (plain must come first)", got)
	}
	if got := readBody(t, plain); got != msg.Text {
		t.Errorf("plain body = %q, want %q", got, msg.Text)
	}

	htmlPart := nextPart(t, mr)
	if got := mediaType(t, htmlPart); got != "text/html" {
		t.Errorf("second part type = %q, want text/html", got)
	}
	if got := readBody(t, htmlPart); got != msg.HTML {
		t.Errorf("html body = %q, want %q", got, msg.HTML)
	}

	if _, err := mr.NextPart(); err != io.EOF {
		t.Errorf("expected exactly two parts, got err %v", err)
	}
}

func TestWritePlainOnlyRoundTrip(t *testing.T) {
	e := build(t, &compose.Message{
		From:    []*mail.Address{mustAddress(t, "alice@example.com")},
		To:      []*mail.Address{mustAddress(t, "bob@example.com")},
		Subject: "hello",
		Date:    fixedDate,
		Text:    "just plain",
	})

	if got := mediaType(t, e); got != "text/plain" {
		t.Fatalf("media type = %q, want text/plain", got)
	}
	if got := readBody(t, e); got != "just plain" {
		t.Errorf("body = %q", got)
	}
}

func TestWriteHTMLOnlyRoundTrip(t *testing.T) {
	e := build(t, &compose.Message{
		From:    []*mail.Address{mustAddress(t, "alice@example.com")},
		To:      []*mail.Address{mustAddress(t, "bob@example.com")},
		Subject: "hello",
		Date:    fixedDate,
		HTML:    "<b>just html</b>",
	})

	if got := mediaType(t, e); got != "text/html" {
		t.Fatalf("media type = %q, want text/html", got)
	}
	if got := readBody(t, e); got != "<b>just html</b>" {
		t.Errorf("body = %q", got)
	}
}

func TestWriteAttachmentRoundTrip(t *testing.T) {
	payload := []byte{0x00, 0x01, 0x02, 'p', 'd', 'f', 0xff}
	msg := &compose.Message{
		From:    []*mail.Address{mustAddress(t, "alice@example.com")},
		To:      []*mail.Address{mustAddress(t, "bob@example.com")},
		Subject: "with attachment",
		Date:    fixedDate,
		Text:    "see attached",
		HTML:    "<p>see attached</p>",
		Attachments: []compose.Attachment{{
			Filename: "report.pdf",
			Data:     payload,
		}},
	}

	e := build(t, msg)

	if got := mediaType(t, e); got != "multipart/mixed" {
		t.Fatalf("top media type = %q, want multipart/mixed", got)
	}

	mr := e.MultipartReader()
	if mr == nil {
		t.Fatal("no multipart reader")
	}

	// First part is the multipart/alternative body.
	body := nextPart(t, mr)
	if got := mediaType(t, body); got != "multipart/alternative" {
		t.Fatalf("body part type = %q, want multipart/alternative", got)
	}
	alt := body.MultipartReader()
	plain := nextPart(t, alt)
	if got := readBody(t, plain); got != msg.Text {
		t.Errorf("plain body = %q, want %q", got, msg.Text)
	}
	htmlPart := nextPart(t, alt)
	if got := readBody(t, htmlPart); got != msg.HTML {
		t.Errorf("html body = %q, want %q", got, msg.HTML)
	}

	// Second part is the attachment.
	att := nextPart(t, mr)
	disp, params, err := att.Header.ContentDisposition()
	if err != nil {
		t.Fatalf("ContentDisposition: %v", err)
	}
	if disp != "attachment" {
		t.Errorf("disposition = %q, want attachment", disp)
	}
	if params["filename"] != "report.pdf" {
		t.Errorf("filename = %q, want report.pdf", params["filename"])
	}
	if got := mediaType(t, att); got != "application/pdf" {
		t.Errorf("attachment type = %q, want application/pdf", got)
	}
	if got := readBody(t, att); !bytes.Equal([]byte(got), payload) {
		t.Errorf("attachment data = %v, want %v", []byte(got), payload)
	}

	if _, err := mr.NextPart(); err != io.EOF {
		t.Errorf("expected exactly two parts, got err %v", err)
	}
}

func TestWriteStripsSubjectHeaderInjection(t *testing.T) {
	e := build(t, &compose.Message{
		From:    []*mail.Address{mustAddress(t, "alice@example.com")},
		To:      []*mail.Address{mustAddress(t, "bob@example.com")},
		Subject: "Hello\r\nX-Injected: yes",
		Date:    fixedDate,
		Text:    "body",
	})

	if got := e.Header.Get("X-Injected"); got != "" {
		t.Fatalf("injected header present: %q", got)
	}
	got, err := e.Header.Text("Subject")
	if err != nil {
		t.Fatalf("Text(Subject): %v", err)
	}
	if got != "HelloX-Injected: yes" {
		t.Errorf("Subject = %q, want the CRLF stripped", got)
	}
}

func TestWriteStripsAddressHeaderInjection(t *testing.T) {
	// net/mail passes the domain part of an addr-spec through verbatim, so a
	// CRLF here would inject a header unless the writer strips it.
	e := build(t, &compose.Message{
		From: []*mail.Address{mustAddress(t, "alice@example.com")},
		To: []*mail.Address{{
			Address: "eve@example.com\r\nX-Injected: yes",
		}},
		Subject: "hi",
		Date:    fixedDate,
		Text:    "body",
	})

	if got := e.Header.Get("X-Injected"); got != "" {
		t.Fatalf("injected header present: %q", got)
	}
	if e.Header.Get("To") == "" {
		t.Fatal("To header missing")
	}
}

func TestWriteStripsAttachmentFilenameInjection(t *testing.T) {
	e := build(t, &compose.Message{
		From:    []*mail.Address{mustAddress(t, "alice@example.com")},
		To:      []*mail.Address{mustAddress(t, "bob@example.com")},
		Subject: "hi",
		Date:    fixedDate,
		Text:    "body",
		Attachments: []compose.Attachment{{
			Filename: "evil\r\nX-Injected: yes.txt",
			Data:     []byte("data"),
		}},
	})

	if got := e.Header.Get("X-Injected"); got != "" {
		t.Fatalf("injected header present: %q", got)
	}

	mr := e.MultipartReader()
	_ = nextPart(t, mr) // body
	att := nextPart(t, mr)
	_, params, err := att.Header.ContentDisposition()
	if err != nil {
		t.Fatalf("ContentDisposition: %v", err)
	}
	if params["filename"] != "evilX-Injected: yes.txt" {
		t.Errorf("filename = %q, want CRLF stripped", params["filename"])
	}
}

func TestWriteStripsAttachmentContentTypeInjection(t *testing.T) {
	// A quoted parameter value can carry CR/LF through mime.ParseMediaType;
	// the writer must strip it before re-emitting the Content-Type header.
	e := build(t, &compose.Message{
		From:    []*mail.Address{mustAddress(t, "alice@example.com")},
		To:      []*mail.Address{mustAddress(t, "bob@example.com")},
		Subject: "hi",
		Date:    fixedDate,
		Text:    "body",
		Attachments: []compose.Attachment{{
			Filename:    "a.txt",
			ContentType: "text/plain; x=\"a\r\nX-Injected: 1\"",
			Data:        []byte("data"),
		}},
	})

	if got := e.Header.Get("X-Injected"); got != "" {
		t.Fatalf("injected header present: %q", got)
	}

	mr := e.MultipartReader()
	_ = nextPart(t, mr) // body
	att := nextPart(t, mr)
	mt, params, err := att.Header.ContentType()
	if err != nil {
		t.Fatalf("ContentType: %v", err)
	}
	if mt != "text/plain" {
		t.Errorf("attachment type = %q, want text/plain", mt)
	}
	if params["x"] != "aX-Injected: 1" {
		t.Errorf("param x = %q, want the CRLF stripped", params["x"])
	}
}

func TestWriteStripsDisplayNameInjection(t *testing.T) {
	// mail.Address.Name is emitted in a header phrase; a CRLF there would
	// terminate the To field and inject a new one.
	e := build(t, &compose.Message{
		From: []*mail.Address{mustAddress(t, "alice@example.com")},
		To: []*mail.Address{{
			Name:    "Evil\r\nX-Injected: yes",
			Address: "eve@example.com",
		}},
		Subject: "hi",
		Date:    fixedDate,
		Text:    "body",
	})

	if got := e.Header.Get("X-Injected"); got != "" {
		t.Fatalf("injected header present: %q", got)
	}
	if e.Header.Get("To") == "" {
		t.Fatal("To header missing")
	}
}

func TestWriteStripsNULInHeader(t *testing.T) {
	var buf bytes.Buffer
	msg := &compose.Message{
		From:    []*mail.Address{mustAddress(t, "alice@example.com")},
		To:      []*mail.Address{mustAddress(t, "bob@example.com")},
		Subject: "Hello\x00World",
		Date:    fixedDate,
		Text:    "body",
	}
	if err := compose.Write(&buf, msg); err != nil {
		t.Fatalf("Write: %v", err)
	}
	raw := buf.Bytes()
	if bytes.IndexByte(raw, 0) >= 0 {
		t.Fatalf("written message contains a NUL byte:\n%q", raw)
	}
	e, err := message.Read(bytes.NewReader(raw))
	if err != nil {
		t.Fatalf("message.Read: %v\nraw:\n%s", err, raw)
	}
	if got, err := e.Header.Text("Subject"); err != nil || got != "HelloWorld" {
		t.Errorf("Subject = %q (err %v), want the NUL stripped", got, err)
	}
}

func TestWriteAttachmentOnlyOmitsBodyPart(t *testing.T) {
	payload := []byte("data")
	e := build(t, &compose.Message{
		From:    []*mail.Address{mustAddress(t, "alice@example.com")},
		To:      []*mail.Address{mustAddress(t, "bob@example.com")},
		Subject: "attachment only",
		Date:    fixedDate,
		Attachments: []compose.Attachment{{
			Filename: "report.pdf",
			Data:     payload,
		}},
	})

	if got := mediaType(t, e); got != "multipart/mixed" {
		t.Fatalf("top media type = %q, want multipart/mixed", got)
	}
	mr := e.MultipartReader()
	if mr == nil {
		t.Fatal("no multipart reader")
	}
	part := nextPart(t, mr)
	if got := mediaType(t, part); got != "application/pdf" {
		t.Errorf("first part type = %q, want application/pdf (the attachment, no body part)", got)
	}
	if got := readBody(t, part); got != string(payload) {
		t.Errorf("first part body = %q, want the attachment payload", got)
	}
	if _, err := mr.NextPart(); err != io.EOF {
		t.Errorf("expected exactly one part, got err %v", err)
	}
}

// singleAttachmentDisposition writes a message with one attachment and returns
// the attachment part's raw Content-Disposition, so a test can assert the wire
// form rather than only what a parser recovers from it.
func singleAttachmentDisposition(t *testing.T, filename string) string {
	t.Helper()
	e := build(t, &compose.Message{
		From:    []*mail.Address{mustAddress(t, "alice@example.com")},
		To:      []*mail.Address{mustAddress(t, "bob@example.com")},
		Subject: "hi",
		Date:    fixedDate,
		Text:    "body",
		Attachments: []compose.Attachment{{
			Filename: filename,
			Data:     []byte("data"),
		}},
	})
	mr := e.MultipartReader()
	_ = nextPart(t, mr) // the multipart/alternative body
	att := nextPart(t, mr)
	return att.Header.Get("Content-Disposition")
}

// TestWriteAttachmentFilenameEncoding pins the Content-Disposition parameter
// form. A non-ASCII filename travels as an RFC 2231 extended parameter
// (`filename*=` with the `utf-8` charset prefix) with an ASCII-only
// `filename="…"` fallback ahead of it; an
// RFC 2047 encoded word inside the parameter is what the writer used to emit and
// what some clients show verbatim or refuse (finding L2-F).
func TestWriteAttachmentFilenameEncoding(t *testing.T) {
	tests := []struct {
		name     string
		filename string
		// wantRaw is a substring the raw header must carry.
		wantRaw []string
		// wantExtended reports whether filename*= must be present.
		wantExtended bool
		// wantFilename is what a parser recovers, which is the name the
		// recipient's client shows.
		wantFilename string
	}{
		{
			name:         "ascii token needs no quotes and no extended form",
			filename:     "notes.txt",
			wantRaw:      []string{"attachment; filename=notes.txt"},
			wantExtended: false,
			wantFilename: "notes.txt",
		},
		{
			name:         "ascii with a space is quoted and stays plain",
			filename:     "report final.pdf",
			wantRaw:      []string{`filename="report final.pdf"`},
			wantExtended: false,
			wantFilename: "report final.pdf",
		},
		{
			name:         "non-ascii is extended with an ascii fallback",
			filename:     "résumé_final.pdf",
			wantRaw:      []string{"filename=r_sum__final.pdf", "filename*=utf-8''r%C3%A9sum%C3%A9_final.pdf"},
			wantExtended: true,
			wantFilename: "résumé_final.pdf",
		},
		{
			name:         "space quote and non-ascii survive intact",
			filename:     `ré"sumé's report.pdf`,
			wantRaw:      []string{"filename*=utf-8''r%C3%A9%22sum%C3%A9%27s%20report.pdf"},
			wantExtended: true,
			wantFilename: `ré"sumé's report.pdf`,
		},
		{
			name:         "crlf is stripped before encoding",
			filename:     "rés\r\numé.pdf",
			wantRaw:      []string{"filename*=utf-8''r%C3%A9sum%C3%A9.pdf"},
			wantExtended: true,
			wantFilename: "résumé.pdf",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			raw := singleAttachmentDisposition(t, tt.filename)
			if strings.Contains(raw, "=?") {
				t.Errorf("Content-Disposition = %q, want no RFC 2047 encoded word in a parameter", raw)
			}
			for _, want := range tt.wantRaw {
				if !strings.Contains(raw, want) {
					t.Errorf("Content-Disposition = %q, want it to contain %q", raw, want)
				}
			}
			if got := strings.Contains(raw, "filename*="); got != tt.wantExtended {
				t.Errorf("Content-Disposition = %q, filename*= present = %v, want %v", raw, got, tt.wantExtended)
			}
			_, params, err := mime.ParseMediaType(raw)
			if err != nil {
				t.Fatalf("ParseMediaType(%q): %v", raw, err)
			}
			if params["filename"] != tt.wantFilename {
				t.Errorf("filename = %q, want %q (raw %q)", params["filename"], tt.wantFilename, raw)
			}
		})
	}
}
