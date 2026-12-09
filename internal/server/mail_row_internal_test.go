package server

import (
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	xhtml "golang.org/x/net/html"

	"git.assilvestrar.club/lourenco/squaresphere"
	"git.assilvestrar.club/lourenco/squaresphere/internal/mailparse"
	"git.assilvestrar.club/lourenco/squaresphere/internal/web"
)

// This file pins the list column's one control row (v2.0 ticket 08d). Ticket 08c
// merged the mailbox's two bars into a full-width band above the panes, and the
// operator rejected it: the band spanned the sidebar it had nothing to do with,
// and it duplicated the filter row. There is no band now. The folder on screen is
// the sidebar's heading, and Compose, Search, the filter's field and the filter's
// toggles are one row inside the list column, above the messages.
//
// The swap scopes the band existed to protect still hold, and are asserted here
// rather than assumed: Compose swaps #mail-pane alone, the quick filter swaps
// #message-list alone, and none of the three controls lives inside the region a
// refine replaces.

// mailRowDocument renders a surface of the mailbox shell and parses it.
func mailRowDocument(t *testing.T, rec *httptest.ResponseRecorder) (string, *xhtml.Node) {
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

// mailRowListPage renders the mailbox's list page: the one entry that carries the
// list, and therefore the control row, in the pane. The folder tree is supplied
// so the sidebar draws the rows that mark the loaded folder.
func mailRowListPage(t *testing.T) (string, *xhtml.Node) {
	t.Helper()
	ren, err := web.New(squaresphere.Templates())
	if err != nil {
		t.Fatalf("web.New: %v", err)
	}
	s := New(slog.New(slog.NewTextHandler(io.Discard, nil)), ren, nil,
		WithMessages(&fakeMessageStore{rows: []MailMessage{{UID: 1}, {UID: 2}}}),
		WithFolders(&fakeFolderSource{folders: []*FolderNode{{Name: "INBOX"}, {Name: "Archive"}}}))
	rec := httptest.NewRecorder()
	s.handleMail(rec, messageRequest(t, "/mail?folder=INBOX"))
	return mailRowDocument(t, rec)
}

// mailRowMessagePage renders a whole-page message: a mailbox shell whose pane
// holds a message instead of the list.
func mailRowMessagePage(t *testing.T) (string, *xhtml.Node) {
	t.Helper()
	src := &fakeMessageSource{opened: &OpenedMessage{UID: 2, Message: &mailparse.Message{Plain: "body"}}}
	s := messageViewServer(t, &fakeMessageStore{}, src,
		WithFolders(&fakeFolderSource{folders: []*FolderNode{{Name: "INBOX"}, {Name: "Archive"}}}))
	rec := httptest.NewRecorder()
	s.handleMailMessage(rec, viewRequest(t, "/mail/message?folder=INBOX&page=1&uid=2"))
	return mailRowDocument(t, rec)
}

// TestTheMailboxDrawsNoBandAboveTheList is the deletion itself: nothing spans the
// page between the layout's app bar and the two panes, and the rows the band
// replaced are gone too, so a later ticket cannot revive one of them as a
// vestigial class.
func TestTheMailboxDrawsNoBandAboveTheList(t *testing.T) {
	body, doc := mailRowListPage(t)

	for _, gone := range []string{"mail-band", "mail-band-actions", "mail-toolbar", "list-header"} {
		if got := countElements(doc, func(n *xhtml.Node) bool { return hasClass(n, gone) }); got != 0 {
			t.Errorf("%d element(s) still carry .%s, so the mailbox still draws a band above the panes:\n%s", got, gone, body)
		}
	}

	// The mailbox section holds the app bar's peers, not a row of its own: its
	// first child is the pane grid, and it draws no <header> besides the layout's
	// one bar, which lives outside #main.
	section := findElement(doc, "section.mail")
	if section == nil {
		t.Fatalf("the page has no mailbox section:\n%s", body)
	}
	if got := countElements(section, func(n *xhtml.Node) bool { return n.Data == "header" }); got != 0 {
		t.Errorf("the mailbox section draws %d header row(s), want none above the panes:\n%s", got, body)
	}
	if first := firstElement(section, func(n *xhtml.Node) bool { return hasClass(n, "mail-body") }); first == nil {
		t.Errorf("the mailbox's first block is not the pane grid:\n%s", body)
	}
}

// TestTheSidebarNamesTheFolderAsTheOneHeading proves where the title went: the
// sidebar's heading is the folder on screen, it is the id the section names, and
// it is the document's only h1 — one indicator spoken as the outline, on the row
// that already marks the folder.
func TestTheSidebarNamesTheFolderAsTheOneHeading(t *testing.T) {
	for _, page := range []struct {
		name   string
		render func(*testing.T) (string, *xhtml.Node)
	}{
		{"the list", mailRowListPage},
		{"a message", mailRowMessagePage},
	} {
		t.Run(page.name, func(t *testing.T) {
			body, doc := page.render(t)

			sidebar := findElement(doc, "aside.folder-pane")
			if sidebar == nil {
				t.Fatalf("the page has no folder sidebar:\n%s", body)
			}
			heading := findElement(sidebar, "h1")
			if heading == nil {
				t.Fatalf("the sidebar's heading is not an h1, so the folder on screen is not the page's title:\n%s", body)
			}
			if got := textOf(heading); got != "INBOX" {
				t.Errorf("the sidebar's heading reads %q, want the folder on screen (INBOX)", got)
			}
			if got := attr(heading, "id"); got != "mail-title" {
				t.Errorf("the sidebar's heading id is %q, want mail-title (the id the section names)", got)
			}
			section := findElement(doc, "section.mail")
			if section == nil || attr(section, "aria-labelledby") != "mail-title" {
				t.Errorf("the mailbox section does not name the sidebar's heading:\n%s", body)
			}
			if got := countElements(doc, func(n *xhtml.Node) bool { return n.Data == "h1" }); got != 1 {
				t.Errorf("the document has %d h1 elements, want exactly the sidebar's:\n%s", got, body)
			}
			// The row that marks the folder is the existing indicator, and it
			// stays: the heading names the folder, it does not replace the mark.
			if current := firstElement(sidebar, func(n *xhtml.Node) bool { return attr(n, "aria-current") == "page" }); current == nil {
				t.Errorf("the sidebar no longer marks the loaded folder on its row:\n%s", body)
			}
		})
	}
}

// TestTheControlRowSitsInTheListColumnAboveTheMessages proves the row's place and
// its one order: Compose, Search, the filter's field and the toggles, inside
// #mail-pane and above #message-list.
func TestTheControlRowSitsInTheListColumnAboveTheMessages(t *testing.T) {
	body, doc := mailRowListPage(t)

	pane := findElement(doc, "#mail-pane")
	if pane == nil {
		t.Fatalf("the page has no #mail-pane:\n%s", body)
	}
	row := findElement(pane, ".list-controls")
	if row == nil {
		t.Fatalf("the list column has no control row:\n%s", body)
	}
	if got := countElements(doc, func(n *xhtml.Node) bool { return hasClass(n, "list-controls") }); got != 1 {
		t.Errorf("the page draws %d control rows, want exactly 1:\n%s", got, body)
	}

	// The row is inside the pane and outside the list: it is the block the
	// messages follow, not a row the list replaces on every refine.
	rendered := renderNode(t, row)
	listAt := strings.Index(rendered, `id="message-list"`)
	for _, control := range []string{`class="btn-primary mail-compose"`, `class="mail-search-link"`, `class="quick-filter"`} {
		at := strings.Index(rendered, control)
		if at < 0 {
			t.Errorf("the control row does not hold %s:\n%s", control, rendered)
			continue
		}
		if listAt >= 0 && at > listAt {
			t.Errorf("%s sits after #message-list inside the list column, so it is not the row above the messages:\n%s", control, rendered)
		}
	}
	if strings.Contains(rendered, `id="message-list"`) {
		t.Errorf("the control row contains #message-list:\n%s", rendered)
	}

	// One row, one order: the actions lead it, the filter's field and toggles
	// follow.
	compose := strings.Index(rendered, `class="btn-primary mail-compose"`)
	search := strings.Index(rendered, `class="mail-search-link"`)
	filter := strings.Index(rendered, `class="quick-filter"`)
	if !(compose < search && search < filter) {
		t.Errorf("the control row reads Compose %d → Search %d → filter %d, want Compose, Search, filter", compose, search, filter)
	}
}

// TestComposeSearchAndTheFilterKeepTheirOwnTargets is the swap-scope contract the
// row could have broken: a refine replaces #message-list alone, so nothing the row
// contributes may live inside that region — and Compose must keep swapping the
// pane, or opening the compose form would land inside the list.
func TestComposeSearchAndTheFilterKeepTheirOwnTargets(t *testing.T) {
	body, doc := mailRowListPage(t)

	list := findElement(doc, "#message-list")
	if list == nil {
		t.Fatalf("the mailbox has no #message-list:\n%s", body)
	}
	for _, control := range []struct{ selector, name string }{
		{"form.quick-filter", "the quick filter"},
		{".mail-search-link", "Search"},
	} {
		if findElement(list, control.selector) != nil {
			t.Errorf("%s is inside #message-list, so a refine replaces it:\n%s", control.name, body)
		}
	}
	if got := countElements(list, func(n *xhtml.Node) bool { return hasClass(n, "mail-compose") }); got != 0 {
		t.Errorf("Compose is inside #message-list, so a refine replaces it and a message action drops it:\n%s", body)
	}

	compose := findElement(doc, ".mail-compose")
	if compose == nil {
		t.Fatalf("the page has no Compose control:\n%s", body)
	}
	for _, want := range []struct{ attr, value string }{
		{"hx-get", "/compose"},
		{"hx-target", "#mail-pane"},
		{"hx-select", "#mail-pane"},
	} {
		if got := attr(compose, want.attr); got != want.value {
			t.Errorf("Compose's %s is %q, want %q", want.attr, got, want.value)
		}
	}

	// The filter still swaps the list and nothing wider: a wider target replaces
	// the field that started the request (v2.0 ticket 02).
	filter := findElement(doc, "form.quick-filter")
	if filter == nil {
		t.Fatalf("the list column has no quick filter:\n%s", body)
	}
	for _, want := range []struct{ attr, value string }{
		{"hx-target", "#message-list"},
		{"hx-select", "#message-list"},
	} {
		if got := attr(filter, want.attr); got != want.value {
			t.Errorf("the quick filter's %s is %q, want %q", want.attr, got, want.value)
		}
	}

	// Search stays a plain link to the dedicated page, carrying the folder.
	if search := findElement(doc, ".mail-search-link"); search != nil {
		if got := attr(search, "href"); got != "/mail/search?folder=INBOX" {
			t.Errorf("Search's href is %q, want the search page for the folder on screen", got)
		}
	}
}

// TestTheActionsAreNamedOnceAtEveryWidth proves the icon-only shape a phone gets
// cannot arrive nameless: each action states its name on the control, the glyph is
// decoration, and the words it replaces are the same name, so the two shapes
// announce one control each.
func TestTheActionsAreNamedOnceAtEveryWidth(t *testing.T) {
	body, doc := mailRowListPage(t)

	for _, action := range []struct{ selector, name, label string }{
		{".mail-compose", "Compose", "Compose"},
		{".mail-search-link", "Search", "Search"},
	} {
		control := findElement(doc, action.selector)
		if control == nil {
			t.Fatalf("the page has no %s control:\n%s", action.name, body)
		}
		if got := attr(control, "aria-label"); got != action.name {
			t.Errorf("%s's accessible name is %q, want %q — the glyph names nothing on its own", action.name, got, action.name)
		}
		for _, decorative := range []struct{ selector, why string }{
			{".mail-action-glyph", "the glyph"},
			{".mail-action-label", "the words"},
		} {
			inner := findElement(control, decorative.selector)
			if inner == nil {
				t.Errorf("%s lost %s, one of the two shapes the sheet switches between:\n%s", action.name, decorative.why, body)
			}
		}
		if got := textOf(findElement(control, ".mail-action-label")); got != action.label {
			t.Errorf("%s's words read %q, want %q", action.name, got, action.label)
		}
		if attr(findElement(control, ".mail-action-glyph"), "aria-hidden") != "true" {
			t.Errorf("%s's glyph is not hidden from assistive tech, so the control is named twice:\n%s", action.name, body)
		}
	}
}

// TestTheTogglesRideTheRowInBothShapes proves the filter's toggles are one
// disclosure inside the row's form: open in the markup, so the desktop shows them
// with no click and a phone whose script never runs keeps them, and flattened by
// the wide rules; closed by static/nav.js on a phone, where the summary is the
// touch target that opens them. The stylesheet's two halves are pinned in
// mail_layout_css_test.go.
func TestTheTogglesRideTheRowInBothShapes(t *testing.T) {
	body, doc := mailRowListPage(t)

	filter := findElement(doc, "form.quick-filter")
	if filter == nil {
		t.Fatalf("the list column has no quick filter:\n%s", body)
	}
	toggles := findElement(filter, "details.list-filters")
	if toggles == nil {
		t.Fatalf("the toggles are not in the filter's own form, so they submit nothing:\n%s", body)
	}
	rendered := renderNode(t, toggles)
	if !strings.HasPrefix(rendered, `<details class="list-filters" open`) {
		t.Errorf("the toggles render closed, so the desktop has no criteria until a click:\n%s", rendered)
	}
	summary := findElement(toggles, "summary")
	if summary == nil || textOf(summary) == "" {
		t.Errorf("the toggles have no summary, so a phone has no control to open them:\n%s", body)
	}
	if got := countElements(filter, func(n *xhtml.Node) bool { return n.Data == "input" && attr(n, "type") == "checkbox" }); got != 3 {
		t.Errorf("the filter's form holds %d chip inputs, want the three it submits", got)
	}
}

// renderNode writes one parsed node back to HTML, so a test can read one block of
// the page without the rest of it.
func renderNode(t *testing.T, n *xhtml.Node) string {
	t.Helper()
	var b strings.Builder
	if err := xhtml.Render(&b, n); err != nil {
		t.Fatalf("render node: %v", err)
	}
	return b.String()
}

// TestTheControlRowIsDrawnOnlyWithTheList is the reason no stylesheet rule has to
// hide the filter: the row lives inside #mail-pane, so a pane that is not the list
// has no row, no field and no target the field could aim at.
func TestTheControlRowIsDrawnOnlyWithTheList(t *testing.T) {
	body, doc := mailRowMessagePage(t)

	for _, gone := range []string{".list-controls", "form.quick-filter", "#message-list"} {
		if findElement(doc, gone) != nil {
			t.Errorf("a message page draws %s, so the row outlives the list it refines:\n%s", gone, body)
		}
	}
	// The sidebar's heading is not the row's: the folder on screen stays named on
	// a message page, and the message stays inside the pane.
	if findElement(doc, "#mail-title") == nil {
		t.Errorf("a message page lost the folder heading:\n%s", body)
	}
	if findElement(doc, "#mail-pane") == nil {
		t.Errorf("a message page lost the pane:\n%s", body)
	}
	if got := countElements(doc, func(n *xhtml.Node) bool { return hasClass(n, "message-view") }); got != 1 {
		t.Errorf("a message page draws %d message views, want 1:\n%s", got, body)
	}
}
