// This file pins the one comparison nothing made before: the shortcut table in
// internal/web/shortcuts.go — the single list the base layout's help dialog
// renders — against the dispatcher in static/keyboard.js. The two are
// maintained apart, so a key can be added to one side only and ship as help that
// promises a dead key, or as a key nobody can discover.
//
// Both key sets are derived from their source (the switch's case labels, the
// table's rows) rather than kept by hand, because a hand-kept list beside the one
// it mirrors is the same drift in a new place.
package server

import (
	"io"
	"log/slog"
	"maps"
	"net/http"
	"net/http/httptest"
	"regexp"
	"slices"
	"strings"
	"testing"

	"git.assilvestrar.club/lourenco/squaresphere"
	"git.assilvestrar.club/lourenco/squaresphere/internal/web"
)

// shortcutSeparator is the table's own separator inside a Keys field: one row
// may document several keys ("o / Enter", "d / r / f"), and splitting on it is
// what lets a documented row be compared key by key.
const shortcutSeparator = " / "

// shortcutAliases folds a key as the dispatcher spells it onto the spelling the
// table documents. It is the only place the two halves may disagree, and it is
// deliberately tiny:
//
//   - Escape: the switch matches KeyboardEvent.key, whose value for the escape
//     key is "Escape"; the table writes the terse glyph "Esc" the help renders.
//     One key, two spellings.
//
// Enter needs no entry: the table files it in the shared "o / Enter" row, whose
// tokens are split apart before the comparison, so the documented set already
// holds "Enter" beside "o". Ctrl+K needs none either: the modifier branch's key
// is read back with its modifier spelled in, exactly as the table writes it.
var shortcutAliases = map[string]string{
	"Escape": "Esc",
}

// TestShortcutTableCoversTheDispatcher proves the table and the dispatcher cover
// each other in both directions. The two failures are reported separately
// because they mean different things: an undocumented key works but cannot be
// discovered, and a documented key is a promise the page cannot keep.
func TestShortcutTableCoversTheDispatcher(t *testing.T) {
	script := servedKeyboardScript(t)
	handled := dispatchedKeys(t, script)
	documented := documentedKeys(web.KeyboardShortcuts)
	if len(handled) == 0 {
		t.Fatal("keyboard.js dispatches no keys: the switch cases were not found")
	}
	if len(documented) == 0 {
		t.Fatal("web.KeyboardShortcuts documents no keys")
	}

	claimed := make(map[string]struct{}, len(documented))
	var undocumented []string
	for _, key := range slices.Sorted(maps.Keys(handled)) {
		spelling, aliased := shortcutAliases[key]
		if !aliased {
			spelling = key
		}
		if _, ok := documented[spelling]; !ok {
			undocumented = append(undocumented, key)
			continue
		}
		claimed[spelling] = struct{}{}
	}
	var unhandled []string
	for _, key := range slices.Sorted(maps.Keys(documented)) {
		if _, ok := claimed[key]; !ok {
			unhandled = append(unhandled, key)
		}
	}

	if len(undocumented) > 0 {
		t.Errorf("handled in keyboard.js but not documented: %s", strings.Join(undocumented, ", "))
	}
	if len(unhandled) > 0 {
		t.Errorf("documented but not handled: %s", strings.Join(unhandled, ", "))
	}

	// An alias that no longer matches either side would silently narrow the
	// comparison, so it has to stay live too: the dispatcher must still handle
	// the key it renames and the table must still document the target.
	for _, from := range slices.Sorted(maps.Keys(shortcutAliases)) {
		to := shortcutAliases[from]
		if _, ok := handled[from]; !ok {
			t.Errorf("alias %q: keyboard.js no longer dispatches it, so the alias is stale", from)
		}
		if _, ok := documented[to]; !ok {
			t.Errorf("alias %q → %q: the table no longer documents %q", from, to, to)
		}
	}
}

