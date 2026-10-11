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

// TestAppCSSSizesMessageHTMLFrame proves the stylesheet gives the sandboxed
// message iframe a usable height. Its opaque origin means message-frame.js
// cannot read the frame to auto-fit it, so a CSS height is the only thing
// keeping a long HTML message from clipping to the browser's default ~150px
// box.
func TestAppCSSSizesMessageHTMLFrame(t *testing.T) {
	rec := get(t, "/static/app.css")
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", rec.Code)
	}
	css := rec.Body.String()
	i := strings.Index(css, ".message-html")
	if i < 0 {
		t.Fatal("app.css has no .message-html rule to size the sandboxed message iframe")
	}
	rule := css[i:]
	if end := strings.Index(rule, "}"); end >= 0 {
		rule = rule[:end]
	}
	if !strings.Contains(rule, "height") {
		t.Errorf(".message-html rule sets no height; the sandboxed iframe would clip to the default box:\n%s", rule)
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

// TestBaseIncludesCalendarAlarmsAsset proves the layout loads the open-tab
// calendar reminders script, which the calendar page's hidden reminder list
// depends on.
func TestBaseIncludesCalendarAlarmsAsset(t *testing.T) {
	rec := get(t, "/login")
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", rec.Code)
	}
	if body := rec.Body.String(); !strings.Contains(body, `src="/static/calendar-alarms.js"`) {
		t.Errorf("layout missing the calendar-alarms.js script:\n%s", body)
	}
}

// TestCalendarAlarmsScriptWiresReminders proves the script targets the
// server-rendered markers, asks for permission through a real control, and
// reschedules after an htmx swap. The behaviour itself needs a live browser;
// this pins the wiring that browser depends on.
func TestCalendarAlarmsScriptWiresReminders(t *testing.T) {
	rec := get(t, "/static/calendar-alarms.js")
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", rec.Code)
	}
	body := rec.Body.String()
	for _, want := range []string{
		`[data-reminders]`,
		`[data-reminders-enable]`,
		`[data-reminders-list]`,
		`data-at`,
		`Notification.requestPermission()`,
		`new Notification(`,
		`htmx:after:swap`,
		`clearTimers()`,
	} {
		if !strings.Contains(body, want) {
			t.Errorf("calendar-alarms.js missing %q", want)
		}
	}
}
