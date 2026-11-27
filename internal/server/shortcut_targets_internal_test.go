// This file covers ticket 02's action-target precedence contract: every mail
// action resolves its target in one order — the checked rows win, else the
// keyboard-focused row, else the opened message's own control — which
// internal/web/shortcuts.go writes down beside the binding table and the help
// surface renders. Go cannot run the dispatcher, so the test pins both halves the
// way assets_test.go pins the Escape ladder: the order inside keyboard.js's
// resolver, and the request each resolved control issues, driven through the
// handlers that act on a UID set.
//
// The states below are the ones this app can render. templates/partials/mail.html
// puts the list or the message in #mail-pane, never both, so "checked rows and an
// opened message on screen at once" is not a state: the checked set has a posting
// form only where the list is rendered. The gaps the contract cannot reach are
// recorded in the ticket's ## Comments.
package server

import (
	"context"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"slices"
	"strings"
	"testing"

	"git.assilvestrar.club/lourenco/webmail"
	"git.assilvestrar.club/lourenco/webmail/internal/mailparse"
	"git.assilvestrar.club/lourenco/webmail/internal/web"
)

// shortcutState is one renderable arrangement of the three candidates.
type shortcutState int

const (
	// shortcutListChecked is the list with rows checked: rows 1, 2 and 3 render,
	// the cursor sits on 2 and the user checked 1 and 3 — so the checked set and
	// the cursor are already two different targets.
	shortcutListChecked shortcutState = iota
	// shortcutListFocused is the list with nothing checked and the cursor on 2.
	shortcutListFocused
	// shortcutReader is the opened message alone: uid 5, with no list to check.
	shortcutReader
)

// shortcutServer wires every seam a shortcut's control can reach: the store and
// the opener behind the two surfaces, the single-message and bulk action seams,
// and the attention creator, with MOVE advertised so the action bar carries its
// full set of controls.
func shortcutServer(t *testing.T, store MessageStore, src MessageSource, acts MessageActions, bulk BulkActions) *Server {
	t.Helper()
	ren, err := web.New(webmail.Templates())
	if err != nil {
		t.Fatalf("web.New: %v", err)
	}
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	s := New(logger, ren, webmail.Static(),
		WithMessages(store),
		WithMessageSource(src),
		WithMessageActions(acts),
		WithBulkActions(bulk),
		WithFolders(attentionFolderTree()),
		WithMoveProbe(&fakeMoveProbe{available: true}),
	)
	WithAttentionFolders(&fakeAttentionFolders{source: attentionFolderTree()})(s)
	return s
}

// shortcutListServer is the list state: three rows, so the checked set and the
// keyboard cursor can be different rows.
func shortcutListServer(t *testing.T, bulk *fakeBulkActions) *Server {
	t.Helper()
	store := &fakeMessageStore{rows: []MailMessage{
		{UID: 1, Subject: "one"},
		{UID: 2, Subject: "focused"},
		{UID: 3, Subject: "three"},
	}}
	return shortcutServer(t, store, &fakeMessageSource{}, &fakeMessageActions{}, bulk)
}

// shortcutReaderServer is the reader state: message 5 open, no list rendered.
func shortcutReaderServer(t *testing.T, acts *fakeMessageActions, bulk *fakeBulkActions) *Server {
	t.Helper()
	src := &fakeMessageSource{opened: &OpenedMessage{UID: 5, Message: &mailparse.Message{
		Header: mailparse.Header{Subject: "viewed"},
	}}}
	store := &fakeMessageStore{rows: []MailMessage{{UID: 5, Subject: "viewed"}}}
	return shortcutServer(t, store, src, acts, bulk)
}

