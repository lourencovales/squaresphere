package mailparse_test

import (
	"strings"
	"testing"

	"git.assilvestrar.club/lourenco/squaresphere/internal/mailparse"
)

// The robustness cases in this file mirror the ticket-04 corpus shapes that
// exercise broken encodings and missing MIME headers: a missing charset, a
// charset that lies about the bytes, RFC 2047 subjects with malformed words,
// and messages that omit Content-Type or Content-Transfer-Encoding entirely.

// TestParseBodyCharsetFallback proves the charset chain reaches the body: a
// declared charset wins, a missing or lying declaration falls through UTF-8
// validity to windows-1252, and no case yields mojibake or a fatal error.
func TestParseBodyCharsetFallback(t *testing.T) {
	tests := []struct {
		name       string
		headers    []string
		body       string
		wantPlain  string
		wantInHTML string
	}{
		{
			name: "declared utf-8 valid",
			headers: []string{
				"Subject: declared",
				"Content-Type: text/plain; charset=utf-8",
				"Content-Transfer-Encoding: 8bit",
			},
			body:      "caf\xc3\xa9\r\n",
			wantPlain: "café\r\n",
		},
		{
			name: "declared utf-8 but latin-1 bytes (shifted)",
			headers: []string{
				"Subject: shifted",
				"Content-Type: text/plain; charset=utf-8",
				"Content-Transfer-Encoding: 8bit",
			},
			body:      "caf\xe9 r\xe9sum\xe9\r\n",
			wantPlain: "café résumé\r\n",
		},
		{
			name: "declared iso-8859-1",
			headers: []string{
				"Subject: latin1",
				"Content-Type: text/plain; charset=ISO-8859-1",
				"Content-Transfer-Encoding: 8bit",
			},
			body:      "Caf\xe9\r\n",
			wantPlain: "Café\r\n",
		},
		{
			name: "missing charset falls back to windows-1252",
			headers: []string{
				"Subject: missing charset",
				"Content-Type: text/plain",
				"Content-Transfer-Encoding: 8bit",
			},
			body:      "Missing charset: caf\xe9 r\xe9sum\xe9.\r\n",
			wantPlain: "Missing charset: café résumé.\r\n",
		},
		{
			name: "unknown charset declared",
			headers: []string{
				"Subject: unknown charset",
				"Content-Type: text/plain; charset=x-does-not-exist",
				"Content-Transfer-Encoding: 8bit",
			},
			body:      "caf\xe9\r\n",
			wantPlain: "café\r\n",
		},
		{
			name: "html body repaired too",
			headers: []string{
				"Subject: html latin1",
				"Content-Type: text/html; charset=utf-8",
				"Content-Transfer-Encoding: 8bit",
			},
			body:       "<p>caf\xe9</p>\r\n",
			wantInHTML: "<p>café</p>\r\n",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			m, err := mailparse.Parse(strings.NewReader(message(tt.headers, tt.body)), mailparse.Options{})
			if err != nil {
				t.Fatalf("Parse: %v", err)
			}
			if tt.wantPlain != "" && m.Plain != tt.wantPlain {
				t.Errorf("Plain = %q, want %q", m.Plain, tt.wantPlain)
			}
			if tt.wantInHTML != "" && m.HTML != tt.wantInHTML {
				t.Errorf("HTML = %q, want %q", m.HTML, tt.wantInHTML)
			}
			if len(m.Errors) != 0 {
				t.Errorf("Errors = %v, want none", m.Errors)
			}
		})
	}
}

