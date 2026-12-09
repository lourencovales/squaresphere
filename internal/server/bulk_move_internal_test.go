package server

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"testing"

	"git.assilvestrar.club/lourenco/squaresphere"
	"git.assilvestrar.club/lourenco/squaresphere/internal/mailbox"
	"git.assilvestrar.club/lourenco/squaresphere/internal/web"
)

// bulkMoveTestServer builds the real templates over a fake message store, the
// fake bulk seam, and the folder source and MOVE probe the destination select
// and its validation read. A nil bulk seam leaves the action bar unrendered.
func bulkMoveTestServer(t *testing.T, store MessageStore, bulk BulkActions, folders FolderSource, probe MoveProbe) *Server {
	t.Helper()
	ren, err := web.New(squaresphere.Templates())
	if err != nil {
		t.Fatalf("web.New: %v", err)
	}
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	opts := []Option{WithMessages(store), WithMessageSource(&fakeMessageSource{})}
	if bulk != nil {
		opts = append(opts, WithBulkActions(bulk))
	}
	if folders != nil {
		opts = append(opts, WithFolders(folders))
	}
	if probe != nil {
		opts = append(opts, WithMoveProbe(probe))
	}
	return New(logger, ren, nil, opts...)
}

// moveFolders is the account's tree for the move tests: INBOX with two nested
// folders, so the select's indentation has something to show, and two peers.
func moveFolders() *fakeFolderSource {
	return &fakeFolderSource{folders: []*FolderNode{
		{Name: "INBOX", Children: []*FolderNode{
			{Name: "INBOX.Archive", Children: []*FolderNode{{Name: "INBOX.Archive.2026"}}},
		}},
		{Name: "Sent"},
		{Name: "Trash"},
	}}
}

// moveServer is the common arrangement: a MOVE-capable server over the standard
// folder tree, with a fake store holding the given rows.
func moveServer(t *testing.T, rows []MailMessage, bulk BulkActions) *Server {
	t.Helper()
	return bulkMoveTestServer(t,
		&fakeMessageStore{rows: rows}, bulk, moveFolders(), &fakeMoveProbe{available: true})
}

// bulkMoveForm builds the request the action bar's Move control posts: the
// folder, page, CSRF token, the repeated uid fields and the destination.
func bulkMoveForm(csrf, dest string, uids ...string) url.Values {
	form := url.Values{"folder": {"INBOX"}, "page": {"2"}, "csrf_token": {csrf}}
	form.Set("dest", dest)
	for _, uid := range uids {
		form.Add("uid", uid)
	}
	return form
}

func TestBulkMoveRejectsBadCSRF(t *testing.T) {
	bulk := &fakeBulkActions{}
	s := moveServer(t, nil, bulk)

	rec := bulkBody(t, s, s.handleMailBulkMove,
		actionRequest(t, "/mail/bulk/move", bulkMoveForm("wrong", "Sent", "2", "5")))

	if rec.Code != http.StatusForbidden {
		t.Fatalf("status = %d, want 403", rec.Code)
	}
	if len(bulk.moveCalls) != 0 {
		t.Errorf("bulk move called %d times before CSRF passed, want 0", len(bulk.moveCalls))
	}
}

// TestBulkMoveMovesTheSetToTheDestination proves one request reaches the seam
// once with the whole selection and re-renders the list naming the count and the
// destination.
func TestBulkMoveMovesTheSetToTheDestination(t *testing.T) {
	store := &fakeMessageStore{rows: []MailMessage{{UID: 5, Subject: "survivor"}}}
	bulk := &fakeBulkActions{}
	s := bulkMoveTestServer(t, store, bulk, moveFolders(), &fakeMoveProbe{available: true})

	rec := bulkBody(t, s, s.handleMailBulkMove,
		actionRequest(t, "/mail/bulk/move", bulkMoveForm("csrf-1", "Sent", "2", "5")))

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", rec.Code)
	}
	if len(bulk.moveCalls) != 1 {
		t.Fatalf("bulk move called %d times, want 1", len(bulk.moveCalls))
	}
	call := bulk.moveCalls[0]
	if !slices.Equal(call.query.UIDs, []uint32{2, 5}) {
		t.Errorf("move uids = %v, want [2 5]", call.query.UIDs)
	}
	if call.dest != "Sent" {
		t.Errorf("move destination = %q, want Sent", call.dest)
	}
	if call.query.UserID != 7 || call.query.Username != "test1@example.test" || call.query.Password != "s3cret" {
		t.Errorf("move query identity = %+v, want the authenticated user", call.query)
	}
	if call.query.Mailbox != "INBOX" || call.query.Page != 2 {
		t.Errorf("move query mailbox/page = %q/%d, want INBOX/2", call.query.Mailbox, call.query.Page)
	}
	body := rec.Body.String()
	if !strings.Contains(body, `class="message-list"`) {
		t.Errorf("move response is not the list fragment:\n%s", body)
	}
	if !strings.Contains(body, "Moved 2 messages to Sent.") {
		t.Errorf("the list does not name the count and destination:\n%s", body)
	}
	if store.lastQuery().Page != 2 {
		t.Errorf("list re-rendered page = %d, want 2", store.lastQuery().Page)
	}
}

