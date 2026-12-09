package mailparse_test

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	"git.assilvestrar.club/lourenco/squaresphere/internal/mailparse"
)

// The tests in this file cover ticket 21's robustness rules end to end through
// Parse: nested multiparts, ADR-0008 alternative selection, lenient transfer
// encodings, header folding/duplication/sanitization, and bounded recursion.

// part renders one MIME part with its header lines and body.
func part(headers []string, body string) string {
	return strings.Join(headers, "\r\n") + "\r\n\r\n" + body
}

// alternativeMessage builds a multipart/alternative body whose parts are given
// in document order.
func alternativeMessage(parts ...string) string {
	const boundary = "alt-boundary"
	body := ""
	for _, p := range parts {
		body += "--" + boundary + "\r\n" + p
	}
	body += "--" + boundary + "--\r\n"
	return message([]string{
		"From: Dev Fixture <fixture@webmail.test>",
		"Subject: alternative ordering",
		"MIME-Version: 1.0",
		"Content-Type: multipart/alternative; boundary=\"" + boundary + "\"",
	}, body)
}

// TestParseAlternativePrefersPlainEitherOrder proves text/plain is captured
// whenever it is present, with the plain body in Plain and the html body in
// HTML, no matter which sibling comes first (ADR-0008: never assume plain is
// first). The reader's plain preference then selects Plain.
func TestParseAlternativePrefersPlainEitherOrder(t *testing.T) {
	const plain = "Plain alternative body."
	const html = "<p>HTML alternative body.</p>"
	plainPart := part([]string{"Content-Type: text/plain; charset=utf-8", "Content-Transfer-Encoding: 7bit"}, plain+"\r\n")
	htmlPart := part([]string{"Content-Type: text/html; charset=utf-8", "Content-Transfer-Encoding: 7bit"}, html+"\r\n")

	tests := []struct {
		name  string
		parts []string
	}{
		{name: "plain before html", parts: []string{plainPart, htmlPart}},
		{name: "html before plain", parts: []string{htmlPart, plainPart}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			m, err := mailparse.Parse(strings.NewReader(alternativeMessage(tt.parts...)), mailparse.Options{})
			if err != nil {
				t.Fatalf("Parse: %v", err)
			}
			if !strings.Contains(m.Plain, plain) {
				t.Errorf("Plain = %q, want the text/plain alternative", m.Plain)
			}
			if !strings.Contains(m.HTML, html) {
				t.Errorf("HTML = %q, want the text/html alternative", m.HTML)
			}
			if len(m.Errors) != 0 {
				t.Errorf("Errors = %v, want none", m.Errors)
			}
		})
	}
}

// TestParseAlternativeLastRenderableHTML proves the fallback when no text/plain
// sibling exists: the last renderable part wins (RFC 2046), not the first.
func TestParseAlternativeLastRenderableHTML(t *testing.T) {
	first := part([]string{"Content-Type: text/html; charset=utf-8"}, "<p>FIRST</p>\r\n")
	second := part([]string{"Content-Type: text/html; charset=utf-8"}, "<p>SECOND</p>\r\n")

	m, err := mailparse.Parse(strings.NewReader(alternativeMessage(first, second)), mailparse.Options{})
	if err != nil {
		t.Fatalf("Parse: %v", err)
	}
	if strings.Contains(m.HTML, "FIRST") {
		t.Errorf("HTML = %q, want the last renderable part", m.HTML)
	}
	if !strings.Contains(m.HTML, "SECOND") {
		t.Errorf("HTML = %q, want the last renderable part", m.HTML)
	}
	if m.Plain != "" {
		t.Errorf("Plain = %q, want empty when no plain sibling exists", m.Plain)
	}
}

