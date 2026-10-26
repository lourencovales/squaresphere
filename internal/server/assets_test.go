package server_test

import (
	"maps"
	"math"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strconv"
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

// decorativeTokens are the colour tokens the contrast gate leaves unmeasured,
// each with the reason it is exempt. ADR-0016 and DESIGN.md make --border the
// decorative separator: it draws panel edges and dividers and is never the
// boundary of a control, so it is not held to 3:1. A control boundary is
// --border-control, which is measured. Any further exemption must be added to
// this list so it shows up in review instead of turning into an omission.
var decorativeTokens = map[string]string{
	"--border": "decorative separator, never a control boundary",
}

// colourPair is one contrast requirement: the foreground token drawn on the
// background token, at or above minRatio.
type colourPair struct {
	foreground string
	background string
	minRatio   float64
}

// tokens returns the tokens the pair names, both sides, so the spelling guard
// can walk them without caring which one is the foreground.
func (p colourPair) tokens() []string {
	return []string{p.foreground, p.background}
}

// contrastPairs is the role table from ADR-0016: text roles need WCAG AA 4.5:1
// for normal text, boundary roles 3:1 for non-text contrast.
var contrastPairs = []colourPair{
	{"--text", "--surface", 4.5},
	{"--text", "--bg", 4.5},
	{"--text-muted", "--surface", 4.5},
	{"--accent", "--surface", 4.5},
	{"--accent-contrast", "--accent", 4.5},
	{"--text", "--selected", 4.5},
	{"--danger", "--surface", 4.5},
	{"--border-control", "--surface", 3.0},
	{"--border-control", "--bg", 3.0},
}

// TestAppCSSTokenContrast measures the pairs in the served stylesheet instead
// of trusting the ratios written down in prose. A palette that has no dark-only
// token simply skips the pairs that name it, so the light legacy theme stays
// green without gaining tokens it never had.
func TestAppCSSTokenContrast(t *testing.T) {
	rec := get(t, "/static/app.css")
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", rec.Code)
	}
	palettes := colourPalettes(t, rec.Body.String())

	for _, token := range slices.Sorted(maps.Keys(decorativeTokens)) {
		if !paletteDefines(palettes, token) {
			t.Errorf("%s is exempted but defined in no palette; drop the stale exemption", token)
		}
	}

	// The per-palette skip below is right for a token a palette never had, but
	// the same branch would swallow a misspelt token name forever: every token
	// the role table names must exist in at least one palette.
	for _, pair := range contrastPairs {
		for _, token := range pair.tokens() {
			if !paletteDefines(palettes, token) {
				t.Errorf("contrastPairs names %s, which no palette defines; check the spelling", token)
			}
		}
	}

	for _, palette := range palettes {
		t.Run(palette.name, func(t *testing.T) {
			for _, pair := range contrastPairs {
				fg, hasFG := palette.props[pair.foreground]
				bg, hasBG := palette.props[pair.background]
				if !hasFG || !hasBG {
					t.Logf("skip %s on %s: absent from the %s palette", pair.foreground, pair.background, palette.name)
					continue
				}
				ratio := contrastRatio(t, fg, bg)
				t.Logf("%s on %s = %.2f:1 (need %.1f), %s on %s",
					pair.foreground, pair.background, ratio, pair.minRatio, fg, bg)
				if ratio < pair.minRatio {
					t.Errorf("%s on %s = %.2f:1, want at least %.1f (%s on %s, %s palette)",
						pair.foreground, pair.background, ratio, pair.minRatio, fg, bg, palette.name)
				}
			}
		})
	}
}

// TestDesignMDMatchesAppCSS keeps DESIGN.md's colours mapping from drifting
// away from the stylesheet it documents: the file describes the dark palette,
// so every value there must equal the dark :root block, and a token the
// stylesheet grows must be documented there too.
func TestDesignMDMatchesAppCSS(t *testing.T) {
	rec := get(t, "/static/app.css")
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", rec.Code)
	}
	dark := colourPalettes(t, rec.Body.String())[1]
	if dark.name != "dark" {
		t.Fatalf("palette = %q, want dark", dark.name)
	}
	design := designColours(t)

	for _, name := range slices.Sorted(maps.Keys(design)) {
		want := design[name]
		token := "--" + name
		got, ok := dark.props[token]
		if !ok {
			t.Errorf("DESIGN.md colours.%s = %s, but the dark :root block defines no %s", name, want, token)
			continue
		}
		if !strings.EqualFold(got, want) {
			t.Errorf("colours.%s = %s in DESIGN.md, %s = %s in app.css", name, want, token, got)
		}
	}

	for _, token := range slices.Sorted(maps.Keys(dark.props)) {
		name := strings.TrimPrefix(token, "--")
		if _, ok := design[name]; !ok {
			t.Errorf("app.css dark %s = %s is missing from DESIGN.md colours", token, dark.props[token])
		}
	}
}

// paletteDefines reports whether any palette declares token.
func paletteDefines(palettes []colourPalette, token string) bool {
	return slices.ContainsFunc(palettes, func(p colourPalette) bool {
		_, ok := p.props[token]
		return ok
	})
}

// colourPalette is one custom-property block of the stylesheet.
type colourPalette struct {
	name  string
	props map[string]string
}

// colourPalettes returns the light :root block and the one inside
// @media (prefers-color-scheme: dark).
func colourPalettes(t *testing.T, css string) []colourPalette {
	t.Helper()
	lightCSS, darkCSS, ok := strings.Cut(css, "@media (prefers-color-scheme: dark)")
	if !ok {
		t.Fatal("app.css has no @media (prefers-color-scheme: dark) block")
	}
	return []colourPalette{
		{name: "light", props: customProperties(t, lightCSS, "light")},
		{name: "dark", props: customProperties(t, darkCSS, "dark")},
	}
}

