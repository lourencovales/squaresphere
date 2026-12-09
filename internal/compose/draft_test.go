package compose_test

import (
	"bytes"
	"net/mail"
	"strings"
	"testing"

	"git.assilvestrar.club/lourenco/squaresphere/internal/compose"
)

// mustAddresses parses one address list for a draft fixture.
func mustAddresses(t *testing.T, list string) []*mail.Address {
	t.Helper()
	addrs, err := mail.ParseAddressList(list)
	if err != nil {
		t.Fatalf("ParseAddressList(%q): %v", list, err)
	}
	return addrs
}

// addresses renders a parsed address list the way the compose form shows it.
func addresses(addrs []*mail.Address) string {
	parts := make([]string, 0, len(addrs))
	for _, a := range addrs {
		if a != nil {
			parts = append(parts, a.String())
		}
	}
	return strings.Join(parts, ", ")
}

// composeDraft writes msg with the compose writer and reads it back with
// ParseDraft, the round trip every saved draft takes through IMAP.
func composeDraft(t *testing.T, msg *compose.Message) *compose.Draft {
	t.Helper()
	var buf bytes.Buffer
	if err := compose.Write(&buf, msg); err != nil {
		t.Fatalf("compose.Write: %v", err)
	}
	draft, err := compose.ParseDraft(buf.Bytes())
	if err != nil {
		t.Fatalf("compose.ParseDraft: %v", err)
	}
	return draft
}

// TestParseDraftRoundTripFields proves a saved draft comes back with the
// content the compose form edits: recipients, subject, plain body, and the
// threading headers a reply carried.
func TestParseDraftRoundTripFields(t *testing.T) {
	from := mustAddresses(t, "Alice <alice@example.org>")
	to := mustAddresses(t, "Bob <bob@example.com>")
	cc := mustAddresses(t, "Carol <carol@example.com>")
	bcc := mustAddresses(t, "dan@example.com")
	draft := composeDraft(t, &compose.Message{
		From:    from,
		To:      to,
		Cc:      cc,
		Bcc:     bcc,
		Subject: "Draft subject",
		Text:    "Draft body",
		Headers: []compose.HeaderField{
			{Key: "In-Reply-To", Value: "<orig@example.com>"},
			{Key: "References", Value: "<first@example.com> <orig@example.com>"},
		},
	})

	if draft.From != "alice@example.org" {
		t.Errorf("From = %q, want alice@example.org", draft.From)
	}
	if got, want := addresses(draft.To), addresses(to); got != want {
		t.Errorf("To = %q, want %q", got, want)
	}
	if got, want := addresses(draft.Cc), addresses(cc); got != want {
		t.Errorf("Cc = %q, want %q", got, want)
	}
	if got, want := addresses(draft.Bcc), addresses(bcc); got != want {
		t.Errorf("Bcc = %q, want %q", got, want)
	}
	if draft.Subject != "Draft subject" {
		t.Errorf("Subject = %q, want Draft subject", draft.Subject)
	}
	if draft.Text != "Draft body" || draft.HTML != "" {
		t.Errorf("body = (%q, %q), want the plain body only", draft.Text, draft.HTML)
	}
	if draft.InReplyTo != "<orig@example.com>" {
		t.Errorf("InReplyTo = %q, want the saved threading header", draft.InReplyTo)
	}
	if draft.References != "<first@example.com> <orig@example.com>" {
		t.Errorf("References = %q, want the saved reference chain", draft.References)
	}
	if draft.Date.IsZero() {
		t.Error("draft has no date")
	}
}

// TestParseDraftRoundTripHTMLFormat proves an HTML draft resumes in HTML
// format, not as a plain-text message.
func TestParseDraftRoundTripHTMLFormat(t *testing.T) {
	draft := composeDraft(t, &compose.Message{
		From:    mustAddresses(t, "alice@example.org"),
		To:      mustAddresses(t, "bob@example.com"),
		Subject: "HTML draft",
		HTML:    "<p>Hello</p>",
	})

	if draft.HTML != "<p>Hello</p>" {
		t.Errorf("HTML = %q, want the saved HTML body", draft.HTML)
	}
	if draft.Text != "" {
		t.Errorf("Text = %q, want no plain body", draft.Text)
	}
}

// TestParseDraftRoundTripAttachments proves attachment bytes survive the round
// trip, so a resumed draft can carry them back to the send path.
func TestParseDraftRoundTripAttachments(t *testing.T) {
	draft := composeDraft(t, &compose.Message{
		From:    mustAddresses(t, "alice@example.org"),
		To:      mustAddresses(t, "bob@example.com"),
		Subject: "With attachment",
		Text:    "See attached",
		Attachments: []compose.Attachment{{
			Filename:    "notes.txt",
			ContentType: "text/plain",
			Data:        []byte("attachment bytes"),
		}},
	})

	if len(draft.Attachments) != 1 {
		t.Fatalf("attachments = %d, want 1", len(draft.Attachments))
	}
	att := draft.Attachments[0]
	if att.Filename != "notes.txt" {
		t.Errorf("filename = %q, want notes.txt", att.Filename)
	}
	if att.ContentType != "text/plain" {
		t.Errorf("content type = %q, want text/plain", att.ContentType)
	}
	if !bytes.Equal(att.Data, []byte("attachment bytes")) {
		t.Errorf("data = %q, want the saved bytes", att.Data)
	}
	if draft.Text != "See attached" {
		t.Errorf("Text = %q, want the body beside the attachment", draft.Text)
	}
}

// TestParseDraftRejectsUnreadableRecipients proves a draft whose recipient
// header cannot be parsed is reported rather than resumed with recipients
// silently dropped.
func TestParseDraftRejectsUnreadableRecipients(t *testing.T) {
	raw := []byte("From: alice@example.org\r\nTo: not an address\r\nSubject: broken\r\n\r\nbody\r\n")
	if _, err := compose.ParseDraft(raw); err == nil {
		t.Fatal("ParseDraft error = nil, want the To header reported")
	}
}