// TestParseNestedAlternativeRelated proves the canonical
// mixed -> alternative -> (plain, related -> (html, inline image)) shape: both
// bodies are found, the image is an attachment with its dotted section, and its
// cid resolves through InlineCID.
func TestParseNestedAlternativeRelated(t *testing.T) {
	raw := message([]string{
		"From: Dev Fixture <fixture@webmail.test>",
		"Subject: nested alternative and related",
		"MIME-Version: 1.0",
		"Content-Type: multipart/mixed; boundary=\"mix\"",
	}, "--mix\r\n"+
		part([]string{"Content-Type: multipart/alternative; boundary=\"alt\""},
			"--alt\r\n"+
				part([]string{"Content-Type: text/plain; charset=utf-8"}, "PLAIN BODY\r\n")+
				"--alt\r\n"+
				part([]string{"Content-Type: multipart/related; boundary=\"rel\""},
					"--rel\r\n"+
						part([]string{"Content-Type: text/html; charset=utf-8"}, "<p>HTML BODY</p>\r\n")+
						"--rel\r\n"+
						part([]string{
							"Content-Type: image/png",
							"Content-Transfer-Encoding: base64",
							"Content-ID: <img1>",
							"Content-Disposition: inline",
						}, "iVBORw0KGgo=\r\n")+
						"--rel--\r\n")+
				"--alt--\r\n")+
		"--mix--\r\n")

	m, err := mailparse.Parse(strings.NewReader(raw), mailparse.Options{})
	if err != nil {
		t.Fatalf("Parse: %v", err)
	}
	if !strings.Contains(m.Plain, "PLAIN BODY") {
		t.Errorf("Plain = %q, want the plain alternative", m.Plain)
	}
	if !strings.Contains(m.HTML, "HTML BODY") {
		t.Errorf("HTML = %q, want the related html part", m.HTML)
	}
	if len(m.Attachments) != 1 {
		t.Fatalf("Attachments = %d, want 1", len(m.Attachments))
	}
	att := m.Attachments[0]
	if att.ContentType != "image/png" {
		t.Errorf("ContentType = %q, want image/png", att.ContentType)
	}
	if want := "[1 2 2]"; fmt.Sprint(att.Section) != want {
		t.Errorf("Section = %v, want %s", att.Section, want)
	}
	if att.ContentID != "img1" || !att.Inline {
		t.Errorf("attachment = %+v, want inline with ContentID img1", att)
	}
	if got := m.InlineCID["img1"]; got != "1.2.2" {
		t.Errorf("InlineCID[img1] = %q, want 1.2.2", got)
	}
}

// TestParseLenientTransferEncoding proves corrupt transfer encodings never make
// the parse fatal and the decodable bytes survive.
func TestParseLenientTransferEncoding(t *testing.T) {
	tests := []struct {
		name    string
		headers []string
		body    string
		want    string
	}{
		{
			name:    "base64 missing padding",
			headers: []string{"Subject: b64", "Content-Type: text/plain; charset=utf-8", "Content-Transfer-Encoding: base64"},
			body:    "aGVsbG8",
			want:    "hello",
		},
		{
			name:    "base64 invalid characters",
			headers: []string{"Subject: b64", "Content-Type: text/plain; charset=utf-8", "Content-Transfer-Encoding: base64"},
			body:    "aGVs!bG8=",
			want:    "hello",
		},
		{
			name:    "base64 overlong line",
			headers: []string{"Subject: b64", "Content-Type: text/plain; charset=utf-8", "Content-Transfer-Encoding: base64"},
			body:    "aGVsbG8=" + strings.Repeat("A", 4000),
			want:    "hello",
		},
		{
			name:    "quoted-printable soft break with whitespace",
			headers: []string{"Subject: qp", "Content-Type: text/plain; charset=utf-8", "Content-Transfer-Encoding: quoted-printable"},
			body:    "hello = \r\nworld",
			want:    "hello world",
		},
		{
			name:    "quoted-printable invalid escape stays literal",
			headers: []string{"Subject: qp", "Content-Type: text/plain; charset=utf-8", "Content-Transfer-Encoding: quoted-printable"},
			body:    "cost =ZZ dollars",
			want:    "cost =ZZ dollars",
		},
		{
			name:    "quoted-printable overlong line",
			headers: []string{"Subject: qp", "Content-Type: text/plain; charset=utf-8", "Content-Transfer-Encoding: quoted-printable"},
			body:    strings.Repeat("a", 6000),
			want:    strings.Repeat("a", 6000),
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			m, err := mailparse.Parse(strings.NewReader(message(tt.headers, tt.body)), mailparse.Options{})
			if err != nil {
				t.Fatalf("Parse returned a fatal error: %v", err)
			}
			if !strings.HasPrefix(m.Plain, tt.want) {
				t.Errorf("Plain = %q, want prefix %q", m.Plain, tt.want)
			}
		})
	}
}

