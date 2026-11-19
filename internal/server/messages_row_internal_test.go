package server

import (
	"strings"
	"testing"
	"time"
)

// TestMessageListRowsAreAGridNotATable pins the row anatomy (v1.9 ticket 02):
// the list is a stack of grid rows rather than a table, each row carrying the
// unread dot, the sender, two glyph slots, the subject and the time — with no
// column headings and no separators.
func TestMessageListRowsAreAGridNotATable(t *testing.T) {
	date := time.Now().Add(-3 * time.Hour)
	store := &fakeMessageStore{rows: []MailMessage{
		{UID: 42, From: "Alice Example", Subject: "Hello there", Date: date, Unread: true, Flagged: true, HasAttachment: true},
		{UID: 41, From: "bob@example.test", Subject: "Re: Hello", Date: date},
	}}
	s := messageTestServer(t, store)

	body := renderMessages(t, s, "/mail/messages?folder=INBOX")

	for _, want := range []string{
		`<div class="message-rows">`,
		`<div class="message-row unread" data-message-row="42">`,
		`<div class="message-row" data-message-row="41">`,
		`<span class="message-unread-dot" aria-hidden="true"></span>`,
		`<span class="message-from" title="Alice Example">Alice Example</span>`,
		`<span class="message-subject">`,
		`<span class="message-date">`,
		`hx-target="#mail-pane"`,
	} {
		if !strings.Contains(body, want) {
			t.Errorf("message row markup missing %q:\n%s", want, body)
		}
	}

	for _, banned := range []string{"<table", "<thead", "<tbody", "<th ", "<td ", `class="message-table`} {
		if strings.Contains(body, banned) {
			t.Errorf("the list still renders table markup %q:\n%s", banned, body)
		}
	}
}

// TestMessageListRowsCarryTwoUnreadSignals pins the state half of the anatomy:
// unread is the dot *and* the row's unread class (which the sheet turns into a
// bold sender). The dot is rendered only on the unread row — the sender lane is
// pinned by CSS, so a read row is not indented differently.
func TestMessageListRowsCarryTwoUnreadSignals(t *testing.T) {
	store := &fakeMessageStore{rows: []MailMessage{
		{UID: 42, From: "Alice Example", Subject: "Hello there", Unread: true},
		{UID: 41, From: "bob@example.test", Subject: "Re: Hello"},
	}}
	s := messageTestServer(t, store)

	body := renderMessages(t, s, "/mail/messages?folder=INBOX")

	if got := strings.Count(body, `class="message-row unread"`); got != 1 {
		t.Errorf("unread row count = %d, want 1", got)
	}
	if got := strings.Count(body, `class="message-unread-dot"`); got != 1 {
		t.Errorf("unread dot count = %d, want 1", got)
	}
}

// TestMessageListRowsRenderFlagAndAttachmentAsGlyphs pins the slot half: the
// literal words "Flagged" and "Attachment" are gone, replaced by a glyph in its
// own slot that carries the words as its accessible name and tooltip. A row
// without the flag renders no glyph at all. Above 48rem the slot is a fixed grid
// track, so nothing shifts; at phone width the two glyphs share one `auto` cell
// (v1.10 ticket 05), so a row carrying both starts its subject 36px later than a
// bare one — the trade recorded in that ticket, not a fixed origin.
func TestMessageListRowsRenderFlagAndAttachmentAsGlyphs(t *testing.T) {
	store := &fakeMessageStore{rows: []MailMessage{
		{UID: 42, From: "Alice Example", Subject: "Hello there", Flagged: true, HasAttachment: true},
		{UID: 41, From: "bob@example.test", Subject: "Re: Hello"},
	}}
	s := messageTestServer(t, store)

	body := renderMessages(t, s, "/mail/messages?folder=INBOX")

	for _, want := range []string{
		`<span class="message-glyph message-glyph-flag" role="img" aria-label="Flagged" title="Flagged"></span>`,
		`<span class="message-glyph message-glyph-attachment" role="img" aria-label="Has attachment" title="Has attachment"></span>`,
	} {
		if got := strings.Count(body, want); got != 1 {
			t.Errorf("glyph %q count = %d, want 1 (only the flagged row carries it):\n%s", want, got, body)
		}
	}
	for _, banned := range []string{">Flagged<", ">Attachment<"} {
		if strings.Contains(body, banned) {
			t.Errorf("the list still spells out %q:\n%s", banned, body)
		}
	}
}

