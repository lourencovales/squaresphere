package server

import (
	"bytes"
	"html/template"
	"io/fs"
	"regexp"
	"slices"
	"strings"
	"testing"

	"git.assilvestrar.club/lourenco/squaresphere"
)

// modeSurfaces pairs every template that renders a whole surface with the mode
// its root element names. The mode is what the footer's bar reads to decide
// which keymap to draw, so it has to travel with the markup the htmx swap
// replaces: an attribute on the swapped pane's root survives the swap, a
// document-level setting would not.
var modeSurfaces = map[string]struct{ tmpl, mode string }{
	"partials/message-list.html": {"message-list", "mail"},
	"partials/message.html":      {"message", "read"},
	"partials/search.html":       {"search", "search"},
	"partials/compose.html":      {"compose", "compose"},
	"partials/calendar.html":     {"calendar", "calendar"},
	"partials/contacts.html":     {"contacts", "contacts"},
	"partials/settings.html":     {"settings", "settings"},
}

// templateSource reads one template from the embedded set the server parses.
func templateSource(t *testing.T, name string) string {
	t.Helper()
	source, err := fs.ReadFile(squaresphere.Templates(), name)
	if err != nil {
		t.Fatalf("read %s: %v", name, err)
	}
	return string(source)
}

// rootElement returns the start tag of the first element a define renders,
// skipping the leading comments a template carries above its markup.
func rootElement(t *testing.T, source, name string) string {
	t.Helper()
	at := strings.Index(source, `{{define "`+name+`"}}`)
	if at < 0 {
		t.Fatalf("no {{define %q}} block", name)
	}
	rest := source[at+len(`{{define "`+name+`"}}`):]
	for {
		rest = strings.TrimLeft(rest, " \t\r\n")
		if !strings.HasPrefix(rest, "{{/*") {
			break
		}
		end := strings.Index(rest, "*/}}")
		if end < 0 {
			t.Fatalf("%q has an unterminated comment above its root", name)
		}
		rest = rest[end+len("*/}}"):]
	}
	if !strings.HasPrefix(rest, "<") {
		t.Fatalf("the %q root is not an element:\n%s", name, rest[:min(len(rest), 120)])
	}
	end := strings.Index(rest, ">")
	if end < 0 {
		t.Fatalf("the %q root element is not closed", name)
	}
	return rest[:end+1]
}

// modeBar renders the footer's mode bar on its own: it takes no view model, so
// the layout's template set is enough to execute it.
func modeBar(t *testing.T) string {
	t.Helper()
	tmpl, err := template.ParseFS(squaresphere.Templates(), "partials/mode-bar.html")
	if err != nil {
		t.Fatalf("parse mode-bar: %v", err)
	}
	var buf bytes.Buffer
	if err := tmpl.ExecuteTemplate(&buf, "mode-bar", nil); err != nil {
		t.Fatalf("render mode-bar: %v", err)
	}
	return buf.String()
}

var (
	buttonTag = regexp.MustCompile(`<button[^>]*>`)
	attrValue = regexp.MustCompile(`(\w[\w-]*)="([^"]*)"`)
)

// attributes returns the attributes of one start tag.
func attributes(tag string) map[string]string {
	attrs := make(map[string]string)
	for _, m := range attrValue.FindAllStringSubmatch(tag, -1) {
		attrs[m[1]] = m[2]
	}
	return attrs
}

// keyboardScript reads the served keyboard map.
func keyboardScript(t *testing.T) string {
	t.Helper()
	source, err := fs.ReadFile(squaresphere.Static(), "keyboard.js")
	if err != nil {
		t.Fatalf("read static/keyboard.js: %v", err)
	}
	return string(source)
}

// TestModeSurfacesNameTheirMode proves every surface tells the bar which mode it
// is, on the root of the fragment an htmx swap replaces.
func TestModeSurfacesNameTheirMode(t *testing.T) {
	for name, surface := range modeSurfaces {
		root := rootElement(t, templateSource(t, name), surface.tmpl)
		want := `data-mode="` + surface.mode + `"`
		if !strings.Contains(root, want) {
			t.Errorf("%s: the %s root does not carry %s, so the bar cannot follow a swap:\n%s",
				name, surface.tmpl, want, root)
		}
	}
}

// TestModeBarDrawsEveryModeAndNothingElse proves the bar and the surfaces agree
// in both directions: every surface has a group to reveal, and no group names a
// mode no surface renders.
func TestModeBarDrawsEveryModeAndNothingElse(t *testing.T) {
	bar := modeBar(t)

	groups := make(map[string]string)
	for _, group := range strings.Split(bar, `data-mode-group="`)[1:] {
		mode, _, ok := strings.Cut(group, `"`)
		if !ok {
			t.Fatalf("mode group is not a quoted attribute:\n%s", group)
		}
		groups[mode] = group
	}

	surfaces := make(map[string]bool, len(modeSurfaces))
	for _, surface := range modeSurfaces {
		surfaces[surface.mode] = true
		if _, ok := groups[surface.mode]; !ok {
			t.Errorf("surface mode %q has no group in the bar, so its keys are never drawn", surface.mode)
		}
	}
	for mode := range groups {
		if !surfaces[mode] {
			t.Errorf("the bar draws a %q group no surface ever names", mode)
		}
		badge := `<span class="mode-badge">` + strings.ToUpper(mode) + `</span>`
		if !strings.Contains(groups[mode], badge) {
			t.Errorf("the %q group does not name its surface with %s", mode, badge)
		}
	}
}

