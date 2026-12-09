package mailparse_test

import (
	"strings"
	"testing"

	"git.assilvestrar.club/lourenco/squaresphere/internal/mailparse"
)

// TestParseCalendarPartExposed proves a text/calendar iMIP part inside a
// multipart/alternative is surfaced with its decoded bytes, MIME method and
// component instead of being drained into an attachment.
func TestParseCalendarPartExposed(t *testing.T) {
	boundary := "alt-boundary"
	ics := "BEGIN:VCALENDAR\r\n" +
		"VERSION:2.0\r\n" +
		"METHOD:REQUEST\r\n" +
		"BEGIN:VEVENT\r\n" +
		"UID:invite-1@example.test\r\n" +
		"SUMMARY:Project sync\r\n" +
		"END:VEVENT\r\n" +
		"END:VCALENDAR\r\n"
	raw := message([]string{
		"From: Alice <alice@example.org>",
		"To: Bob <bob@example.net>",
		"Subject: Invitation: Project sync",
		"MIME-Version: 1.0",
		"Content-Type: multipart/alternative; boundary=\"" + boundary + "\"",
	}, "--"+boundary+"\r\n"+
		"Content-Type: text/plain; charset=utf-8\r\n"+
		"Content-Transfer-Encoding: 7bit\r\n\r\n"+
		"Invitation: Project sync\r\n"+
		"--"+boundary+"\r\n"+
		"Content-Type: text/calendar; method=REQUEST; component=vevent; charset=utf-8\r\n"+
		"Content-Transfer-Encoding: 7bit\r\n\r\n"+
		ics+
		"--"+boundary+"--\r\n")

	m, err := mailparse.Parse(strings.NewReader(raw), mailparse.Options{})
	if err != nil {
		t.Fatalf("Parse: %v", err)
	}
	if len(m.Calendars) != 1 {
		t.Fatalf("Calendars = %d part(s), want 1", len(m.Calendars))
	}
	part := m.Calendars[0]
	if part.Method != "REQUEST" {
		t.Errorf("Method = %q, want REQUEST", part.Method)
	}
	if part.Component != "vevent" {
		t.Errorf("Component = %q, want vevent", part.Component)
	}
	if got := string(part.Data); !strings.Contains(got, "UID:invite-1@example.test") {
		t.Errorf("Data = %q, want the decoded VCALENDAR", got)
	}
	// The iMIP part must not also be surfaced as an attachment.
	for _, att := range m.Attachments {
		if strings.EqualFold(att.ContentType, "text/calendar") {
			t.Errorf("iMIP part also listed as attachment: %+v", att)
		}
	}
}

// TestParseCalendarPartWithoutMethodIgnored proves a text/calendar part with no
// method parameter is not iMIP (RFC 6047 §2.4) and is left as an attachment.
func TestParseCalendarPartWithoutMethodIgnored(t *testing.T) {
	raw := message([]string{
		"Subject: Calendar attachment",
		"Content-Type: text/calendar; charset=utf-8",
		"Content-Transfer-Encoding: 7bit",
	}, "BEGIN:VCALENDAR\r\nEND:VCALENDAR\r\n")

	m, err := mailparse.Parse(strings.NewReader(raw), mailparse.Options{})
	if err != nil {
		t.Fatalf("Parse: %v", err)
	}
	if len(m.Calendars) != 0 {
		t.Fatalf("Calendars = %d part(s), want none for a part with no method", len(m.Calendars))
	}
	if len(m.Attachments) != 1 {
		t.Fatalf("Attachments = %d, want the no-method calendar part kept as an attachment", len(m.Attachments))
	}
	if got := strings.ToLower(m.Attachments[0].ContentType); got != "text/calendar" {
		t.Errorf("attachment ContentType = %q, want text/calendar", got)
	}
}

// TestParseQuotedPrintableCalendarPart proves the calendar body is decoded like
// any text part (transfer encoding undone) before it is surfaced.
func TestParseQuotedPrintableCalendarPart(t *testing.T) {
	raw := message([]string{
		"Subject: Invitation",
		"Content-Type: text/calendar; method=REQUEST; charset=utf-8",
		"Content-Transfer-Encoding: quoted-printable",
	}, "BEGIN:VCALENDAR\r\nMETHOD:REQUEST\r\nSUMMARY:Project=20sync\r\nEND:VCALENDAR\r\n")

	m, err := mailparse.Parse(strings.NewReader(raw), mailparse.Options{})
	if err != nil {
		t.Fatalf("Parse: %v", err)
	}
	if len(m.Calendars) != 1 {
		t.Fatalf("Calendars = %d part(s), want 1", len(m.Calendars))
	}
	if got := string(m.Calendars[0].Data); !strings.Contains(got, "SUMMARY:Project sync") {
		t.Errorf("Data = %q, want the quoted-printable body decoded", got)
	}
}