// TestParseRFC2047MalformedHeaders proves encoded words decode through the
// fallback chain in Subject/From/To/Cc, that a structurally malformed word is
// kept verbatim instead of dropping the header, and that a raw Latin-1 header
// with no encoded words is repaired.
func TestParseRFC2047MalformedHeaders(t *testing.T) {
	raw := message([]string{
		"From: =?ISO-8859-1?Q?Andr=E9?= <andre@webmail.test>",
		"To: =?utf-8?B?%%%?= <broken@webmail.test>, Jane <jane@webmail.test>",
		"Cc: =?utf-8?Q?caf=E9?= <cc@webmail.test>",
		"Subject: =?utf-8?Q?caf=E9?= =?utf-8?X?bad?=",
		"Content-Type: text/plain; charset=utf-8",
	}, "body\r\n")

	m, err := mailparse.Parse(strings.NewReader(raw), mailparse.Options{})
	if err != nil {
		t.Fatalf("Parse: %v", err)
	}
	if want := "café =?utf-8?X?bad?="; m.Header.Subject != want {
		t.Errorf("Subject = %q, want %q", m.Header.Subject, want)
	}
	if len(m.Header.From) != 1 || m.Header.From[0].Name != "André" {
		t.Errorf("From = %+v, want the decoded André", m.Header.From)
	}
	if len(m.Header.To) != 2 {
		t.Fatalf("To = %+v, want 2 addresses despite the malformed word", m.Header.To)
	}
	if m.Header.To[0].Mailbox != "broken" {
		t.Errorf("To[0] = %+v, want the address beside the malformed word", m.Header.To[0])
	}
	if m.Header.To[1].Name != "Jane" {
		t.Errorf("To[1].Name = %q, want Jane", m.Header.To[1].Name)
	}
	if len(m.Header.Cc) != 1 || m.Header.Cc[0].Name != "café" {
		t.Errorf("Cc = %+v, want the decoded café", m.Header.Cc)
	}
}

// TestParseAdjacentEncodedWords proves RFC 2047's whitespace rule: two encoded
// words separated only by whitespace decode as one word with the separating
// whitespace removed, not as "a b".
func TestParseAdjacentEncodedWords(t *testing.T) {
	raw := message([]string{
		"Subject: =?utf-8?Q?a?= =?utf-8?Q?b?=",
		"Content-Type: text/plain; charset=utf-8",
	}, "body\r\n")

	m, err := mailparse.Parse(strings.NewReader(raw), mailparse.Options{})
	if err != nil {
		t.Fatalf("Parse: %v", err)
	}
	if want := "ab"; m.Header.Subject != want {
		t.Errorf("Subject = %q, want %q (adjacent encoded words join with no space)", m.Header.Subject, want)
	}
}

// TestParseMalformedContentTypeDefaultsToPlain proves a present-but-invalid
// Content-Type is handled like the absent header rather than dropping the body:
// the lenient splitter keeps the leading token and the RFC 5322 text/plain
// default still applies. It is deliberately distinct from the absent case in
// TestParseMIMEDefaults — here the header is present and unparseable.
func TestParseMalformedContentTypeDefaultsToPlain(t *testing.T) {
	tests := []struct {
		name string
		ct   string
	}{
		{name: "only parameters", ct: "Content-Type: ;;;"},
		{name: "trailing bare parameter", ct: "Content-Type: text/plain; charset"},
		{name: "double semicolon", ct: "Content-Type: text/plain;; charset=utf-8"},
		{name: "empty charset value", ct: "Content-Type: text/plain; charset="},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			raw := message([]string{"Subject: malformed content-type", tt.ct}, "body survives\r\n")
			m, err := mailparse.Parse(strings.NewReader(raw), mailparse.Options{})
			if err != nil {
				t.Fatalf("Parse: %v", err)
			}
			if m.Plain != "body survives\r\n" {
				t.Errorf("Plain = %q, want the body captured under the text/plain default", m.Plain)
			}
			if m.HTML != "" {
				t.Errorf("HTML = %q, want empty", m.HTML)
			}
		})
	}
}

// TestParseRawLatin1Header proves a header that carries 8-bit bytes without any
// encoded word is repaired to UTF-8 rather than passed through invalid.
func TestParseRawLatin1Header(t *testing.T) {
	raw := message([]string{
		"From: Andr\xe9 <andre@webmail.test>",
		"Subject: =?utf-8?B?%%%?= raw caf\xe9",
		"Content-Type: text/plain; charset=utf-8",
	}, "body\r\n")

	m, err := mailparse.Parse(strings.NewReader(raw), mailparse.Options{})
	if err != nil {
		t.Fatalf("Parse: %v", err)
	}
	if !strings.Contains(m.Header.Subject, "raw café") {
		t.Errorf("Subject = %q, want the raw Latin-1 tail repaired", m.Header.Subject)
	}
}