// TestModeBarHintsPressTheKeysKeyboardBinds is the parity rule (ADR-0018
// decision 5): a hint promises a key, so that key must be one static/keyboard.js
// dispatches, and the button's accessible name must say which press it stands
// for. The keys are read out of the rendered bar, so a pair added to the markup
// is checked without anyone remembering to add it to a list here.
func TestModeBarHintsPressTheKeysKeyboardBinds(t *testing.T) {
	bar := modeBar(t)
	bindings := keyboardScript(t)

	tags := buttonTag.FindAllString(bar, -1)
	if len(tags) == 0 {
		t.Fatal("the bar has no hint buttons")
	}
	var keys []string
	for _, tag := range tags {
		attrs := attributes(tag)
		key := attrs["data-mode-key"]
		if key == "" {
			t.Errorf("hint button names no key, so a click cannot press one:\n%s", tag)
			continue
		}
		keys = append(keys, key)
		if want := "Press " + key + ": "; !strings.HasPrefix(attrs["aria-label"], want) {
			t.Errorf("hint %q has aria-label %q, want it to start %q", key, attrs["aria-label"], want)
		}
		// A hint sits in the layout's footer, which can be inside a form on
		// some later surface: it must never be the button that submits one.
		if attrs["type"] != "button" {
			t.Errorf("hint %q is not type=button, so it could submit the form around it:\n%s", key, tag)
		}
		if got := attrs["class"]; !strings.Contains(got, "mode-hint") {
			t.Errorf("hint %q is not a mode-hint (%q)", key, got)
		}
	}

	for _, key := range keys {
		if !strings.Contains(bindings, `case "`+key+`":`) {
			t.Errorf("the bar offers %q, but static/keyboard.js binds no such key", key)
		}
	}
	// The right-hand hint opens the shortcut help, which is the key the help
	// dialog itself is bound to. Ctrl+K is the search page, so it is not it.
	if !slices.Contains(keys, "?") {
		t.Errorf("the bar's command hint does not press %q, so it would not open the help dialog", "?")
	}
}

// TestModeBarNavHintsHideUntilTheViewDeclaresNeighbours pins the read group's
// j/k hints: they name keys that move to the adjacent message through the
// rendered Previous/Next links, so they carry data-nav (the direction) and ship
// hidden — keyboard.js reveals one only when the swapped view's root declares
// that neighbour in data-message-nav, keeping the never-name-a-dead-key rule
// per hint rather than per mode.
func TestModeBarNavHintsHideUntilTheViewDeclaresNeighbours(t *testing.T) {
	bar := modeBar(t)
	if !strings.Contains(bar, `data-mode-group="read"`) {
		t.Fatal("the bar has no read group:\n", bar)
	}
	// The read group carries both directions, each hidden and direction-marked.
	keyFor := map[string]string{"prev": "k", "next": "j"}
	for _, nav := range []string{"prev", "next"} {
		var found bool
		for _, tag := range buttonTag.FindAllString(bar, -1) {
			attrs := attributes(tag)
			if attrs["data-nav"] != nav {
				continue
			}
			found = true
			if attrs["data-mode-key"] != keyFor[nav] {
				t.Errorf("%s nav hint presses %q, want %q:\n%s", nav, attrs["data-mode-key"], keyFor[nav], tag)
			}
			if !strings.Contains(tag, " hidden") {
				t.Errorf("%s nav hint ships visible; keyboard.js must reveal it only when the view declares the neighbour:\n%s", nav, tag)
			}
		}
		if !found {
			t.Errorf("the read group has no %s nav hint (data-nav=%q)", nav, nav)
		}
	}
	// The reveal reads the view's declaration, not held state.
	if script := keyboardScript(t); !strings.Contains(script, "data-message-nav") {
		t.Error("keyboard.js does not read data-message-nav, so the nav hints cannot follow a swap")
	}
}

// TestKeyboardScriptOwnsTheModeBar proves the bar's mode awareness and the
// button-to-key wiring live in static/keyboard.js, read the mode back out of
// the document instead of holding one, and press keys by raising the event the
// handler already listens for.
func TestKeyboardScriptOwnsTheModeBar(t *testing.T) {
	script := keyboardScript(t)
	for _, want := range []string{
		`document.querySelector("#main [data-mode]")`,
		`data-mode-group`,
		`syncModeBar();`,
		`"htmx:after:swap"`,
		// The click handler presses the key the button names: it reads the
		// attribute and hands that value to the event the keydown handler above
		// listens for, rather than calling anything of its own.
		`getAttribute("data-mode-key")`,
		`new KeyboardEvent("keydown", { key: key,`,
	} {
		if !strings.Contains(script, want) {
			t.Errorf("static/keyboard.js does not carry the bar's %q", want)
		}
	}
	// No new client state: the mode is the server's, read from the document.
	// A script that wrote it would be a second source of truth.
	for _, banned := range []string{`setAttribute("data-mode"`, `dataset.mode =`} {
		if strings.Contains(script, banned) {
			t.Errorf("static/keyboard.js writes the mode (%q); it must only read it", banned)
		}
	}
}
