package server

import (
	"strconv"
	"strings"
	"testing"
)

// TestMessageRowNamesUnreadToAssistiveTech proves the unread mark is not
// visual-only: the dot is decorative, so the word has to be in the row's own
// text for a reader that never sees the dot. It belongs to the unread row and
// only that row — a read row must not announce a state it does not have.
func TestMessageRowNamesUnreadToAssistiveTech(t *testing.T) {
	rows := []MailMessage{
		{UID: 2, From: "Alice", Subject: "newest", Unread: true},
		{UID: 1, From: "Bob", Subject: "older"},
	}
	s := messageTestServer(t, &fakeMessageStore{rows: rows})
	body := renderedList(t, s, "/mail/messages?folder=INBOX", "")

	unread := messageRowHTML(t, body, 2)
	read := messageRowHTML(t, body, 1)

	if !strings.Contains(unread, `<span class="visually-hidden">Unread. </span>`) {
		t.Errorf("the unread row has no hidden word for its state:\n%s", unread)
	}
	if strings.Contains(read, "Unread") {
		t.Errorf("a read row announces an unread state it does not have:\n%s", read)
	}

	// The word is inside the subject link, so the link's accessible name reads
	// "Unread. From Alice: <subject>" instead of losing the state at the
	// name boundary.
	link := unread[strings.Index(unread, `<a class="message-link"`):]
	if !strings.Contains(link[:strings.Index(link, "</a>")], "Unread. ") {
		t.Errorf("the unread word sits outside the row's link, so the link's name does not carry it:\n%s", unread)
	}
	if got := strings.Count(unread, "message-unread-dot"); got != 1 {
		t.Errorf("unread dot count = %d, want 1: the dot stays the visual mark, not a second one", got)
	}
}

// messageRowHTML returns the markup of one rendered row, from its opening marker
// to the next row's, so a state can be attributed to the row that carries it.
func messageRowHTML(t *testing.T, body string, uid uint32) string {
	t.Helper()
	marker := `data-message-row="` + strconv.FormatUint(uint64(uid), 10) + `"`
	start := strings.Index(body, marker)
	if start < 0 {
		t.Fatalf("the rendered list has no row %d:\n%s", uid, body)
	}
	row := body[start:]
	if next := strings.Index(row[len(marker):], `data-message-row="`); next >= 0 {
		row = row[:len(marker)+next]
	}
	return row
}
