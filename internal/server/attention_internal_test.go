// This file covers the attention endpoint (POST /mail/attention, v1.5 ticket 08):
// the two folders created on first use (D13), the one-UID-MOVE batch into them
// (D10), and the states the list must render — a CREATE failure that leaves the
// messages alone, an empty set that announces rather than acting, the quick
// filter preserved across the action, and no action at all without MOVE (D11).
package server

import (
	"context"
	"errors"
	"net/http"
	"net/url"
	"strings"
	"testing"

	"git.assilvestrar.club/lourenco/squaresphere/internal/imap"
	"git.assilvestrar.club/lourenco/squaresphere/internal/mailparse"
)

// fakeAttentionFolders is the AttentionFolderCreator seam stand-in: it records
// the folders it was asked to ensure, and can either add the folder to the fake
// folder source (as a real CREATE would make it appear) or fail.
type fakeAttentionFolders struct {
	// source, when set, gains the folder on a successful ensure, so the
	// re-rendered sidebar shows what the request created.
	source *fakeFolderSource
	err    error

	calls    []string
	username string
	password string
}

func (f *fakeAttentionFolders) EnsureFolder(_ context.Context, username, password, name string) error {
	f.calls = append(f.calls, name)
	f.username, f.password = username, password
	if f.err != nil {
		return f.err
	}
	if f.source != nil {
		f.source.folders = append(f.source.folders, &FolderNode{Name: name})
	}
	return nil
}

// attentionTestServer builds the real templates over a fake message store, the
// fake bulk seam, the folder source the sidebar reads and the MOVE probe, plus
// the attention creator. Nil seams are left unwired, as production leaves them
// before the option is supplied.
func attentionTestServer(t *testing.T, store MessageStore, bulk BulkActions, folders *fakeFolderSource, probe *fakeMoveProbe, creator *fakeAttentionFolders) *Server {
	t.Helper()
	s := bulkMoveTestServer(t, store, bulk, folders, probe)
	if creator != nil {
		WithAttentionFolders(creator)(s)
	}
	return s
}

// attentionForm builds the body both entry points post: the view it came from
// (folder, page, the quick filter) and the UID set. A which here names the folder
// to move into in the body; the templates put it in the URL instead, which
// TestAttentionReadsTheFolderFromTheURL covers.
func attentionForm(which, csrf string, uids ...string) url.Values {
	form := url.Values{
		"folder":     {"INBOX"},
		"page":       {"1"},
		"csrf_token": {csrf},
	}
	if which != "" {
		form.Set("which", which)
	}
	for _, uid := range uids {
		form.Add("uid", uid)
	}
	return form
}

// attentionFolderTree is the account's tree for the attention tests.
func attentionFolderTree() *fakeFolderSource {
	return &fakeFolderSource{folders: []*FolderNode{
		{Name: "INBOX"},
		{Name: "Sent"},
		{Name: "Trash"},
	}}
}

// TestAttentionRejectsBadCSRF proves the write is refused before any IMAP work:
// no folder is created and nothing moves.
func TestAttentionRejectsBadCSRF(t *testing.T) {
	bulk := &fakeBulkActions{}
	creator := &fakeAttentionFolders{}
	s := attentionTestServer(t, &fakeMessageStore{}, bulk, attentionFolderTree(), &fakeMoveProbe{available: true}, creator)

	rec := bulkBody(t, s, s.handleMailAttention,
		actionRequest(t, attentionURL, attentionForm(attentionReplyLaterParam, "wrong", "2")))

	if rec.Code != http.StatusForbidden {
		t.Fatalf("status = %d, want 403", rec.Code)
	}
	if len(creator.calls) != 0 || len(bulk.moveCalls) != 0 {
		t.Errorf("creator/move calls = %v/%d before CSRF passed, want none", creator.calls, len(bulk.moveCalls))
	}
}