// TestBulkMoveRejectsTheSourceFolder proves a destination naming the folder the
// selection came from is refused before IMAP.
func TestBulkMoveRejectsTheSourceFolder(t *testing.T) {
	bulk := &fakeBulkActions{}
	s := moveServer(t, nil, bulk)

	rec := bulkBody(t, s, s.handleMailBulkMove,
		actionRequest(t, "/mail/bulk/move", bulkMoveForm("csrf-1", "INBOX", "2")))

	if len(bulk.moveCalls) != 0 {
		t.Errorf("bulk move called %d times for the source folder, want 0", len(bulk.moveCalls))
	}
	if body := rec.Body.String(); !strings.Contains(body, "already in that folder") {
		t.Errorf("the list does not explain the refusal:\n%s", body)
	}
}

// TestBulkMoveRejectsAnUnknownDestination proves a destination outside the
// account's current tree is refused, so a hand-made form cannot move messages
// into a folder that does not exist.
func TestBulkMoveRejectsAnUnknownDestination(t *testing.T) {
	bulk := &fakeBulkActions{}
	s := moveServer(t, nil, bulk)

	rec := bulkBody(t, s, s.handleMailBulkMove,
		actionRequest(t, "/mail/bulk/move", bulkMoveForm("csrf-1", "INBOX.Nowhere", "2")))

	if len(bulk.moveCalls) != 0 {
		t.Errorf("bulk move called %d times for an unknown destination, want 0", len(bulk.moveCalls))
	}
	if body := rec.Body.String(); !strings.Contains(body, "not in the folder list") {
		t.Errorf("the list does not explain the refusal:\n%s", body)
	}
}

// TestBulkMoveRejectsAnEmptyDestination proves the select's placeholder is
// refused with a message instead of a command.
func TestBulkMoveRejectsAnEmptyDestination(t *testing.T) {
	bulk := &fakeBulkActions{}
	s := moveServer(t, nil, bulk)

	rec := bulkBody(t, s, s.handleMailBulkMove,
		actionRequest(t, "/mail/bulk/move", bulkMoveForm("csrf-1", "", "2")))

	if len(bulk.moveCalls) != 0 {
		t.Errorf("bulk move called %d times with no destination, want 0", len(bulk.moveCalls))
	}
	if body := rec.Body.String(); !strings.Contains(body, "Choose a folder to move the messages to.") {
		t.Errorf("the list does not explain the refusal:\n%s", body)
	}
}

// TestBulkMoveRejectsAnEmptySet proves a request with no usable uid is refused
// before any IMAP command.
func TestBulkMoveRejectsAnEmptySet(t *testing.T) {
	bulk := &fakeBulkActions{}
	s := moveServer(t, nil, bulk)

	rec := bulkBody(t, s, s.handleMailBulkMove,
		actionRequest(t, "/mail/bulk/move", bulkMoveForm("csrf-1", "Sent")))

	if len(bulk.moveCalls) != 0 {
		t.Errorf("bulk move called %d times for an empty set, want 0", len(bulk.moveCalls))
	}
	if body := rec.Body.String(); !strings.Contains(body, "No messages were selected.") {
		t.Errorf("the list does not explain the refusal:\n%s", body)
	}
}

