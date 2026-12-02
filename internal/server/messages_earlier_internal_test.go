package server

import (
	"strings"
	"testing"
)

// earlierDividerHTML is the marker the row partial draws, as it reaches the
// browser: one full-width label between the unread run and the read rows, in the
// same block flow as the rows (v1.9 ticket 02 dropped the table around it).
const earlierDividerHTML = `<p class="message-divider">Earlier</p>`

// TestMessagePageMarksTheEarlierBoundary pins where the divider goes: on the
// first read row after at least one unread row, page 1 only, unfiltered only. It
// never reorders — the rows come back in the order the store returned them.
func TestMessagePageMarksTheEarlierBoundary(t *testing.T) {
	cases := []struct {
		name      string
		rows      []MailMessage
		page      int
		filter    listFilter
		wantUID   uint32 // 0 means no divider anywhere
		wantOrder []uint32
	}{
		{
			name:      "unread run then read rows",
			rows:      []MailMessage{{UID: 5, Unread: true}, {UID: 4, Unread: true}, {UID: 3}, {UID: 2}},
			wantUID:   3,
			wantOrder: []uint32{5, 4, 3, 2},
		},
		{
			name:      "read row before the unread run keeps its place",
			rows:      []MailMessage{{UID: 5}, {UID: 4, Unread: true}, {UID: 3}, {UID: 2}},
			wantUID:   3,
			wantOrder: []uint32{5, 4, 3, 2},
		},
		{
			name:      "unread, read, unread: only the first read row after the run",
			rows:      []MailMessage{{UID: 5, Unread: true}, {UID: 4}, {UID: 3, Unread: true}, {UID: 2}},
			wantUID:   4,
			wantOrder: []uint32{5, 4, 3, 2},
		},
		{
			name:      "every row unread",
			rows:      []MailMessage{{UID: 3, Unread: true}, {UID: 2, Unread: true}, {UID: 1, Unread: true}},
			wantUID:   0,
			wantOrder: []uint32{3, 2, 1},
		},
		{
			name:      "every row read",
			rows:      []MailMessage{{UID: 3}, {UID: 2}, {UID: 1}},
			wantUID:   0,
			wantOrder: []uint32{3, 2, 1},
		},
		{
			name:      "unread at the bottom, nothing read after it",
			rows:      []MailMessage{{UID: 3}, {UID: 2}, {UID: 1, Unread: true}},
			wantUID:   0,
			wantOrder: []uint32{3, 2, 1},
		},
		{
			name:      "page 2 never carries the divider",
			rows:      []MailMessage{{UID: 5, Unread: true}, {UID: 4}, {UID: 3}},
			page:      2,
			wantUID:   0,
			wantOrder: []uint32{5, 4, 3},
		},
		{
			name:      "a filtered list never carries the divider",
			rows:      []MailMessage{{UID: 5, Unread: true}, {UID: 4}, {UID: 3}},
			filter:    listFilter{Text: "invoice"},
			wantUID:   0,
			wantOrder: []uint32{5, 4, 3},
		},
		{
			name:      "an empty page has no boundary",
			rows:      nil,
			wantUID:   0,
			wantOrder: nil,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			s := messageTestServer(t, &fakeMessageStore{rows: tc.rows})
			page := 1
			if tc.page != 0 {
				page = tc.page
			}
			got := s.messagePage(t.Context(), settingsUser(), "INBOX", page, tc.filter)

			if len(got.Messages) != len(tc.wantOrder) {
				t.Fatalf("rows = %d, want %d", len(got.Messages), len(tc.wantOrder))
			}
			for i, uid := range tc.wantOrder {
				if got.Messages[i].UID != uid {
					t.Fatalf("row %d UID = %d, want %d: the list was reordered", i, got.Messages[i].UID, uid)
				}
			}
			for _, row := range got.Messages {
				want := row.UID == tc.wantUID
				if row.Earlier != want {
					t.Errorf("UID %d Earlier = %v, want %v", row.UID, row.Earlier, want)
				}
			}
		})
	}
}