// TestAttentionCreatesTheFolderThenMovesTheSelection proves the first-use path:
// the folder is ensured once under its exact name, the whole selection moves into
// it with one call, and the re-rendered list says what happened — plus the sidebar
// carries the folder the request created, so it is visible without a reload.
func TestAttentionCreatesTheFolderThenMovesTheSelection(t *testing.T) {
	store := &fakeMessageStore{rows: []MailMessage{{UID: 5, Subject: "survivor"}}}
	bulk := &fakeBulkActions{}
	folders := attentionFolderTree()
	creator := &fakeAttentionFolders{source: folders}
	s := attentionTestServer(t, store, bulk, folders, &fakeMoveProbe{available: true}, creator)

	rec := bulkBody(t, s, s.handleMailAttention,
		actionRequest(t, attentionURL, attentionForm(attentionReplyLaterParam, "csrf-1", "2", "5")))

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200 (body: %s)", rec.Code, rec.Body.String())
	}
	if len(creator.calls) != 1 || creator.calls[0] != AttentionReplyLater {
		t.Fatalf("ensured folders = %v, want [%s]", creator.calls, AttentionReplyLater)
	}
	if creator.username != "test1@example.test" || creator.password != "s3cret" {
		t.Errorf("ensure credentials = %q/%q, want the session account", creator.username, creator.password)
	}
	if len(bulk.moveCalls) != 1 {
		t.Fatalf("move calls = %d, want one UID MOVE for the set", len(bulk.moveCalls))
	}
	call := bulk.moveCalls[0]
	if call.dest != AttentionReplyLater {
		t.Errorf("move destination = %q, want %q", call.dest, AttentionReplyLater)
	}
	if len(call.query.UIDs) != 2 {
		t.Errorf("moved uids = %v, want both selected", call.query.UIDs)
	}
	body := rec.Body.String()
	if !strings.Contains(body, `class="message-list"`) {
		t.Errorf("the response is not the list fragment:\n%s", body)
	}
	if !strings.Contains(body, "Moved 2 messages to Reply Later.") {
		t.Errorf("the list does not report the move:\n%s", body)
	}
	if !strings.Contains(body, `id="folder-list"`) || !strings.Contains(body, `>Reply Later<`) {
		t.Errorf("the sidebar does not carry the folder the request created:\n%s", body)
	}
}

// TestAttentionReusesAnExistingFolder proves the second use is not a CREATE
// error: the folder the account already has is ensured again (the creator's LIST
// finds it), and the move happens exactly as on the first use.
func TestAttentionReusesAnExistingFolder(t *testing.T) {
	bulk := &fakeBulkActions{}
	folders := attentionFolderTree()
	folders.folders = append(folders.folders, &FolderNode{Name: AttentionSetAside})
	creator := &fakeAttentionFolders{source: folders}
	s := attentionTestServer(t, &fakeMessageStore{}, bulk, folders, &fakeMoveProbe{available: true}, creator)

	rec := bulkBody(t, s, s.handleMailAttention,
		actionRequest(t, attentionURL, attentionForm(attentionSetAsideParam, "csrf-1", "3")))

	if strings.Contains(rec.Body.String(), "could not be created") {
		t.Errorf("reusing a folder reported a creation failure:\n%s", rec.Body.String())
	}
	if len(creator.calls) != 1 || creator.calls[0] != AttentionSetAside {
		t.Fatalf("ensured folders = %v, want [%s]", creator.calls, AttentionSetAside)
	}
	if len(bulk.moveCalls) != 1 || bulk.moveCalls[0].dest != AttentionSetAside {
		t.Errorf("move calls = %+v, want one into %s", bulk.moveCalls, AttentionSetAside)
	}
	if !strings.Contains(rec.Body.String(), "Moved 1 message to Set Aside.") {
		t.Errorf("the list does not report the move:\n%s", rec.Body.String())
	}
}

