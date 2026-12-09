package mailparse_test

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"git.assilvestrar.club/lourenco/squaresphere/internal/mailparse"
)

// The corpus under testdata/corpus is the regression wall for ticket 22: a
// fixed set of real and low-quality messages (vendored from enmime's
// testdata/mail and testdata/low-quality, plus hand-made corrupt samples) that
// must keep parsing to the same shape forever. Every file must have an entry
// here; the runner fails on an unexpected file so the corpus cannot grow
// silently.

// corpusCase is the expected parse shape of one corpus message. A zero
// attachment count and empty substring checks are exact expectations, not
// wildcards: add a field only when the shape genuinely varies between files.
type corpusCase struct {
	attachments   int
	plainContains string
	htmlContains  string
	partErrors    bool
}

var corpusCases = map[string]corpusCase{
	// Vendored from enmime testdata/low-quality.
	"low-quality--bad-final-boundary.raw":      {attachments: 1, plainContains: "A text section", partErrors: true},
	"low-quality--bad-header-wrap.raw":         {plainContains: "A text section", partErrors: true},
	"low-quality--empty-header.raw":            {plainContains: "A text section"},
	"low-quality--incorrect-charset.raw":       {plainContains: "Using Unicode/UTF-8"},
	"low-quality--malformed-base64-attach.raw": {attachments: 1, plainContains: "A text section"},
	"low-quality--missing-content-type.raw":    {plainContains: "A plain text email"},
	"low-quality--missing-content-type2.raw":   {plainContains: "A text section"},
	"low-quality--unk-charset-html-only.raw":   {htmlContains: "Hello World!"},
	"low-quality--unk-charset-part.raw":        {attachments: 1, plainContains: "A text section"},
	"low-quality--unk-encoding-part.raw":       {attachments: 1, plainContains: "A text section"},

	// Vendored from enmime testdata/mail.
	"mail--attachment-application.raw":             {attachments: 1, plainContains: "A text section"},
	"mail--attachment-missing-ctype.raw":           {attachments: 1, plainContains: "A text section"},
	"mail--attachment-octet.raw":                   {attachments: 1, plainContains: "A text section"},
	"mail--mime-alternative.raw":                   {plainContains: "Section one"},
	"mail--mime-bad-content-transfer-encoding.raw": {htmlContains: "<meta http-equiv=\"Content-Type\""},
	"mail--mime-bad-content-type.raw":              {attachments: 1, plainContains: "Thank you for booking"},
	"mail--mime-mixed-related.raw":                 {htmlContains: "<p>html1</p>"},
	"mail--mime-mixed.raw":                         {plainContains: "Section one"},
	"mail--multipart-wo-boundary.raw":              {partErrors: true},

	// Hand-made corrupt samples.
	"handmade--base64-bad-padding.raw":       {attachments: 1, plainContains: "Base64 body"},
	"handmade--duplicate-folded-headers.raw": {plainContains: "Duplicated and folded headers."},
	"handmade--header-injection.raw":         {plainContains: "Injection attempt."},
	"handmade--multi-part-errors.raw":        {plainContains: "still readable", partErrors: true},
	"handmade--multipart-no-boundary.raw":    {partErrors: true},
	"handmade--nested-depth-bomb.raw":        {partErrors: true},
	"handmade--qp-overlong-line.raw":         {plainContains: "tail line"},
	"handmade--references-injection.raw":     {plainContains: "References injection body."},
	"handmade--rfc822-attachment.raw":        {attachments: 1, plainContains: "See the forwarded message."},
}

// TestParseCorpus runs every corpus message through the parser and asserts the
// four guarantees of the regression wall: no panic, no fatal error, per-part
// errors collected rather than aborting, and the documented body/attachment
// shape. A message whose header block is unreadable (enmime's
// bad-header-start.raw, a first line that is a continuation) is deliberately
// not vendored, because net/mail rejects such a block before any part is seen;
// TestParseMalformedHeaderBlockReportsError covers that boundary instead.
func TestParseCorpus(t *testing.T) {
	files, err := filepath.Glob(filepath.Join("testdata", "corpus", "*.raw"))
	if err != nil {
		t.Fatalf("glob corpus: %v", err)
	}
	if len(files) == 0 {
		t.Fatal("no corpus files found under testdata/corpus")
	}
	for _, path := range files {
		name := filepath.Base(path)
		want, ok := corpusCases[name]
		if !ok {
			t.Errorf("corpus file %s has no expectation; add it to corpusCases", name)
			continue
		}
		t.Run(name, func(t *testing.T) {
			raw, err := os.ReadFile(path)
			if err != nil {
				t.Fatalf("read %s: %v", name, err)
			}
			m, err := mailparse.Parse(bytes.NewReader(raw), mailparse.Options{})
			if err != nil {
				t.Fatalf("Parse returned a fatal error: %v", err)
			}
			if got := len(m.Attachments); got != want.attachments {
				t.Errorf("Attachments = %d, want %d", got, want.attachments)
			}
			if want.plainContains != "" && !strings.Contains(m.Plain, want.plainContains) {
				t.Errorf("Plain = %q, want it to contain %q", m.Plain, want.plainContains)
			}
			if want.htmlContains != "" && !strings.Contains(m.HTML, want.htmlContains) {
				t.Errorf("HTML = %q, want it to contain %q", m.HTML, want.htmlContains)
			}
			if got := len(m.Errors) > 0; got != want.partErrors {
				t.Errorf("len(Errors) = %d (%v), want partErrors=%v", len(m.Errors), m.Errors, want.partErrors)
			}
			assertNoHeaderLineBreak(t, m)
		})
	}
}

