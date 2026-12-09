package server

import (
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"strings"
	"testing"

	"git.assilvestrar.club/lourenco/squaresphere"
	"git.assilvestrar.club/lourenco/squaresphere/internal/mailbox"
	"git.assilvestrar.club/lourenco/squaresphere/internal/mailparse"
	"git.assilvestrar.club/lourenco/squaresphere/internal/web"
)

// Trash semantics (ADR-0017's deferred revisit, landed in v2): delete outside
// Trash and Junk is a move to the account's \Trash special-use mailbox,
// announced by the undo toast; delete from Trash or Junk expunges, and only
// there carries the permanent-death confirmation. A folder merely named
// "Trash" without the special-use attribute is not Trash: the fallback is
// expunge, not a name guess.

// trashFolderTree is an account whose \Junk and \Trash carry their special-use
// attributes, the way the provided server advertises them.
func trashFolderTree() *fakeFolderSource {
	return &fakeFolderSource{folders: []*FolderNode{
		{Name: "INBOX"},
		{Name: "Archive"},
		{Name: "Junk", SpecialUse: mailbox.SpecialUseJunk},
		{Name: "Trash", SpecialUse: mailbox.SpecialUseTrash},
	}}
}

// unmarkedTrashFolderTree is an account whose Trash folder is only named so:
// no special-use attribute, so the delete contract cannot know it is Trash.
func unmarkedTrashFolderTree() *fakeFolderSource {
	return &fakeFolderSource{folders: []*FolderNode{
		{Name: "INBOX"},
		{Name: "Trash"},
	}}
}

// deleteForm is a bulk delete POST body for folder: the checked UIDs, the page
// and the CSRF token, as the action bar's form posts them.
func deleteForm(folder, csrf string, uids ...string) url.Values {
	form := url.Values{"folder": {folder}, "page": {"2"}, "csrf_token": {csrf}}
	for _, uid := range uids {
		form.Add("uid", uid)
	}
	return form
}

func TestBulkDeleteMovesToTrashAndOffersUndo(t *testing.T) {
	bulk := &fakeBulkActions{destUIDs: []uint32{9}}
	s := bulkMoveTestServer(t, &fakeMessageStore{}, bulk, trashFolderTree(), &fakeMoveProbe{available: true})
	WithUndoMover(&fakeUndoMover{})(s)

	rec := bulkBody(t, s, s.handleMailBulkDelete,
		actionRequest(t, "/mail/bulk/delete", deleteForm("INBOX", "csrf-1", "2", "5")))

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200\n%s", rec.Code, rec.Body.String())
	}
	if len(bulk.moveCalls) != 1 {
		t.Fatalf("the delete moved %d times, want 1:\n%s", len(bulk.moveCalls), rec.Body.String())
	}
	if dest := bulk.moveCalls[0].dest; dest != "Trash" {
		t.Errorf("delete destination = %q, want the \\Trash mailbox", dest)
	}
	if got := bulk.moveCalls[0].query.UIDs; len(got) != 2 {
		t.Errorf("moved uids = %v, want the whole checked set", got)
	}
	if len(bulk.deleteCalls) != 0 {
		t.Errorf("the move path also expunged %d times, want 0", len(bulk.deleteCalls))
	}
	body := rec.Body.String()
	if !strings.Contains(body, "/undo/") {
		t.Errorf("the move to Trash offered no undo:\n%s", body)
	}
	if strings.Contains(body, "permanently deleted") {
		t.Errorf("a move to Trash speaks the expunge confirmation:\n%s", body)
	}
}

func TestBulkDeleteFromTrashExpunges(t *testing.T) {
	bulk := &fakeBulkActions{deleted: []uint32{2}}
	s := bulkMoveTestServer(t, &fakeMessageStore{}, bulk, trashFolderTree(), &fakeMoveProbe{available: true})

	rec := bulkBody(t, s, s.handleMailBulkDelete,
		actionRequest(t, "/mail/bulk/delete", deleteForm("Trash", "csrf-1", "2")))

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", rec.Code)
	}
	if len(bulk.deleteCalls) != 1 {
		t.Fatalf("delete from Trash called the mover %d times, want 0, and expunged %d times, want 1",
			len(bulk.moveCalls), len(bulk.deleteCalls))
	}
	if len(bulk.moveCalls) != 0 {
		t.Errorf("delete from Trash moved instead of expunging")
	}
	if body := rec.Body.String(); !strings.Contains(body, "Deleted 1 message") {
		t.Errorf("delete from Trash does not report the expunge:\n%s", body)
	}
}

func TestBulkDeleteFromJunkExpunges(t *testing.T) {
	bulk := &fakeBulkActions{deleted: []uint32{2}}
	s := bulkMoveTestServer(t, &fakeMessageStore{}, bulk, trashFolderTree(), &fakeMoveProbe{available: true})

	rec := bulkBody(t, s, s.handleMailBulkDelete,
		actionRequest(t, "/mail/bulk/delete", deleteForm("Junk", "csrf-1", "2")))

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", rec.Code)
	}
	if len(bulk.deleteCalls) != 1 || len(bulk.moveCalls) != 0 {
		t.Fatalf("delete from Junk expunged %d times and moved %d times, want 1 and 0",
			len(bulk.deleteCalls), len(bulk.moveCalls))
	}
}