// TestMessageListRowsWrapTheirGlyphsInOneCell pins the phone row's one glyph
// cell (v1.10 ticket 05): the flagged and attachment glyphs share a single
// .message-glyphs span, so the row spends one `auto` track on state instead of
// two reserved 1.25rem tracks, and a row with neither renders no cell at all —
// there is nothing left to leave a hole. On the wide grid the span is
// display:contents, so the two glyphs keep the fixed slots ADR-0018 gave them.
func TestMessageListRowsWrapTheirGlyphsInOneCell(t *testing.T) {
	store := &fakeMessageStore{rows: []MailMessage{
		{UID: 42, From: "Alice Example", Subject: "Hello there", Flagged: true, HasAttachment: true},
		{UID: 41, From: "bob@example.test", Subject: "Re: Hello", Flagged: true},
		{UID: 40, From: "carol@example.test", Subject: "No state"},
	}}
	s := messageTestServer(t, store)

	body := renderMessages(t, s, "/mail/messages?folder=INBOX")

	both := `<span class="message-glyphs"><span class="message-glyph message-glyph-flag" role="img" aria-label="Flagged" title="Flagged"></span><span class="message-glyph message-glyph-attachment" role="img" aria-label="Has attachment" title="Has attachment"></span></span>`
	if got := strings.Count(body, both); got != 1 {
		t.Errorf("the flag and attachment glyphs are not one cell on the row that has both; count = %d:\n%s", got, body)
	}
	flaggedOnly := `<span class="message-glyphs"><span class="message-glyph message-glyph-flag" role="img" aria-label="Flagged" title="Flagged"></span></span>`
	if got := strings.Count(body, flaggedOnly); got != 1 {
		t.Errorf("the row with only a flag does not render it in a one-glyph cell; count = %d:\n%s", got, body)
	}
	if got := strings.Count(body, `<span class="message-glyphs">`); got != 2 {
		t.Errorf("glyph cell count = %d, want 2 (the row with no state glyph renders none):\n%s", got, body)
	}
	if got := strings.Count(body, `class="message-glyph `); got != 3 {
		t.Errorf("glyph count = %d, want 3:\n%s", got, body)
	}
}

// TestMessageListRowLinkNamesSenderAndSubject pins the accessibility contract
// the table's column headings used to satisfy: the subject is the link, so the
// link's name carries the sender too, and the glyph names add the state words a
// screen reader no longer reads as text.
func TestMessageListRowLinkNamesSenderAndSubject(t *testing.T) {
	store := &fakeMessageStore{rows: []MailMessage{
		{UID: 42, From: "Alice Example", Subject: "Hello there", Unread: true},
	}}
	s := messageTestServer(t, store)

	body := renderMessages(t, s, "/mail/messages?folder=INBOX")

	want := `><span class="visually-hidden">From Alice Example: </span>Hello there</a>`
	if !strings.Contains(body, want) {
		t.Errorf("the row link does not name the sender and the subject %q:\n%s", want, body)
	}
}

// TestMessageListRowDateIsRelative pins the time column against the render, not
// just the DateLabel seam: a three-hour-old row reads "3h" and a four-day-old one
// "4d", and no row prints a timestamp.
func TestMessageListRowDateIsRelative(t *testing.T) {
	store := &fakeMessageStore{rows: []MailMessage{
		{UID: 42, From: "Alice Example", Subject: "Hello there", Date: time.Now().Add(-3 * time.Hour)},
		{UID: 41, From: "bob@example.test", Subject: "Re: Hello", Date: time.Now().Add(-4 * 24 * time.Hour)},
	}}
	s := messageTestServer(t, store)

	body := renderMessages(t, s, "/mail/messages?folder=INBOX")

	for _, want := range []string{`<span class="message-date">3h</span>`, `<span class="message-date">4d</span>`} {
		if !strings.Contains(body, want) {
			t.Errorf("relative time column missing %q:\n%s", want, body)
		}
	}
}

// TestMessageListRowRendersTheSnippetAfterTheSubject pins the preview half of
// the row (v1.9 ticket 03): the snippet follows the subject on the same line, it
// sits outside the link (it is a preview, not a second affordance), and a row the
// cache has no body text for renders the subject alone rather than an empty span.
func TestMessageListRowRendersTheSnippetAfterTheSubject(t *testing.T) {
	store := &fakeMessageStore{rows: []MailMessage{
		{UID: 42, From: "Alice Example", Subject: "Hello there", Snippet: "a preview line"},
		{UID: 41, From: "bob@example.test", Subject: "Re: Hello"},
	}}
	s := messageTestServer(t, store)

	body := renderMessages(t, s, "/mail/messages?folder=INBOX")

	want := `</a><span class="message-snippet">a preview line</span></span>`
	if !strings.Contains(body, want) {
		t.Errorf("the row does not render subject then snippet %q:\n%s", want, body)
	}
	if got := strings.Count(body, `class="message-snippet"`); got != 1 {
		t.Errorf("snippet count = %d, want 1 (the row with no snippet renders none):\n%s", got, body)
	}
	// The snippet must not be inside the subject link.
	if strings.Contains(body, `a preview line</a>`) {
		t.Errorf("the snippet is inside the row's link:\n%s", body)
	}
}
