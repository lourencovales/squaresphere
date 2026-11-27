package imap

import (
	"encoding/json"
	"testing"
	"time"

	goimap "github.com/emersion/go-imap/v2"
)

// TestDecodeEnvelopeDecodesHeaders proves the raw HEADER.FIELDS bytes become the
// JSONB document a message list renders: RFC 2047 words decode and addresses
// split into mailbox and host.
func TestDecodeEnvelopeDecodesHeaders(t *testing.T) {
	raw := []byte("From: =?utf-8?q?Ana_Mueller?= <ana@example.test>\r\n" +
		"To: bob@example.test\r\n" +
		"Cc: =?ISO-8859-1?Q?Gr=FC=DFe?= <cc@example.test>\r\n" +
		"Subject: =?ISO-8859-1?Q?Gr=FC=DFe?=\r\n" +
		"Date: Mon, 02 Jan 2006 15:04:05 -0700\r\n" +
		"Message-ID: <abc@example.test>\r\n" +
		"In-Reply-To: <def@example.test>\r\n" +
		"References: <def@example.test> <ghi@example.test>\r\n")

	doc, decodeErr := decodeEnvelope(raw, true)
	if decodeErr != "" {
		t.Fatalf("decodeEnvelope reported %q for a well-formed block", decodeErr)
	}
	var got Envelope
	if err := json.Unmarshal(doc, &got); err != nil {
		t.Fatalf("unmarshal envelope: %v", err)
	}

	if got.Subject != "Grüße" {
		t.Errorf("subject = %q, want %q", got.Subject, "Grüße")
	}
	if len(got.From) != 1 || got.From[0].Name != "Ana Mueller" || got.From[0].Mailbox != "ana" || got.From[0].Host != "example.test" {
		t.Errorf("from = %+v, want Ana Mueller <ana@example.test>", got.From)
	}
	if len(got.Cc) != 1 || got.Cc[0].Name != "Grüße" {
		t.Errorf("cc = %+v, want decoded display name", got.Cc)
	}
	if got.MessageID != "abc@example.test" {
		t.Errorf("message_id = %q, want abc@example.test", got.MessageID)
	}
	if want := []string{"def@example.test"}; len(got.InReplyTo) != 1 || got.InReplyTo[0] != want[0] {
		t.Errorf("in_reply_to = %v, want %v", got.InReplyTo, want)
	}
	if want := []string{"def@example.test", "ghi@example.test"}; len(got.References) != 2 || got.References[0] != want[0] || got.References[1] != want[1] {
		t.Errorf("references = %v, want %v", got.References, want)
	}
	if !got.HasAttachment {
		t.Error("has_attachment = false, want true")
	}
	wantDate := time.Date(2006, 1, 2, 15, 4, 5, 0, time.FixedZone("", -7*3600))
	if !got.Date.Equal(wantDate) {
		t.Errorf("date = %v, want %v", got.Date, wantDate)
	}
}

// TestDecodeEnvelopeEmptyHeaders proves a message whose HEADER.FIELDS section is
// empty still yields a valid document rather than an error.
func TestDecodeEnvelopeEmptyHeaders(t *testing.T) {
	doc, decodeErr := decodeEnvelope(nil, false)
	if decodeErr != "" {
		t.Fatalf("decodeEnvelope(nil) reported %q", decodeErr)
	}
	var got Envelope
	if err := json.Unmarshal(doc, &got); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	if got.HasAttachment || got.Subject != "" {
		t.Errorf("envelope = %+v, want empty", got)
	}
}

// TestDecodeEnvelopeSalvagesGarbageLine proves the decode is total for the
// first shape net/mail rejects: a header line with no colon. The document is
// still built from the headers around it and the salvaged line is reported, so
// one bad line costs that line rather than the message's whole list metadata —
// and, in sync, rather than the rest of its page.
func TestDecodeEnvelopeSalvagesGarbageLine(t *testing.T) {
	raw := []byte("From: Ana <ana@example.test>\r\n" +
		"this header line has no colon\r\n" +
		"Subject: Survivor\r\n")

	doc, decodeErr := decodeEnvelope(raw, false)
	if decodeErr == "" {
		t.Fatal("an undecodable header line was not reported")
	}
	if len(doc) == 0 {
		t.Fatal("decodeEnvelope returned no document for a salvageable block")
	}
	var got Envelope
	if err := json.Unmarshal(doc, &got); err != nil {
		t.Fatalf("unmarshal envelope: %v", err)
	}
	if got.Subject != "Survivor" {
		t.Errorf("subject = %q, want the surviving header %q", got.Subject, "Survivor")
	}
	if len(got.From) != 1 || got.From[0].Mailbox != "ana" {
		t.Errorf("from = %+v, want the surviving From header", got.From)
	}
}