// TestParseCorruptBase64Attachment proves a corrupt base64 attachment is still
// listed with its metadata, its bytes never leak into a body, and the parse is
// not fatal.
func TestParseCorruptBase64Attachment(t *testing.T) {
	raw := message([]string{
		"Subject: corrupt attachment",
		"Content-Type: multipart/mixed; boundary=\"mix\"",
	}, "--mix\r\n"+
		part([]string{"Content-Type: text/plain; charset=utf-8"}, "body text\r\n")+
		"--mix\r\n"+
		part([]string{
			"Content-Type: application/octet-stream",
			"Content-Transfer-Encoding: base64",
			"Content-Disposition: attachment; filename=\"blob.bin\"",
		}, "%not base64 at all%%\r\n")+
		"--mix--\r\n")

	m, err := mailparse.Parse(strings.NewReader(raw), mailparse.Options{})
	if err != nil {
		t.Fatalf("Parse returned a fatal error: %v", err)
	}
	if len(m.Attachments) != 1 {
		t.Fatalf("Attachments = %d, want 1", len(m.Attachments))
	}
	att := m.Attachments[0]
	if att.ContentType != "application/octet-stream" || att.Filename != "blob.bin" {
		t.Errorf("attachment = %+v, want the octet-stream blob.bin", att)
	}
	if strings.Contains(m.Plain, "blob") || strings.Contains(m.HTML, "blob") {
		t.Errorf("attachment bytes leaked into a body: Plain=%q HTML=%q", m.Plain, m.HTML)
	}
}

// TestParseHeaderInjectionSanitized proves no stored header value can carry a
// CR or LF, whether it came from an encoded-word that decodes to a newline, a
// folded field, or duplicate fields.
func TestParseHeaderInjectionSanitized(t *testing.T) {
	tests := []struct {
		name    string
		headers []string
		check   func(t *testing.T, m *mailparse.Message)
	}{
		{
			name: "encoded-word subject decodes to CRLF",
			headers: []string{
				"Subject: =?utf-8?Q?Hi=0D=0AInjected:=20evil?=",
				"Content-Type: text/plain; charset=utf-8",
			},
			check: func(t *testing.T, m *mailparse.Message) {
				if strings.ContainsAny(m.Header.Subject, "\r\n") {
					t.Errorf("Subject = %q, want no CR/LF", m.Header.Subject)
				}
				if !strings.Contains(m.Header.Subject, "Injected") {
					t.Errorf("Subject = %q, want the decoded text kept", m.Header.Subject)
				}
			},
		},
		{
			name: "encoded-word display name decodes to CRLF",
			headers: []string{
				"From: =?utf-8?Q?Bob=0D=0AInjected?= <bob@webmail.test>",
				"Subject: name injection",
				"Content-Type: text/plain; charset=utf-8",
			},
			check: func(t *testing.T, m *mailparse.Message) {
				if len(m.Header.From) != 1 {
					t.Fatalf("From = %+v, want 1 address", m.Header.From)
				}
				name := m.Header.From[0].Name
				if strings.ContainsAny(name, "\r\n") {
					t.Errorf("From[0].Name = %q, want no CR/LF", name)
				}
				if m.Header.From[0].Mailbox != "bob" {
					t.Errorf("From[0] = %+v, want the bob mailbox", m.Header.From[0])
				}
			},
		},
		{
			name: "folded subject is unfolded",
			headers: []string{
				"Subject: A folded",
				" subject line",
				"Content-Type: text/plain; charset=utf-8",
			},
			check: func(t *testing.T, m *mailparse.Message) {
				if strings.ContainsAny(m.Header.Subject, "\r\n") {
					t.Errorf("Subject = %q, want no CR/LF", m.Header.Subject)
				}
				if m.Header.Subject != "A folded subject line" {
					t.Errorf("Subject = %q, want the unfolded value", m.Header.Subject)
				}
			},
		},
		{
			name: "duplicate subject keeps the first",
			headers: []string{
				"Subject: first subject",
				"Subject: second subject",
				"Content-Type: text/plain; charset=utf-8",
			},
			check: func(t *testing.T, m *mailparse.Message) {
				if m.Header.Subject != "first subject" {
					t.Errorf("Subject = %q, want the first value", m.Header.Subject)
				}
			},
		},
		{
			name: "duplicate To joins every value",
			headers: []string{
				"To: a@webmail.test",
				"To: b@webmail.test",
				"Subject: duplicate to",
				"Content-Type: text/plain; charset=utf-8",
			},
			check: func(t *testing.T, m *mailparse.Message) {
				if len(m.Header.To) != 2 {
					t.Fatalf("To = %+v, want both recipients", m.Header.To)
				}
				if m.Header.To[0].Mailbox != "a" || m.Header.To[1].Mailbox != "b" {
					t.Errorf("To = %+v, want a and b", m.Header.To)
				}
			},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			m, err := mailparse.Parse(strings.NewReader(message(tt.headers, "body\r\n")), mailparse.Options{})
			if err != nil {
				t.Fatalf("Parse: %v", err)
			}
			tt.check(t, m)
		})
	}
}