// TestAttentionReportsACreateFailureAndLeavesTheMessage proves D13's failure path:
// the folder could not be created, nothing moves, and the notice says so — the
// message stays in its source folder.
func TestAttentionReportsACreateFailureAndLeavesTheMessage(t *testing.T) {
	store := &fakeMessageStore{rows: []MailMessage{{UID: 2, Subject: "untouched"}}}
	bulk := &fakeBulkActions{}
	creator := &fakeAttentionFolders{err: errors.New("CREATE refused")}
	s := attentionTestServer(t, store, bulk, attentionFolderTree(), &fakeMoveProbe{available: true}, creator)

	rec := bulkBody(t, s, s.handleMailAttention,
		actionRequest(t, attentionURL, attentionForm(attentionReplyLaterParam, "csrf-1", "2")))

	if len(bulk.moveCalls) != 0 {
		t.Errorf("move calls = %d, want none after a failed CREATE", len(bulk.moveCalls))
	}
	if !strings.Contains(rec.Body.String(), "Reply Later could not be created, so the messages were not moved.") {
		t.Errorf("the list does not explain the failed CREATE:\n%s", rec.Body.String())
	}
	// The source list is re-read, so the rows the user was looking at come back;
	// the notice replaces them, as it does for every failed batch action.
	if store.listCount() != 1 {
		t.Errorf("list reads = %d, want the source list re-rendered once", store.listCount())
	}
}

// TestAttentionWithoutMoveHidesTheActions proves D11: a server that does not
// advertise MOVE is refused, nothing is created, and the re-rendered list carries
// the explanation with the move control gone.
func TestAttentionWithoutMoveHidesTheActions(t *testing.T) {
	bulk := &fakeBulkActions{}
	creator := &fakeAttentionFolders{}
	s := attentionTestServer(t, &fakeMessageStore{}, bulk, attentionFolderTree(), &fakeMoveProbe{available: false}, creator)

	rec := bulkBody(t, s, s.handleMailAttention,
		actionRequest(t, attentionURL, attentionForm(attentionReplyLaterParam, "csrf-1", "2")))

	if len(creator.calls) != 0 || len(bulk.moveCalls) != 0 {
		t.Errorf("creator/move calls = %v/%d, want none without MOVE", creator.calls, len(bulk.moveCalls))
	}
	body := rec.Body.String()
	if !strings.Contains(body, moveUnsupportedError) {
		t.Errorf("the list does not say why nothing moved:\n%s", body)
	}
	for _, unwanted := range []string{`class="bulk-move"`, `data-attention-submit=`} {
		if strings.Contains(body, unwanted) {
			t.Errorf("the list still offers %q without MOVE:\n%s", unwanted, body)
		}
	}
}

// TestAttentionRefusesAnEmptySet proves an empty set is a no-op with an
// announcement rather than a folder-wide operation: nothing is created and
// nothing moves.
func TestAttentionRefusesAnEmptySet(t *testing.T) {
	bulk := &fakeBulkActions{}
	creator := &fakeAttentionFolders{}
	s := attentionTestServer(t, &fakeMessageStore{}, bulk, attentionFolderTree(), &fakeMoveProbe{available: true}, creator)

	rec := bulkBody(t, s, s.handleMailAttention,
		actionRequest(t, attentionURL, attentionForm(attentionReplyLaterParam, "csrf-1")))

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200 with the announcement", rec.Code)
	}
	if len(creator.calls) != 0 || len(bulk.moveCalls) != 0 {
		t.Errorf("creator/move calls = %v/%d, want none for an empty set", creator.calls, len(bulk.moveCalls))
	}
	if !strings.Contains(rec.Body.String(), "No messages were selected.") {
		t.Errorf("the list does not announce the empty selection:\n%s", rec.Body.String())
	}
}

