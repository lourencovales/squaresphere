package imap

import (
	"testing"

	goimap "github.com/emersion/go-imap/v2"
)

// imipCalendarPart is a text/calendar BODYSTRUCTURE leaf carrying the iMIP
// method and component parameters.
func imipCalendarPart(method, component string) *goimap.BodyStructureSinglePart {
	return &goimap.BodyStructureSinglePart{
		Type: "text", Subtype: "calendar",
		Params: map[string]string{"method": method, "component": component, "charset": "utf-8"},
	}
}

// TestSelectTextPartsIncludesCalendarPart proves the open fetch names the
// text/plain body, the text/html body and the text/calendar iMIP part, so the
// message model carries all three.
func TestSelectTextPartsIncludesCalendarPart(t *testing.T) {
	bs := &goimap.BodyStructureMultiPart{Subtype: "alternative", Children: []goimap.BodyStructure{
		&goimap.BodyStructureSinglePart{Type: "text", Subtype: "plain", Params: map[string]string{"charset": "utf-8"}},
		&goimap.BodyStructureSinglePart{Type: "text", Subtype: "html", Params: map[string]string{"charset": "utf-8"}},
		imipCalendarPart("REQUEST", "vevent"),
	}}

	parts := selectTextParts(bs)
	if len(parts) != 3 {
		t.Fatalf("selectTextParts = %d part(s), want 3:\n%+v", len(parts), parts)
	}
	calendar := parts[2]
	if calendar.mediaType != "text/calendar" || calendar.method != "REQUEST" || calendar.component != "vevent" {
		t.Errorf("calendar part = %+v, want text/calendar method=REQUEST component=vevent", calendar)
	}
}

// TestSelectTextPartsIgnoresCalendarWithoutMethod proves a text/calendar part
// with no method parameter is not iMIP and is not fetched as a body part.
func TestSelectTextPartsIgnoresCalendarWithoutMethod(t *testing.T) {
	bs := &goimap.BodyStructureMultiPart{Subtype: "mixed", Children: []goimap.BodyStructure{
		&goimap.BodyStructureSinglePart{Type: "text", Subtype: "plain", Params: map[string]string{"charset": "utf-8"}},
		&goimap.BodyStructureSinglePart{Type: "text", Subtype: "calendar", Params: map[string]string{"charset": "utf-8"}},
	}}

	for _, p := range selectTextParts(bs) {
		if p.mediaType == "text/calendar" {
			t.Fatalf("selectTextParts fetched a no-method calendar part: %+v", p)
		}
	}
}

// TestSelectTextPartsMatchesMethodParamCaseInsensitively proves a server that
// sends METHOD rather than method still yields an iMIP part.
func TestSelectTextPartsMatchesMethodParamCaseInsensitively(t *testing.T) {
	bs := &goimap.BodyStructureSinglePart{
		Type: "text", Subtype: "calendar",
		Params: map[string]string{"METHOD": "REQUEST", "COMPONENT": "vevent"},
	}
	parts := selectTextParts(bs)
	if len(parts) != 1 || parts[0].method != "REQUEST" || parts[0].component != "vevent" {
		t.Fatalf("selectTextParts = %+v, want the calendar part with method/component", parts)
	}
}

// TestAttachmentMetadataSkipsIMIPPart proves a method-bearing calendar part is
// surfaced as a calendar part, not listed again as an attachment.
func TestAttachmentMetadataSkipsIMIPPart(t *testing.T) {
	bs := &goimap.BodyStructureMultiPart{Subtype: "mixed", Children: []goimap.BodyStructure{
		&goimap.BodyStructureSinglePart{Type: "text", Subtype: "plain", Params: map[string]string{"charset": "utf-8"}},
		imipCalendarPart("REQUEST", "vevent"),
		&goimap.BodyStructureSinglePart{
			Type: "text", Subtype: "calendar",
			Params: map[string]string{"charset": "utf-8"},
		},
	}}

	attachments, _ := attachmentMetadata(bs)
	if len(attachments) != 1 {
		t.Fatalf("attachmentMetadata = %d attachment(s), want only the no-method calendar part:\n%+v", len(attachments), attachments)
	}
	if attachments[0].ContentType != "text/calendar" {
		t.Errorf("attachment ContentType = %q, want text/calendar", attachments[0].ContentType)
	}
}
