package server_test

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// get fetches a path from the real handler and returns the recorder.
func get(t *testing.T, target string) *httptest.ResponseRecorder {
	t.Helper()
	rec := httptest.NewRecorder()
	newHandler(t).ServeHTTP(rec, httptest.NewRequest(http.MethodGet, target, nil))
	return rec
}

// TestBaseIncludesThemeAndKeyboardAssets proves the layout loads the CSS theme
// and the keyboard script, and marks up the skip link and main landmark.
func TestBaseIncludesThemeAndKeyboardAssets(t *testing.T) {
	rec := get(t, "/login")
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", rec.Code)
	}
	body := rec.Body.String()
	for _, want := range []string{
		`href="/static/app.css"`,
		`src="/static/keyboard.js"`,
		`name="color-scheme"`,
		`class="skip-link"`,
		`id="main"`,
		`tabindex="-1"`,
	} {
		if !strings.Contains(body, want) {
			t.Errorf("layout missing %q:\n%s", want, body)
		}
	}
}

// TestAppCSSDefinesLightDarkThemes proves the stylesheet is variable-driven and
// switches on prefers-color-scheme, with a responsive three-pane grid.
func TestAppCSSDefinesLightDarkThemes(t *testing.T) {
	rec := get(t, "/static/app.css")
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", rec.Code)
	}
	if ct := rec.Header().Get("Content-Type"); !strings.Contains(ct, "css") {
		t.Errorf("Content-Type = %q, want a css type", ct)
	}
	body := rec.Body.String()
	for _, want := range []string{
		":root",
		"@media (prefers-color-scheme: dark)",
		"--bg:",
		":focus-visible",
		"grid-template-columns",
		"@media (max-width: 48rem)",
	} {
		if !strings.Contains(body, want) {
			t.Errorf("app.css missing %q", want)
		}
	}
}

// TestComposeScriptGuardsAgainstDoubleSubmit proves the compose script carries
// the in-flight guards: a successful send marks the form so a queued draft
// autosave cannot fire afterwards and re-save the sent message, and a draft
// request from an already-sent form is prevented.
func TestComposeScriptGuardsAgainstDoubleSubmit(t *testing.T) {
	rec := get(t, "/static/compose.js")
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", rec.Code)
	}
	body := rec.Body.String()
	for _, want := range []string{
		`"htmx:before:request"`,
		`"/compose/draft"`,
		`"/compose/send"`,
		`form.dataset.sent`,
		`event.preventDefault()`,
	} {
		if !strings.Contains(body, want) {
			t.Errorf("compose.js missing %q", want)
		}
	}
}

// TestKeyboardScriptBindsShortcuts proves the script targets the server-rendered
// markers and binds every key the help documents. The behaviour itself needs a
// live browser; this pins the wiring that a browser relies on.
func TestKeyboardScriptBindsShortcuts(t *testing.T) {
	rec := get(t, "/static/keyboard.js")
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", rec.Code)
	}
	body := rec.Body.String()
	for _, want := range []string{
		`[data-message-row]`,
		`data-shortcut-action`,
		`"webmail:shortcut"`,
		`case "j":`,
		`case "k":`,
		`case "o":`,
		`case "Enter":`,
		`case "r":`,
		`case "d":`,
		`case "f":`,
		`case "s":`,
		`case "?":`,
	} {
		if !strings.Contains(body, want) {
			t.Errorf("keyboard.js missing %q", want)
		}
	}
}

// TestKeyboardScriptSuppressesWhileTyping proves the keydown handler bails out
// while a text field is focused, so d/s cannot fire during composition.
func TestKeyboardScriptSuppressesWhileTyping(t *testing.T) {
	rec := get(t, "/static/keyboard.js")
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", rec.Code)
	}
	body := rec.Body.String()
	for _, want := range []string{
		`isTyping(event.target)`,
		`el.tagName === "INPUT"`,
		`el.tagName === "TEXTAREA"`,
		`el.isContentEditable`,
	} {
		if !strings.Contains(body, want) {
			t.Errorf("keyboard.js missing typing-suppression marker %q", want)
		}
	}
}