// TestParseDeeplyNestedRFC822 proves a deeply nested message/rfc822 chain is
// handled by one opaque attachment without recursing, so it can never drive
// unbounded work or leak the embedded body into the outer message.
func TestParseDeeplyNestedRFC822(t *testing.T) {
	const boundary = "rfc"
	inner := "From: inner@webmail.test\r\nSubject: INNERMOST\r\n\r\nfinal body\r\n"
	for range 30 {
		inner = "From: fwd@webmail.test\r\nSubject: forwarded\r\nContent-Type: message/rfc822\r\n\r\n" + inner
	}
	raw := message([]string{
		"Subject: deep rfc822",
		"Content-Type: multipart/mixed; boundary=\"" + boundary + "\"",
	}, "--"+boundary+"\r\n"+
		part([]string{"Content-Type: text/plain; charset=utf-8"}, "see attached\r\n")+
		"--"+boundary+"\r\n"+
		part([]string{"Content-Type: message/rfc822"}, inner)+
		"--"+boundary+"--\r\n")

	m, err := mailparse.Parse(strings.NewReader(raw), mailparse.Options{})
	if err != nil {
		t.Fatalf("Parse: %v", err)
	}
	if len(m.Attachments) != 1 {
		t.Fatalf("Attachments = %d, want 1 opaque message/rfc822", len(m.Attachments))
	}
	if got := m.Attachments[0].ContentType; got != "message/rfc822" {
		t.Errorf("ContentType = %q, want message/rfc822", got)
	}
	if strings.Contains(m.Plain, "INNERMOST") || m.Header.Subject != "deep rfc822" {
		t.Errorf("embedded message leaked: Plain=%q Subject=%q", m.Plain, m.Header.Subject)
	}
}

// TestParseDeepMultipartNestingBounded proves an adversarial multipart tree is
// cut off at the depth limit with a collected error instead of recursing
// without bound.
func TestParseDeepMultipartNestingBounded(t *testing.T) {
	inner := part([]string{"Content-Type: text/plain; charset=utf-8"}, "deep body\r\n")
	for i := range 60 {
		b := fmt.Sprintf("deep-%d", i)
		inner = "Content-Type: multipart/mixed; boundary=\"" + b + "\"\r\n\r\n" +
			"--" + b + "\r\n" + inner + "--" + b + "--\r\n"
	}
	raw := "Subject: deep nesting\r\nMIME-Version: 1.0\r\n" + inner

	m, err := mailparse.Parse(strings.NewReader(raw), mailparse.Options{})
	if err != nil {
		t.Fatalf("Parse returned a fatal error: %v", err)
	}
	if len(m.Errors) == 0 {
		t.Error("Errors = none, want the depth limit reported")
	}
	if !strings.Contains(strings.Join(errStrings(m), "\n"), "depth") {
		t.Errorf("Errors = %v, want a depth-limit report", m.Errors)
	}
}

// TestParseMissingBoundaryNotFatal proves a multipart part with no boundary is
// reported as a per-part error rather than failing the whole message.
func TestParseMissingBoundaryNotFatal(t *testing.T) {
	raw := message([]string{
		"Subject: no boundary",
		"Content-Type: multipart/mixed",
	}, "opaque body\r\n")

	m, err := mailparse.Parse(strings.NewReader(raw), mailparse.Options{})
	if err != nil {
		t.Fatalf("Parse returned a fatal error: %v", err)
	}
	if len(m.Errors) != 1 {
		t.Errorf("Errors = %v, want one boundary error", m.Errors)
	}
}

// TestParseMessageIDAndDate proves the singleton headers whose canonical key
// differs from the spelling (Message-ID -> Message-Id) are still read.
func TestParseMessageIDAndDate(t *testing.T) {
	raw := message([]string{
		"Subject: ids",
		"Message-ID: <abc.123@webmail.test>",
		"Date: Tue, 06 Oct 2026 12:00:00 +0000",
		"Content-Type: text/plain; charset=utf-8",
	}, "body\r\n")

	m, err := mailparse.Parse(strings.NewReader(raw), mailparse.Options{})
	if err != nil {
		t.Fatalf("Parse: %v", err)
	}
	if m.Header.MessageID != "abc.123@webmail.test" {
		t.Errorf("MessageID = %q, want the bare id", m.Header.MessageID)
	}
	if m.Header.Date.IsZero() {
		t.Error("Date is zero, want the parsed date")
	}
}