// TestAttentionRejectsAnUnknownFolderName proves the endpoint cannot be pointed
// at a folder of the request's choosing: only the two attention names are
// accepted.
func TestAttentionRejectsAnUnknownFolderName(t *testing.T) {
	bulk := &fakeBulkActions{}
	creator := &fakeAttentionFolders{}
	s := attentionTestServer(t, &fakeMessageStore{}, bulk, attentionFolderTree(), &fakeMoveProbe{available: true}, creator)

	rec := bulkBody(t, s, s.handleMailAttention,
		actionRequest(t, attentionURL, attentionForm("archive", "csrf-1", "2")))

	if len(creator.calls) != 0 || len(bulk.moveCalls) != 0 {
		t.Errorf("creator/move calls = %v/%d, want none for an unknown action", creator.calls, len(bulk.moveCalls))
	}
	if !strings.Contains(rec.Body.String(), "That action is not available.") {
		t.Errorf("the list does not explain the refusal:\n%s", rec.Body.String())
	}
}

// TestAttentionKeepsTheQuickFilter proves the re-rendered list is the one the user
// acted from: the quick filter travels with the action, comes back on the rows,
// and the list's own convention still holds — a filtered list starts at page 1.
func TestAttentionKeepsTheQuickFilter(t *testing.T) {
	store := &fakeMessageStore{rows: []MailMessage{{UID: 4, Subject: "filtered row"}}}
	bulk := &fakeBulkActions{}
	s := attentionTestServer(t, store, bulk, attentionFolderTree(), &fakeMoveProbe{available: true}, &fakeAttentionFolders{})

	form := attentionForm(attentionReplyLaterParam, "csrf-1", "4")
	form.Set("page", "2")
	form.Set("q", "quarterly")
	form.Set("unread", "1")

	rec := bulkBody(t, s, s.handleMailAttention, actionRequest(t, attentionURL, form))

	if len(bulk.moveCalls) != 1 {
		t.Fatalf("move calls = %d, want 1", len(bulk.moveCalls))
	}
	if q := bulk.moveCalls[0].query; q.Page != 2 || q.Filter.Text != "quarterly" || !q.Filter.Unread {
		t.Errorf("move query = page %d filter %+v, want page 2 with the quarterly unread filter", q.Page, q.Filter)
	}
	if got := store.lastQuery().Filter; got.Text != "quarterly" || got.NotFlags&imap.FlagSeen == 0 {
		t.Errorf("list re-rendered filter = %+v, want the posted quick filter", got)
	}
	if store.lastQuery().Page != 1 {
		t.Errorf("filtered list re-rendered page = %d, want 1: a filtered list always starts at page 1", store.lastQuery().Page)
	}
	body := rec.Body.String()
	if !strings.Contains(body, `name="q" value="quarterly"`) || !strings.Contains(body, `name="unread" value="1"`) {
		t.Errorf("the re-rendered list lost the quick filter fields:\n%s", body)
	}
}

// TestAttentionKeepsThePage proves an unfiltered action comes back to the page it
// was posted from, so triaging page 3 does not bounce the user to page 1.
func TestAttentionKeepsThePage(t *testing.T) {
	store := &fakeMessageStore{rows: []MailMessage{{UID: 9, Subject: "third page"}}}
	s := attentionTestServer(t, store, &fakeBulkActions{}, attentionFolderTree(), &fakeMoveProbe{available: true}, &fakeAttentionFolders{})

	form := attentionForm(attentionSetAsideParam, "csrf-1", "9")
	form.Set("page", "3")

	bulkBody(t, s, s.handleMailAttention, actionRequest(t, attentionURL, form))

	if store.lastQuery().Page != 3 {
		t.Errorf("list re-rendered page = %d, want 3", store.lastQuery().Page)
	}
}