// TestMessageListRendersTheEarlierDivider proves the marker reaches the markup
// once, as a full-width text row, and before the first read row rather than
// after it.
func TestMessageListRendersTheEarlierDivider(t *testing.T) {
	rows := []MailMessage{
		{UID: 5, From: "Alice", Subject: "newest", Unread: true},
		{UID: 4, From: "Bob", Subject: "older", Unread: true},
		{UID: 3, From: "Carol", Subject: "read one"},
		{UID: 2, From: "Dave", Subject: "read two"},
	}
	s := messageTestServer(t, &fakeMessageStore{rows: rows})
	body := renderedList(t, s, "/mail/messages?folder=INBOX", "")

	if got := strings.Count(body, earlierDividerHTML); got != 1 {
		t.Fatalf("divider count = %d, want exactly one:\n%s", got, body)
	}
	divider := strings.Index(body, earlierDividerHTML)
	firstRead := strings.Index(body, `data-message-row="3"`)
	secondRead := strings.Index(body, `data-message-row="2"`)
	lastUnread := strings.Index(body, `data-message-row="4"`)
	if divider < lastUnread {
		t.Errorf("the divider is drawn before the last unread row:\n%s", body)
	}
	if divider > firstRead || divider > secondRead {
		t.Errorf("the divider is drawn after the read rows it separates:\n%s", body)
	}
	if firstRead < 0 || secondRead < 0 || lastUnread < 0 {
		t.Fatalf("the rendered rows are incomplete:\n%s", body)
	}
}

// TestMessageListOmitsTheDividerWhereItWouldLie proves the boundaries that make
// the divider honest: no unread rows, no read rows after them, page 2, and any
// active filter.
func TestMessageListOmitsTheDividerWhereItWouldLie(t *testing.T) {
	cases := []struct {
		name   string
		target string
		rows   []MailMessage
	}{
		{
			name:   "all unread",
			target: "/mail/messages?folder=INBOX",
			rows:   []MailMessage{{UID: 3, Unread: true}, {UID: 2, Unread: true}},
		},
		{
			name:   "all read",
			target: "/mail/messages?folder=INBOX",
			rows:   []MailMessage{{UID: 3}, {UID: 2}},
		},
		{
			name:   "page 2",
			target: "/mail/messages?folder=INBOX&page=2",
			rows:   []MailMessage{{UID: 3, Unread: true}, {UID: 2}},
		},
		{
			name:   "filtered",
			target: "/mail/messages?folder=INBOX&q=invoice",
			rows:   []MailMessage{{UID: 3, Unread: true}, {UID: 2}},
		},
		{
			name:   "unread chip",
			target: "/mail/messages?folder=INBOX&unread=1",
			rows:   []MailMessage{{UID: 3, Unread: true}, {UID: 2}},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			s := messageTestServer(t, &fakeMessageStore{rows: tc.rows})
			body := renderedList(t, s, tc.target, "")
			if strings.Contains(body, "message-divider") {
				t.Errorf("a divider was drawn where it would misplace the unread run:\n%s", body)
			}
		})
	}
}

// TestMessagePageDividerIgnoresTheDensity is the density contract: the divider is
// part of the row flow, so a compact or comfortable list needs no second template
// and no client-side branching — only the row pitch changes.
func TestMessagePageDividerIgnoresTheDensity(t *testing.T) {
	rows := []MailMessage{{UID: 2, Unread: true}, {UID: 1}}
	for _, density := range []string{"compact", "comfortable"} {
		s := messageTestServer(t, &fakeMessageStore{rows: rows})
		body := renderedList(t, s, "/mail/messages?folder=INBOX", density)

		if !strings.Contains(body, `data-density="`+density+`"`) {
			t.Fatalf("the %s list is missing its density:\n%s", density, body)
		}
		if got := strings.Count(body, earlierDividerHTML); got != 1 {
			t.Errorf("divider count on the %s list = %d, want 1:\n%s", density, got, body)
		}
	}
}

// TestMessageListDividerIsPlainTextNotDecorative pins the accessibility choice:
// the label is plain text in the row flow, read once, with no role that would
// hide it from the accessibility tree.
func TestMessageListDividerIsPlainTextNotDecorative(t *testing.T) {
	s := messageTestServer(t, &fakeMessageStore{rows: []MailMessage{{UID: 2, Unread: true}, {UID: 1}}})
	body := renderedList(t, s, "/mail/messages?folder=INBOX", "")

	// The exact markup is the assertion: an element with a role or aria-hidden on
	// it would not match.
	if !strings.Contains(body, earlierDividerHTML) {
		t.Fatalf("the divider is not a plain label:\n%s", body)
	}
	// The unread dot is the list's only aria-hidden decoration; the divider adds
	// none. Counted inside #message-list rather than across the page: the app bar's
	// session control is a glyph with a visually hidden name (v2.0 ticket 08b) and
	// sits outside the list this test is about.
	list := messageListMarkup(t, body)
	if got := strings.Count(list, `aria-hidden="true"`); got != 1 {
		t.Errorf("aria-hidden count in the list = %d, want 1 (the unread dot):\n%s", got, list)
	}
}