// TestParseCorpusReferencesSanitized pins the References CR/LF guard
// (review-13): no corpus file carried a References header before, so the check
// in assertNoHeaderLineBreak never ran. This fixture carries a bare CR inside
// the value plus a folded continuation, and the parsed identifiers must be free
// of any line break.
func TestParseCorpusReferencesSanitized(t *testing.T) {
	raw, err := os.ReadFile(filepath.Join("testdata", "corpus", "handmade--references-injection.raw"))
	if err != nil {
		t.Fatalf("read fixture: %v", err)
	}
	if !bytes.ContainsRune(raw, '\r') {
		t.Fatal("fixture no longer carries an adversarial CR; the guard would be vacuous")
	}
	m, err := mailparse.Parse(bytes.NewReader(raw), mailparse.Options{})
	if err != nil {
		t.Fatalf("Parse: %v", err)
	}
	if len(m.Header.References) == 0 {
		t.Fatal("References is empty; the fixture does not exercise the guard")
	}
	for _, ref := range m.Header.References {
		if strings.ContainsAny(ref, "\r\n") {
			t.Errorf("References entry carries a line break: %q", ref)
		}
	}
}

// TestParseMalformedHeaderBlockReportsError pins the one boundary the corpus
// excludes: a header block whose first line is a continuation is not a valid
// RFC 5322 message, so Parse reports an error instead of guessing. The point of
// the test is that the failure is a clean error, never a panic.
func TestParseMalformedHeaderBlockReportsError(t *testing.T) {
	raw := []byte(" From: James <james@webmail.test>\r\nSubject: plain\r\n\r\nbody\r\n")
	m, err := mailparse.Parse(bytes.NewReader(raw), mailparse.Options{})
	if err == nil {
		t.Fatalf("Parse = %+v, nil error; want a fatal error", m)
	}
	if m != nil {
		t.Errorf("Parse returned a message alongside the error: %+v", m)
	}
}

// assertNoHeaderLineBreak fails when any header-derived string carries a CR or
// LF. Bodies are exempt: they legitimately contain line breaks. This is the
// header-injection guard (CVE-2024-6923 class) checked against every decoded
// value the model exposes.
func assertNoHeaderLineBreak(t *testing.T, m *mailparse.Message) {
	t.Helper()
	check := func(what, s string) {
		if strings.ContainsAny(s, "\r\n") {
			t.Errorf("%s carries a line break: %q", what, s)
		}
	}
	check("Subject", m.Header.Subject)
	check("MessageID", m.Header.MessageID)
	for _, addr := range m.Header.From {
		check("From.Name", addr.Name)
		check("From.Mailbox", addr.Mailbox)
		check("From.Host", addr.Host)
	}
	for _, addr := range m.Header.To {
		check("To.Name", addr.Name)
		check("To.Mailbox", addr.Mailbox)
		check("To.Host", addr.Host)
	}
	for _, addr := range m.Header.Cc {
		check("Cc.Name", addr.Name)
		check("Cc.Mailbox", addr.Mailbox)
		check("Cc.Host", addr.Host)
	}
	for _, addr := range m.Header.ReplyTo {
		check("ReplyTo.Name", addr.Name)
		check("ReplyTo.Mailbox", addr.Mailbox)
		check("ReplyTo.Host", addr.Host)
	}
	for _, ref := range m.Header.References {
		check("References", ref)
	}
	for _, a := range m.Attachments {
		check("Attachment.Filename", a.Filename)
		check("Attachment.ContentType", a.ContentType)
		check("Attachment.Disposition", a.Disposition)
		check("Attachment.ContentID", a.ContentID)
	}
}