// customProperties returns the --name: value declarations of the first :root
// block in css, named palette in failure messages.
func customProperties(t *testing.T, css, palette string) map[string]string {
	t.Helper()
	i := strings.Index(css, ":root")
	if i < 0 {
		t.Fatalf("the %s palette has no :root block", palette)
	}
	block := css[i:]
	open, closing := strings.Index(block, "{"), strings.Index(block, "}")
	if open < 0 || closing < open {
		t.Fatalf("the %s :root block is not brace-delimited", palette)
	}
	props := make(map[string]string)
	for decl := range strings.SplitSeq(block[open+1:closing], ";") {
		name, value, ok := strings.Cut(decl, ":")
		name, value = strings.TrimSpace(name), strings.TrimSpace(value)
		if !ok || !strings.HasPrefix(name, "--") {
			continue
		}
		props[name] = value
	}
	if len(props) == 0 {
		t.Fatalf("the %s :root block declares no custom properties", palette)
	}
	return props
}

// designColours hand-parses the flat `key: "#hex"` lines of the colors
// mapping in DESIGN.md's YAML frontmatter. The mapping is a dozen scalars, so
// a YAML dependency would be more machinery than the drift check needs. Keys
// are returned without the leading --, values normalised to lower case.
func designColours(t *testing.T) map[string]string {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join("..", "..", "DESIGN.md"))
	if err != nil {
		t.Fatalf("read DESIGN.md: %v", err)
	}
	lines := strings.Split(string(raw), "\n")
	if len(lines) == 0 || strings.TrimSpace(lines[0]) != "---" {
		t.Fatal("DESIGN.md has no YAML frontmatter")
	}
	colours := make(map[string]string)
	inColours := false
	for _, line := range lines[1:] {
		trimmed := strings.TrimSpace(line)
		if trimmed == "---" {
			break
		}
		if trimmed == "" || strings.HasPrefix(trimmed, "#") {
			continue
		}
		if trimmed == line {
			// An unindented key ends the colours mapping.
			inColours = trimmed == "colors:"
			continue
		}
		if !inColours {
			continue
		}
		key, value, ok := strings.Cut(trimmed, ":")
		if !ok {
			t.Fatalf("DESIGN.md colors line %q is not a key: value pair", line)
		}
		colours[strings.TrimSpace(key)] = strings.ToLower(strings.Trim(strings.TrimSpace(value), `"'`))
	}
	if len(colours) == 0 {
		t.Fatal("DESIGN.md frontmatter has no colors mapping")
	}
	return colours
}

// contrastRatio is the WCAG 2.1 contrast ratio between two opaque hex colours.
func contrastRatio(t *testing.T, a, b string) float64 {
	t.Helper()
	la, lb := relativeLuminance(t, a), relativeLuminance(t, b)
	if la < lb {
		la, lb = lb, la
	}
	return (la + 0.05) / (lb + 0.05)
}

// relativeLuminance is the WCAG 2.1 relative luminance of a #rgb or #rrggbb
// colour: linearised sRGB channels weighted for human sensitivity.
func relativeLuminance(t *testing.T, hex string) float64 {
	t.Helper()
	digits := strings.TrimPrefix(strings.TrimSpace(hex), "#")
	if len(digits) == 3 {
		r, g, b := digits[0:1], digits[1:2], digits[2:3]
		digits = r + r + g + g + b + b
	}
	if len(digits) != 6 {
		t.Fatalf("colour %q is not #rgb or #rrggbb", hex)
	}
	var channels [3]uint8
	for i := range channels {
		v, err := strconv.ParseUint(digits[i*2:i*2+2], 16, 8)
		if err != nil {
			t.Fatalf("colour %q is not valid hex: %v", hex, err)
		}
		channels[i] = uint8(v)
	}
	return 0.2126*luminanceChannel(channels[0]) + 0.7152*luminanceChannel(channels[1]) + 0.0722*luminanceChannel(channels[2])
}

// luminanceChannel linearises one sRGB channel, WCAG 2.1's c/12.92 below
// 0.04045 and ((c+0.055)/1.055)^2.4 above it.
func luminanceChannel(v uint8) float64 {
	c := float64(v) / 255
	if c <= 0.04045 {
		return c / 12.92
	}
	return math.Pow((c+0.055)/1.055, 2.4)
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

// TestBaseIncludesLiveRegions proves the shell carries the two live regions
// before any content changes, empty and outside #main, and loads ui.js: a
// screen reader only announces text inserted into a region that was already
// present, so where the regions sit in the document is the mechanism.
func TestBaseIncludesLiveRegions(t *testing.T) {
	body := get(t, "/login").Body.String()
	for _, want := range []string{
		`<div id="announce-polite" class="visually-hidden" role="status" aria-atomic="true"></div>`,
		`<div id="announce-assertive" class="visually-hidden" role="alert" aria-atomic="true"></div>`,
		`src="/static/ui.js"`,
	} {
		if !strings.Contains(body, want) {
			t.Errorf("layout missing %q:\n%s", want, body)
		}
	}
	polite := strings.Index(body, `id="announce-polite"`)
	main := strings.Index(body, `<main id="main"`)
	if polite < 0 || main < 0 || polite > main {
		t.Errorf("live regions are not before #main, so a swap of it could remove them:\n%s", body)
	}
}