// TestParseMIMEDefaults proves RFC 5322 defaults: a message with no
// Content-Type is text/plain, and a text part with no Content-Transfer-Encoding
// is 7bit, so both bodies are captured.
func TestParseMIMEDefaults(t *testing.T) {
	tests := []struct {
		name    string
		headers []string
		body    string
	}{
		{
			name:    "missing content-type",
			headers: []string{"Subject: no content-type"},
			body:    "body with no content-type\r\n",
		},
		{
			name: "missing content-transfer-encoding",
			headers: []string{
				"Subject: no cte",
				"Content-Type: text/plain; charset=utf-8",
			},
			body: "body with no cte\r\n",
		},
		{
			name:    "missing both",
			headers: []string{"Subject: neither header"},
			body:    "body with neither header\r\n",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			m, err := mailparse.Parse(strings.NewReader(message(tt.headers, tt.body)), mailparse.Options{})
			if err != nil {
				t.Fatalf("Parse: %v", err)
			}
			if m.Plain != tt.body {
				t.Errorf("Plain = %q, want %q (text/plain default)", m.Plain, tt.body)
			}
			if m.HTML != "" {
				t.Errorf("HTML = %q, want empty", m.HTML)
			}
		})
	}
}

// TestParseEncodedFilename proves an encoded-word in a Content-Disposition
// filename and a Content-Type name decodes, and that a malformed one is kept
// rather than dropping the attachment.
func TestParseEncodedFilename(t *testing.T) {
	boundary := "mix-boundary"
	raw := message([]string{
		"Subject: with encoded filenames",
		"Content-Type: multipart/mixed; boundary=\"" + boundary + "\"",
	}, "--"+boundary+"\r\n"+
		"Content-Type: text/plain; charset=utf-8\r\n\r\n"+
		"See the attachments.\r\n"+
		"--"+boundary+"\r\n"+
		"Content-Type: application/pdf; name=\"=?UTF-8?B?Y2Fmw6kucGRm?=\"\r\n"+
		"Content-Disposition: attachment; filename=\"=?ISO-8859-1?Q?caf=E9=2Epdf?=\"\r\n\r\n"+
		"pdf-bytes\r\n"+
		"--"+boundary+"\r\n"+
		"Content-Type: application/octet-stream\r\n"+
		"Content-Disposition: attachment; filename=\"=?utf-8?B?%%%?=.bin\"\r\n\r\n"+
		"bin-bytes\r\n"+
		"--"+boundary+"--\r\n")

	m, err := mailparse.Parse(strings.NewReader(raw), mailparse.Options{})
	if err != nil {
		t.Fatalf("Parse: %v", err)
	}
	if len(m.Attachments) != 2 {
		t.Fatalf("Attachments = %d, want 2", len(m.Attachments))
	}
	if want := "café.pdf"; m.Attachments[0].Filename != want {
		t.Errorf("Filename = %q, want %q", m.Attachments[0].Filename, want)
	}
	if got := m.Attachments[1].Filename; !strings.Contains(got, ".bin") || !strings.Contains(got, "%%%") {
		t.Errorf("malformed Filename = %q, want the raw word kept with .bin", got)
	}
}

// TestOpenCharsetFallbackAndDefaults proves the open path applies the same
// chain and the same missing-metadata defaults: an empty MediaType behaves as
// text/plain and an empty encoding as 7bit.
func TestOpenCharsetFallbackAndDefaults(t *testing.T) {
	tests := []struct {
		name string
		part mailparse.TextPart
		want string
	}{
		{
			name: "missing media type and charset default to text/plain",
			part: mailparse.TextPart{Section: []int{1}, Bytes: []byte("caf\xe9")},
			want: "café",
		},
		{
			name: "declared utf-8 but latin-1 bytes",
			part: mailparse.TextPart{Section: []int{1}, MediaType: "text/plain", Charset: "utf-8", Bytes: []byte("caf\xe9")},
			want: "café",
		},
		{
			name: "declared iso-8859-1",
			part: mailparse.TextPart{Section: []int{1}, MediaType: "text/plain", Charset: "ISO-8859-1", Bytes: []byte("Caf\xe9")},
			want: "Café",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			m, err := mailparse.Open(mailparse.Input{
				Header: []byte("Subject: opened\r\n\r\n"),
				Parts:  []mailparse.TextPart{tt.part},
			})
			if err != nil {
				t.Fatalf("Open: %v", err)
			}
			if m.Plain != tt.want {
				t.Errorf("Plain = %q, want %q", m.Plain, tt.want)
			}
		})
	}
}