// TestDecodeEnvelopeSalvagesLeadingContinuation proves the second shape: a
// header block whose first line is a continuation, which net/mail rejects
// because there is no field for it to continue.
func TestDecodeEnvelopeSalvagesLeadingContinuation(t *testing.T) {
	raw := []byte(" orphaned continuation line\r\n" +
		"Subject: After the orphan\r\n")

	doc, decodeErr := decodeEnvelope(raw, false)
	if decodeErr == "" {
		t.Fatal("a leading continuation line was not reported")
	}
	var got Envelope
	if err := json.Unmarshal(doc, &got); err != nil {
		t.Fatalf("unmarshal envelope: %v", err)
	}
	if got.Subject != "After the orphan" {
		t.Errorf("subject = %q, want the field after the orphan line", got.Subject)
	}
}

// TestFlagsBitmask maps the IMAP flags to their cache bit positions and drops
// keywords the app does not render.
func TestFlagsBitmask(t *testing.T) {
	got := flagsBitmask([]goimap.Flag{
		goimap.FlagSeen, goimap.FlagAnswered, goimap.FlagDeleted, "$Notable",
	})
	want := FlagSeen | FlagAnswered | FlagDeleted
	if got != want {
		t.Errorf("flagsBitmask = %d, want %d", got, want)
	}
	if flagsBitmask(nil) != 0 {
		t.Errorf("flagsBitmask(nil) = %d, want 0", flagsBitmask(nil))
	}
	if flagsBitmask([]goimap.Flag{goimap.FlagFlagged, goimap.FlagDraft}) != FlagFlagged|FlagDraft {
		t.Error("flagged/draft bits not set")
	}
}

// inlinePart builds a single part carrying Content-Disposition: inline, the
// shape an HTML body's embedded image takes under multipart/related.
func inlinePart(typ, subtype string) *goimap.BodyStructureSinglePart {
	return &goimap.BodyStructureSinglePart{
		Type: typ, Subtype: subtype,
		Extended: &goimap.BodyStructureSinglePartExt{
			Disposition: &goimap.BodyStructureDisposition{Value: "inline"},
		},
	}
}

// attachmentPart builds a single part carrying Content-Disposition: attachment.
func attachmentPart(typ, subtype string) *goimap.BodyStructureSinglePart {
	return &goimap.BodyStructureSinglePart{
		Type: typ, Subtype: subtype,
		Extended: &goimap.BodyStructureSinglePartExt{
			Disposition: &goimap.BodyStructureDisposition{Value: "attachment"},
		},
	}
}

// TestHasAttachment covers the BODYSTRUCTURE verdict: a plain text leaf is not
// an attachment, an attachment disposition is, and a non-text leaf is.
func TestHasAttachment(t *testing.T) {
	cases := []struct {
		name string
		bs   goimap.BodyStructure
		want bool
	}{
		{
			name: "plain text",
			bs:   &goimap.BodyStructureSinglePart{Type: "text", Subtype: "plain"},
		},
		{
			name: "multipart alternative",
			bs: &goimap.BodyStructureMultiPart{Subtype: "alternative", Children: []goimap.BodyStructure{
				&goimap.BodyStructureSinglePart{Type: "text", Subtype: "plain"},
				&goimap.BodyStructureSinglePart{Type: "text", Subtype: "html"},
			}},
		},
		{
			name: "explicit attachment disposition",
			bs: &goimap.BodyStructureMultiPart{Subtype: "mixed", Children: []goimap.BodyStructure{
				&goimap.BodyStructureSinglePart{Type: "text", Subtype: "plain"},
				&goimap.BodyStructureSinglePart{
					Type: "application", Subtype: "pdf",
					Extended: &goimap.BodyStructureSinglePartExt{
						Disposition: &goimap.BodyStructureDisposition{Value: "attachment"},
					},
				},
			}},
			want: true,
		},
		{
			name: "non-text leaf without disposition",
			bs: &goimap.BodyStructureMultiPart{Subtype: "mixed", Children: []goimap.BodyStructure{
				&goimap.BodyStructureSinglePart{Type: "text", Subtype: "plain"},
				&goimap.BodyStructureSinglePart{Type: "image", Subtype: "png"},
			}},
			want: true,
		},
		{
			name: "inline image under multipart related",
			bs: &goimap.BodyStructureMultiPart{Subtype: "related", Children: []goimap.BodyStructure{
				&goimap.BodyStructureSinglePart{Type: "text", Subtype: "html"},
				inlinePart("image", "png"),
			}},
		},
		{
			name: "real attachment under multipart related",
			bs: &goimap.BodyStructureMultiPart{Subtype: "related", Children: []goimap.BodyStructure{
				&goimap.BodyStructureSinglePart{Type: "text", Subtype: "html"},
				attachmentPart("application", "pdf"),
			}},
			want: true,
		},
		{
			name: "inline image under multipart mixed is still an attachment",
			bs: &goimap.BodyStructureMultiPart{Subtype: "mixed", Children: []goimap.BodyStructure{
				&goimap.BodyStructureSinglePart{Type: "text", Subtype: "plain"},
				inlinePart("image", "png"),
			}},
			want: true,
		},
		{
			name: "nil",
			bs:   nil,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := hasAttachment(tc.bs); got != tc.want {
				t.Errorf("hasAttachment = %v, want %v", got, tc.want)
			}
		})
	}
}
