package server

import (
	"net/http/httptest"
	"strings"
	"testing"
)

// TestMailHeaderFoldsTheQuickFilterBehindADisclosure proves the filter's toggles
// live behind one native disclosure in the list's control row (v1.10 ticket 04;
// v2.0 ticket 08d narrowed it to the chips and left the field on the row): a
// <details>/<summary> pair, so the disclosure is keyboard-operable and announced
// by the platform with no ARIA, and it renders open, so the desktop — and a phone
// whose script never runs — shows the criteria exactly as before.
//
// The summary is named for what it holds (v2.0 design triage, Phone mailbox): the
// label was "Options", which named nothing, and it now closes the filter field's
// row at that row's trailing end, so it reads as the row's last word.
func TestMailHeaderFoldsTheQuickFilterBehindADisclosure(t *testing.T) {
	s := messageTestServer(t, &fakeMessageStore{rows: []MailMessage{{UID: 1, Subject: "row"}}})

	rec := httptest.NewRecorder()
	s.handleMail(rec, messageRequest(t, "/mail?folder=INBOX"))
	if rec.Code != 200 {
		t.Fatalf("handleMail status = %d, want 200", rec.Code)
	}
	body := rec.Body.String()

	open := strings.Index(body, `<details class="list-filters" open>`)
	if open < 0 {
		t.Fatalf("the list header does not open with a filter disclosure:\n%s", body)
	}
	form := strings.Index(body, `class="quick-filter"`)
	summary := strings.Index(body, "<summary>Filters</summary>")
	close := strings.Index(body[summary:], "</details>")
	if form < 0 || summary < form || close < 0 {
		t.Errorf("the disclosure does not wrap the filter's toggles inside the filter's own form (form %d, summary %d, close %d)\n%s",
			form, summary, close, body)
	}
	if strings.Contains(body, `class="list-filters" open data-filter-active`) {
		t.Error("an unfiltered list is marked as filtering")
	}
}

// TestMailHeaderMarksTheFilterDisclosureWhileFiltering proves a filter in force
// is announced by the markup rather than only by the chips inside: the open
// marker tells static/nav.js to leave the disclosure open on a phone, so the
// criteria the user is in the middle of editing never vanish under them.
func TestMailHeaderMarksTheFilterDisclosureWhileFiltering(t *testing.T) {
	s := messageTestServer(t, &fakeMessageStore{rows: []MailMessage{{UID: 1, Subject: "row"}}})

	rec := httptest.NewRecorder()
	s.handleMail(rec, messageRequest(t, "/mail?folder=INBOX&unread=1"))
	if rec.Code != 200 {
		t.Fatalf("handleMail status = %d, want 200", rec.Code)
	}
	if body := rec.Body.String(); !strings.Contains(body, `<details class="list-filters" open data-filter-active>`) {
		t.Errorf("a filtered list does not mark the disclosure as active:\n%s", body)
	}
}
