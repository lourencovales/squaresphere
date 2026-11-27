package server

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"git.assilvestrar.club/lourenco/webmail/internal/cache"
	"git.assilvestrar.club/lourenco/webmail/internal/imap"
)

// envelopeJSON marshals a cached envelope document the way sync stores it.
func envelopeJSON(t *testing.T, env imap.Envelope) []byte {
	t.Helper()
	b, err := json.Marshal(env)
	if err != nil {
		t.Fatalf("marshal envelope: %v", err)
	}
	return b
}

func TestMailMessagesEmptyIsNil(t *testing.T) {
	got, err := mailMessages(nil)
	if err != nil {
		t.Fatalf("mailMessages(nil): %v", err)
	}
	if got != nil {
		t.Fatalf("mailMessages(nil) = %v, want nil", got)
	}
}

// TestMailMessagesDecodesRow is the round-trip of the writer side: a cached
// envelope document decodes back into the list row, with INTERNALDATE preferred
// over the Date header and the flag bitmask mapped to unread/flagged.
func TestMailMessagesDecodesRow(t *testing.T) {
	internal := time.Date(2026, time.March, 4, 10, 0, 0, 0, time.UTC)
	headerDate := time.Date(2026, time.January, 1, 0, 0, 0, 0, time.UTC)
	rows := []cache.Envelope{{
		UserID:       7,
		Mailbox:      "INBOX",
		UIDValidity:  100,
		UID:          42,
		Flags:        imap.FlagSeen | imap.FlagFlagged,
		Size:         2048,
		InternalDate: internal,
		Envelope: envelopeJSON(t, imap.Envelope{
			Subject:       "hello",
			Date:          headerDate,
			From:          []imap.Address{{Name: "Alice", Mailbox: "alice", Host: "example.com"}},
			HasAttachment: true,
		}),
	}}

	got, err := mailMessages(rows)
	if err != nil {
		t.Fatalf("mailMessages: %v", err)
	}
	if len(got) != 1 {
		t.Fatalf("len = %d, want 1", len(got))
	}
	m := got[0]
	if m.UID != 42 || m.Subject != "hello" || m.Size != 2048 {
		t.Errorf("row = %+v, want uid 42, subject hello, size 2048", m)
	}
	if !m.Date.Equal(internal) {
		t.Errorf("Date = %v, want the INTERNALDATE %v", m.Date, internal)
	}
	if m.From != "Alice" {
		t.Errorf("From = %q, want Alice", m.From)
	}
	if m.Unread {
		t.Error("Unread = true, want false with FlagSeen set")
	}
	if !m.Flagged {
		t.Error("Flagged = false, want true with FlagFlagged set")
	}
	if !m.HasAttachment {
		t.Error("HasAttachment = false, want true")
	}
}

// TestMailMessagesFallsBackToHeaderDate covers a row whose server reported no
// INTERNALDATE (stored NULL): the decoded Date header supplies the date column.
func TestMailMessagesFallsBackToHeaderDate(t *testing.T) {
	headerDate := time.Date(2026, time.January, 1, 12, 30, 0, 0, time.UTC)
	rows := []cache.Envelope{{
		UID:      1,
		Envelope: envelopeJSON(t, imap.Envelope{Date: headerDate}),
	}}

	got, err := mailMessages(rows)
	if err != nil {
		t.Fatalf("mailMessages: %v", err)
	}
	if len(got) != 1 || !got[0].Date.Equal(headerDate) {
		t.Fatalf("Date = %v, want header date %v", got[0].Date, headerDate)
	}
	if !got[0].Unread {
		t.Error("Unread = false, want true when FlagSeen is clear")
	}
}

// TestMailMessagesEmptyEnvelopeDocument covers a row cached before the decoded
// document was written: an empty Envelope blob must not fail the page.
func TestMailMessagesEmptyEnvelopeDocument(t *testing.T) {
	got, err := mailMessages([]cache.Envelope{{UID: 9}})
	if err != nil {
		t.Fatalf("mailMessages: %v", err)
	}
	if len(got) != 1 || got[0].UID != 9 || !got[0].Date.IsZero() {
		t.Fatalf("row = %+v, want uid 9 and a zero date", got)
	}
}

