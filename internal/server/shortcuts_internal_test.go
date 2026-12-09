package server

import (
	"html"
	"slices"
	"strings"
	"testing"

	"git.assilvestrar.club/lourenco/squaresphere/internal/web"
)

// shortcutGroups returns the distinct groups in the order the table renders
// them.
func shortcutGroups(list []shortcut) []string {
	var groups []string
	seen := make(map[string]bool, len(list))
	for _, sc := range list {
		if seen[sc.Group] {
			continue
		}
		seen[sc.Group] = true
		groups = append(groups, sc.Group)
	}
	return groups
}

// TestKeyboardShortcutsAreGrouped proves the table can render from
// keyboardShortcuts alone: every binding names one of the four groups, no key
// is documented twice, and each group's rows are contiguous so a single heading
// per group is enough.
func TestKeyboardShortcutsAreGrouped(t *testing.T) {
	allowed := []string{web.ShortcutGroupNavigation, web.ShortcutGroupReading, web.ShortcutGroupActions, web.ShortcutGroupBulk}
	keys := make(map[string]bool, len(keyboardShortcuts))
	var last string
	closed := make(map[string]bool, len(allowed))
	for _, sc := range keyboardShortcuts {
		if sc.Keys == "" {
			t.Errorf("shortcut %q has no keys", sc.Action)
		}
		if keys[sc.Keys] {
			t.Errorf("key %q is documented twice", sc.Keys)
		}
		keys[sc.Keys] = true
		if sc.Group == "" {
			t.Errorf("key %q has no group", sc.Keys)
			continue
		}
		if !slices.Contains(allowed, sc.Group) {
			t.Errorf("key %q has group %q, want one of %v", sc.Keys, sc.Group, allowed)
		}
		if sc.Group != last {
			if closed[sc.Group] {
				t.Errorf("key %q reopens the %q group after another group, so one heading cannot cover it", sc.Keys, sc.Group)
			}
			if last != "" {
				closed[last] = true
			}
			last = sc.Group
		}
	}
	if got := len(shortcutGroups(keyboardShortcuts)); got != len(allowed) {
		t.Errorf("shortcuts cover %d groups, want all %d", got, len(allowed))
	}
}

// TestMailPageRendersShortcutHelpDialog proves the keyboard map is a native
// modal dialog every page carries rather than a surface of its own: `?` in
// static/keyboard.js opens exactly this element, it is labelled by its own
// heading, and it has a real close control.
func TestMailPageRendersShortcutHelpDialog(t *testing.T) {
	s := folderTestServer(t, nil)
	body := renderMail(t, s, "/mail", false)

	for _, want := range []string{
		`<dialog id="keyboard-help" class="keyboard-help-dialog" data-dialog-guard aria-labelledby="keyboard-help-title">`,
		`<h2 id="keyboard-help-title">Keyboard shortcuts</h2>`,
		`<table class="shortcut-table">`,
		`<caption class="visually-hidden">Keyboard shortcuts</caption>`,
		`<form method="dialog"><button type="submit" class="keyboard-help-close">Close</button></form>`,
	} {
		if !strings.Contains(body, want) {
			t.Errorf("mail page missing %q:\n%s", want, body)
		}
	}
	if strings.Contains(body, `<details class="keyboard-help">`) {
		t.Errorf("mail page still renders the inline keyboard-help details block:\n%s", body)
	}
	// The dialog renders every row and group of the one keyboard map.
	dialog := body[strings.Index(body, `<dialog id="keyboard-help"`):]
	if end := strings.Index(dialog, "</dialog>"); end >= 0 {
		dialog = dialog[:end]
	}
	for _, sc := range keyboardShortcuts {
		if !strings.Contains(html.UnescapeString(dialog), "<kbd>"+sc.Keys+"</kbd>") {
			t.Errorf("help dialog is missing keys %q:\n%s", sc.Keys, dialog)
		}
	}
	for _, group := range shortcutGroups(keyboardShortcuts) {
		if !strings.Contains(dialog, `<th scope="rowgroup" colspan="2">`+group+`</th>`) {
			t.Errorf("help dialog is missing the %q group heading:\n%s", group, dialog)
		}
	}
}