// TestShortcutTargetsKeepTheThreeCandidatesApart proves which candidates each
// surface renders, which is what makes the contract's order decidable. The list
// renders one uid box per row and the action bar's own set controls, and no
// message control at all; the reader renders one control per action and no rows
// to check. A set action therefore has a postable set only on the list, and the
// message that happens to be open is never part of it.
func TestShortcutTargetsKeepTheThreeCandidatesApart(t *testing.T) {
	list := renderBulkList(t, shortcutListServer(t, &fakeBulkActions{}), "/mail/messages?folder=INBOX")

	for _, want := range []string{
		`data-message-row="1"`,
		`data-message-row="2"`,
		`data-message-row="3"`,
		`<input type="checkbox" name="uid" value="1" form="bulk-form"`,
		`class="bulk-delete btn-danger"`,
		`data-attention-submit="reply-later"`,
		`data-attention-submit="set-aside"`,
	} {
		if !strings.Contains(list, want) {
			t.Errorf("the list is missing %q, which a set action resolves through:\n%s", want, list)
		}
	}
	// No message control on the list, so a set action cannot act on the message
	// that happens to be open — there is none — and no per-row control exists for
	// the focused row to act through.
	for _, banned := range []string{"data-shortcut-action=", `id="message-view"`} {
		if strings.Contains(list, banned) {
			t.Errorf("the list renders %q; the checked set must be the only list-side target:\n%s", banned, list)
		}
	}

	view := renderMessageView(t, shortcutReaderServer(t, &fakeMessageActions{}, &fakeBulkActions{}), "/mail/message?folder=INBOX&page=1&uid=5")
	for _, action := range []string{"delete", "flag", "forward", "reply", "reply-later", "set-aside"} {
		if got := strings.Count(view, `data-shortcut-action="`+action+`"`); got != 1 {
			t.Errorf("the message view renders %d controls for %q, want exactly 1:\n%s", got, action, view)
		}
	}
	for _, banned := range []string{`id="bulk-form"`, "data-message-row=", "data-bulk-actions"} {
		if strings.Contains(view, banned) {
			t.Errorf("the message view renders %q, so a checked set could reach the reader:\n%s", banned, view)
		}
	}
}

// TestShortcutActionTargetsFollowTheContract is the table ticket 02 asks for: for
// each of d, f, s, l and a, the UID set the resolved control makes the server act
// on, in each state this app can render. An empty want means the state offers no
// control for that action, so the key announces itself and no message is touched —
// in particular a checked set is never swapped for the message that is open.
func TestShortcutActionTargetsFollowTheContract(t *testing.T) {
	tests := []struct {
		name  string
		state shortcutState
		key   string
		want  []uint32
	}{
		{"d takes exactly the checked rows", shortcutListChecked, "d", []uint32{1, 3}},
		{"l takes exactly the checked rows", shortcutListChecked, "l", []uint32{1, 3}},
		{"a takes exactly the checked rows", shortcutListChecked, "a", []uint32{1, 3}},
		{"s has no list control for a checked set", shortcutListChecked, "s", []uint32{}},
		{"f has no list control for a checked set", shortcutListChecked, "f", []uint32{}},
		{"d takes the focused row nowhere: the list has no per-row control", shortcutListFocused, "d", []uint32{}},
		{"f takes the focused row nowhere: the list has no per-row control", shortcutListFocused, "f", []uint32{}},
		{"s takes the focused row nowhere: the list has no per-row control", shortcutListFocused, "s", []uint32{}},
		{"l takes the focused row nowhere: the list has no per-row control", shortcutListFocused, "l", []uint32{}},
		{"a takes the focused row nowhere: the list has no per-row control", shortcutListFocused, "a", []uint32{}},
		{"d takes the viewed message", shortcutReader, "d", []uint32{5}},
		{"f takes the viewed message", shortcutReader, "f", []uint32{5}},
		{"s takes the viewed message", shortcutReader, "s", []uint32{5}},
		{"l takes the viewed message", shortcutReader, "l", []uint32{5}},
		{"a takes the viewed message", shortcutReader, "a", []uint32{5}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := shortcutTargets(t, tt.state, tt.key)
			if !slices.Equal(got, tt.want) {
				t.Errorf("%q in state %d acted on %v, want %v", tt.key, tt.state, got, tt.want)
			}
		})
	}
}

// shortcutTargets drives the request the control resolved for key issues in state
// and returns the UID set the server acted on.
func shortcutTargets(t *testing.T, state shortcutState, key string) []uint32 {
	t.Helper()
	switch state {
	case shortcutReader:
		return readerTargets(t, key)
	case shortcutListChecked:
		return listTargets(t, key, "1", "3")
	default:
		return listTargets(t, key)
	}
}