// TestMessageViewOffersAttentionOnlyWithMove pins the message view's side of D11:
// both actions render as secondary controls when the server can move, each posting
// one UID to its own attention URL, and neither renders when it cannot.
func TestMessageViewOffersAttentionOnlyWithMove(t *testing.T) {
	for _, available := range []bool{true, false} {
		src := &fakeMessageSource{opened: &OpenedMessage{UID: 5, Message: &mailparse.Message{
			Header: mailparse.Header{Subject: "Attention"},
		}}}
		s := bulkMoveTestServer(t, &fakeMessageStore{rows: []MailMessage{{UID: 5}}}, &fakeBulkActions{},
			attentionFolderTree(), &fakeMoveProbe{available: available})
		WithMessageSource(src)(s)

		body := renderMessageView(t, s, "/mail/message?folder=INBOX&page=1&uid=5")

		for _, want := range []string{
			`hx-post="/mail/attention?which=reply-later"`,
			`hx-post="/mail/attention?which=set-aside"`,
			`data-shortcut-action="reply-later"`,
			`data-shortcut-action="set-aside"`,
		} {
			if got := strings.Contains(body, want); got != available {
				t.Errorf("MoveAvailable = %v: action marker %q present = %v", available, want, got)
			}
		}
		if !available {
			continue
		}
		if !strings.Contains(body, `name="uid" value="5"`) {
			t.Errorf("the attention form does not carry the open message's uid:\n%s", body)
		}
		if !strings.Contains(body, ">Reply Later</button>") || !strings.Contains(body, ">Set Aside</button>") {
			t.Errorf("the two actions are not labelled:\n%s", body)
		}
	}
}

// TestListOffersTheAttentionShortcutTargets pins the list's half of D28: the
// action bar's form carries one hidden submit per folder, each naming its own
// endpoint so the clicked key posts the whole selection there, and carries neither
// when the server cannot move (D11).
func TestListOffersTheAttentionShortcutTargets(t *testing.T) {
	for _, available := range []bool{true, false} {
		store := &fakeMessageStore{rows: []MailMessage{{UID: 2, Subject: "a row"}}}
		s := bulkMoveTestServer(t, store, &fakeBulkActions{}, attentionFolderTree(), &fakeMoveProbe{available: available})

		body := renderMessages(t, s, "/mail/messages?folder=INBOX")

		for _, want := range []string{
			`data-attention-submit="reply-later"`,
			`data-attention-submit="set-aside"`,
			`formaction="/mail/attention?which=reply-later"`,
			`formaction="/mail/attention?which=set-aside"`,
		} {
			if got := strings.Contains(body, want); got != available {
				t.Errorf("MoveAvailable = %v: %q present = %v", available, want, got)
			}
		}
		if !available {
			continue
		}
		// The submits live inside the bulk form, so the checked uid boxes travel
		// with them; hidden, because `l`/`a` are the list's way in.
		bar := strings.Index(body, `class="bulk-actions"`)
		submit := strings.Index(body, `data-attention-submit="reply-later"`)
		end := strings.Index(body, "</form>")
		if bar < 0 || submit < 0 || end < 0 || !(bar < submit && submit < end) {
			t.Errorf("the attention submits are not inside the bulk form (bar=%d submit=%d form end=%d):\n%s", bar, submit, end, body)
		}
		if !strings.Contains(body, `hx-target="#message-list"`) {
			t.Errorf("the attention submits do not swap the list they came from:\n%s", body)
		}
	}
}

// TestAttentionReadsTheFolderFromTheURL proves the folder travels in the URL, the
// way both templates spell it: one endpoint per action, so a request made by a
// submit button that carries its own hx-post still names where it goes.
func TestAttentionReadsTheFolderFromTheURL(t *testing.T) {
	bulk := &fakeBulkActions{}
	creator := &fakeAttentionFolders{}
	s := attentionTestServer(t, &fakeMessageStore{}, bulk, attentionFolderTree(), &fakeMoveProbe{available: true}, creator)

	form := url.Values{"csrf_token": {"csrf-1"}, "folder": {"INBOX"}, "page": {"1"}, "uid": {"2"}}
	bulkBody(t, s, s.handleMailAttention,
		actionRequest(t, attentionURL+"?which="+attentionSetAsideParam, form))

	if len(creator.calls) != 1 || creator.calls[0] != AttentionSetAside {
		t.Fatalf("ensured folders = %v, want [%s] from the URL", creator.calls, AttentionSetAside)
	}
	if len(bulk.moveCalls) != 1 || bulk.moveCalls[0].dest != AttentionSetAside {
		t.Errorf("move calls = %+v, want one into %s", bulk.moveCalls, AttentionSetAside)
	}
}