// servedKeyboardScript reads keyboard.js through the handler, not from disk, so
// the bytes compared are the embedded copy that ships.
func servedKeyboardScript(t *testing.T) string {
	t.Helper()
	ren, err := web.New(squaresphere.Templates())
	if err != nil {
		t.Fatalf("web.New: %v", err)
	}
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	rec := httptest.NewRecorder()
	New(logger, ren, squaresphere.Static()).Handler().ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/static/keyboard.js", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /static/keyboard.js status = %d, want 200", rec.Code)
	}
	return rec.Body.String()
}

// dispatchedKeys is every key static/keyboard.js acts on: the `switch (key)`
// case labels plus the modifier branch the keydown listener handles above the
// switch, whose key is returned with its modifier spelled in ("Ctrl+K").
func dispatchedKeys(t *testing.T, script string) map[string]struct{} {
	t.Helper()
	keys := make(map[string]struct{})
	for _, key := range slices.Concat(switchCaseLabels(t, script), modifierBranchKeys(t, script)) {
		keys[key] = struct{}{}
	}
	return keys
}

var (
	keydownSwitchHeader = "switch (key) {"
	keydownListener     = `document.addEventListener("keydown"`
)

// switchCaseLabels returns the case labels of the keydown switch. The block is
// found by its header and read to its matching closing brace, so a case added
// anywhere inside it is picked up without editing this test.
func switchCaseLabels(t *testing.T, script string) []string {
	t.Helper()
	body := switchBody(t, script)
	var labels []string
	for _, match := range caseLabel.FindAllStringSubmatch(body, -1) {
		labels = append(labels, match[1])
	}
	return labels
}

func switchBody(t *testing.T, script string) string {
	t.Helper()
	start := strings.Index(script, keydownSwitchHeader)
	if start < 0 {
		t.Fatalf("keyboard.js has no %q", keydownSwitchHeader)
	}
	open := start + len(keydownSwitchHeader)
	depth := 1
	for i := open; i < len(script); i++ {
		// No case body of this switch holds a brace inside a string literal, so
		// counting braces finds the block's end.
		switch script[i] {
		case '{':
			depth++
		case '}':
			depth--
			if depth == 0 {
				return script[open:i]
			}
		}
	}
	t.Fatalf("keyboard.js's %q is never closed", keydownSwitchHeader)
	return ""
}

var (
	eventKeyLiteral = regexp.MustCompile(`event\.key === "([^"]*)"`)
	caseLabel       = regexp.MustCompile(`case "([^"]*)":`)
	ctrlGuard       = "event.ctrlKey || event.metaKey"
)

// modifierBranchKeys returns the keys the keydown listener handles before the
// switch, with the modifier its guard requires spelled into the name. Ctrl+K
// lives in a guard rather than a case because it has to run before the
// modifier-dropping guard below it, and it is still part of the contract.
func modifierBranchKeys(t *testing.T, script string) []string {
	t.Helper()
	switchStart := strings.Index(script, keydownSwitchHeader)
	if switchStart < 0 {
		t.Fatalf("keyboard.js has no %q", keydownSwitchHeader)
	}
	listenStart := strings.Index(script, keydownListener)
	if listenStart < 0 || listenStart > switchStart {
		t.Fatalf("keyboard.js has no keydown listener before %q", keydownSwitchHeader)
	}
	region := script[listenStart:switchStart]
	if !strings.Contains(region, ctrlGuard) {
		t.Fatalf("keydown listener no longer guards %q", ctrlGuard)
	}
	var keys []string
	for _, match := range eventKeyLiteral.FindAllStringSubmatch(region, -1) {
		keys = append(keys, "Ctrl+"+strings.ToUpper(match[1]))
	}
	return keys
}

// documentedKeys returns the key spellings the table documents, split on the
// table's own separator so a multi-key row contributes each of its keys.
func documentedKeys(shortcuts []web.Shortcut) map[string]struct{} {
	keys := make(map[string]struct{}, len(shortcuts))
	for _, shortcut := range shortcuts {
		for part := range strings.SplitSeq(shortcut.Keys, shortcutSeparator) {
			keys[strings.TrimSpace(part)] = struct{}{}
		}
	}
	return keys
}