// TestOpenCalendarPartExposed proves the BODYSTRUCTURE-driven Open path
// surfaces a text/calendar iMIP part the same way the streaming Parse does.
func TestOpenCalendarPartExposed(t *testing.T) {
	m, err := mailparse.Open(mailparse.Input{
		Header: []byte("Subject: Invitation\r\nMIME-Version: 1.0\r\n\r\n"),
		Parts: []mailparse.TextPart{{
			Section:   []int{2},
			MediaType: "text/calendar",
			Charset:   "utf-8",
			Encoding:  "7bit",
			Method:    "REQUEST",
			Component: "vevent",
			Bytes:     []byte("BEGIN:VCALENDAR\r\nMETHOD:REQUEST\r\nEND:VCALENDAR\r\n"),
		}},
	})
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	if len(m.Calendars) != 1 {
		t.Fatalf("Calendars = %d part(s), want 1", len(m.Calendars))
	}
	if m.Calendars[0].Method != "REQUEST" || m.Calendars[0].Component != "vevent" {
		t.Errorf("CalendarPart = %+v, want method REQUEST / component vevent", m.Calendars[0])
	}
}

// TestParseTruncatedCalendarPartFlagged proves a calendar part capped by the
// size limit still surfaces (with its decoded prefix) and marks the message
// truncated, so a dropped iMIP part is visible to the caller.
func TestParseTruncatedCalendarPartFlagged(t *testing.T) {
	ics := "BEGIN:VCALENDAR\r\nMETHOD:REQUEST\r\n" + strings.Repeat("X", 200) + "\r\nEND:VCALENDAR\r\n"
	raw := message([]string{
		"Subject: Invitation",
		"Content-Type: text/calendar; method=REQUEST; charset=utf-8",
		"Content-Transfer-Encoding: 7bit",
	}, ics)

	m, err := mailparse.Parse(strings.NewReader(raw), mailparse.Options{MaxPartBytes: 32})
	if err != nil {
		t.Fatalf("Parse: %v", err)
	}
	if len(m.Calendars) != 1 {
		t.Fatalf("Calendars = %d part(s), want 1", len(m.Calendars))
	}
	if !m.Truncated {
		t.Error("Truncated = false, want true for a capped calendar part")
	}
	if len(m.Calendars[0].Data) != 32 {
		t.Errorf("len(Data) = %d, want the 32-byte cap", len(m.Calendars[0].Data))
	}
}

// TestOpenTruncatedCalendarPartFlagged proves the Open path flags a fetched
// iMIP part the fetch capped, matching the streaming Parse path.
func TestOpenTruncatedCalendarPartFlagged(t *testing.T) {
	m, err := mailparse.Open(mailparse.Input{
		Header: []byte("Subject: Invitation\r\n\r\n"),
		Parts: []mailparse.TextPart{{
			Section:   []int{2},
			MediaType: "text/calendar",
			Method:    "REQUEST",
			Truncated: true,
			Bytes:     []byte("BEGIN:VCALENDAR\r\nMETHOD:REQUEST\r\nEND:VCALENDAR\r\n"),
		}},
	})
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	if !m.Truncated {
		t.Error("Truncated = false, want true for a capped calendar part")
	}
}

// TestOpenCalendarPartWithoutMethodIgnored proves the Open path drops a
// text/calendar part with no method parameter from Calendars.
func TestOpenCalendarPartWithoutMethodIgnored(t *testing.T) {
	m, err := mailparse.Open(mailparse.Input{
		Header: []byte("Subject: Attachment\r\n\r\n"),
		Parts: []mailparse.TextPart{{
			Section:   []int{1},
			MediaType: "text/calendar",
			Bytes:     []byte("BEGIN:VCALENDAR\r\nEND:VCALENDAR\r\n"),
		}},
	})
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	if len(m.Calendars) != 0 {
		t.Fatalf("Calendars = %d part(s), want none", len(m.Calendars))
	}
}
