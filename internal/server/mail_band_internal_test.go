package server

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	xhtml "golang.org/x/net/html"

	"git.assilvestrar.club/lourenco/webmail/internal/mailparse"
)

// This file pins the mailbox's band (v2.0 ticket 08c): the operator read the
// mailbox as having two top bars, the app bar and — under it — a row carrying
// only "inbox, compose and search". The two rows are one band now: the folder
// title, Compose, Search and the list's criteria in a single row above the
// panes.
//
// The constraint that makes the merge safe is the swap scope, and it is asserted
// here rather than assumed: the quick filter, the pager and the bulk form all
// swap #message-list, so the band sits OUTSIDE that region and a refine cannot
// rebuild (or unfocus) the Compose button, the Search link or the field that
// started the request.

// mailBandDocument renders a surface of the mailbox shell and parses it.
func mailBandDocument(t *testing.T, rec *httptest.ResponseRecorder) (string, *xhtml.Node) {
	t.Helper()
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200:\n%s", rec.Code, rec.Body.String())
	}
	body := rec.Body.String()
	doc, err := xhtml.Parse(strings.NewReader(body))
	if err != nil {
		t.Fatalf("the rendered page does not parse as HTML: %v", err)
	}
	return body, doc
}

// mailBandListPage renders the mailbox's list page: the one entry that carries
// the list, and therefore the filter, in the pane.
func mailBandListPage(t *testing.T) (string, *xhtml.Node) {
	t.Helper()
	s := messageTestServer(t, &fakeMessageStore{rows: []MailMessage{{UID: 1}, {UID: 2}}})
	rec := httptest.NewRecorder()
	s.handleMail(rec, messageRequest(t, "/mail?folder=INBOX"))
	return mailBandDocument(t, rec)
}

// mailBandMessagePage renders a whole-page message: a mailbox shell whose pane
// holds a message instead of the list.
func mailBandMessagePage(t *testing.T) (string, *xhtml.Node) {
	t.Helper()
	src := &fakeMessageSource{opened: &OpenedMessage{UID: 2, Message: &mailparse.Message{Plain: "body"}}}
	s := messageViewServer(t, &fakeMessageStore{}, src)
	rec := httptest.NewRecorder()
	s.handleMailMessage(rec, viewRequest(t, "/mail/message?folder=INBOX&page=1&uid=2"))
	return mailBandDocument(t, rec)
}

// TestTheMailboxDrawsOneBandAboveTheList is the merge itself: above the message
// list there is the layout's app bar and exactly one content band, and the two
// rows it replaced are gone — no `.mail-toolbar`, no `.list-header` left to draw
// a second one.
func TestTheMailboxDrawsOneBandAboveTheList(t *testing.T) {
	body, doc := mailBandListPage(t)

	if got := countElements(doc, func(n *xhtml.Node) bool { return hasClass(n, "mail-band") }); got != 1 {
		t.Errorf("the mailbox draws %d bands above the panes, want exactly 1:\n%s", got, body)
	}
	band := findElement(doc, "header.mail-band")
	if band == nil {
		t.Fatalf("the mailbox has no header.mail-band; the folder title, Compose and Search are somewhere else:\n%s", body)
	}

	// The band is the mailbox section's own leading child, not a row inside the
	// pane and not a second bar above the section.
	section := findElement(doc, "section.mail")
	if section == nil || band.Parent != section {
		t.Errorf("the band is not the mailbox section's own row:\n%s", body)
	}

	// The rows the merge deleted must not survive as vestigial classes: either
	// one would be the second band the operator reported.
	for _, gone := range []string{"mail-toolbar", "list-header"} {
		if got := countElements(doc, func(n *xhtml.Node) bool { return hasClass(n, gone) }); got != 0 {
			t.Errorf("%d element(s) still carry .%s, so the mailbox still draws a second band:\n%s", got, gone, body)
		}
	}

	// Order and count in the document: app bar, then the band, then the list.
	// Exactly one <header> belongs to the mailbox section, so a second band on
	// the way down to the list fails here rather than only in a screenshot.
	list := findElement(doc, "#message-list")
	if list == nil {
		t.Fatalf("the mailbox has no #message-list:\n%s", body)
	}
	bar, bandAt, listAt := strings.Index(body, `<header class="app-bar">`), strings.Index(body, `<header class="mail-band panel">`), strings.Index(body, `id="message-list"`)
	if bar < 0 || bandAt < 0 || listAt < 0 || !(bar < bandAt && bandAt < listAt) {
		t.Errorf("the page does not read app bar (%d) → band (%d) → list (%d):\n%s", bar, bandAt, listAt, body)
	}
	if got := countElements(section, func(n *xhtml.Node) bool { return n.Data == "header" }); got != 1 {
		t.Errorf("the mailbox section draws %d headers, want exactly the one band:\n%s", got, body)
	}
}