// TestBulkMoveRejectsAnOversizedSet proves a selection larger than one page is
// refused rather than sent to IMAP.
func TestBulkMoveRejectsAnOversizedSet(t *testing.T) {
	bulk := &fakeBulkActions{}
	s := moveServer(t, nil, bulk)

	form := url.Values{"folder": {"INBOX"}, "page": {"1"}, "csrf_token": {"csrf-1"}, "dest": {"Sent"}}
	for uid := range maxBulkUIDs + 1 {
		form.Add("uid", strconv.Itoa(uid+1))
	}
	rec := bulkBody(t, s, s.handleMailBulkMove, actionRequest(t, "/mail/bulk/move", form))

	if len(bulk.moveCalls) != 0 {
		t.Errorf("bulk move called %d times for an oversized set, want 0", len(bulk.moveCalls))
	}
	if body := rec.Body.String(); !strings.Contains(body, "at most") {
		t.Errorf("the list does not explain the cap:\n%s", body)
	}
}

// TestBulkMoveDeduplicatesUIDs proves a repeated uid moves once: the set the
// UID MOVE carries is a set, not a multiset.
func TestBulkMoveDeduplicatesUIDs(t *testing.T) {
	bulk := &fakeBulkActions{}
	s := moveServer(t, nil, bulk)

	bulkBody(t, s, s.handleMailBulkMove,
		actionRequest(t, "/mail/bulk/move", bulkMoveForm("csrf-1", "Sent", "4", "4", "7", "4")))

	if len(bulk.moveCalls) != 1 {
		t.Fatalf("bulk move called %d times, want 1", len(bulk.moveCalls))
	}
	if got := bulk.moveCalls[0].query.UIDs; !slices.Equal(got, []uint32{4, 7}) {
		t.Errorf("move uids = %v, want [4 7]", got)
	}
}

// TestBulkMoveRendersTheFilteredList proves a move re-renders the list under the
// quick filter and page it was made from, rather than widening it to the folder.
func TestBulkMoveRendersTheFilteredList(t *testing.T) {
	store := &fakeMessageStore{rows: []MailMessage{{UID: 2, Subject: "invoice"}}}
	bulk := &fakeBulkActions{}
	s := bulkMoveTestServer(t, store, bulk, moveFolders(), &fakeMoveProbe{available: true})

	form := bulkMoveForm("csrf-1", "Sent", "2")
	form.Set("q", "invoice")
	form.Set("unread", "1")
	rec := bulkBody(t, s, s.handleMailBulkMove, actionRequest(t, "/mail/bulk/move", form))

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", rec.Code)
	}
	want := listFilter{Text: "invoice", Unread: true}
	if store.lastQuery().Filter != want.storeFilter() {
		t.Errorf("re-rendered list filter = %+v, want %+v", store.lastQuery().Filter, want.storeFilter())
	}
	if !store.lastQuery().Filtering {
		t.Error("re-rendered list is not marked as filtered")
	}
	body := rec.Body.String()
	for _, want := range []string{
		`<input type="hidden" name="q" value="invoice">`,
		`<input type="hidden" name="unread" value="1">`,
	} {
		if !strings.Contains(body, want) {
			t.Errorf("the re-rendered list lost the filter (%q missing):\n%s", want, body)
		}
	}
}

// TestBulkMoveReportsTheDestinationRefreshFailure proves a move that succeeded
// while the destination's cache index could not be invalidated reports both: the
// count that moved and the refresh the destination still needs, with the list
// and its rows still on screen.
func TestBulkMoveReportsTheDestinationRefreshFailure(t *testing.T) {
	store := &fakeMessageStore{rows: []MailMessage{{UID: 9, Subject: "survivor"}}}
	bulk := &fakeBulkActions{moveErr: errors.New("invalidate: connection reset"), moved: []uint32{2, 5}}
	s := bulkMoveTestServer(t, store, bulk, moveFolders(), &fakeMoveProbe{available: true})

	rec := bulkBody(t, s, s.handleMailBulkMove,
		actionRequest(t, "/mail/bulk/move", bulkMoveForm("csrf-1", "Sent", "2", "5")))

	body := rec.Body.String()
	for _, want := range []string{
		"Moved 2 messages to Sent.",
		"Sent could not be refreshed",
		`class="message-warning" role="status"`,
		"survivor",
	} {
		if !strings.Contains(body, want) {
			t.Errorf("partial move render missing %q:\n%s", want, body)
		}
	}
	if strings.Contains(body, `class="message-error status status-error"`) {
		t.Errorf("a move that happened rendered the list as an error:\n%s", body)
	}
}