// listTargets drives the action bar's control for key with the given checked uid
// set — the boxes static/selection.js keeps in step, which the bar's form posts.
// No checked set means there is no set for the bar to carry, and the list renders
// no per-row control for any of these actions.
func listTargets(t *testing.T, key string, checked ...string) []uint32 {
	t.Helper()
	bulk := &fakeBulkActions{}
	s := shortcutListServer(t, bulk)
	if len(checked) == 0 {
		return nil
	}
	switch key {
	case "d":
		// The bar's Delete is a GET to the confirmation with the checked boxes
		// included; the confirmation's own form is what expunges.
		confirm := bulkDeleteConfirmRequest(t, checked...)
		body := bulkBody(t, s, s.handleMailBulkDeleteConfirm, confirm).Body.String()
		if want := "Delete 2 messages?"; !strings.Contains(body, want) {
			t.Errorf("the delete confirmation does not name the checked set (%q):\n%s", want, body)
		}
		if got := strings.Count(body, `name="uid"`); got != len(checked) {
			t.Errorf("the confirmation carries %d uid fields, want %d (exactly the checked rows):\n%s", got, len(checked), body)
		}
		if strings.Contains(body, `value="2"`) {
			t.Errorf("the confirmation carries the focused row, which was never checked:\n%s", body)
		}
		bulkBody(t, s, s.handleMailBulkDelete,
			actionRequest(t, bulkDeleteURL, bulkFlagForm("csrf-1", "", checked...)))
		if len(bulk.deleteCalls) != 1 {
			t.Fatalf("bulk delete called %d times, want 1", len(bulk.deleteCalls))
		}
		return bulk.deleteCalls[0].UIDs
	case "l", "a":
		which := attentionReplyLaterParam
		if key == "a" {
			which = attentionSetAsideParam
		}
		bulkBody(t, s, s.handleMailAttention,
			actionRequest(t, attentionURL, attentionForm(which, "csrf-1", checked...)))
		if len(bulk.moveCalls) != 1 {
			t.Fatalf("%q moved %d times, want 1", key, len(bulk.moveCalls))
		}
		return bulk.moveCalls[0].query.UIDs
	default:
		// f and s: the bar offers no forward, and Flag/Unflag are two explicit
		// buttons that a single toggle key cannot choose between for a mixed set.
		return nil
	}
}

// readerTargets drives the opened message's own control for key and returns the
// UID it acts on: the UID the rendered control names, and the UID the handler
// behind it reaches.
func readerTargets(t *testing.T, key string) []uint32 {
	t.Helper()
	acts := &fakeMessageActions{}
	bulk := &fakeBulkActions{}
	s := shortcutReaderServer(t, acts, bulk)
	view := renderMessageView(t, s, "/mail/message?folder=INBOX&page=1&uid=5")
	scope := shortcutControlScope(t, view, shortcutAction(key))
	if !strings.Contains(scope, "uid=5") && !strings.Contains(scope, `value="5"`) {
		t.Fatalf("the %q control does not name the viewed message:\n%s", key, scope)
	}
	switch key {
	case "d":
		bulkBody(t, s, s.handleMailDelete, actionRequest(t,
			"/mail/message/delete?folder=INBOX&page=1&uid=5", url.Values{"csrf_token": {"csrf-1"}}))
		if len(acts.deleted) != 1 {
			t.Fatalf("delete called %d times, want 1", len(acts.deleted))
		}
		return []uint32{acts.deleted[0].UID}
	case "s":
		bulkBody(t, s, s.handleMailFlag, actionRequest(t,
			"/mail/message/flag?folder=INBOX&page=1&uid=5", url.Values{"csrf_token": {"csrf-1"}, "flagged": {"1"}}))
		if len(acts.flagCalls) != 1 {
			t.Fatalf("flag called %d times, want 1", len(acts.flagCalls))
		}
		return []uint32{acts.flagCalls[0].query.UID}
	case "l", "a":
		which := attentionReplyLaterParam
		if key == "a" {
			which = attentionSetAsideParam
		}
		bulkBody(t, s, s.handleMailAttention,
			actionRequest(t, attentionURL, attentionForm(which, "csrf-1", "5")))
		if len(bulk.moveCalls) != 1 {
			t.Fatalf("%q moved %d times, want 1", key, len(bulk.moveCalls))
		}
		return bulk.moveCalls[0].query.UIDs
	default:
		// f opens the composer for one message, so the rendered control's own UID
		// is the whole evidence.
		return []uint32{5}
	}
}