// TestParseReplyToAndReferences proves the additive threading headers are
// populated: Reply-To decodes as an address list and References yields bare
// message identifiers, sanitized against CR/LF like every other header value.
func TestParseReplyToAndReferences(t *testing.T) {
	raw := message([]string{
		"From: Dev Fixture <fixture@webmail.test>",
		"Reply-To: =?utf-8?Q?Support=0D=0ATeam?= <support@webmail.test>",
		"References: <first@webmail.test>\t<second@webmail.test>",
		"Subject: threading",
		"Content-Type: text/plain; charset=utf-8",
	}, "body\r\n")

	m, err := mailparse.Parse(strings.NewReader(raw), mailparse.Options{})
	if err != nil {
		t.Fatalf("Parse: %v", err)
	}
	if len(m.Header.ReplyTo) != 1 {
		t.Fatalf("ReplyTo = %+v, want 1 address", m.Header.ReplyTo)
	}
	if strings.ContainsAny(m.Header.ReplyTo[0].Name, "\r\n") {
		t.Errorf("ReplyTo.Name = %q, want no CR/LF", m.Header.ReplyTo[0].Name)
	}
	if m.Header.ReplyTo[0].Mailbox != "support" {
		t.Errorf("ReplyTo = %+v, want the support mailbox", m.Header.ReplyTo)
	}
	if got := strings.Join(m.Header.References, ","); got != "first@webmail.test,second@webmail.test" {
		t.Errorf("References = %v, want the two bare ids", m.Header.References)
	}
}

// TestParseNoReplyToOrReferences proves the additive fields stay nil when the
// headers are absent.
func TestParseNoReplyToOrReferences(t *testing.T) {
	m, err := mailparse.Parse(strings.NewReader(message([]string{
		"Subject: bare",
		"Content-Type: text/plain; charset=utf-8",
	}, "body\r\n")), mailparse.Options{})
	if err != nil {
		t.Fatalf("Parse: %v", err)
	}
	if m.Header.ReplyTo != nil || m.Header.References != nil {
		t.Errorf("ReplyTo = %v, References = %v, want nil", m.Header.ReplyTo, m.Header.References)
	}
}

// errStrings renders the collected part errors for assertions.
func errStrings(m *mailparse.Message) []string {
	out := make([]string, len(m.Errors))
	for i, e := range m.Errors {
		out[i] = e.Error()
	}
	return out
}

// TestClassify pins the one part rule both open paths call: a text part with no
// attachment disposition is body text, everything else is an attachment, and an
// attachment is inline when the sender said so or referenced it by Content-ID.
// The rows are the shapes the two paths are driven through in
// TestClassifyAgreesAcrossBothOpenPaths (internal/imap/part_test.go).
func TestClassify(t *testing.T) {
	tests := []struct {
		name string
		part mailparse.PartHeader
		want mailparse.PartClass
	}{
		{
			name: "unnamed plain",
			part: mailparse.PartHeader{MediaType: "text/plain", Params: map[string]string{"charset": "utf-8"}},
			want: mailparse.PartClass{Body: true},
		},
		{
			name: "unnamed html",
			part: mailparse.PartHeader{MediaType: "text/html"},
			want: mailparse.PartClass{Body: true},
		},
		{
			name: "named plain with no disposition",
			part: mailparse.PartHeader{MediaType: "text/plain", Filename: "log.txt"},
			want: mailparse.PartClass{Body: true, Attachment: true},
		},
		{
			name: "named plain with an inline disposition",
			part: mailparse.PartHeader{MediaType: "text/plain", Disposition: "inline", Filename: "log.txt"},
			want: mailparse.PartClass{Body: true, Attachment: true, Inline: true},
		},
		{
			name: "text attachment with a filename",
			part: mailparse.PartHeader{MediaType: "text/plain", Disposition: "attachment", Filename: "report.txt"},
			want: mailparse.PartClass{Attachment: true},
		},
		{
			name: "image referenced by Content-ID with no disposition",
			part: mailparse.PartHeader{MediaType: "image/png", Filename: "pixel.png", ContentID: "pixel-1"},
			want: mailparse.PartClass{Attachment: true, Inline: true},
		},
		{
			name: "image with an attachment disposition and a Content-ID",
			part: mailparse.PartHeader{MediaType: "image/png", Disposition: "attachment", ContentID: "pixel-1"},
			want: mailparse.PartClass{Attachment: true},
		},
		{
			name: "iMIP calendar part",
			part: mailparse.PartHeader{MediaType: "text/calendar", Params: map[string]string{"METHOD": "REQUEST"}},
			want: mailparse.PartClass{},
		},
		{
			name: "calendar part with no method is an attachment",
			part: mailparse.PartHeader{MediaType: "text/calendar", Filename: "invite.ics"},
			want: mailparse.PartClass{Attachment: true},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := mailparse.Classify(tt.part); got != tt.want {
				t.Errorf("Classify(%+v) = %+v, want %+v", tt.part, got, tt.want)
			}
		})
	}
}

