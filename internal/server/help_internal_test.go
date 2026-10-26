package server

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// TestHelpDocumentsKeyboardShortcuts proves the help surface lists every
// binding static/keyboard.js dispatches, so the two cannot drift silently.
func TestHelpDocumentsKeyboardShortcuts(t *testing.T) {
	s := settingsTestServer(t, nil)
	req := httptest.NewRequest(http.MethodGet, "/help", nil)
	req = req.WithContext(context.WithValue(t.Context(), authUserKey{}, settingsUser()))
	rec := httptest.NewRecorder()
	s.handleHelp(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", rec.Code)
	}
	body := rec.Body.String()

	// The shortcut list is the contract the help page must render.
	if len(keyboardShortcuts) == 0 {
		t.Fatal("keyboardShortcuts is empty")
	}
	for _, sc := range keyboardShortcuts {
		if !strings.Contains(body, sc.Keys) {
			t.Errorf("help is missing keys %q:\n%s", sc.Keys, body)
		}
		if !strings.Contains(body, sc.Action) {
			t.Errorf("help is missing action %q:\n%s", sc.Action, body)
		}
		// Delete and star now ship; the help must not mark them planned.
		if strings.Contains(sc.Action, "planned") {
			t.Errorf("shortcut %q is still marked planned: %q", sc.Keys, sc.Action)
		}
	}
	if strings.Contains(body, "planned") {
		t.Errorf("help still advertises a planned shortcut:\n%s", body)
	}
	// The keys named by the ticket, spelled exactly.
	for _, key := range []string{"j", "k", "o / Enter", "r", "d", "f", "s", "?"} {
		if !strings.Contains(body, "<kbd>"+key+"</kbd>") {
			t.Errorf("help is missing <kbd>%s</kbd>:\n%s", key, body)
		}
	}
}

// TestMailPageLinksToShortcutHelp proves the mailbox links to the shortcut help
// page and no longer repeats it inline: the duplicate <details> block went in
// ticket v1.2/04, so the text appears only on the app-bar destination links.
func TestMailPageLinksToShortcutHelp(t *testing.T) {
	s := folderTestServer(t, nil)
	body := renderMail(t, s, "/mail", false)

	for _, want := range []string{"Keyboard shortcuts", `href="/help"`, `href="/settings"`} {
		if !strings.Contains(body, want) {
			t.Errorf("mail page missing %q:\n%s", want, body)
		}
	}
	if strings.Contains(body, `class="keyboard-help"`) {
		t.Errorf("mail page still renders the inline keyboard-help block:\n%s", body)
	}
	if strings.Contains(body, "<kbd>j</kbd>") {
		t.Errorf("mail page still renders the inline shortcut table:\n%s", body)
	}
}