// TestTheMailboxBandLeadsWithTheFolderHeading proves the folder on screen is
// still the page's heading: an h1 with an accessible name, the name the section
// points aria-labelledby at, and the only h1 in the document — the pane's own
// surfaces must not add a second one for the band to duplicate.
func TestTheMailboxBandLeadsWithTheFolderHeading(t *testing.T) {
	for _, page := range []struct {
		name   string
		render func(*testing.T) (string, *xhtml.Node)
	}{
		{"the list", mailBandListPage},
		{"a message", mailBandMessagePage},
	} {
		t.Run(page.name, func(t *testing.T) {
			body, doc := page.render(t)

			band := findElement(doc, "header.mail-band")
			if band == nil {
				t.Fatalf("the mailbox has no band:\n%s", body)
			}
			heading := findElement(band, "h1")
			if heading == nil {
				t.Fatalf("the band's title is not an h1, so the page has no heading:\n%s", body)
			}
			if got := textOf(heading); got != "INBOX" {
				t.Errorf("the band's heading reads %q, want the folder on screen (INBOX)", got)
			}
			if got := attr(heading, "id"); got != "mail-title" {
				t.Errorf("the band's heading id is %q, want mail-title (the id the section names)", got)
			}
			if section := findElement(doc, "section.mail"); section == nil || attr(section, "aria-labelledby") != "mail-title" {
				t.Errorf("the mailbox section does not name the band's heading:\n%s", body)
			}
			if got := countElements(doc, func(n *xhtml.Node) bool { return n.Data == "h1" }); got != 1 {
				t.Errorf("the document has %d h1 elements, want exactly the band's:\n%s", got, body)
			}
		})
	}
}

// TestComposeSearchAndTheFilterStayOutsideTheMessageList is the swap-scope
// contract the merge could have broken: a refine replaces #message-list alone, so
// nothing the band contributes may live inside that region — Compose and Search
// because a swap would rebuild them (and drop the focus the request started
// with), and the filter's own form because a region cannot contain the control
// that swaps it.
func TestComposeSearchAndTheFilterStayOutsideTheMessageList(t *testing.T) {
	body, doc := mailBandListPage(t)

	list := findElement(doc, "#message-list")
	if list == nil {
		t.Fatalf("the mailbox has no #message-list:\n%s", body)
	}
	composeInList := countElements(list, func(n *xhtml.Node) bool { return attr(n, "hx-get") == "/compose" })
	if composeInList != 0 {
		t.Errorf("Compose is inside #message-list, so a refine replaces it and a message action drops it:\n%s", body)
	}
	for _, class := range []string{"mail-search-link", "quick-filter"} {
		if findElement(list, "."+class) != nil {
			t.Errorf(".%s is inside #message-list, so a refine replaces it:\n%s", class, body)
		}
	}
	band := findElement(doc, "header.mail-band")
	if band == nil {
		t.Fatalf("the mailbox has no band:\n%s", body)
	}
	for _, control := range []struct{ class, want string }{
		{"mail-band-actions", `hx-get="/compose"`},
		{"mail-search-link", `href="/mail/search?folder=INBOX"`},
		{"quick-filter", ""},
	} {
		found := findElement(band, "."+control.class)
		if found == nil {
			t.Errorf("the band does not hold .%s:\n%s", control.class, body)
			continue
		}
		if control.want != "" && !strings.Contains(renderNode(t, found), control.want) {
			t.Errorf(".%s in the band lost %s:\n%s", control.class, control.want, body)
		}
	}

	// The filter still swaps the list and nothing wider: a wider target replaces
	// the field that started the request (v2.0 ticket 02).
	filter := findElement(doc, "form.quick-filter")
	if filter == nil {
		t.Fatalf("the mailbox has no quick filter:\n%s", body)
	}
	for _, want := range []struct{ attr, value string }{
		{"hx-target", "#message-list"},
		{"hx-select", "#message-list"},
	} {
		if got := attr(filter, want.attr); got != want.value {
			t.Errorf("the quick filter's %s is %q, want %q", want.attr, got, want.value)
		}
	}
}

// renderNode writes one parsed node back to HTML, so a test can read the htmx
// attributes of an element without re-reading the whole page.
func renderNode(t *testing.T, n *xhtml.Node) string {
	t.Helper()
	var b strings.Builder
	if err := xhtml.Render(&b, n); err != nil {
		t.Fatalf("render node: %v", err)
	}
	return b.String()
}

// TestTheFilterIsDrawnOnlyWhileTheListIsOnScreen is the server's half of the
// rule that lets the band hold a filter at all: the criteria render where the
// pane is the list, and nowhere else — a message, a compose form or a
// confirmation is not a list to refine. The client's half (a pane swap that
// inserts a bare fragment, which no server render can see) is app.css's
// `.mail:not(:has(#message-list))` rule, pinned in the CSS tests and proved in
// the browser's BAND-FILTER check.
func TestTheFilterIsDrawnOnlyWhileTheListIsOnScreen(t *testing.T) {
	listBody, listDoc := mailBandListPage(t)
	if findElement(listDoc, "details.list-filters") == nil {
		t.Errorf("the list page lost the quick filter:\n%s", listBody)
	}

	messageBody, messageDoc := mailBandMessagePage(t)
	if findElement(messageDoc, "details.list-filters") != nil {
		t.Errorf("a message page draws the folder's quick filter above a message:\n%s", messageBody)
	}
	if findElement(messageDoc, "#message-list") != nil {
		t.Errorf("a message page carries #message-list, so the stylesheet's presence rule cannot tell a message from a list:\n%s", messageBody)
	}
	if findElement(messageDoc, "header.mail-band") == nil {
		t.Errorf("a message page lost the band (the folder title, Compose and Search):\n%s", messageBody)
	}
}
