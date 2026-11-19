package server

import (
	"strings"
	"testing"
	"time"
)

// TestSearchRowsMarkTheMatchedStretches pins the search surface of v1.9 ticket
// 06: a result row wraps the query's matches in `<mark class="search-match">`
// inside the sender, the subject and the snippet — coloured, not highlighted —
// and leaves the rest of each field as the escaped text it was.
func TestSearchRowsMarkTheMatchedStretches(t *testing.T) {
	date := time.Now().Add(-3 * time.Hour)
	store := &fakeSearchStore{result: SearchResults{
		Messages: []MailMessage{{
			UID:     9,
			From:    "Alice Example",
			Subject: "Quarterly report: Lisbon",
			Snippet: "The Lisbon numbers",
			Date:    date,
		}},
		Source: SearchSourceCache,
	}}
	s := searchTestServer(t, store)

	body := renderSearch(t, s, "/mail/search?folder=INBOX&subject=lisbon")

	for _, want := range []string{
		`<span class="message-subject"><a class="message-link"`,
		`Quarterly report: <mark class="search-match">Lisbon</mark>`,
		`<span class="message-snippet">The <mark class="search-match">Lisbon</mark> numbers</span>`,
	} {
		if !strings.Contains(body, want) {
			t.Errorf("search row missing %q:\n%s", want, body)
		}
	}
	if got := strings.Count(body, `<mark class="search-match">`); got != 2 {
		t.Errorf("marked %d stretches, want 2 (subject and snippet):\n%s", got, body)
	}
}

// TestSearchRowsMarkTheSender proves the sender is searched and marked too, on
// the same seam: parcel marks who a search names, and our who is the From
// header. The row's accessible name and its aria-label stay plain text.
func TestSearchRowsMarkTheSender(t *testing.T) {
	store := &fakeSearchStore{result: SearchResults{
		Messages: []MailMessage{{UID: 9, From: "Alice Example", Subject: "Hello"}},
		Source:   SearchSourceCache,
	}}
	s := searchTestServer(t, store)

	body := renderSearch(t, s, "/mail/search?folder=INBOX&from=alice")

	if want := `<span class="message-from" title="Alice Example"><mark class="search-match">Alice</mark> Example</span>`; !strings.Contains(body, want) {
		t.Errorf("sender is not marked:\n%s", body)
	}
	if want := `<span class="visually-hidden">From Alice Example: </span>`; !strings.Contains(body, want) {
		t.Errorf("the row's accessible name is marked or changed:\n%s", body)
	}
}

// TestSearchRowsWithoutTermsAreUnmarked pins the plain render: a search with no
// text criterion marks nothing, so the results of a flag-only search are the
// rows they always were.
func TestSearchRowsWithoutTermsAreUnmarked(t *testing.T) {
	store := &fakeSearchStore{result: SearchResults{
		Messages: []MailMessage{{UID: 9, From: "Alice Example", Subject: "Quarterly report"}},
		Source:   SearchSourceCache,
	}}
	s := searchTestServer(t, store)

	body := renderSearch(t, s, "/mail/search?folder=INBOX&unread=1")

	if strings.Contains(body, "search-match") {
		t.Errorf("a search with no text term marked a row:\n%s", body)
	}
	if !strings.Contains(body, `<span class="message-from" title="Alice Example">Alice Example</span>`) {
		t.Errorf("the sender is not the plain escaped text:\n%s", body)
	}
}

// TestSearchRowsEscapeAMatchedMessage pins the escaping seam end to end: the
// marking helper builds the row's markup from the message, so a subject that
// carries markup — and matches the query — reaches the browser as text inside
// the mark, never as an element.
func TestSearchRowsEscapeAMatchedMessage(t *testing.T) {
	store := &fakeSearchStore{result: SearchResults{
		Messages: []MailMessage{{
			UID:     9,
			From:    `<b>Mallory</b>`,
			Subject: `Quarterly <script>alert(1)</script> report`,
		}},
		Source: SearchSourceCache,
	}}
	s := searchTestServer(t, store)

	body := renderSearch(t, s, "/mail/search?folder=INBOX&subject=script")

	if strings.Contains(body, "<script>") || strings.Contains(body, "<b>Mallory</b>") {
		t.Errorf("a matched message's markup reached the document:\n%s", body)
	}
	for _, want := range []string{
		`&lt;b&gt;Mallory&lt;/b&gt;`,
		// The term matches the tag's own letters, so the escaped tag is marked
		// where it matched and stays text everywhere else.
		`Quarterly &lt;<mark class="search-match">script</mark>&gt;alert(1)&lt;/<mark class="search-match">script</mark>&gt; report`,
	} {
		if !strings.Contains(body, want) {
			t.Errorf("search row missing %q:\n%s", want, body)
		}
	}
}

// TestQuickFilterRowsMarkTheMatchedStretches pins the second render path: the
// quick filter feeds the mail list through the same message-rows partial, so a
// filtered list marks its term in the sender, the subject and the snippet the
// way the search results do.
func TestQuickFilterRowsMarkTheMatchedStretches(t *testing.T) {
	store := &fakeMessageStore{rows: []MailMessage{{
		UID:     42,
		From:    "Lisbon Travel",
		Subject: "Lisbon trip",
		Snippet: "the lisbon hotel",
	}}}
	s := messageTestServer(t, store)

	body := renderMessages(t, s, "/mail/messages?folder=INBOX&q=lisbon")

	for _, want := range []string{
		`<span class="message-from" title="Lisbon Travel"><mark class="search-match">Lisbon</mark> Travel</span>`,
		`<mark class="search-match">Lisbon</mark> trip`,
		`the <mark class="search-match">lisbon</mark> hotel`,
	} {
		if !strings.Contains(body, want) {
			t.Errorf("quick-filtered row missing %q:\n%s", want, body)
		}
	}
}

// TestUnfilteredListRowsAreUnmarked pins the scope: an unfiltered folder list
// has no query, so its rows carry no mark at all.
func TestUnfilteredListRowsAreUnmarked(t *testing.T) {
	store := &fakeMessageStore{rows: []MailMessage{{
		UID: 42, From: "Alice Example", Subject: "Hello there", Snippet: "a snippet",
	}}}
	s := messageTestServer(t, store)

	body := renderMessages(t, s, "/mail/messages?folder=INBOX")

	if strings.Contains(body, "search-match") {
		t.Errorf("the unfiltered list marked a row:\n%s", body)
	}
	if want := `<span class="message-from" title="Alice Example">Alice Example</span>`; !strings.Contains(body, want) {
		t.Errorf("the sender is not the plain escaped text:\n%s", body)
	}
}