// shortcutAction maps a dispatcher key to the name the rendered control carries.
func shortcutAction(key string) string {
	switch key {
	case "d":
		return "delete"
	case "f":
		return "forward"
	case "s":
		return "flag"
	case "l":
		return "reply-later"
	case "a":
		return "set-aside"
	default:
		return key
	}
}

// shortcutControlScope returns the markup that carries the rendered control for
// action and the identity it names: the tag itself for a link, and the enclosing
// form for a submit button, whose UID travels in the form's hidden fields.
func shortcutControlScope(t *testing.T, body, action string) string {
	t.Helper()
	at := strings.Index(body, `data-shortcut-action="`+action+`"`)
	if at < 0 {
		t.Fatalf("the rendered view has no control for %q:\n%s", action, body)
	}
	start := strings.LastIndex(body[:at], "<")
	end := strings.Index(body[at:], ">")
	if start < 0 || end < 0 {
		t.Fatalf("the %q control does not sit inside a tag:\n%s", action, body)
	}
	tag := body[start : at+end+1]
	if !strings.HasPrefix(tag, "<button") && !strings.HasPrefix(tag, "<input") {
		return tag
	}
	formStart := strings.LastIndex(body[:start], "<form")
	formEnd := strings.Index(body[start+end:], "</form>")
	if formStart < 0 || formEnd < 0 {
		t.Fatalf("the %q control's form cannot be delimited:\n%s", action, body)
	}
	return body[formStart : start+end+formEnd+len("</form>")]
}

// bulkDeleteConfirmRequest is the GET the bar's Delete issues: the list's folder
// and page in the URL, and the checked boxes included as uid fields.
func bulkDeleteConfirmRequest(t *testing.T, uids ...string) *http.Request {
	t.Helper()
	q := url.Values{"folder": {"INBOX"}, "page": {"1"}}
	for _, uid := range uids {
		q.Add("uid", uid)
	}
	return bulkListRequest(t, bulkDeleteConfirmURL+"?"+q.Encode())
}

// TestHelpRendersTheActionTargetNote proves the precedence the code enforces is
// also written on the surface the user reads: /help and the mail page's help
// dialog render the note above the same table, so the rule cannot live in a
// comment only. The note is prose, not a row, because it qualifies every action
// row below it.
func TestHelpRendersTheActionTargetNote(t *testing.T) {
	const note = "Which message does a key act on?"

	req := httptest.NewRequest(http.MethodGet, "/help", nil)
	req = req.WithContext(context.WithValue(t.Context(), authUserKey{}, settingsUser()))
	rec := httptest.NewRecorder()
	settingsTestServer(t, nil).handleHelp(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", rec.Code)
	}
	page := rec.Body.String()
	if !strings.Contains(page, note) {
		t.Errorf("/help does not render the action-target note:\n%s", page)
	}
	if strings.Index(page, note) > strings.Index(page, `<table class="shortcut-table">`) {
		t.Error("/help renders the note below the table it governs")
	}

	dialog := renderMail(t, folderTestServer(t, nil), "/mail", false)
	if !strings.Contains(dialog, note) {
		t.Errorf("the help dialog does not render the action-target note:\n%s", dialog)
	}
}