// TestMailMessagesRendersDegradedRow proves a message sync had to salvage still
// reaches the list: the row is written with whatever headers survived, so a page
// containing one renders the rest of its metadata instead of failing, and a
// degraded row whose whole block was unreadable renders blank rather than as an
// error. This is the read half of ticket 11's bookkeeping — the row set and the
// list's cached count keep agreeing because the message is cached, not skipped.
func TestMailMessagesRendersDegradedRow(t *testing.T) {
	rows := []cache.Envelope{{
		UID:            7,
		Envelope:       envelopeJSON(t, imap.Envelope{Subject: "Survivor", From: []imap.Address{{Name: "Ana"}}}),
		DecodeState:    imap.DecodeStateDegraded,
		DecodeErr:      "line 2 is not a header field",
		DecodeAttempts: 1,
	}, {
		UID:            6,
		Envelope:       envelopeJSON(t, imap.Envelope{}),
		DecodeState:    imap.DecodeStateDegraded,
		DecodeErr:      "line 1 is a continuation with no field before it",
		DecodeAttempts: 1,
	}}

	got, err := mailMessages(rows)
	if err != nil {
		t.Fatalf("mailMessages: %v", err)
	}
	if len(got) != 2 {
		t.Fatalf("rendered %d rows, want both degraded rows", len(got))
	}
	if got[0].Subject != "Survivor" || got[0].From != "Ana" {
		t.Errorf("row = %+v, want the salvaged subject and sender", got[0])
	}
	if got[1].Subject != "" || got[1].From != "" {
		t.Errorf("row = %+v, want a blank row for an unreadable block", got[1])
	}
}

// TestMailMessagesCorruptEnvelopeFails proves a row whose JSON cannot decode
// surfaces as an error rather than a silently blank row.
func TestMailMessagesCorruptEnvelopeFails(t *testing.T) {
	_, err := mailMessages([]cache.Envelope{{UID: 3, Envelope: []byte(`{"subject":`)}})
	if err == nil {
		t.Fatal("mailMessages(corrupt) = nil error, want a decode error")
	}
	if !strings.Contains(err.Error(), "decode cached envelope") {
		t.Errorf("error = %v, want it to name the decode failure", err)
	}
}

func TestAddressLabel(t *testing.T) {
	tests := map[string]struct {
		addrs []imap.Address
		want  string
	}{
		"empty":            {nil, ""},
		"display name":     {[]imap.Address{{Name: "Alice", Mailbox: "alice", Host: "example.com"}}, "Alice"},
		"mailbox and host": {[]imap.Address{{Mailbox: "bob", Host: "example.com"}}, "bob@example.com"},
		"mailbox only":     {[]imap.Address{{Mailbox: "carol"}}, "carol"},
		"first of many":    {[]imap.Address{{Name: "First"}, {Name: "Second"}}, "First"},
	}
	for name, tc := range tests {
		if got := addressLabel(tc.addrs); got != tc.want {
			t.Errorf("%s: addressLabel = %q, want %q", name, got, tc.want)
		}
	}
}

// TestMailMessagesCarriesTheSnippet covers the read half of the preview path: the
// cached snippet reaches the render model, and a row the cache has no body text
// for (SQL NULL, read back as the empty string) leaves it empty so the row
// renders subject-only.
func TestMailMessagesCarriesTheSnippet(t *testing.T) {
	rows := []cache.Envelope{
		{UID: 42, Envelope: envelopeJSON(t, imap.Envelope{Subject: "hello"}), Snippet: "a preview line"},
		{UID: 41, Envelope: envelopeJSON(t, imap.Envelope{Subject: "no body"})},
	}

	got, err := mailMessages(rows)
	if err != nil {
		t.Fatalf("mailMessages: %v", err)
	}
	if len(got) != 2 {
		t.Fatalf("len = %d, want 2", len(got))
	}
	if got[0].Snippet != "a preview line" {
		t.Errorf("Snippet = %q, want the cached preview", got[0].Snippet)
	}
	if got[1].Snippet != "" {
		t.Errorf("Snippet = %q, want empty for a row with no cached body", got[1].Snippet)
	}
}