// TestBulkMoveReportsFailure proves a refused move renders the list with an
// error rather than a misleading success.
func TestBulkMoveReportsFailure(t *testing.T) {
	bulk := &fakeBulkActions{moveErr: context.DeadlineExceeded}
	s := moveServer(t, nil, bulk)

	rec := bulkBody(t, s, s.handleMailBulkMove,
		actionRequest(t, "/mail/bulk/move", bulkMoveForm("csrf-1", "Sent", "2")))

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", rec.Code)
	}
	body := rec.Body.String()
	if !strings.Contains(body, "could not be moved") {
		t.Errorf("failed batch move did not surface an error:\n%s", body)
	}
	if strings.Contains(body, "Moved") {
		t.Errorf("failed batch move still reported success:\n%s", body)
	}
}

// TestBulkMoveUnsupportedHidesTheControl proves D11: a server without MOVE
// reports the refusal and comes back without a destination control, because no
// retry could work.
func TestBulkMoveUnsupportedHidesTheControl(t *testing.T) {
	bulk := &fakeBulkActions{moveErr: mailbox.ErrMoveUnsupported}
	s := moveServer(t, nil, bulk)

	rec := bulkBody(t, s, s.handleMailBulkMove,
		actionRequest(t, "/mail/bulk/move", bulkMoveForm("csrf-1", "Sent", "2")))

	body := rec.Body.String()
	if !strings.Contains(body, "This server cannot move messages.") {
		t.Errorf("the list does not report the missing capability:\n%s", body)
	}
	if strings.Contains(body, `id="bulk-move-dest"`) {
		t.Errorf("the destination control survived a server without MOVE:\n%s", body)
	}
}

// TestBulkMoveWithoutTheSeamReportsIt proves a server with no bulk seam refuses
// a hand-made move request instead of panicking, so a route added before its
// dependency is still safe.
func TestBulkMoveWithoutTheSeamReportsIt(t *testing.T) {
	s := bulkMoveTestServer(t, &fakeMessageStore{}, nil, moveFolders(), &fakeMoveProbe{available: true})

	rec := bulkBody(t, s, s.handleMailBulkMove,
		actionRequest(t, "/mail/bulk/move", bulkMoveForm("csrf-1", "Sent", "2")))

	if body := rec.Body.String(); !strings.Contains(body, "could not be moved") {
		t.Errorf("a server without the bulk seam did not report the move:\n%s", body)
	}
}

// TestMessageListRendersTheMoveControl proves the action bar's destination
// select lists the account's folder tree indented by nesting, omits the folder
// the list is showing, and names its own endpoint, so the move posts with the
// selection instead of the flag change.
func TestMessageListRendersTheMoveControl(t *testing.T) {
	store := &fakeMessageStore{rows: []MailMessage{{UID: 42, Subject: "Hello"}}}
	s := bulkMoveTestServer(t, store, &fakeBulkActions{}, moveFolders(), &fakeMoveProbe{available: true})

	body := renderBulkList(t, s, "/mail/messages?folder=INBOX")

	for _, want := range []string{
		`<label class="bulk-move-label" for="bulk-move-dest">Move to</label>`,
		`<select class="bulk-move-dest" id="bulk-move-dest" name="dest">`,
		`<option value="">Choose a folder…</option>`,
		"<option value=\"INBOX.Archive\">\u00a0\u00a0INBOX.Archive</option>",
		"<option value=\"INBOX.Archive.2026\">\u00a0\u00a0\u00a0\u00a0INBOX.Archive.2026</option>",
		"<option value=\"Sent\">Sent</option>",
		`formaction="/mail/bulk/move"`,
		`formmethod="post"`,
		`hx-post="/mail/bulk/move"`,
		`hx-target="#message-list"`,
		`>Move</button>`,
	} {
		if !strings.Contains(body, want) {
			t.Errorf("message list missing %q:\n%s", want, body)
		}
	}
	// The folder the list is showing is not a destination: moving a message into
	// its own folder is a no-op the server refuses anyway.
	if strings.Contains(body, `<option value="INBOX">`) {
		t.Errorf("the destination select offers the current folder:\n%s", body)
	}
}