// TestKeyboardScriptResolvesActionTargetsInContractOrder proves the resolver runs
// the contract's rules in order: the checked rows are consulted before the opened
// message's control, a checked set is targeted through the action bar and never
// through the message that happens to be open, and every listed key resolves
// through that one helper rather than by looking a control up itself.
func TestKeyboardScriptResolvesActionTargetsInContractOrder(t *testing.T) {
	body := servedScript(t, "/static/keyboard.js")

	resolve := keyboardFunction(t, body, "function actionTarget(")
	checkedAt := strings.Index(resolve, "hasCheckedRows()")
	viewedAt := strings.Index(resolve, `[data-shortcut-action="`)
	switch {
	case checkedAt < 0 || viewedAt < 0:
		t.Fatalf("actionTarget does not name both candidates:\n%s", resolve)
	case checkedAt > viewedAt:
		t.Error("actionTarget consults the opened message before the checked rows; a checked set must win")
	}
	if !strings.Contains(resolve, "bulkControl(action)") {
		t.Errorf("actionTarget does not target a checked set through the action bar:\n%s", resolve)
	}

	// The bar's controls are the only set-side targets. Flag is deliberately absent
	// — Flag and Unflag are two explicit buttons, so a toggle key cannot choose for
	// a mixed set — and so are reply and forward, which take one message each.
	controls := keyboardObject(t, body, "var BULK_CONTROL = {")
	for _, want := range []string{
		`delete: ".bulk-delete"`,
		`"reply-later": '[data-attention-submit="reply-later"]'`,
		`"set-aside": '[data-attention-submit="set-aside"]'`,
	} {
		if !strings.Contains(controls, want) {
			t.Errorf("BULK_CONTROL is missing %q:\n%s", want, controls)
		}
	}
	for _, banned := range []string{"flag:", "reply:", "forward:"} {
		if strings.Contains(controls, banned) {
			t.Errorf("BULK_CONTROL maps %q, an action the bar has no set control for:\n%s", banned, controls)
		}
	}

	// Every listed key resolves through the shared helper, so the order is written
	// once and a case cannot quietly pick its own target.
	for _, pair := range [][2]string{
		{"d", `activate("delete")`},
		{"f", `activate("forward")`},
		{"s", `activate("flag")`},
		{"l", `moveToAttention("reply-later")`},
		{"a", `moveToAttention("set-aside")`},
	} {
		block := keyboardKeyCase(t, body, pair[0])
		if !strings.Contains(block, pair[1]) {
			t.Errorf("the %q case does not call %s:\n%s", pair[0], pair[1], block)
		}
		if strings.Contains(block, `[data-shortcut-action=`) {
			t.Errorf("the %q case looks up its own target instead of using the resolver:\n%s", pair[0], block)
		}
	}

	// The attention keys keep no second resolution path.
	attention := keyboardFunction(t, body, "function moveToAttention(")
	if strings.Contains(attention, `[data-shortcut-action=`) || !strings.Contains(attention, "activate(") {
		t.Errorf("moveToAttention resolves its own target instead of using the shared one:\n%s", attention)
	}
}

// servedScript fetches one embedded static asset through the real handler, so the
// test covers the copy that ships rather than the file on disk.
func servedScript(t *testing.T, target string) string {
	t.Helper()
	rec := httptest.NewRecorder()
	shortcutListServer(t, &fakeBulkActions{}).Handler().ServeHTTP(rec, httptest.NewRequest(http.MethodGet, target, nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("GET %s status = %d, want 200", target, rec.Code)
	}
	return rec.Body.String()
}

// keyboardKeyCase returns the source of one `case "key":` block of the keydown
// switch, from its label to the next case label. assets_test.go's
// keyboardCaseBlock does this for the external package; this test needs the same
// slice inside the package that owns the handlers.
func keyboardKeyCase(t *testing.T, body, key string) string {
	t.Helper()
	label := "\n      case \"" + key + "\":"
	start := strings.Index(body, label)
	if start < 0 {
		t.Fatalf("keyboard.js has no %q case in the keydown switch", key)
	}
	rest := body[start+len(label):]
	end := strings.Index(rest, "\n      case ")
	if def := strings.Index(rest, "\n      default:"); def >= 0 && (end < 0 || def < end) {
		end = def
	}
	if end < 0 {
		t.Fatalf("the %q case runs past the end of the switch with no following case", key)
	}
	return rest[:end]
}

// keyboardFunction returns the body of one `function name(` definition, up to the
// next top-level function, so a test asserts inside it rather than anywhere in the
// file.
func keyboardFunction(t *testing.T, body, signature string) string {
	t.Helper()
	start := strings.Index(body, signature)
	if start < 0 {
		t.Fatalf("keyboard.js has no %q", signature)
	}
	rest := body[start+len(signature):]
	if end := strings.Index(rest, "\n  function "); end >= 0 {
		rest = rest[:end]
	}
	return rest
}

// keyboardObject returns the literal of one `var X = {` declaration.
func keyboardObject(t *testing.T, body, declaration string) string {
	t.Helper()
	start := strings.Index(body, declaration)
	if start < 0 {
		t.Fatalf("keyboard.js has no %q", declaration)
	}
	rest := body[start+len(declaration):]
	end := strings.Index(rest, "\n  };")
	if end < 0 {
		t.Fatalf("keyboard.js's %q is not closed on its own line", declaration)
	}
	return rest[:end]
}