// TestParseKeepsNamedTextPartsAsAttachments pins ticket 01's rule: a text part
// that carries a filename (or a name parameter) is an attachment as well as a
// candidate body, so an Outlook-shaped message whose file sits in a second
// text/plain part keeps the file. The three shapes are the ones the ticket's
// probe covers; the last two rows are the shapes that already worked and must
// keep working.
func TestParseKeepsNamedTextPartsAsAttachments(t *testing.T) {
	unnamedPlain := part([]string{"Content-Type: text/plain; charset=utf-8"}, "PLAIN BODY\r\n")
	unnamedHTML := part([]string{"Content-Type: text/html; charset=utf-8"}, "<p>HTML BODY</p>\r\n")
	namedPlain := func(disposition string) string {
		headers := []string{`Content-Type: text/plain; name="log.txt"`}
		if disposition != "" {
			headers = append(headers, `Content-Disposition: `+disposition+`; filename="log.txt"`)
		}
		return part(headers, "LOG TEXT\r\n")
	}

	tests := []struct {
		name       string
		parts      []string
		wantPlain  string
		wantHTML   string
		wantAttach []string
	}{
		{
			name:       "named with no disposition",
			parts:      []string{unnamedPlain, namedPlain("")},
			wantPlain:  "PLAIN BODY",
			wantAttach: []string{"log.txt"},
		},
		{
			name:       "named with an inline disposition",
			parts:      []string{unnamedPlain, namedPlain("inline")},
			wantPlain:  "PLAIN BODY",
			wantAttach: []string{"log.txt"},
		},
		{
			name:       "named with an attachment disposition",
			parts:      []string{unnamedPlain, namedPlain("attachment")},
			wantPlain:  "PLAIN BODY",
			wantAttach: []string{"log.txt"},
		},
		{
			name:       "named part that is the first plain part",
			parts:      []string{namedPlain(""), unnamedHTML},
			wantPlain:  "LOG TEXT",
			wantHTML:   "<p>HTML BODY</p>",
			wantAttach: []string{"log.txt"},
		},
		{
			name:      "unnamed first plain part stays the body and nothing else",
			parts:     []string{unnamedPlain, unnamedHTML},
			wantPlain: "PLAIN BODY",
			wantHTML:  "<p>HTML BODY</p>",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			m, err := mailparse.Parse(strings.NewReader(multipartMessage("mixed", tt.parts...)), mailparse.Options{})
			if err != nil {
				t.Fatalf("Parse: %v", err)
			}
			if !strings.Contains(m.Plain, tt.wantPlain) {
				t.Errorf("Plain = %q, want %q", m.Plain, tt.wantPlain)
			}
			if tt.wantHTML == "" {
				if m.HTML != "" {
					t.Errorf("HTML = %q, want none", m.HTML)
				}
			} else if !strings.Contains(m.HTML, tt.wantHTML) {
				t.Errorf("HTML = %q, want %q", m.HTML, tt.wantHTML)
			}
			var got []string
			for _, att := range m.Attachments {
				got = append(got, att.Filename)
			}
			if !slices.Equal(got, tt.wantAttach) {
				t.Errorf("attachment filenames = %v, want %v", got, tt.wantAttach)
			}
		})
	}
}

// multipartMessage builds a message whose body is a multipart container of the
// given subtype holding the given parts in document order.
func multipartMessage(subtype string, parts ...string) string {
	const boundary = "multi-boundary"
	body := ""
	for _, p := range parts {
		body += "--" + boundary + "\r\n" + p
	}
	body += "--" + boundary + "--\r\n"
	return message([]string{
		"From: Dev Fixture <fixture@webmail.test>",
		"Subject: multipart " + subtype,
		"MIME-Version: 1.0",
		"Content-Type: multipart/" + subtype + "; boundary=\"" + boundary + "\"",
	}, body)
}