// TestMessageListOmitsTheCurrentNestedFolder proves the exclusion follows the
// list's folder wherever it sits in the tree, not only at the top level.
func TestMessageListOmitsTheCurrentNestedFolder(t *testing.T) {
	store := &fakeMessageStore{rows: []MailMessage{{UID: 42, Subject: "Hello"}}}
	s := bulkMoveTestServer(t, store, &fakeBulkActions{}, moveFolders(), &fakeMoveProbe{available: true})

	body := renderBulkList(t, s, "/mail/messages?folder=INBOX.Archive")

	if strings.Contains(body, `<option value="INBOX.Archive">`) {
		t.Errorf("the destination select offers the current nested folder:\n%s", body)
	}
	if !strings.Contains(body, `<option value="INBOX">`) {
		t.Errorf("the destination select dropped the current folder's parent:\n%s", body)
	}
}

// TestMessageListOmitsTheMoveControlWithoutMOVE proves D11's hidden state: a
// server without the MOVE extension renders no destination control, and the rest
// of the action bar is unchanged.
func TestMessageListOmitsTheMoveControlWithoutMOVE(t *testing.T) {
	store := &fakeMessageStore{rows: []MailMessage{{UID: 42, Subject: "Hello"}}}
	folders := moveFolders()
	s := bulkMoveTestServer(t, store, &fakeBulkActions{}, folders, &fakeMoveProbe{available: false})

	body := renderBulkList(t, s, "/mail/messages?folder=INBOX")
	// The shell lists the folder tree once for every mailbox page; without MOVE
	// there is no second listing to build a destination tree from.
	if folders.calls != 1 {
		t.Errorf("folder LIST calls = %d without MOVE, want 1 (the shell's own tree, and no destination tree)", folders.calls)
	}

	for _, unwanted := range []string{`id="bulk-move-dest"`, "bulk-move", `class="bulk-move-label"`} {
		if strings.Contains(body, unwanted) {
			t.Errorf("the action bar rendered %q without MOVE:\n%s", unwanted, body)
		}
	}
	for _, want := range []string{
		`<button type="submit" class="bulk-flag" name="action" value="flag">Flag</button>`,
		`<button type="button" class="bulk-clear" data-bulk-clear>Clear</button>`,
	} {
		if !strings.Contains(body, want) {
			t.Errorf("the rest of the action bar lost %q:\n%s", want, body)
		}
	}
}

// TestMoveDestinationLabelIndentsByDepth pins the label's indentation, which is
// what makes a flat select read as the tree the sidebar shows.
func TestMoveDestinationLabelIndentsByDepth(t *testing.T) {
	for _, tt := range []struct {
		dest MoveDestination
		want string
	}{
		{MoveDestination{Name: "Sent"}, "Sent"},
		{MoveDestination{Name: "INBOX.Archive", Depth: 1}, "\u00a0\u00a0INBOX.Archive"},
		{MoveDestination{Name: "INBOX.Archive.2026", Depth: 2}, "\u00a0\u00a0\u00a0\u00a0INBOX.Archive.2026"},
	} {
		if got := tt.dest.Label(); got != tt.want {
			t.Errorf("Label(%q at depth %d) = %q, want %q", tt.dest.Name, tt.dest.Depth, got, tt.want)
		}
	}
}

// TestMoveDestinationsFlattensInTreeOrder proves the flattening keeps the tree's
// order and its depth, and drops only the excluded folder.
func TestMoveDestinationsFlattensInTreeOrder(t *testing.T) {
	tree := []*FolderNode{
		{Name: "INBOX", Children: []*FolderNode{
			{Name: "INBOX.Archive", Children: []*FolderNode{{Name: "INBOX.Archive.2026"}}},
		}},
		{Name: "Sent"},
	}

	got := moveDestinations(tree, "INBOX.Archive")

	want := []MoveDestination{
		{Name: "INBOX", Depth: 0},
		{Name: "INBOX.Archive.2026", Depth: 2},
		{Name: "Sent", Depth: 0},
	}
	if !slices.Equal(got, want) {
		t.Errorf("moveDestinations = %+v, want %+v", got, want)
	}
}