func TestBulkDeleteWithoutTrashSpecialUseExpunges(t *testing.T) {
	// A folder named "Trash" without the attribute is not a Trash mailbox: the
	// fallback is today's expunge, not a name heuristic.
	bulk := &fakeBulkActions{deleted: []uint32{2}}
	s := bulkMoveTestServer(t, &fakeMessageStore{}, bulk, unmarkedTrashFolderTree(), &fakeMoveProbe{available: true})

	rec := bulkBody(t, s, s.handleMailBulkDelete,
		actionRequest(t, "/mail/bulk/delete", deleteForm("INBOX", "csrf-1", "2")))

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", rec.Code)
	}
	if len(bulk.deleteCalls) != 1 || len(bulk.moveCalls) != 0 {
		t.Fatalf("delete without a \\Trash mailbox expunged %d times and moved %d times, want 1 and 0",
			len(bulk.deleteCalls), len(bulk.moveCalls))
	}
}

// trashDeleteServer is a server with the message actions, the bulk mover, the
// folder tree and the MOVE probe the delete path resolves through.
func trashDeleteServer(t *testing.T, store MessageStore, src MessageSource, acts MessageActions, bulk BulkActions, folders FolderSource) *Server {
	t.Helper()
	ren, err := web.New(squaresphere.Templates())
	if err != nil {
		t.Fatalf("web.New: %v", err)
	}
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	opts := []Option{
		WithMessages(store),
		WithMessageSource(src),
		WithMessageActions(acts),
		WithBulkActions(bulk),
		WithFolders(folders),
		WithMoveProbe(&fakeMoveProbe{available: true}),
		WithUndoMover(&fakeUndoMover{}),
	}
	return New(logger, ren, nil, opts...)
}

func TestDeleteActionMovesToTrashAndOffersUndo(t *testing.T) {
	acts := &fakeMessageActions{}
	bulk := &fakeBulkActions{destUIDs: []uint32{9}}
	s := trashDeleteServer(t, &fakeMessageStore{}, &fakeMessageSource{}, acts, bulk, trashFolderTree())

	rec := bulkBody(t, s, s.handleMailDelete,
		actionRequest(t, "/mail/message/delete?folder=INBOX&uid=2&page=2", url.Values{"csrf_token": {"csrf-1"}}))

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200\n%s", rec.Code, rec.Body.String())
	}
	if len(acts.deleted) != 0 {
		t.Errorf("the move path also expunged %d times, want 0", len(acts.deleted))
	}
	if len(bulk.moveCalls) != 1 {
		t.Fatalf("the delete moved %d times, want 1", len(bulk.moveCalls))
	}
	if dest := bulk.moveCalls[0].dest; dest != "Trash" {
		t.Errorf("delete destination = %q, want the \\Trash mailbox", dest)
	}
	if got := bulk.moveCalls[0].query.UIDs; len(got) != 1 || got[0] != 2 {
		t.Errorf("moved uids = %v, want [2]", got)
	}
	if body := rec.Body.String(); !strings.Contains(body, "/undo/") {
		t.Errorf("the move to Trash offered no undo:\n%s", body)
	}
	// The response re-renders the folder's list, a page the message URL does
	// not name, so it names the list page in history.
	if got := rec.Header().Get("HX-Push-Url"); got != "/mail?folder=INBOX&page=2" {
		t.Errorf("HX-Push-Url = %q, want the list page the response renders", got)
	}
}

func TestDeleteActionFromTrashExpunges(t *testing.T) {
	acts := &fakeMessageActions{}
	bulk := &fakeBulkActions{}
	s := trashDeleteServer(t, &fakeMessageStore{}, &fakeMessageSource{}, acts, bulk, trashFolderTree())

	rec := bulkBody(t, s, s.handleMailDelete,
		actionRequest(t, "/mail/message/delete?folder=Trash&uid=2&page=2", url.Values{"csrf_token": {"csrf-1"}}))

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", rec.Code)
	}
	if len(acts.deleted) != 1 || len(bulk.moveCalls) != 0 {
		t.Fatalf("delete from Trash expunged %d times and moved %d times, want 1 and 0",
			len(acts.deleted), len(bulk.moveCalls))
	}
}

// TestMessageViewRendersTheDirectDeleteControlWhenItMoves pins the control's
// shape per mode: a move posts the delete endpoint directly (no confirmation,
// no dead key for the `d` shortcut), and the expunge path keeps the confirm
// link it always opened.
func TestMessageViewRendersTheDirectDeleteControlWhenItMoves(t *testing.T) {
	store := &fakeMessageStore{rows: []MailMessage{{UID: 2}}}
	src := &fakeMessageSource{opened: &OpenedMessage{UID: 2, Message: &mailparse.Message{Plain: "body"}}}
	folders := trashFolderTree()

	moveServer := trashDeleteServer(t, store, src, &fakeMessageActions{}, &fakeBulkActions{}, folders)
	moveBody := renderMessageView(t, moveServer, "/mail/message?folder=INBOX&uid=2")
	if !strings.Contains(moveBody, `action="/mail/message/delete?folder=INBOX`) {
		t.Errorf("a move-to-Trash delete renders no direct form:\n%s", moveBody)
	}
	if strings.Contains(moveBody, `/mail/message/delete/confirm`) {
		t.Errorf("a move-to-Trash delete still opens the expunge confirmation:\n%s", moveBody)
	}

	expungeServer := trashDeleteServer(t, store, src, &fakeMessageActions{}, &fakeBulkActions{}, unmarkedTrashFolderTree())
	expungeBody := renderMessageView(t, expungeServer, "/mail/message?folder=INBOX&uid=2")
	if !strings.Contains(expungeBody, `/mail/message/delete/confirm`) {
		t.Errorf("an expunge delete lost its confirmation link:\n%s", expungeBody)
	}
}
